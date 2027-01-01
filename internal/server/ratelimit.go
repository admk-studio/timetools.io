package server

import (
	"container/list"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// limiter is a per-client token bucket. State is in memory: a restart
// forgives everyone, which is the right trade for a service like this.
type limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	rate    float64 // tokens added per second
	burst   float64 // bucket capacity
	now     func() time.Time
	order   *list.List // least recently used first
}

type bucket struct {
	tokens float64
	last   time.Time
	entry  *list.Element
}

// maxBuckets is a hard bound. Only fully replenished idle buckets may be
// replaced, so rotating identities cannot reset active clients' limits.
const maxBuckets = 8192

func newLimiter(rpm, burst int, now func() time.Time) *limiter {
	return &limiter{
		buckets: make(map[string]*bucket),
		order:   list.New(),
		rate:    float64(rpm) / 60,
		burst:   float64(burst),
		now:     now,
	}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= maxBuckets {
			oldest := l.order.Front()
			old := l.buckets[oldest.Value.(string)]
			if now.Sub(old.last).Seconds()*l.rate < l.burst {
				return false
			}
			delete(l.buckets, oldest.Value.(string))
			l.order.Remove(oldest)
		}
		b = &bucket{tokens: l.burst, last: now, entry: l.order.PushBack(key)}
		l.buckets[key] = b
	}

	l.order.MoveToBack(b.entry)
	b.tokens += now.Sub(b.last).Seconds() * l.rate
	if b.tokens > l.burst {
		b.tokens = l.burst
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// privateRanges is what "private" stands for in TT_TRUSTED_PROXIES: the
// loopback and private networks a proxy on the same host connects from.
var privateRanges = mustPrefixes(
	"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16",
	"::1/128", "fc00::/7",
)

// cloudflareRanges is what "cloudflare" stands for: the addresses
// published at https://www.cloudflare.com/ips/ (read 1 January 2027).
var cloudflareRanges = mustPrefixes(
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22",
	"141.101.64.0/18", "108.162.192.0/18", "190.93.240.0/20", "188.114.96.0/20",
	"197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13",
	"104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32",
	"2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32",
)

func mustPrefixes(values ...string) []netip.Prefix {
	prefixes := make([]netip.Prefix, len(values))
	for i, v := range values {
		prefixes[i] = netip.MustParsePrefix(v)
	}
	return prefixes
}

// parseTrustedProxies requires explicit peers whenever forwarded headers are enabled.
func parseTrustedProxies(cfg Config) ([]netip.Prefix, error) {
	if !cfg.TrustProxy {
		return nil, nil
	}
	if strings.TrimSpace(cfg.TrustedProxies) == "" {
		return nil, fmt.Errorf("TT_TRUST_PROXY requires TT_TRUSTED_PROXIES (proxy IPs or CIDRs)")
	}
	var prefixes []netip.Prefix
	for _, value := range strings.Split(cfg.TrustedProxies, ",") {
		value = strings.TrimSpace(value)
		if strings.EqualFold(value, "private") {
			prefixes = append(prefixes, privateRanges...)
		} else if strings.EqualFold(value, "cloudflare") {
			prefixes = append(prefixes, cloudflareRanges...)
		} else if ip, err := netip.ParseAddr(value); err == nil {
			ip = ip.Unmap()
			prefixes = append(prefixes, netip.PrefixFrom(ip, ip.BitLen()))
		} else if prefix, err := netip.ParsePrefix(value); err == nil {
			prefixes = append(prefixes, prefix.Masked())
		} else {
			return nil, fmt.Errorf("invalid trusted proxy %q", value)
		}
	}
	return prefixes, nil
}

func trustedIP(ip netip.Addr, prefixes []netip.Prefix) bool {
	for _, prefix := range prefixes {
		if prefix.Contains(ip.Unmap()) {
			return true
		}
	}
	return false
}

func remoteIP(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, _ := netip.ParseAddr(host)
	return ip.Unmap()
}

// Walk from the connected peer toward the client, stopping at the first
// untrusted address. An untrusted leftmost header value cannot override it.
// Malformed chains fall back to the connected peer, never a supplied identity.
//
// Cloudflare overwrites CF-Connecting-IP with the visitor's address, so once
// the walk reaches a trusted Cloudflare address that header names the client.
func clientIP(r *http.Request, prefixes []netip.Prefix) string {
	peer := remoteIP(r)
	if !peer.IsValid() {
		return "unknown"
	}
	ip := peer
	values := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(values) - 1; trustedIP(ip, prefixes); i-- {
		if trustedIP(ip, cloudflareRanges) {
			if visitor, err := netip.ParseAddr(r.Header.Get("CF-Connecting-IP")); err == nil {
				return visitor.Unmap().String()
			}
		}
		if i < 0 {
			break
		}
		next, err := netip.ParseAddr(strings.TrimSpace(values[i]))
		if err != nil {
			return peer.String()
		}
		ip = next.Unmap()
	}
	return ip.String()
}

// limiterKey is the identity a client's requests are counted under. One
// IPv6 customer usually holds a whole /64, so those count as one client.
func limiterKey(client string) string {
	ip, err := netip.ParseAddr(client)
	if err != nil || ip.Is4() {
		return client
	}
	prefix, err := ip.WithZone("").Prefix(64)
	if err != nil {
		return client
	}
	return prefix.String()
}

// forwardedScheme is the scheme the visitor used, as reported by a trusted
// proxy, or "". Cloudflare's own header wins: behind it, X-Forwarded-Proto
// can describe the connection from Cloudflare instead of the visitor's.
func (s *Server) forwardedScheme(r *http.Request) string {
	if !trustedIP(remoteIP(r), s.trustedProxies) {
		return ""
	}
	if visitor := r.Header.Get("CF-Visitor"); visitor != "" {
		var v struct {
			Scheme string `json:"scheme"`
		}
		if json.Unmarshal([]byte(visitor), &v) == nil && v.Scheme != "" {
			return v.Scheme
		}
	}
	return r.Header.Get("X-Forwarded-Proto")
}
