package server

import (
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

func serverAt(t *testing.T, when string) *Server {
	t.Helper()
	s := testServer(t)
	at, err := time.Parse(time.RFC3339, when)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return at }
	s.limiter = newLimiter(1e9, 1e9, time.Now)
	return s
}

func TestConversionText(t *testing.T) {
	s := serverAt(t, "2027-01-01T12:00:00Z")
	for path, want := range map[string][]string{
		"/5pm_nyc_in_tokyo":                               {"New York   17:00     Fri, Jan 1", "Tokyo      07:00     Sat, Jan 2 +1d"},
		"/5pm%20nyc%20in%20tokyo":                         {"Tokyo      07:00"},
		"/5pm+nyc+to+tokyo":                               {"Tokyo      07:00"},
		"/17:30_utc+5:30_in_london":                       {"UTC+05:30   17:30", "London      12:00"},
		"/noon_kathmandu_in_utc":                          {"UTC         06:15"},
		"/2027-07-01_9am_london_in_nyc/tokyo":             {"New York   04:00     Thu, Jul 1", "Tokyo      17:00"},
		"/now_tokyo_in_london":                            {"Tokyo    21:00", "London   12:00"},
		"/5pm_paris,texas_in_paris,france":                {"Paris, Texas    17:00", "Paris, France   00:00     Sat, Jan 2 +1d"},
		"/2027-10-31_1:30_london_in_utc":                  {"comes twice", "UTC      00:30"},
		"/2027-10-31_1:30_london_in_utc?occurrence=later": {"the second", "UTC      01:30"},
		"/2026-12-31_23:59_kiritimati_in_pago_pago":       {"Wed, Dec 30 -1d"},
	} {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		resp, body := get(t, s, path+sep+"plain", curlUA, "*/*")
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s = %d: %s", path, resp.StatusCode, body)
			continue
		}
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s lacks %q:\n%s", path, w, body)
			}
		}
	}
	for path, want := range map[string]int{
		"/2027-03-14_2:30_nyc_in_london":                  400, // skipped hour
		"/2027-02-30_5pm_nyc_in_london":                   400,
		"/1850-01-01_5pm_nyc_in_london":                   400,
		"/25:00_nyc_in_london":                            400,
		"/13pm_nyc_in_london":                             400,
		"/5pm_nyc_in_tokyo?at=1798761600":                 400,
		"/2027-01-01_now_nyc_in_tokyo":                    400,
		"/5pm_nowhereville_in_tokyo":                      404,
		"/5pm_nyc_in_canada":                              404,
		"/5pm_nyc":                                        404,
		"/5pm_nyc_in_tokyo" + strings.Repeat("/tokyo", 9): 404,
	} {
		if resp, body := get(t, s, path, curlUA, "*/*"); resp.StatusCode != want {
			t.Errorf("%s = %d, want %d: %s", path, resp.StatusCode, want, body)
		}
	}
}

func TestConversionInBrowser(t *testing.T) {
	s := serverAt(t, "2027-01-01T12:00:00Z")
	resp, _ := get(t, s, "/5pm_nyc_in_paris,texas", browserUA, htmlAccept)
	location := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusFound || !strings.HasPrefix(location, "/timezone-converter?") {
		t.Fatalf("%d %s", resp.StatusCode, location)
	}
	if resp, body := get(t, s, location, browserUA, htmlAccept); resp.StatusCode != 200 ||
		!strings.Contains(body, `>16:00</time>`) || !strings.Contains(body, "Paris, Texas") {
		t.Errorf("converter does not show the answer (%d)", resp.StatusCode)
	}
}

func TestMoment(t *testing.T) {
	s := serverAt(t, "2026-06-01T00:00:00Z")
	for path, want := range map[string]string{
		"/utc?at=1798761600":                           "2027-01-01T00:00:00Z",
		"/unix?at=2027-01-01T00:00:00Z":                "1798761600",
		"/unix?at=2027-01-01T00:00Z":                   "1798761600",
		"/unix?at=2027-01-01T01:00:00+01:00":           "1798761600",
		"/unix?at=2027-01-01T01:00:00%2B01:00":         "1798761600",
		"/unix?at=-1":                                  "", // 1969
		"/unix?at=0":                                   "0",
		"/unix?at=99999999999999999999":                "",
		"/unix?at=tomorrow":                            "",
		"/unix?at=":                                    "",
		"/tokyo?at=1798761600&line=%F+%T+%z+%Z":        "2027-01-01 09:00:00 +0900 JST",
		"/tokyo?at=1798761600&line=%25H%3A%25M":        "09:00",
		"/tokyo?at=1798761600&line=%H%20%M%":           "09 00%",
		"/tokyo?at=1798761600&line":                    "Tokyo 09:00",
		"/tokyo?at=1798761600&line&12":                 "Tokyo 09:00 AM",
		"/kathmandu?at=1798761600&line=%a+%e+%b+%Z":    "Fri  1 Jan +05:45",
		"/nyc/tokyo?at=1798761600&line=%N+%R":          "New York 19:00\nTokyo 09:00",
		"/5pm_nyc_in_tokyo?line=%R":                    "17:00\n06:00",
		"/week?at=1798761600":                          "2026-W53",
		"/week?at=2027-01-03T23:59:59Z":                "2026-W53",
		"/week?at=2027-01-04T00:00:00Z":                "2027-W01",
		"/week/tokyo?at=2027-01-03T15:00:00Z":          "2027-W01",
		"/week/honolulu?at=2027-01-04T09:59:59Z":       "2026-W53",
		"/week?at=2024-12-30T00:00:00Z":                "2025-W01",
		"/until/2027-01-01?at=2026-12-31T23:59:59Z":    "1",
		"/until/2027-01-01/tokyo?at=2026-12-31T23:59Z": "0",
		"/until/2028-03-01?at=2028-02-28T00:00:00Z":    "2",
		"/until/2026-12-25?at=1798761600":              "-7",
		"/until/2027-02-29":                            "",
	} {
		resp, body := get(t, s, path, curlUA, "*/*")
		if want == "" {
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("%s = %d, want 400", path, resp.StatusCode)
			}
			continue
		}
		if got := strings.TrimSuffix(body, "\n"); resp.StatusCode != 200 || got != want {
			t.Errorf("%s = %d %q, want %q", path, resp.StatusCode, got, want)
		}
	}
	// A page for a fixed moment has no running clock.
	if _, body := get(t, s, "/tokyo?at=1798761600", browserUA, htmlAccept); strings.Contains(body, " data-clock") ||
		!strings.Contains(body, "<h1>Time in Tokyo</h1>") || !strings.Contains(body, "09:00:00") {
		t.Error("page for a fixed moment is wrong")
	}
}

func TestLineIsSafe(t *testing.T) {
	s := serverAt(t, "2027-01-01T00:00:00Z")
	if _, body := get(t, s, "/tokyo?line=a%1b[31m%0a%25H", curlUA, "*/*"); body != "a[31m09\n" {
		t.Errorf("control characters: %q", body)
	}
	if resp, _ := get(t, s, "/tokyo?line="+strings.Repeat("x", 300), curlUA, "*/*"); resp.StatusCode != 400 {
		t.Errorf("overlong layout = %d", resp.StatusCode)
	}
	if resp, body := get(t, s, "/tokyo?line=<script>", browserUA, htmlAccept); !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
		t.Errorf("layout served as a page: %s", body)
	}
}

func TestGoStaysOnSite(t *testing.T) {
	s := testServer(t)
	for q, want := range map[string]string{
		"tokyo": "/tokyo", "5pm nyc in tokyo": "/5pm_nyc_in_tokyo", "nyc/london": "/nyc/london",
		"//evil.example/x": "/evil.example/x", `/\evil.example`: "/%5Cevil.example",
		"https://evil.example": "/https:/evil.example", "": "/", "a?b#c": "/a%3Fb%23c",
	} {
		req := "/go?q=" + strings.NewReplacer(" ", "+", "?", "%3F", "#", "%23", `\`, "%5C").Replace(q)
		resp, _ := get(t, s, req, browserUA, htmlAccept)
		if got := resp.Header.Get("Location"); resp.StatusCode != 302 || got != want {
			t.Errorf("go %q = %d %q, want %q", q, resp.StatusCode, got, want)
		}
	}
}

func TestDocs(t *testing.T) {
	s := testServer(t)
	for _, path := range []string{"/examples", "/api"} {
		resp, body := get(t, s, path, curlUA, "*/*")
		if resp.StatusCode != 200 || strings.Contains(body, "<") && strings.Contains(body, "</") {
			t.Errorf("%s in a terminal: %d\n%.200s", path, resp.StatusCode, body)
		}
		_, page := get(t, s, path, browserUA, htmlAccept)
		if !strings.Contains(page, `<link rel="canonical" href="https://timetools.io`+path+`">`) {
			t.Errorf("%s has no canonical address", path)
		}
		if !strings.Contains(string(mustRead(t, "static/sitemap.xml")), "https://timetools.io"+path+"<") {
			t.Errorf("%s is missing from the sitemap", path)
		}
	}
}

func mustRead(t *testing.T, name string) []byte {
	t.Helper()
	data, err := searchFiles.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestConversionNotes(t *testing.T) {
	s := serverAt(t, "2027-01-01T12:00:00Z")
	for path, want := range map[string][]string{
		"/2026-07-01_noon_cst_in_ist":  {"CST was read as the time in Chicago", "CDT (UTC-05:00)", "utc-06:00", "IST was read as the time in India"},
		"/2026-07-01_noon_est_in_utc":  {"EST was read as the time in New York", "utc-05:00"},
		"/2027-11-07_1:30_nyc_in_utc":  {"comes twice"},
		"/2026-01-15_noon_est_in_utc":  nil,
		"/2026-07-01_noon_nyc_in_rome": nil,
	} {
		for _, format := range []string{"?plain", "?format=json"} {
			_, body := get(t, s, path+format, "curl/8", "*/*")
			for _, w := range want {
				if !strings.Contains(body, w) {
					t.Errorf("%s%s lacks %q:\n%s", path, format, w, body)
				}
			}
			if want == nil && (strings.Contains(body, "notes") || strings.Contains(body, "was read")) {
				t.Errorf("%s%s has a note:\n%s", path, format, body)
			}
		}
	}
}

// Nothing that drives or confuses a terminal comes back, in any format.
func TestHostileInput(t *testing.T) {
	s := serverAt(t, "2027-01-01T12:00:00Z")
	for _, path := range []string{"/%1b[31mx", "/%C2%9B31mx", "/%9b31mx", "/x%E2%80%AEy", "/x%7F%08",
		"/timezone-converter?to=x&from=%1b]0;x%07%C2%9B", "/places?q=%C2%9B%1b"} {
		for _, format := range []string{"text", "json", "html"} {
			sep := "?"
			if strings.Contains(path, "?") {
				sep = "&"
			}
			_, body := get(t, s, path+sep+"plain&format="+format, "curl/8", "*/*")
			if !utf8.ValidString(body) {
				t.Errorf("%s as %s: not UTF-8", path, format)
			}
			for _, r := range body {
				if r != '\n' && !unicode.IsPrint(r) {
					t.Errorf("%s as %s: %U in the answer", path, format, r)
					break
				}
			}
		}
	}
}
