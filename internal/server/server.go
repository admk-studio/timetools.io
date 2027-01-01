// Package server is the HTTP layer: routing, format negotiation between
// terminals and browsers, rate limiting, and the HTML pages.
package server

import (
	"embed"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

//go:embed static/3c742b38d7cf4a149482bb6a3d50c987.txt
var indexNowKey string

//go:embed static/google836ae15ac195447e.html static/BingSiteAuth.xml static/sitemap.xml
var searchFiles embed.FS

type Server struct {
	cfg            Config
	trustedProxies []netip.Prefix
	log            *slog.Logger
	limiter        *limiter
	tmpl           *template.Template

	// now is swappable so handler tests can pin the clock.
	now func() time.Time
}

func New(cfg Config, log *slog.Logger) (*Server, error) {
	trusted, err := parseTrustedProxies(cfg)
	if err != nil {
		return nil, err
	}
	tmpl, err := parseTemplates()
	if err != nil {
		return nil, fmt.Errorf("parsing templates: %w", err)
	}
	return &Server{
		cfg:            cfg,
		trustedProxies: trusted,
		log:            log,
		limiter:        newLimiter(cfg.RateRPM, cfg.RateBurst, time.Now),
		tmpl:           tmpl,
		now:            time.Now,
	}, nil
}

// Handler returns the full middleware stack.
func (s *Server) Handler() http.Handler {
	return s.recoverPanics(s.rateLimit(http.HandlerFunc(s.route)))
}

// HTTPServer wraps the handler in an http.Server with timeouts suitable
// for a small public service.
func (s *Server) HTTPServer() *http.Server {
	return &http.Server{
		Addr:              s.cfg.Addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
}

func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// `curl timetools.io/tokyo` has to work without -L, so the proxy must
	// not blanket-redirect to HTTPS. Instead we upgrade selectively:
	// browsers get sent to HTTPS, terminals get their answer over HTTP.
	// Only possible when a trusted proxy reports the original scheme.
	if s.forwardedScheme(r) == "http" && negotiate(r) == formatHTML {
		http.Redirect(w, r, "https://"+r.Host+r.URL.RequestURI(), http.StatusMovedPermanently)
		return
	}

	head, rest, _ := strings.Cut(rawPath(r), "/")
	switch strings.ToLower(head) {
	case "week":
		s.handleWeek(w, r, rest)
		return
	case "until":
		s.handleUntil(w, r, rest)
		return
	}

	switch trimPath(r) {
	case "":
		s.handleRoot(w, r)
	case "help":
		s.handleHelp(w, r)
	case "timezone-converter":
		s.handleConverter(w, r)
	case "health", "healthz":
		s.writeText(w, http.StatusOK, "ok\n")
	case "version":
		s.writeText(w, http.StatusOK, s.cfg.Version+"\n")
	case "unix", "epoch":
		if at, ok := s.localMoment(w, r, ""); ok {
			s.writeText(w, http.StatusOK, fmt.Sprintf("%d\n", at.Unix()))
		}
	case "utc":
		if at, ok := s.localMoment(w, r, ""); ok {
			s.writeText(w, http.StatusOK, at.Format(time.RFC3339)+"\n")
		}
	case "places":
		s.handlePlaces(w, r)
	case "go":
		s.handleGo(w, r)
	case "examples":
		s.handleDocs(w, r, "examples")
	case "api":
		s.handleDocs(w, r, "api")
	case "zones":
		s.handleZones(w, r)
	case "3c742b38d7cf4a149482bb6a3d50c987.txt":
		s.writeText(w, http.StatusOK, indexNowKey)
	case "google836ae15ac195447e.html", "bingsiteauth.xml", "sitemap.xml":
		name := trimPath(r)
		contentType := "application/xml; charset=utf-8"
		if name == "bingsiteauth.xml" {
			name = "BingSiteAuth.xml"
		} else if name == "google836ae15ac195447e.html" {
			contentType = "text/html; charset=utf-8"
		}
		data, err := searchFiles.ReadFile("static/" + name)
		if err != nil {
			http.Error(w, "file unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", contentType)
		if r.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
	case "robots.txt":
		s.writeText(w, http.StatusOK, "User-agent: *\nAllow: /\n\nSitemap: https://timetools.io/sitemap.xml\n")
	case "favicon.ico":
		w.WriteHeader(http.StatusNoContent)
	default:
		s.handleCities(w, r)
	}
}

func (s *Server) rateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Health checks must never be throttled or the orchestrator
		// will restart a perfectly healthy container.
		if p := trimPath(r); p == "health" || p == "healthz" {
			next.ServeHTTP(w, r)
			return
		}
		if !s.limiter.allow(limiterKey(clientIP(r, s.trustedProxies))) {
			w.Header().Set("Retry-After", "10")
			s.writeText(w, http.StatusTooManyRequests,
				"easy there — rate limit hit, try again in a few seconds\n")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				// Without the address: the API page says requests aren't logged.
				s.log.Error("panic serving request", "err", err, "stack", string(debug.Stack()))
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) writeText(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	setDataHeaders(w)
	w.WriteHeader(status)
	fmt.Fprint(w, body)
}

// setDataHeaders marks an answer for programs: never stored, because it is
// out of date a second later; different per client at the same address; and
// readable by scripts on other sites.
func setDataHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Accept, User-Agent")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	setDataHeaders(w)
	w.WriteHeader(status)
	w.Write(append(escapeControls(body), '\n'))
}

// escapeControls writes what a terminal could act on, or hide, as \u escapes.
// encoding/json only does so below U+0020, which leaves the C1 controls.
func escapeControls(body []byte) []byte {
	var out []byte
	for _, r := range string(body) {
		if r >= 0x7f && !unicode.IsPrint(r) {
			for _, unit := range utf16.Encode([]rune{r}) {
				out = fmt.Appendf(out, "\\u%04x", unit)
			}
			continue
		}
		out = utf8.AppendRune(out, r)
	}
	return out
}
