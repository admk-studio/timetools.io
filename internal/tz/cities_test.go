package tz

import (
	"errors"
	"slices"
	"testing"
)

func TestCityList(t *testing.T) {
	for query, want := range map[string]struct{ display, zone string }{
		"leeds":                {"Leeds", "Europe/London"},
		"chengdu":              {"Chengdu", "Asia/Shanghai"},
		"paris":                {"Paris", "Europe/Paris"}, // the zone's own city still wins
		"san jose":             {"San Jose", "America/Los_Angeles"},
		"paris,texas":          {"Paris, Texas", "America/Chicago"},
		"paris,tx":             {"Paris, Texas", "America/Chicago"},
		"Paris, Texas, US":     {"Paris, Texas", "America/Chicago"},
		"paris_texas":          {"Paris, Texas", "America/Chicago"},
		"san_jose_costa_rica":  {"San José, Costa Rica", "America/Costa_Rica"},
		"san_juan,puerto_rico": {"San Juan, Puerto Rico", "America/Puerto_Rico"},
		"valencia,venezuela":   {"Valencia, Venezuela", "America/Caracas"},
		"birmingham,alabama":   {"Birmingham, Alabama", "America/Chicago"},
		"london,uk":            {"London, United Kingdom", "Europe/London"},
		"london,canada":        {"London, Ontario", "America/Toronto"},
		"victoria":             {"Victoria, British Columbia", "America/Vancouver"},
		"saint louis":          {"St. Louis, Missouri", "America/Chicago"},
		"cebu":                 {"Cebu City", "Asia/Manila"},
		"ireland":              {"Ireland (Dublin)", "Europe/Dublin"},
		"south korea":          {"South Korea (Seoul)", "Asia/Seoul"},
		"california":           {"California (Los Angeles)", "America/Los_Angeles"},
		"hawaii":               {"Hawaii (Honolulu)", "Pacific/Honolulu"},
		"scotland":             {"Scotland (Edinburgh)", "Europe/London"},
	} {
		p, err := Resolve(query)
		if err != nil || p.Display != want.display || p.Zone != want.zone || !p.HasCoords {
			t.Errorf("%s = %q %s, %v; want %q %s", query, p.Display, p.Zone, err, want.display, want.zone)
		}
	}
	for _, query := range []string{"paris,atlantis", "tokyo,france", "a,b,c", ","} {
		if p, err := Resolve(query); err == nil {
			t.Errorf("%q resolved to %q", query, p.Display)
		}
	}
}

func TestAreasWithSeveralTimes(t *testing.T) {
	for query, want := range map[string][]string{
		"canada":  {"toronto", "vancouver", "winnipeg", "halifax"},
		"usa":     {"los_angeles", "chicago", "denver", "phoenix", "honolulu"},
		"texas":   {"houston", "el_paso"},
		"georgia": {"tbilisi", "atlanta"},
	} {
		_, err := Resolve(query)
		var nf *NotFoundError
		if !errors.As(err, &nf) || nf.Several == "" {
			t.Errorf("%s: %v", query, err)
			continue
		}
		for _, city := range want {
			if !slices.Contains(nf.Suggestions, city) {
				t.Errorf("%s: %v lacks %s", query, nf.Suggestions, city)
			}
		}
		for _, s := range nf.Suggestions {
			if _, err := Resolve(s); err != nil {
				t.Errorf("%s suggests %s: %v", query, s, err)
			}
		}
	}
}

// Every city's address answers with the same clock. A few small towns share
// name, region and country with a larger one, which then answers for both.
func TestEveryCityHasAnAddress(t *testing.T) {
	Warm()
	if len(cities) < 30000 {
		t.Fatalf("only %d cities", len(cities))
	}
	elsewhere := 0
	for _, c := range cities {
		p, err := Resolve(c.Path()[1:])
		if err != nil {
			t.Errorf("%s: %s: %v", c.LongName(), c.Path(), err)
			continue
		}
		if !p.at(c) {
			elsewhere++
			if yearOfOffsets(p.Zone) != yearOfOffsets(c.Zone) {
				t.Errorf("%s: %s is %s, not %s", c.LongName(), c.Path(), p.Zone, c.Zone)
			}
		}
		if _, err := loadLocation(c.Zone); err != nil {
			t.Errorf("%s: %v", c.Name, err)
		}
	}
	if elsewhere > 200 {
		t.Errorf("%d addresses lead to another town", elsewhere)
	}
}

func TestSearch(t *testing.T) {
	found := Search("paris", 20)
	if len(found) < 2 || found[0].Country != "FR" {
		t.Fatalf("paris: %v", found)
	}
	if found := Search("paris, us", 20); len(found) == 0 || found[0].Region != "Texas" {
		t.Errorf("paris, us: %v", found)
	}
	if found := Search("san", 5); len(found) != 5 {
		t.Errorf("limit ignored: %d", len(found))
	}
	if found := Search("!!", 5); found != nil {
		t.Errorf("empty name found %v", found)
	}
}

func TestUnclearNames(t *testing.T) {
	for query, want := range map[string]struct{ display, zone string }{
		// Small places say where they are.
		"leiden":     {"Leiden, Netherlands", "Europe/Amsterdam"},
		"goa":        {"Goa (Panaji)", "Asia/Kolkata"},
		"odessa":     {"Odesa", "Europe/Kyiv"},
		"hanover":    {"Hanover, Germany", "Europe/Berlin"},
		"atlantic":   {"Halifax", "America/Halifax"},
		"cat":        {"Maputo", "Africa/Maputo"},
		"london,on":  {"London, Ontario", "America/Toronto"},
		"wa,ghana":   {"Wa, Ghana", "Africa/Accra"},
		"salt lake":  {"Salt Lake City, Utah", "America/Denver"},
		"Hà Nội":     {"Hanoi", "Asia/Ho_Chi_Minh"},
		"München":    {"Munich", "Europe/Berlin"},
		"Huế":        {"Huế", "Asia/Bangkok"},
		"korea":      {"South Korea (Seoul)", "Asia/Seoul"},
		"kosovo":     {"Kosovo (Pristina)", "Europe/Belgrade"},
		"palestine":  {"Palestine (Gaza)", "Asia/Gaza"},
		"san marino": {"San Marino", "Europe/San_Marino"},
	} {
		p, err := Resolve(query)
		if err != nil || p.Display != want.display || p.Zone != want.zone {
			t.Errorf("%s = %q %s, %v; want %q %s", query, p.Display, p.Zone, err, want.display, want.zone)
		}
	}
	for query, suggestion := range map[string]string{
		"wa": "wa,upper_west,gh", "sun": "sun_city", "asia": "", "hu": "",
		"東京": "", "Paris東京": "", "Москва": "", "cnth": "",
	} {
		p, err := Resolve(query)
		var nf *NotFoundError
		if !errors.As(err, &nf) {
			t.Errorf("%s resolved to %q", query, p.Display)
			continue
		}
		if suggestion != "" && !slices.ContainsFunc(nf.Suggestions, func(s string) bool { return len(s) >= len(suggestion) && s[:len(suggestion)] == suggestion }) {
			t.Errorf("%s: suggestions %v lack %s", query, nf.Suggestions, suggestion)
		}
		for _, s := range nf.Suggestions {
			if _, err := Resolve(s); err != nil {
				t.Errorf("%s suggests %s: %v", query, s, err)
			}
		}
	}
}

// The tz database and national law disagree with GeoNames about these.
func TestCorrectedZones(t *testing.T) {
	for query, zone := range map[string]string{
		"ciudad rio bravo": "America/Matamoros", "nava,mexico": "America/Matamoros",
		"vincennes,indiana": "America/Indiana/Vincennes", "uliastay": "Asia/Ulaanbaatar",
		"san jose del valle": "America/Bahia_Banderas", "nhamunda": "America/Manaus",
	} {
		if p, err := Resolve(query); err != nil || p.Zone != zone {
			t.Errorf("%s: %s, %v; want %s", query, p.Zone, err, zone)
		}
	}
}

func TestPlainNames(t *testing.T) {
	Warm()
	for _, c := range cities {
		for _, r := range ASCII(c.LongName()) {
			if r == '?' || r > 126 {
				t.Errorf("%s: %s", c.LongName(), ASCII(c.LongName()))
				break
			}
		}
	}
}
