// Package tz resolves human place names ("tokyo", "nyc", "utc+5:30") to
// IANA time zones, with coordinates for sunrise/sunset math and a scanner
// for upcoming UTC-offset changes.
package tz

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	// Fallback for names missing from the bundled archive (tzdata.go).
	_ "time/tzdata"
)

//go:generate go run ../../gen/tzzip -out zoneinfo.zip
//go:generate sh -c "go run ../../gen/zones > zones_gen.go"
//go:generate sh -c "go run ../../gen/tznames -zip zoneinfo.zip > names_gen.go"
//go:generate gofmt -w zones_gen.go names_gen.go

// Zone is one canonical IANA zone from zone1970.tab. The coordinates are
// those of the zone's principal city.
type Zone struct {
	Name      string
	Countries string
	Lat, Lon  float64
	HasCoords bool
}

// Place is a resolved query: a display name plus the zone it lives in.
// Display can differ from the zone's city ("Miami" resolves to
// America/New_York but should still be called Miami).
type Place struct {
	Display   string
	Zone      string
	Lat, Lon  float64
	HasCoords bool
	// Slug is the address of a place from the city list, without the
	// slash. It is empty where the display name already works as one.
	Slug string

	fixed *time.Location // set for UTC±HH:MM queries only
}

// Location returns the *time.Location for the place.
func (p Place) Location() (*time.Location, error) {
	if p.fixed != nil {
		return p.fixed, nil
	}
	return loadLocation(p.Zone)
}

// LoadLocation re-parses the zone data on every call, which is wasteful
// under load, so keep the handful of locations we've seen around.
var locCache sync.Map

func loadLocation(name string) (*time.Location, error) {
	if v, ok := locCache.Load(name); ok {
		return v.(*time.Location), nil
	}
	loc, ok := (*time.Location)(nil), false
	if name != "UTC" {
		loc, ok = loadBundled(name)
	}
	if !ok {
		var err error
		if loc, err = time.LoadLocation(name); err != nil {
			return nil, err
		}
	}
	locCache.Store(name, loc)
	return loc, nil
}

// NotFoundError is returned by Resolve for unknown places. Suggestions
// holds query strings the caller can offer: up to three corrections, or one
// city for each time when the query is an area with several.
type NotFoundError struct {
	Query       string
	Several     string // name of a country or state with more than one time
	Suggestions []string
}

func (e *NotFoundError) Error() string {
	if e.Several != "" {
		return fmt.Sprintf("%s has more than one time", e.Several)
	}
	return fmt.Sprintf("unknown place %q", e.Query)
}

var (
	buildOnce sync.Once
	index     map[string]Place
	ianaIndex map[string]string
	indexKeys []string // sorted, for suggestion scans
)

// Resolve maps a query to a Place. It accepts city names ("tokyo",
// "new york"), aliases and abbreviations ("nyc", "pst"), full IANA names
// in any case ("america/new_york"), fixed offsets ("utc+5:30"), countries
// and cities of a state or country ("paris,texas").
func Resolve(query string) (Place, error) {
	if p, ok := Lookup(query); ok {
		return p, nil
	}
	q := strings.TrimSpace(query)
	norm := normalize(q)
	if norm == "" || offsetSyntax(q) {
		return Place{}, &NotFoundError{Query: query}
	}
	if p, err, ok := resolveCity(q); ok {
		return p, err
	}
	return Place{}, &NotFoundError{Query: query, Suggestions: suggestCities(norm, suggest(norm), 3)}
}

// offsetSyntax reports whether a query is written as an offset, which must
// not fall through to the forgiving matching of city names.
func offsetSyntax(q string) bool {
	lower := strings.ToLower(q)
	return strings.HasPrefix(lower, "utc+") || strings.HasPrefix(lower, "utc-") ||
		strings.HasPrefix(lower, "gmt+") || strings.HasPrefix(lower, "gmt-")
}

// Lookup is the quick part of Resolve: offsets, zone names and the curated
// table, without the city list and without suggestions.
func Lookup(query string) (Place, bool) {
	buildOnce.Do(buildIndex)

	q := strings.TrimSpace(query)
	if p, ok := parseFixedOffset(q); ok {
		return p, true
	}
	if offsetSyntax(q) {
		return Place{}, false
	}
	// Preserve punctuation in full IANA names, especially Etc/GMT+N versus -N.
	if strings.Contains(q, "/") {
		if name, ok := ianaIndex[strings.ToLower(strings.ReplaceAll(q, " ", "_"))]; ok {
			if z, ok := zoneByName(name); ok {
				return Place{Display: cityOf(name), Zone: name, Lat: z.Lat, Lon: z.Lon, HasCoords: true}, true
			}
			return linkPlace(name), true
		}
	}
	if p, ok := index[normalize(q)]; ok {
		return p, true
	}
	if name, ok := ianaIndex[strings.ToLower(q)]; ok {
		return linkPlace(name), true
	}
	return Place{}, false
}

// linkPlace is a name that is not in zone1970.tab. National names such as
// Europe/Amsterdam have a position of their own, historic ones do not.
func linkPlace(name string) Place {
	p := Place{Display: cityOf(name), Zone: name}
	if z, ok := findZone(nationalZones, name); ok {
		p.Lat, p.Lon, p.HasCoords = z.Lat, z.Lon, true
	}
	return p
}

// Zones returns the canonical zone table, sorted by name. Callers must
// treat it as read-only.
func Zones() []Zone {
	return zones
}

// Names returns every key a place can be looked up by, sorted.
func Names() []string {
	buildOnce.Do(buildIndex)
	return slices.Clone(indexKeys)
}

func buildIndex() {
	index = make(map[string]Place, 3*len(zones))
	ianaIndex = make(map[string]string, len(ianaNames))
	for _, name := range ianaNames {
		ianaIndex[strings.ToLower(name)] = name
	}

	add := func(key string, p Place) {
		if key == "" {
			return
		}
		if _, exists := index[key]; !exists {
			index[key] = p
		}
	}

	for _, z := range zones {
		p := Place{Display: cityOf(z.Name), Zone: z.Name, Lat: z.Lat, Lon: z.Lon, HasCoords: true}
		add(normalize(z.Name), p)
		add(normalize(cityOf(z.Name)), p)
	}
	for _, z := range nationalZones {
		add(normalize(z.Name), linkPlace(z.Name))
		add(normalize(cityOf(z.Name)), linkPlace(z.Name))
	}
	// Aliases override zone-derived keys on purpose: if a curated entry
	// disagrees with a derived one, the curated one is the deliberate pick.
	for key, a := range aliases {
		p := Place{Display: a.Display, Zone: a.Zone, Lat: a.Lat, Lon: a.Lon, HasCoords: a.HasCoords}
		if p.Display == "" {
			p.Display = cityOf(a.Zone)
		}
		if strings.Contains(p.Display, ",") { // "León, Mexico" is found as "leon"
			p.Slug = strings.ReplaceAll(key, " ", "_")
		}
		if !a.HasCoords {
			if z, ok := zoneByName(a.Zone); ok {
				p.Lat, p.Lon, p.HasCoords = z.Lat, z.Lon, true
			}
		}
		index[normalize(key)] = p
	}

	indexKeys = make([]string, 0, len(index))
	for k := range index {
		indexKeys = append(indexKeys, k)
	}
	sort.Strings(indexKeys)
}

func zoneByName(name string) (Zone, bool) {
	return findZone(zones, name)
}

func findZone(list []Zone, name string) (Zone, bool) {
	i := sort.Search(len(list), func(i int) bool { return list[i].Name >= name })
	if i < len(list) && list[i].Name == name {
		return list[i], true
	}
	return Zone{}, false
}

// cityOf extracts the display city from an IANA name:
// "America/New_York" → "New York".
func cityOf(zoneName string) string {
	city := zoneName[strings.LastIndexByte(zoneName, '/')+1:]
	return strings.ReplaceAll(city, "_", " ")
}

// normalize reduces a query to lowercase letters and digits so that
// "New_York", "new york" and "NewYork" all collide. Latin accents fold to
// ASCII so "São Paulo" and "Hà Nội" work too. Letters of other scripts stay:
// dropping them would turn a name we can't read into a different one.
func normalize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r > 127:
			if folded, ok := accentFold[r]; ok {
				b.WriteString(folded)
			} else if unicode.IsNumber(r) || unicode.IsLetter(r) && !unicode.Is(unicode.Lm, r) {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// accentFold spells Latin letters without their accents.
var accentFold = func() map[rune]string {
	fold := map[rune]string{}
	for plain, letters := range map[string]string{
		"a":  "əàáâãäåāăąǎǟǡǻȁȃȧḁạảấầẩẫậắằẳẵặ",
		"ae": "æǣǽ",
		"b":  "ḃḅḇ",
		"c":  "çćĉċčḉ",
		"d":  "ðďđḋḍḏḑḓ",
		"e":  "èéêëēĕėęěȅȇȩḕḗḙḛḝẹẻẽếềểễệ",
		"f":  "ḟ",
		"g":  "ĝğġģǧǵḡ",
		"h":  "ĥħȟḣḥḧḩḫẖ",
		"i":  "ìíîïĩīĭįıǐȉȋḭḯỉị",
		"j":  "ĵǰ",
		"k":  "ķǩḱḳḵ",
		"l":  "ĺļľłḷḹḻḽ",
		"m":  "ḿṁṃ",
		"n":  "ñńņňŋǹṅṇṉṋ",
		"o":  "òóôõöøōŏőơǒǫǭǿȍȏȫȭȯȱṍṏṑṓọỏốồổỗộớờởỡợ",
		"oe": "œ",
		"p":  "ṕṗ",
		"r":  "ŕŗřȑȓṙṛṝṟ",
		"s":  "śŝşšșṡṣṥṧṩ",
		"ss": "ß",
		"t":  "ţťŧțṫṭṯṱẗ",
		"th": "þ",
		"u":  "ùúûüũūŭůűųưǔǖǘǚǜȕȗṳṵṷṹṻụủứừửữự",
		"v":  "ṽṿ",
		"w":  "ŵẁẃẅẇẉẘ",
		"x":  "ẋẍ",
		"y":  "ýÿŷȳẏẙỳỵỷỹ",
		"z":  "źżžẑẓẕ",
	} {
		for _, r := range letters {
			fold[r] = plain
		}
	}
	return fold
}()

// ASCII spells a name without accents: "São Paulo" → "Sao Paulo". Letters
// it has no spelling for become "?".
func ASCII(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 128 {
			b.WriteRune(r)
			continue
		}
		switch r {
		case '‘', '’', 'ʻ', 'ʼ':
			b.WriteByte('\'')
			continue
		case '–', '—':
			b.WriteByte('-')
			continue
		}
		if unicode.Is(unicode.Mn, r) { // an accent written on its own
			continue
		}
		lower := unicode.ToLower(r)
		folded, ok := accentFold[lower]
		if lower < 128 { // İ
			folded, ok = string(lower), true
		}
		switch {
		case !ok:
			folded = "?"
		case unicode.IsUpper(r):
			folded = strings.ToUpper(folded[:1]) + folded[1:]
		}
		b.WriteString(folded)
	}
	return b.String()
}

// parseFixedOffset handles "utc+5", "gmt-3", "utc+05:30" style queries.
func parseFixedOffset(q string) (Place, bool) {
	s := strings.ToLower(strings.TrimSpace(q))
	switch {
	case strings.HasPrefix(s, "utc"), strings.HasPrefix(s, "gmt"):
		s = s[3:]
	default:
		return Place{}, false
	}
	if s == "" {
		return Place{}, false // bare "utc" resolves through the alias table
	}
	sign := 1
	switch s[0] {
	case '+':
	case '-':
		sign = -1
	default:
		return Place{}, false
	}
	s = s[1:]

	hh, mm := s, "0"
	if h, m, ok := strings.Cut(s, ":"); ok {
		if len(m) != 2 {
			return Place{}, false
		}
		hh, mm = h, m
	} else if len(s) == 4 { // "0530"
		hh, mm = s[:2], s[2:]
	}
	if len(hh) < 1 || len(hh) > 2 || !digits(hh) || !digits(mm) {
		return Place{}, false
	}
	hours, err := strconv.Atoi(hh)
	if err != nil || len(hh) > 2 {
		return Place{}, false
	}
	minutes, err := strconv.Atoi(mm)
	if err != nil || minutes > 59 {
		return Place{}, false
	}
	offset := sign * (hours*3600 + minutes*60)
	// Real-world offsets stop at UTC-12 and UTC+14.
	if offset < -12*3600 || offset > 14*3600 {
		return Place{}, false
	}
	if offset == 0 {
		return Place{Display: "UTC", Zone: "UTC", fixed: time.UTC}, true
	}
	signChar := "+"
	if offset < 0 {
		signChar = "-"
	}
	magnitude := abs(offset)
	name := fmt.Sprintf("UTC%s%02d:%02d", signChar, magnitude/3600, magnitude%3600/60)
	return Place{Display: name, Zone: name, fixed: time.FixedZone(name, offset)}, true
}

// suggest returns up to three known queries within a small edit distance,
// closest first.
func suggest(norm string) []string {
	maxDist := 2
	if len(norm) > 8 {
		maxDist = 3
	}
	type cand struct {
		key  string
		dist int
	}
	var cands []cand
	for _, k := range indexKeys {
		// A length gap larger than the budget can't be within distance.
		if abs(len(k)-len(norm)) > maxDist {
			continue
		}
		if d := levenshtein(norm, k); d <= maxDist {
			cands = append(cands, cand{k, d})
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].dist != cands[j].dist {
			return cands[i].dist < cands[j].dist
		}
		return cands[i].key < cands[j].key
	})
	var out []string
	seen := map[string]bool{}
	for _, c := range cands {
		token := suggestionToken(index[c.key])
		if !seen[token] {
			seen[token] = true
			out = append(out, token)
		}
		if len(out) == 3 {
			break
		}
	}
	return out
}

// suggestionToken renders a place as something the user can put straight
// back into a URL path.
func suggestionToken(p Place) string {
	name, _, _ := strings.Cut(p.Display, " (") // "Bali (Denpasar)"
	return strings.ToLower(strings.ReplaceAll(name, " ", "_"))
}

func levenshtein(a, b string) int {
	if a == b {
		return 0
	}
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, min(curr[j-1]+1, prev[j-1]+cost))
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// SameCountry returns the name of the zone's principal country (the first
// code in zone1970.tab) and the other canonical zones whose principal
// country is the same, in name order. Zones outside zone1970.tab return
// an empty result.
func SameCountry(zoneName string) (country string, others []Zone) {
	z, ok := zoneByName(zoneName)
	if !ok {
		return "", nil
	}
	code, _, _ := strings.Cut(z.Countries, ",")
	for _, o := range zones {
		if o.Name == zoneName {
			continue
		}
		if c, _, _ := strings.Cut(o.Countries, ","); c == code {
			others = append(others, o)
		}
	}
	return countryName(code), others
}

// Label is the zone name without its continent, for link text:
// "America/Indiana/Indianapolis" → "Indiana/Indianapolis".
func (z Zone) Label() string {
	_, rest, ok := strings.Cut(z.Name, "/")
	if !ok {
		rest = z.Name
	}
	return strings.ReplaceAll(rest, "_", " ")
}
