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
