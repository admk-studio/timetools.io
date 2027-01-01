package render

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/admk-studio/timetools.io/internal/tz"
)

// Line renders a place on one line. The layout takes the directives of
// date(1) that matter for a clock, plus %N for the place's name. An empty
// layout means name and time.
func Line(c City, layout string, o Options) string {
	if layout == "" {
		layout = "%N %H:%M"
		if o.TwelveHour {
			layout = "%N %I:%M %p"
		}
	}
	t := c.Now
	_, offset := t.Zone()
	var b strings.Builder
	runes := []rune(strings.ToValidUTF8(layout, "?"))
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r != '%' || i+1 == len(runes) {
			if unicode.IsPrint(r) {
				b.WriteRune(r)
			}
			continue
		}
		i++
		switch runes[i] {
		case 'N':
			b.WriteString(o.name(c.Name))
		case 'H':
			b.WriteString(t.Format("15"))
		case 'I':
			b.WriteString(t.Format("03"))
		case 'M':
			b.WriteString(t.Format("04"))
		case 'S':
			b.WriteString(t.Format("05"))
		case 'p':
			b.WriteString(t.Format("PM"))
		case 'R':
			b.WriteString(t.Format("15:04"))
		case 'T':
			b.WriteString(t.Format("15:04:05"))
		case 'a':
			b.WriteString(t.Format("Mon"))
		case 'A':
			b.WriteString(t.Format("Monday"))
		case 'b':
			b.WriteString(t.Format("Jan"))
		case 'B':
			b.WriteString(t.Format("January"))
		case 'd':
			b.WriteString(t.Format("02"))
		case 'e':
			b.WriteString(t.Format("_2"))
		case 'm':
			b.WriteString(t.Format("01"))
		case 'y':
			b.WriteString(t.Format("06"))
		case 'Y':
			b.WriteString(t.Format("2006"))
		case 'F':
			b.WriteString(t.Format(time.DateOnly))
		case 'j':
			b.WriteString(t.Format("002"))
		case 'G':
			year, _ := t.ISOWeek()
			fmt.Fprintf(&b, "%04d", year)
		case 'V':
			_, week := t.ISOWeek()
			fmt.Fprintf(&b, "%02d", week)
		case 'u':
			fmt.Fprintf(&b, "%d", (int(t.Weekday())+6)%7+1)
		case 's':
			fmt.Fprintf(&b, "%d", t.Unix())
		case 'z':
			b.WriteString(strings.Replace(fmtOffset(offset), ":", "", 1))
		case 'Z':
			if name := zoneAbbrev(t); name != "" {
				b.WriteString(name)
			} else {
				b.WriteString(fmtOffset(offset))
			}
		case '%':
			b.WriteByte('%')
		default: // not ours: leave it as typed
			if unicode.IsPrint(runes[i]) {
				b.WriteRune('%')
				b.WriteRune(runes[i])
			}
		}
	}
	return b.String()
}

// Conversion renders one moment in several places, the first being the one
// the time was given in.
func Conversion(cities []City, notes []string, o Options) string {
	st := styler{on: !o.Plain}
	var b strings.Builder
	b.WriteString("\n")
	writeRows(&b, cities, o, st)
	if len(notes) > 0 {
		b.WriteString("\n")
	}
	for _, note := range notes {
		b.WriteString("  " + st.yellow(o.name(note)) + "\n")
	}
	b.WriteString("\n")
	return b.String()
}

// SeveralText answers for a country or state with more than one time.
func SeveralText(name string, choices []string, o Options) string {
	st := styler{on: !o.Plain}
	var b strings.Builder
	fmt.Fprintf(&b, "\n  %s has more than one time. Pick a city:\n", st.bold(o.name(name)))
	for _, c := range choices {
		fmt.Fprintf(&b, "    curl -L %s/%s\n", o.BaseURL, c)
	}
	b.WriteString("\n")
	return b.String()
}

// PlacesText lists search results: name, region and country, zone, address.
func PlacesText(query string, found []tz.City) string {
	if len(found) == 0 {
		return fmt.Sprintf("no place with more than 15,000 people matches %q\n", Echo(query))
	}
	rows := make([][3]string, len(found))
	var width [2]int
	for i, c := range found {
		name := c.Name
		if c.Region != "" && c.Region != c.Name {
			name += ", " + c.Region
		}
		rows[i] = [3]string{name + ", " + c.CountryName(), c.Zone, c.Path()}
		for j := range width {
			width[j] = max(width[j], len([]rune(rows[i][j])))
		}
	}
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(pad(r[0], width[0]) + "  " + pad(r[1], width[1]) + "  " + r[2] + "\n")
	}
	return b.String()
}

// PlacesJSON is PlacesText for programs.
func PlacesJSON(query string, found []tz.City) []byte {
	type place struct {
		Name        string  `json:"name"`
		Region      string  `json:"region,omitempty"`
		Country     string  `json:"country"`
		CountryCode string  `json:"country_code"`
		Timezone    string  `json:"timezone"`
		Latitude    float64 `json:"latitude"`
		Longitude   float64 `json:"longitude"`
		Population  int     `json:"population"`
		Path        string  `json:"path"`
	}
	places := make([]place, len(found))
	for i, c := range found {
		places[i] = place{c.Name, c.Region, c.CountryName(), c.Country, c.Zone, c.Lat, c.Lon, c.Population, c.Path()}
	}
	body, err := json.MarshalIndent(struct {
		Query  string  `json:"query"`
		Places []place `json:"places"`
	}{query, places}, "", "  ")
	if err != nil {
		return []byte(`{"error":"internal error"}`)
	}
	return body
}
