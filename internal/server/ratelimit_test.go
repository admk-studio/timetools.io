package server

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func TestForwardedClientTrust(t *testing.T) {
	trusted, err := parseTrustedProxies(Config{TrustProxy: true, TrustedProxies: "10.0.0.0/24, ::1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ peer, header, want string }{
		{"10.0.0.1:80", "203.0.113.99, 198.51.100.10", "198.51.100.10"},
		{"10.0.0.1:80", "203.0.113.99, 198.51.100.10, 10.0.0.2", "198.51.100.10"},
		{"198.51.100.10:80", "203.0.113.99", "198.51.100.10"},
		{"10.0.0.1:80", "203.0.113.99, invalid", "10.0.0.1"},
		{"10.0.0.1:80", "invalid, 198.51.100.10", "198.51.100.10"},
		{"10.0.0.1:80", "", "10.0.0.1"},
		{"[::1]:80", "::ffff:198.51.100.10", "198.51.100.10"},
		{"[::1]:80", "2001:0db8:0:0::1", "2001:db8::1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = tc.peer
		r.Header.Set("X-Forwarded-For", tc.header)
		if got := clientIP(r, trusted); got != tc.want {
			t.Errorf("peer=%s header=%q: got %s want %s", tc.peer, tc.header, got, tc.want)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.1:80"
	r.Header.Add("X-Forwarded-For", "203.0.113.99")
	r.Header.Add("X-Forwarded-For", "198.51.100.10")
	if got := clientIP(r, trusted); got != "198.51.100.10" {
		t.Errorf("multiple headers: %s", got)
	}
}

func TestTrustedProxyConfig(t *testing.T) {
	for _, value := range []string{"", "bad", "10.0.0.1,", "10.0.0.0/99"} {
		if _, err := parseTrustedProxies(Config{TrustProxy: true, TrustedProxies: value}); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
	if prefixes, err := parseTrustedProxies(Config{TrustedProxies: "10.0.0.1"}); err != nil || len(prefixes) != 0 {
		t.Fatal("proxy trust should default to disabled")
	}
}

func TestLimiterCapacityAndExpiry(t *testing.T) {
	now := testInstant
	l := newLimiter(120, 3, func() time.Time { return now })
	for i := 0; i < maxBuckets; i++ {
		if !l.allow(fmt.Sprint(i)) {
			t.Fatalf("rejected initial client %d", i)
		}
	}
	// Consume a client's remaining burst. Overflow must not evict its debt.
	l.allow("0")
	l.allow("0")
	for i := 0; i < 100; i++ {
		if l.allow("overflow" + fmt.Sprint(i)) {
			t.Fatal("allowed overflow before expiry")
		}
	}
	if l.allow("0") {
		t.Fatal("overflow reset exhausted client")
	}
	if len(l.buckets) != maxBuckets || l.order.Len() != maxBuckets {
		t.Fatal("capacity exceeded")
	}
	now = now.Add(1499 * time.Millisecond)
	if l.allow("new") {
		t.Fatal("expired before fractional refill interval")
	}
	now = now.Add(time.Millisecond)
	if !l.allow("new") {
		t.Fatal("idle bucket was not reclaimed")
	}
	if len(l.buckets) != maxBuckets || l.order.Len() != maxBuckets {
		t.Fatal("capacity changed")
	}
}

func TestUntrustedPeerCannotRedirect(t *testing.T) {
	s := testServer(t)
	var err error
	s.trustedProxies, err = parseTrustedProxies(Config{TrustProxy: true, TrustedProxies: "10.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "http://example.com/tokyo", nil)
	r.Header.Set("User-Agent", browserUA)
	r.Header.Set("Accept", htmlAccept)
	r.Header.Set("X-Forwarded-Proto", "http")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, r)
	if rec.Code != 200 {
		t.Errorf("untrusted peer triggered status %d", rec.Code)
	}
}

// Visitors arrive as visitor -> Cloudflare -> local proxy -> server. Each
// needs its own limit, and nobody may pick somebody else's.
func TestClientBehindCloudflare(t *testing.T) {
	trusted, err := parseTrustedProxies(Config{TrustProxy: true, TrustedProxies: "private, Cloudflare"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, peer, forwarded, connecting, want string }{
		{"proxy replaces the chain", "10.0.1.5:80", "172.70.1.2", "198.51.100.10", "198.51.100.10"},
		{"proxy appends to the chain", "10.0.1.5:80", "198.51.100.10, 172.70.1.2", "198.51.100.10", "198.51.100.10"},
		{"visitor invents a chain", "10.0.1.5:80", "203.0.113.1, 198.51.100.10, 172.70.1.2", "198.51.100.10", "198.51.100.10"},
		{"visitor inside Cloudflare's own ranges", "10.0.1.5:80", "203.0.113.1, 104.28.5.5, 172.70.1.2", "104.28.5.5", "104.28.5.5"},
		{"IPv6 visitor", "172.18.0.3:80", "162.158.9.9", "2001:db8:1:2:3:4:5:6", "2001:db8:1:2:3:4:5:6"},
		{"no local proxy", "172.70.1.2:443", "", "198.51.100.10", "198.51.100.10"},
		{"past Cloudflare with a forged header", "10.0.1.5:80", "203.0.113.7", "198.51.100.10", "203.0.113.7"},
		{"direct with a forged header", "203.0.113.7:80", "172.70.1.2", "198.51.100.10", "203.0.113.7"},
		{"header missing", "10.0.1.5:80", "198.51.100.10, 172.70.1.2", "", "198.51.100.10"},
		{"header unusable", "10.0.1.5:80", "172.70.1.2", "nonsense", "172.70.1.2"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = tc.peer
		r.Header.Set("X-Forwarded-For", tc.forwarded)
		r.Header.Set("CF-Connecting-IP", tc.connecting)
		if got := clientIP(r, trusted); got != tc.want {
			t.Errorf("%s: got %s want %s", tc.name, got, tc.want)
		}
	}
	// Without "cloudflare" in the list the header means nothing.
	private, _ := parseTrustedProxies(Config{TrustProxy: true, TrustedProxies: "private"})
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.1.5:80"
	r.Header.Set("X-Forwarded-For", "172.70.1.2")
	r.Header.Set("CF-Connecting-IP", "198.51.100.10")
	if got := clientIP(r, private); got != "172.70.1.2" {
		t.Errorf("header believed without configuration: %s", got)
	}
}

func TestLimiterKey(t *testing.T) {
	for in, want := range map[string]string{
		"198.51.100.10":        "198.51.100.10",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::1": "2001:db8:1:2::/64",
		"2001:db8:1:3::1":      "2001:db8:1:3::/64",
		"unknown":              "unknown",
	} {
		if got := limiterKey(in); got != want {
			t.Errorf("limiterKey(%s) = %s, want %s", in, got, want)
		}
	}
}

// Behind Cloudflare the upgrade to HTTPS follows the visitor's connection.
// X-Forwarded-Proto alone could say "http" for a visitor already on HTTPS,
// and redirecting that visitor would never end.
func TestHTTPSUpgradeBehindCloudflare(t *testing.T) {
	s := testServer(t)
	var err error
	s.trustedProxies, err = parseTrustedProxies(Config{TrustProxy: true, TrustedProxies: "private,cloudflare"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		visitor, proto, ua, accept string
		want                       int
	}{
		{`{"scheme":"http"}`, "https", browserUA, htmlAccept, 301},
		{`{"scheme":"https"}`, "http", browserUA, htmlAccept, 200},
		{`{"scheme":"https"}`, "https", browserUA, htmlAccept, 200},
		{`{"scheme":"http"}`, "https", curlUA, "*/*", 200},
		{"", "http", browserUA, htmlAccept, 301},
		{"broken", "http", browserUA, htmlAccept, 301},
	} {
		r := httptest.NewRequest("GET", "http://timetools.io/tokyo", nil)
		r.RemoteAddr = "10.0.1.5:80"
		r.Header.Set("User-Agent", tc.ua)
		r.Header.Set("Accept", tc.accept)
		r.Header.Set("X-Forwarded-Proto", tc.proto)
		if tc.visitor != "" {
			r.Header.Set("CF-Visitor", tc.visitor)
		}
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, r)
		if rec.Code != tc.want {
			t.Errorf("visitor=%s proto=%s ua=%.8s: %d, want %d", tc.visitor, tc.proto, tc.ua, rec.Code, tc.want)
		}
	}
}
