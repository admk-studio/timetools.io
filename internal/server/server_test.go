package server

import (
	"encoding/json"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/admk-studio/timetools.io/internal/tz"
)

var testInstant = time.Date(2024, 7, 16, 13, 41, 7, 0, time.UTC)

func testServer(t *testing.T) *Server {
	t.Helper()
	cfg := FromEnv()
	cfg.Version = "test"
	s, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return testInstant }
	return s
}

// get performs a request as a given kind of client and returns the
// response and body.
func get(t *testing.T, s *Server, path, userAgent, accept string) (*http.Response, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	resp := rec.Result()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(body)
}

const (
	curlUA     = "curl/8.5.0"
	browserUA  = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36"
	htmlAccept = "text/html,application/xhtml+xml,*/*;q=0.8"
)

func TestCityText(t *testing.T) {
	s := testServer(t)
	resp, body := get(t, s, "/tokyo", curlUA, "*/*")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("content type = %q", ct)
	}
	for _, want := range []string{"Tokyo", "Asia/Tokyo", "22:41:07", "UTC+09:00"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q:\n%s", want, body)
		}
	}
}

func TestCityHTML(t *testing.T) {
	s := testServer(t)
	resp, body := get(t, s, "/tokyo", browserUA, htmlAccept)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("content type = %q", ct)
	}
	for _, want := range []string{"<!doctype html>", "Tokyo", "Asia/Tokyo", "data-offset=\"32400\"", `<link rel="canonical" href="https://timetools.io/Asia/Tokyo">`} {
		if !strings.Contains(body, want) {
			t.Errorf("html missing %q", want)
		}
	}
	if resp.Header.Get("Content-Security-Policy") == "" {
		t.Error("HTML page missing CSP header")
	}
}

func TestCityJSON(t *testing.T) {
	s := testServer(t)
	for _, path := range []string{"/tokyo?format=json", "/tokyo"} {
		accept := "*/*"
		if !strings.Contains(path, "format") {
			accept = "application/json"
		}
		resp, body := get(t, s, path, curlUA, accept)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d", resp.StatusCode)
		}
		var parsed struct {
			Locations []struct {
				Timezone string `json:"timezone"`
				Unix     int64  `json:"unix"`
			} `json:"locations"`
		}
		if err := json.Unmarshal([]byte(body), &parsed); err != nil {
			t.Fatalf("bad JSON for %s: %v", path, err)
		}
		if len(parsed.Locations) != 1 || parsed.Locations[0].Timezone != "Asia/Tokyo" {
			t.Errorf("unexpected payload: %s", body)
		}
		if parsed.Locations[0].Unix != testInstant.Unix() {
			t.Errorf("unix = %d, want %d", parsed.Locations[0].Unix, testInstant.Unix())
		}
		if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
			t.Error("JSON response missing CORS header")
		}
	}
}

func TestMultiCity(t *testing.T) {
	s := testServer(t)
	_, body := get(t, s, "/nyc/london/tokyo", curlUA, "*/*")
	for _, want := range []string{"New York", "London", "Tokyo", "working hours"} {
		if !strings.Contains(body, want) {
			t.Errorf("comparison missing %q:\n%s", want, body)
		}
	}
}

func TestFullIANAPath(t *testing.T) {
	// A path with a slash that is itself one zone must not be split.
	s := testServer(t)
	_, body := get(t, s, "/america/new_york", curlUA, "*/*")
	if !strings.Contains(body, "America/New_York") {
		t.Errorf("IANA path not resolved as one zone:\n%s", body)
	}
	if strings.Contains(body, "working hours") {
		t.Error("single zone rendered as comparison table")
	}
}

func TestNotFound(t *testing.T) {
	s := testServer(t)
	resp, body := get(t, s, "/tokio", curlUA, "*/*")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	if !strings.Contains(body, "tokyo") {
		t.Errorf("404 body should suggest tokyo:\n%s", body)
	}

	resp, body = get(t, s, "/tokio", curlUA, "application/json")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("json status = %d, want 404", resp.StatusCode)
	}
	if !strings.Contains(body, `"suggestions"`) {
		t.Errorf("json 404 missing suggestions: %s", body)
	}
}

func TestSpecialEndpoints(t *testing.T) {
	s := testServer(t)

	if _, body := get(t, s, "/unix", curlUA, "*/*"); strings.TrimSpace(body) != "1721137267" {
		t.Errorf("/unix = %q", body)
	}
	if _, body := get(t, s, "/utc", curlUA, "*/*"); strings.TrimSpace(body) != "2024-07-16T13:41:07Z" {
		t.Errorf("/utc = %q", body)
	}
	if resp, body := get(t, s, "/health", curlUA, "*/*"); resp.StatusCode != 200 || strings.TrimSpace(body) != "ok" {
		t.Errorf("/health = %d %q", resp.StatusCode, body)
	}
	if _, body := get(t, s, "/version", curlUA, "*/*"); strings.TrimSpace(body) != "test" {
		t.Errorf("/version = %q", body)
	}
	if _, body := get(t, s, "/", curlUA, "*/*"); !strings.Contains(body, "curl -L timetools.io/tokyo") {
		t.Errorf("root help missing examples:\n%s", body)
	}
	if _, body := get(t, s, "/", browserUA, htmlAccept); !strings.Contains(body, "<!doctype html>") {
		t.Error("root for a browser should be HTML")
	}
}

func TestZones(t *testing.T) {
	s := testServer(t)
	_, body := get(t, s, "/zones?q=india", curlUA, "*/*")
	if !strings.Contains(body, "Asia/Kolkata") {
		t.Errorf("/zones?q=india missing Asia/Kolkata:\n%s", body)
	}
	resp, _ := get(t, s, "/zones?q=zzzz", curlUA, "*/*")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("/zones with no matches = %d, want 404", resp.StatusCode)
	}
	_, all := get(t, s, "/zones", curlUA, "*/*")
	if !strings.Contains(all, "312 zones") {
		t.Errorf("/zones should list all 312:\n%s", all[len(all)-40:])
	}
}

func TestMethodNotAllowed(t *testing.T) {
	s := testServer(t)
	req := httptest.NewRequest(http.MethodPost, "/tokyo", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST = %d, want 405", rec.Code)
	}
}

func TestTooManyCities(t *testing.T) {
	s := testServer(t)
	resp, _ := get(t, s, "/"+strings.Repeat("tokyo/", 11)+"tokyo", curlUA, "*/*")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("11+ cities = %d, want 404", resp.StatusCode)
	}
}

func TestPlainOption(t *testing.T) {
	s := testServer(t)
	_, colored := get(t, s, "/tokyo", curlUA, "*/*")
	if !strings.Contains(colored, "\x1b[") {
		t.Error("default output should use color")
	}
	_, plain := get(t, s, "/tokyo?plain", curlUA, "*/*")
	if strings.Contains(plain, "\x1b[") {
		t.Error("?plain output must not use color")
	}
}

func TestNegotiate(t *testing.T) {
	tests := []struct {
		ua, accept, query string
		want              format
	}{
		{curlUA, "*/*", "", formatText},
		{"Wget/1.21", "*/*", "", formatText},
		{browserUA, htmlAccept, "", formatHTML},
		{browserUA, htmlAccept, "format=text", formatText},
		{curlUA, "application/json", "", formatJSON},
		{curlUA, "*/*", "format=json", formatJSON},
		{browserUA, htmlAccept, "format=json", formatJSON},
		// Unknown clients get text: mangled text in a browser beats
		// HTML soup in a terminal.
		{"SomeNewTool/1.0", "*/*", "", formatText},
		// Search engines and link previews get the page.
		{"Mozilla/5.0 (compatible; bingbot/2.0; +http://www.bing.com/bingbot.htm)", "*/*", "", formatHTML},
		{"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)", "", "", formatHTML},
		{"facebookexternalhit/1.1", "*/*", "", formatHTML},
		{"Slackbot-LinkExpanding 1.0 (+https://api.slack.com/robots)", "*/*", "", formatHTML},
		{"Twitterbot/1.0", "*/*", "format=text", formatText},
		// So do none of the usual script clients.
		{"HTTPie/3.2.2", "*/*", "", formatText},
		{"Mozilla/5.0 (Windows NT 10.0; en-US) PowerShell/7.4.1", "*/*", "", formatText},
		{"python-requests/2.32", "*/*", "", formatText},
		{"node", "*/*", "", formatText},
		{"", "", "", formatText},
	}
	for _, tt := range tests {
		url := "/tokyo"
		if tt.query != "" {
			url += "?" + tt.query
		}
		req := httptest.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("User-Agent", tt.ua)
		req.Header.Set("Accept", tt.accept)
		if got := negotiate(req); got != tt.want {
			t.Errorf("negotiate(ua=%q accept=%q query=%q) = %d, want %d",
				tt.ua, tt.accept, tt.query, got, tt.want)
		}
	}
}

func TestRateLimit(t *testing.T) {
	clock := testInstant
	l := newLimiter(60, 5, func() time.Time { return clock })

	// The burst allows the first five, then we're dry.
	for i := 0; i < 5; i++ {
		if !l.allow("1.2.3.4") {
			t.Fatalf("request %d should be allowed", i)
		}
	}
	if l.allow("1.2.3.4") {
		t.Error("burst exhausted, should be denied")
	}
	// Other clients are unaffected.
	if !l.allow("5.6.7.8") {
		t.Error("second client should be allowed")
	}
	// One second at 60 rpm refills one token.
	clock = clock.Add(time.Second)
	if !l.allow("1.2.3.4") {
		t.Error("token should have refilled")
	}
	if l.allow("1.2.3.4") {
		t.Error("only one token should have refilled")
	}
}

func TestRateLimitEndToEnd(t *testing.T) {
	cfg := FromEnv()
	cfg.RateRPM, cfg.RateBurst = 60, 3
	s, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return testInstant }
	s.limiter = newLimiter(cfg.RateRPM, cfg.RateBurst, s.now)

	var last *http.Response
	for i := 0; i < 4; i++ {
		last, _ = get(t, s, "/tokyo", curlUA, "*/*")
	}
	if last.StatusCode != http.StatusTooManyRequests {
		t.Errorf("4th request = %d, want 429", last.StatusCode)
	}
	// Health stays reachable even when throttled.
	if resp, _ := get(t, s, "/health", curlUA, "*/*"); resp.StatusCode != http.StatusOK {
		t.Errorf("health while throttled = %d, want 200", resp.StatusCode)
	}
}

func TestClientIP(t *testing.T) {
	trusted, err := parseTrustedProxies(Config{TrustProxy: true, TrustedProxies: "10.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.1:5555"
	req.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.1")

	if ip := clientIP(req, nil); ip != "10.0.0.1" {
		t.Errorf("untrusted proxy: ip = %q, want 10.0.0.1", ip)
	}
	if ip := clientIP(req, trusted); ip != "203.0.113.9" {
		t.Errorf("trusted proxy: ip = %q, want 203.0.113.9", ip)
	}
}

func TestHTTPSUpgradeForBrowsersOnly(t *testing.T) {
	cfg := FromEnv()
	cfg.TrustProxy = true
	cfg.TrustedProxies = "192.0.2.1"
	s, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return testInstant }

	req := httptest.NewRequest(http.MethodGet, "http://timetools.io/tokyo", nil)
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", htmlAccept)
	req.Header.Set("X-Forwarded-Proto", "http")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("browser over http = %d, want 301", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "https://timetools.io/tokyo" {
		t.Errorf("redirect location = %q", loc)
	}

	// curl over plain HTTP gets the answer, not a redirect.
	req = httptest.NewRequest(http.MethodGet, "http://timetools.io/tokyo", nil)
	req.Header.Set("User-Agent", curlUA)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("X-Forwarded-Proto", "http")
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("curl over http = %d, want 200", rec.Code)
	}

	// Without a trusted proxy the header is not believed: no redirect.
	s2 := testServer(t)
	req = httptest.NewRequest(http.MethodGet, "http://timetools.io/tokyo", nil)
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", htmlAccept)
	req.Header.Set("X-Forwarded-Proto", "http")
	rec = httptest.NewRecorder()
	s2.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("untrusted proxy = %d, want 200 (no redirect)", rec.Code)
	}
}

func TestCityHTMLLinks(t *testing.T) {
	s := testServer(t)
	_, body := get(t, s, "/australia/adelaide", browserUA, htmlAccept)
	for _, want := range []string{
		"<title>Current Time in Adelaide — ",
		`href="/timezone-converter?from=Australia%2FAdelaide"`,
		"Other time zones in Australia",
		`href="/Australia/Sydney"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("html missing %q", want)
		}
	}
	if strings.Contains(body, `href="/Australia/Adelaide"`) {
		t.Error("page links to itself in the related zones")
	}
	// A single-zone country gets no related-zones section.
	if _, body := get(t, s, "/tokyo", browserUA, htmlAccept); strings.Contains(body, "Other time zones in") {
		t.Error("Tokyo page should have no related zones")
	}
	// The landing page links to city pages.
	if _, body := get(t, s, "/", browserUA, htmlAccept); !strings.Contains(body, `href="/Asia/Tokyo"`) {
		t.Error("landing page missing city links")
	}
}

func TestDataHeaders(t *testing.T) {
	s := testServer(t)
	for _, tc := range []struct{ path, accept string }{
		{"/unix", "*/*"}, {"/utc", "*/*"}, {"/tokyo", "*/*"}, {"/tokyo", "application/json"},
		{"/", "*/*"}, {"/zones", "*/*"}, {"/tokio", "*/*"}, {"/tokio", "application/json"},
	} {
		resp, _ := get(t, s, tc.path, curlUA, tc.accept)
		for name, want := range map[string]string{
			"Cache-Control": "no-store", "Vary": "Accept, User-Agent", "Access-Control-Allow-Origin": "*",
		} {
			if got := resp.Header.Get(name); got != want {
				t.Errorf("%s (%s): %s = %q, want %q", tc.path, tc.accept, name, got, want)
			}
		}
	}
	if resp, _ := get(t, s, "/tokyo", browserUA, htmlAccept); resp.Header.Get("Vary") != "Accept, User-Agent" {
		t.Errorf("page Vary = %q", resp.Header.Get("Vary"))
	}
}

// Every canonical address must lead to the page that names it.
func TestCanonicalAddresses(t *testing.T) {
	s := testServer(t)
	s.limiter = newLimiter(1e9, 1e9, time.Now)
	canonical := regexp.MustCompile(`<link rel="canonical" href="https://timetools\.io([^"]*)">`)
	queries := tz.Names()
	for _, z := range tz.Zones() {
		queries = append(queries, z.Name)
	}
	queries = append(queries, "utc+5:30", "gmt-3", "nyc/london/tokyo", "etc/gmt+5", "us/pacific", "europe/amsterdam")
	for _, q := range queries {
		if q == "utc" {
			continue // the bare timestamp, not a page
		}
		_, body := get(t, s, "/"+url.PathEscape(q), browserUA, htmlAccept)
		if strings.Contains(q, "/") {
			_, body = get(t, s, "/"+q, browserUA, htmlAccept)
		}
		m := canonical.FindStringSubmatch(body)
		if m == nil {
			t.Errorf("%s: no canonical address", q)
			continue
		}
		path := html.UnescapeString(m[1])
		resp, again := get(t, s, path, browserUA, htmlAccept)
		if resp.StatusCode != 200 {
			t.Errorf("%s: canonical %s answers %d", q, path, resp.StatusCode)
			continue
		}
		if m2 := canonical.FindStringSubmatch(again); m2 == nil || m2[1] != m[1] {
			t.Errorf("%s: canonical %s names another address", q, path)
		}
	}
}

func TestTooManyPlacesExplained(t *testing.T) {
	s := testServer(t)
	path := "/" + strings.Repeat("tokyo/", 10) + "tokyo"
	if _, body := get(t, s, path, curlUA, "*/*"); !strings.Contains(body, "That is 11 places") {
		t.Errorf("text: %s", body)
	}
	_, body := get(t, s, path, curlUA, "application/json")
	var v struct {
		Error         string
		Places, Limit int
	}
	if err := json.Unmarshal([]byte(body), &v); err != nil || v.Places != 11 || v.Limit != 10 {
		t.Errorf("json: %s (%v)", body, err)
	}
	if _, body := get(t, s, path, browserUA, htmlAccept); !strings.Contains(body, "up to 10 places") {
		t.Errorf("html does not explain the limit")
	}
}
