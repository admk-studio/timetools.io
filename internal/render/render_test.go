package render

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/admk-studio/timetools.io/internal/solar"
	"github.com/admk-studio/timetools.io/internal/tz"
)

// A fixed instant keeps every rendering test deterministic:
// 2024-07-16 13:41:07 UTC, a Tuesday.
var testInstant = time.Date(2024, 7, 16, 13, 41, 7, 0, time.UTC)

func mustCity(t *testing.T, query string) City {
	t.Helper()
	p, err := tz.Resolve(query)
	if err != nil {
		t.Fatal(err)
	}
	loc, err := p.Location()
	if err != nil {
		t.Fatal(err)
	}
	now := testInstant.In(loc)
	c := City{Name: p.Display, Zone: p.Zone, Now: now}
	if p.HasCoords {
		day := solar.Compute(now, p.Lat, p.Lon)
		c.Sun = &day
	}
	if tr, ok := tz.NextTransition(loc, testInstant); ok {
		c.Next = &tr
	}
	return c
}

func TestCard(t *testing.T) {
	got := Card(mustCity(t, "nyc"), Options{Plain: true})

	for _, want := range []string{
		"New York -- America/New_York",
		"09:41:07",
		"Tuesday, 16 July 2024",
		"UTC-04:00",
		"EDT",
		"daylight saving time",
		// Accuracy is asserted with tolerances in the solar package;
		// here we only care that the line is present and formatted.
		"sunrise 05:39", // US Naval Observatory: 05:39 and 20:25
		"sunset 20:25",
		"clocks go back 1h on Sun, Nov 3 at 02:00",
		"unix 1721137267",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("card missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\x1b[") {
		t.Error("plain card contains ANSI escapes")
	}
}

func TestCardColor(t *testing.T) {
	got := Card(mustCity(t, "tokyo"), Options{})
	if !strings.Contains(got, "\x1b[") {
		t.Error("colored card has no ANSI escapes")
	}
	if !strings.Contains(got, "no seasonal clock changes") {
		t.Errorf("Tokyo card should say it has no clock changes:\n%s", got)
	}
}

func TestCardTwelveHour(t *testing.T) {
	got := Card(mustCity(t, "nyc"), Options{Plain: true, TwelveHour: true})
	if !strings.Contains(got, "9:41:07 AM") {
		t.Errorf("12-hour card missing AM time:\n%s", got)
	}
}

func TestTable(t *testing.T) {
	cities := []City{mustCity(t, "nyc"), mustCity(t, "london"), mustCity(t, "tokyo")}
	got := Table(cities, Options{Plain: true})

	for _, want := range []string{
		"New York",
		"London",
		"Tokyo",
		"09:41", "14:41", "22:41",
		"UTC-04:00", "UTC+01:00", "UTC+09:00",
		"+5h", "+13h",
		"working hours, on New York's clock",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("table missing %q:\n%s", want, got)
		}
	}
	// At 13:41 UTC, NY (09:41), London (14:41) are both inside 09-18;
	// Tokyo (22:41) is not, so the shared window excludes it.
	if !strings.Contains(got, "no shared working hours") {
		t.Errorf("expected no shared working hours with Tokyo in the mix:\n%s", got)
	}
}

func TestTableOverlap(t *testing.T) {
	got := Table([]City{mustCity(t, "nyc"), mustCity(t, "london")}, Options{Plain: true})
	// London is UTC+1, NY is UTC-4: five hours apart, so the shared
	// window on New York's clock is 09:00-13:00.
	if !strings.Contains(got, "everyone is at work 09:00-13:00, New York time") {
		t.Errorf("wrong overlap line:\n%s", got)
	}
}

func TestTableDayMarkers(t *testing.T) {
	// At 13:41 UTC it is already the 17th in Auckland (UTC+12).
	got := Table([]City{mustCity(t, "nyc"), mustCity(t, "auckland")}, Options{Plain: true})
	if !strings.Contains(got, "+1d") {
		t.Errorf("Auckland should be flagged as next day:\n%s", got)
	}
}

func TestJSON(t *testing.T) {
	data, err := JSON([]City{mustCity(t, "nyc"), mustCity(t, "utc+5:30")}, testInstant)
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Generated time.Time `json:"generated"`
		Locations []struct {
			Name         string    `json:"name"`
			Timezone     string    `json:"timezone"`
			Unix         int64     `json:"unix"`
			UTCOffset    string    `json:"utc_offset"`
			Abbreviation string    `json:"abbreviation"`
			DST          bool      `json:"dst"`
			Sun          *struct{} `json:"sun"`
			NextChange   *struct{} `json:"next_change"`
		} `json:"locations"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, data)
	}
	if len(resp.Locations) != 2 {
		t.Fatalf("got %d locations, want 2", len(resp.Locations))
	}
	ny := resp.Locations[0]
	if ny.Timezone != "America/New_York" || ny.UTCOffset != "-04:00" || !ny.DST {
		t.Errorf("bad New York entry: %+v", ny)
	}
	if ny.Unix != testInstant.Unix() {
		t.Errorf("unix = %d, want %d", ny.Unix, testInstant.Unix())
	}
	if ny.Sun == nil || ny.NextChange == nil {
		t.Error("New York should have sun and next_change")
	}
	fixed := resp.Locations[1]
	if fixed.UTCOffset != "+05:30" {
		t.Errorf("fixed offset = %q, want +05:30", fixed.UTCOffset)
	}
	if fixed.Sun != nil {
		t.Error("fixed offsets have no coordinates, so no sun")
	}
}

func TestHelp(t *testing.T) {
	got := Help(testInstant, Options{Plain: true, BaseURL: "timetools.io", Repo: "github.com/x/y"})
	for _, want := range []string{
		"timetools.io",
		"curl -L timetools.io/tokyo",
		"unix 1721137267",
		"github.com/x/y",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("help missing %q:\n%s", want, got)
		}
	}
}

func TestErrorText(t *testing.T) {
	got := ErrorText("tokio", []string{"tokyo"}, Options{Plain: true, BaseURL: "timetools.io"})
	if !strings.Contains(got, "tokio") || !strings.Contains(got, "curl -L timetools.io/tokyo") {
		t.Errorf("error text missing pieces:\n%s", got)
	}
}

func TestFormatHelpers(t *testing.T) {
	if got := fmtOffset(5*3600 + 30*60); got != "+05:30" {
		t.Errorf("fmtOffset = %q", got)
	}
	if got := fmtOffset(-4 * 3600); got != "-04:00" {
		t.Errorf("fmtOffset = %q", got)
	}
	if got := fmtDuration(14*time.Hour + 23*time.Minute); got != "14h23m" {
		t.Errorf("fmtDuration = %q", got)
	}
	if got := fmtDuration(45 * time.Minute); got != "45m" {
		t.Errorf("fmtDuration = %q", got)
	}
	if got := fmtDelta(-time.Hour); got != "-1h" {
		t.Errorf("fmtDelta = %q", got)
	}
}

func TestOverlapCalendarBoundaries(t *testing.T) {
	cases := []struct{ name, anchor, other, date, want string }{
		{"half hour", "UTC", "Asia/Kolkata", "2024-07-16", "09:00-12:30"},
		{"quarter hour", "UTC", "Asia/Kathmandu", "2024-07-16", "09:00-12:15"},
		{"spring forward", "America/New_York", "UTC", "2024-03-10", "09:00-14:00"},
		{"fall back", "America/New_York", "UTC", "2024-11-03", "09:00-13:00"},
		{"fractional DST", "Australia/Lord_Howe", "Australia/Sydney", "2024-10-06", "09:00-18:00"},
		{"date line", "Pacific/Kiritimati", "Pacific/Honolulu", "2024-07-16", "09:00-18:00"},
		{"year boundary", "Pacific/Kiritimati", "Pacific/Honolulu", "2025-01-01", "09:00-18:00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			anchor, err := time.LoadLocation(tc.anchor)
			if err != nil {
				t.Fatal(err)
			}
			other, err := time.LoadLocation(tc.other)
			if err != nil {
				t.Fatal(err)
			}
			midnight, err := time.ParseInLocation("2006-01-02", tc.date, anchor)
			if err != nil {
				t.Fatal(err)
			}
			now := midnight.Add(12 * time.Hour)
			cities := []City{{Name: tc.anchor, Zone: tc.anchor, Now: now}, {Name: tc.other, Zone: tc.other, Now: now.In(other)}}
			got := overlapLine(cities, midnight, Options{Plain: true})
			want := "everyone is at work " + tc.want + ", " + tc.anchor + " time"
			if got != want {
				t.Errorf("got %q, want %q", got, want)
			}
			// The anchor's work blocks must start at civil 09:00 even on DST days.
			var chart strings.Builder
			writeChart(&chart, cities, Options{Plain: true}, styler{}, len(tc.anchor)+3)
			row := strings.Split(chart.String(), "\n")[2]
			cells := row[2+len(tc.anchor)+3:]
			if cells[8] == '#' || cells[9] != '#' {
				t.Errorf("misaligned chart: %s", cells)
			}
			if tc.name == "spring forward" && cells[2] != '-' {
				t.Errorf("missing skipped-hour marker: %s", cells)
			}
		})
	}
}

func TestDayMarkersTwoDaysApart(t *testing.T) {
	// 10:30 UTC on 1 January: still 31 December in Pago Pago, already
	// 2 January in Kiritimati.
	now := time.Date(2027, 1, 1, 10, 30, 0, 0, time.UTC)
	city := func(name string, hours int) City {
		return City{Name: name, Zone: name, Now: now.In(time.FixedZone(name, hours*3600))}
	}
	pago, kiri := city("Pago Pago", -11), city("Kiritimati", 14)
	if got := Table([]City{pago, kiri}, Options{Plain: true}); !strings.Contains(got, "Sat, Jan 2 +2d") {
		t.Errorf("missing +2d:\n%s", got)
	}
	if got := Table([]City{kiri, pago}, Options{Plain: true}); !strings.Contains(got, "Thu, Dec 31 -2d") {
		t.Errorf("missing -2d:\n%s", got)
	}
}

func TestPlainIsASCII(t *testing.T) {
	for _, q := range []string{"brasilia", "medellin", "krakow", "reykjavik"} {
		c := mustCity(t, q)
		for _, out := range []string{
			Card(c, Options{Plain: true}),
			Table([]City{c, mustCity(t, "tokyo")}, Options{Plain: true}),
			ErrorText("zürich\u202e東", nil, Options{Plain: true}),
		} {
			for _, r := range out {
				if r > 126 {
					t.Errorf("%s: %q in plain output:\n%s", q, r, out)
					break
				}
			}
		}
	}
}

func TestErrorTextIsSafeToPrint(t *testing.T) {
	got := ErrorText("a\x1b]0;title\x07b\r\nc\u202ed\x9b31m", nil, Options{Plain: true})
	if strings.ContainsAny(got, "\x1b\x07\r\u202e\u009b") || !strings.Contains(got, "a?]0;title?b??c") {
		t.Errorf("control characters echoed: %q", got)
	}
	if got := ErrorText(strings.Repeat("x", 5000), nil, Options{}); len(got) > 400 {
		t.Errorf("%d bytes for an overlong query", len(got))
	}
}
