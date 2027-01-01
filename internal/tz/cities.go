package tz

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// citiesGz lists the world's places with more than 15,000 inhabitants,
// largest first (built by gen/cities from GeoNames, CC BY 4.0).
//
//go:embed cities.tsv.gz
var citiesGz []byte

// City is one entry of the city list.
type City struct {
	Name       string
	Region     string // first-level division: a state, province or county
	RegionCode string
	Country    string // ISO 3166 code
	Zone       string
	Lat, Lon   float64
	Population int
	Capital    bool

	ascii string
}

var (
	citiesOnce sync.Once
	cities     []City           // largest first
	cityIndex  map[string][]int // normalized name → positions in cities
	regions    map[string][]int // normalized US, CA state name → its cities
	countries  map[string]string
	byCountry  map[string][]int
	cityKeys   []cityKey // every spelling, in the order of cities
)

type cityKey struct {
	key  string
	city int
}

// regionCountries are the countries whose states and provinces are looked
// up on their own ("texas", "ontario").
var regionCountries = []string{"US", "CA"}

// countryAliases are the names people use that iso3166.tab does not.
var countryAliases = map[string]string{
	"america": "US", "usa": "US", "us": "US", "united states of america": "US",
	"uk": "GB", "britain": "GB", "great britain": "GB", "united kingdom": "GB",
	"uae": "AE", "holland": "NL", "czechia": "CZ", "czech republic": "CZ",
	"south korea": "KR", "north korea": "KP", "burma": "MM", "myanmar": "MM",
	"ivory coast": "CI", "drc": "CD", "dr congo": "CD", "congo": "CG",
	"swaziland": "SZ", "macedonia": "MK", "east timor": "TL", "bosnia": "BA",
	"bosnia and herzegovina": "BA", "trinidad": "TT", "trinidad and tobago": "TT",
	"antigua": "AG", "cabo verde": "CV", "turkiye": "TR", "vatican": "VA",
	"samoa": "WS", "falklands": "FK", "viet nam": "VN", "korea": "KR",
	"kosovo": "XK",
}

// provinceCodes are the postal codes of Canadian provinces. GeoNames
// numbers them instead.
var provinceCodes = map[string]string{
	"ab": "01", "bc": "02", "mb": "03", "nb": "04", "nl": "05", "ns": "07",
	"on": "08", "pe": "09", "qc": "10", "sk": "11", "yt": "12", "nt": "13", "nu": "14",
}

// notCities are names of towns that nobody means by them.
var notCities = map[string]bool{"asia": true, "time": true, "date": true}

// preferred settles names where the most populous entry is not the place
// people mean.
var preferred = map[string]string{
	"victoria": "victoria british columbia canada",
}

// Warm loads the city list ahead of the first request that needs it.
func Warm() {
	buildOnce.Do(buildIndex)
	citiesOnce.Do(loadCities)
}

func loadCities() {
	zr, err := gzip.NewReader(bytes.NewReader(citiesGz))
	if err != nil {
		panic("city list: " + err.Error())
	}
	cities = make([]City, 0, 35000)
	cityIndex = make(map[string][]int, 35000)
	regions = map[string][]int{}
	byCountry = map[string][]int{}
	copies := map[string]string{} // one copy of each repeated string
	share := func(s string) string {
		if v, ok := copies[s]; ok {
			return v
		}
		s = strings.Clone(s)
		copies[s] = s
		return s
	}
	sc := bufio.NewScanner(zr)
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		if len(f) != 10 {
			panic("city list: malformed line")
		}
		c := City{
			Name: strings.Clone(f[0]), ascii: strings.Clone(f[1]), Country: share(f[2]),
			Region: share(f[3]), RegionCode: share(f[4]), Zone: share(f[7]), Capital: f[9] == "C",
		}
		c.Lat, _ = strconv.ParseFloat(f[5], 64)
		c.Lon, _ = strconv.ParseFloat(f[6], 64)
		c.Population, _ = strconv.Atoi(f[8])
		i := len(cities)
		cities = append(cities, c)
		byCountry[c.Country] = append(byCountry[c.Country], i)
		if slices.Contains(regionCountries, c.Country) {
			key := normalize(c.Region)
			regions[key] = append(regions[key], i)
		}
		for _, key := range c.keys() {
			cityIndex[key] = append(cityIndex[key], i)
			cityKeys = append(cityKeys, cityKey{key, i})
		}
	}
	if err := sc.Err(); err != nil {
		panic("city list: " + err.Error())
	}

	countries = map[string]string{}
	for code, name := range countryNames {
		countries[normalize(name)] = code
		countries[normalize(countryName(code))] = code
	}
	for name, code := range countryAliases {
		countries[normalize(name)] = code
	}
}

// keys are the normalized spellings a city is found by.
func (c City) keys() []string {
	keys := []string{normalize(c.Name)}
	if c.ascii != "" {
		keys = append(keys, normalize(c.ascii))
	}
	for _, k := range keys {
		if rest, ok := strings.CutPrefix(k, "saint"); ok && rest != "" {
			keys = append(keys, "st"+rest)
		}
	}
	if strings.HasPrefix(c.Name, "St. ") || strings.HasPrefix(c.Name, "St ") {
		keys = append(keys, "saint"+normalize(c.Name[3:]))
	}
	slices.Sort(keys)
	return slices.DeleteFunc(slices.Compact(keys), func(k string) bool { return k == "" })
}

// CountryName is the English name of the city's country.
func (c City) CountryName() string { return countryName(c.Country) }

// commonNames replaces the sorting forms of iso3166.tab, "Korea (South)".
var commonNames = map[string]string{
	"GB": "United Kingdom", "KR": "South Korea", "KP": "North Korea",
	"CD": "DR Congo", "CG": "Republic of the Congo", "MM": "Myanmar",
	"SZ": "Eswatini", "WS": "Samoa", "AS": "American Samoa",
	"MF": "Saint Martin", "SX": "Sint Maarten", "VG": "British Virgin Islands",
	"VI": "US Virgin Islands", "BA": "Bosnia and Herzegovina",
	"TT": "Trinidad and Tobago", "AG": "Antigua and Barbuda",
	"ST": "São Tomé and Príncipe", "TC": "Turks and Caicos Islands",
	"KN": "Saint Kitts and Nevis", "PM": "Saint Pierre and Miquelon",
	"VC": "Saint Vincent and the Grenadines", "CC": "Cocos Islands",
	"GS": "South Georgia", "WF": "Wallis and Futuna", "HM": "Heard Island",
	"SJ": "Svalbard and Jan Mayen", "CF": "Central African Republic",
	"TF": "French Southern Territories", "XK": "Kosovo",
}

func countryName(code string) string {
	if name, ok := commonNames[code]; ok {
		return name
	}
	return countryNames[code]
}

// Path is an address that leads to exactly this city: "/leeds" when nothing
// else has the name, "/san_jose,california,us" otherwise.
func (c City) Path() string {
	citiesOnce.Do(loadCities)
	if p, err := Resolve(c.slug()); err == nil && p.at(c) {
		return "/" + c.slug()
	}
	return "/" + c.fullSlug()
}

// fullSlug names the city so that no other city answers to it.
func (c City) fullSlug() string {
	s := c.slug()
	if !shared(normalize(s)) {
		return s
	}
	if c.Region != "" {
		s += "," + slug(c.Region)
	}
	return s + "," + strings.ToLower(c.Country)
}

// shortName is the length up to which a name alone does not lead to a city.
// Two letters are far more often a state or country ("wa", "pa") than a town
// in Ghana or Burkina Faso.
const shortName = 2

// wellKnown is the population from which a city's name stands on its own.
// Smaller ones are always shown with their state or country, so that
// "Goa, Philippines" can't be mistaken for the Goa in India.
const wellKnown = 500000

// shared reports whether a name means anything besides one listed city:
// another city, a country, a state or a zone.
func shared(norm string) bool {
	_, curated := index[norm]
	_, country := countries[norm]
	_, zone := ianaIndex[norm]
	return curated || country || zone || len(regions[norm]) > 0 || len(cityIndex[norm]) > 1 ||
		len(norm) <= shortName || notCities[norm]
}

func (c City) slug() string {
	if c.ascii != "" {
		return slug(c.ascii)
	}
	return slug(c.Name)
}

func slug(s string) string {
	return strings.ToLower(strings.NewReplacer(" ", "_", ",", "", "/", "_", "'", "", "`", "", ".", "", "?", "").Replace(ASCII(s)))
}

// at reports whether the place is this city: same zone rules and close by.
func (p Place) at(c City) bool {
	return p.HasCoords && abs(int((p.Lat-c.Lat)*100)) < 30 && abs(int((p.Lon-c.Lon)*100)) < 40
}

// place turns a city into an answer. Its name carries the state or country
// when several cities share it or few people know it.
func (c City) place() Place {
	name := c.Name
	if shared(normalize(name)) || c.Population < wellKnown && !c.Capital {
		name = c.LongName()
	}
	return Place{Display: name, Zone: c.Zone, Lat: c.Lat, Lon: c.Lon, HasCoords: true, Slug: c.fullSlug()}
}

// LongName is the name with its state (in the US and Canada) or country.
func (c City) LongName() string {
	if slices.Contains(regionCountries, c.Country) && c.Region != "" {
		return c.Name + ", " + c.Region
	}
	if c.Name == c.CountryName() {
		return c.Name
	}
	return c.Name + ", " + c.CountryName()
}

// resolveCity looks a query up in the city list, after the curated names.
func resolveCity(q string) (Place, error, bool) {
	citiesOnce.Do(loadCities)

	// "paris,texas" or "paris,texas,us".
	if name, rest, ok := strings.Cut(q, ","); ok {
		if c, ok := qualified(name, strings.Split(rest, ",")); ok {
			return c.place(), nil, true
		}
		return Place{}, nil, false
	}

	norm := normalize(q)
	if code, ok := countries[norm]; ok {
		name := countryName(code)
		if in := regions[norm]; len(in) > 0 { // Georgia: a country and a state
			err := &NotFoundError{Query: q, Several: name, Suggestions: []string{
				cities[byCountry[code][0]].Path()[1:], cities[in[0]].Path()[1:],
			}}
			return Place{}, err, true
		}
		return area(q, name, ownZones(code))
	}
	if in := regions[norm]; len(in) > 0 {
		return area(q, cities[in[0]].Region, in)
	}
	if full, ok := preferred[norm]; ok {
		q = full
	}
	if found := cityIndex[norm]; len(found) > 0 && q != preferred[norm] {
		if len(norm) > shortName && !notCities[norm] {
			return cities[found[0]].place(), nil, true
		}
		err := &NotFoundError{Query: q}
		for _, i := range found[:min(len(found), 3)] {
			err.Suggestions = append(err.Suggestions, cities[i].fullSlug())
		}
		return Place{}, err, true
	}

	// "cebu" for Cebu City. Nobody means Sun City by "sun".
	longer := cityIndex[norm+"city"]
	if len(longer) > 0 && cities[longer[0]].Population >= 200000 {
		return cities[longer[0]].place(), nil, true
	}

	// "paris_texas": the last words may be the state or country.
	words := strings.FieldsFunc(q, func(r rune) bool { return r == ' ' || r == '_' || r == '+' })
	for i := len(words) - 1; i > 0 && len(words) <= 8; i-- {
		name, rest := strings.Join(words[:i], " "), strings.Join(words[i:], " ")
		if c, ok := qualified(name, []string{rest}); ok {
			return c.place(), nil, true
		}
		if i > 1 { // "victoria british columbia canada"
			name, state := strings.Join(words[:i-1], " "), words[i-1]
			if c, ok := qualified(name, []string{state, rest}); ok {
				return c.place(), nil, true
			}
			for j := i - 2; j > 0; j-- {
				name, state := strings.Join(words[:j], " "), strings.Join(words[j:i], " ")
				if c, ok := qualified(name, []string{state, rest}); ok {
					return c.place(), nil, true
				}
			}
		}
	}
	if len(longer) > 0 {
		return Place{}, &NotFoundError{Query: q, Suggestions: []string{cities[longer[0]].Path()[1:]}}, true
	}
	return Place{}, nil, false
}

// ownZones are the cities of a country that keep one of its own zones.
// GeoNames lists Israeli settlements under Palestine, for example.
func ownZones(code string) []int {
	var own []int
	for _, i := range byCountry[code] {
		z, ok := zoneByName(cities[i].Zone)
		if !ok || slices.Contains(strings.Split(z.Countries, ","), code) {
			own = append(own, i)
		}
	}
	if len(own) == 0 { // Kosovo, which the tz database has no code for
		return byCountry[code]
	}
	return own
}

// qualified finds the largest city with this name that lies in every one
// of the given states or countries.
func qualified(name string, in []string) (City, bool) {
	for _, i := range cityIndex[normalize(name)] {
		if cities[i].within(in) {
			return cities[i], true
		}
	}
	return City{}, false
}

func (c City) within(in []string) bool {
	for _, q := range in {
		key := normalize(q)
		letters := c.RegionCode != "" && !digits(c.RegionCode)
		switch {
		case key == "":
			return false
		case key == strings.ToLower(c.Country), countries[key] == c.Country:
		case key == normalize(c.Region), letters && key == strings.ToLower(c.RegionCode):
		case c.Country == "CA" && c.RegionCode == provinceCodes[key]:
		default:
			return false
		}
	}
	return true
}

// area answers for a country or state. Where the clocks agree all year it
// is one place, named after its capital or largest city. Otherwise the
// caller gets the largest city of each time to choose from.
func area(q, name string, in []int) (Place, error, bool) {
	if len(in) == 0 {
		return Place{}, nil, false
	}
	main := in[0]
	var times []string
	var choices []string
	for _, i := range in {
		clock := yearOfOffsets(cities[i].Zone)
		if !slices.Contains(times, clock) {
			times = append(times, clock)
			choices = append(choices, cities[i].Path()[1:])
		}
		if cities[i].Capital {
			main = i
		}
	}
	if len(times) > 1 {
		return Place{}, &NotFoundError{Query: q, Several: name, Suggestions: choices}, true
	}
	p := cities[main].place()
	p.Slug = slug(name)
	p.Display = name
	if normalize(cities[main].Name) != normalize(name) {
		p.Display += " (" + cities[main].Name + ")"
	}
	return p, nil, true
}

var (
	offsetCache sync.Map // zone and day → yearOfOffsets
	cachedDay   struct {
		sync.Mutex
		day string
	}
)

// yearOfOffsets describes a zone's clock over the coming year, so zones
// that always show the same time compare equal.
func yearOfOffsets(zone string) string {
	now := time.Now()
	key := zone + now.UTC().Format(" 2006-01-02")
	if v, ok := offsetCache.Load(key); ok {
		return v.(string)
	}
	loc, err := loadLocation(zone)
	if err != nil {
		return zone
	}
	var b strings.Builder
	for week := range 53 {
		_, offset := now.AddDate(0, 0, 7*week).In(loc).Zone()
		b.WriteString(strconv.Itoa(offset) + " ")
	}
	cachedDay.Lock()
	defer cachedDay.Unlock()
	if day := now.UTC().Format(time.DateOnly); cachedDay.day != day {
		offsetCache.Clear() // yesterday's answers
		cachedDay.day = day
	}
	offsetCache.Store(key, b.String())
	return b.String()
}

// Search returns up to limit cities matching a name: the exact name first,
// then names that start with it, each largest first. A state or country
// can follow after a comma.
func Search(query string, limit int) []City {
	buildOnce.Do(buildIndex)
	citiesOnce.Do(loadCities)
	name, rest, hasRest := strings.Cut(query, ",")
	norm := normalize(name)
	if norm == "" {
		return nil
	}
	var in []string
	if hasRest {
		in = strings.Split(rest, ",")
	}
	var found []City
	for _, i := range cityIndex[norm] {
		if cities[i].within(in) {
			found = append(found, cities[i])
		}
	}
	for _, c := range cities {
		if len(found) >= limit {
			break
		}
		keys := c.keys()
		if !slices.Contains(keys, norm) && c.within(in) &&
			slices.ContainsFunc(keys, func(k string) bool { return strings.HasPrefix(k, norm) }) {
			found = append(found, c)
		}
	}
	// A few towns share name, region and country; one address serves them.
	seen := map[string]bool{}
	found = slices.DeleteFunc(found, func(c City) bool {
		path := c.Path()
		defer func() { seen[path] = true }()
		return seen[path]
	})
	if len(found) > limit {
		found = found[:limit]
	}
	return found
}

// Namesakes returns other cities called what the query asked for, largest
// first, at most limit.
func Namesakes(query string, p Place, limit int) []City {
	citiesOnce.Do(loadCities)
	name, _, _ := strings.Cut(query, ",")
	var found []City
	for _, i := range cityIndex[normalize(name)] {
		if !p.at(cities[i]) && len(found) < limit {
			found = append(found, cities[i])
		}
	}
	return found
}

// suggestCities adds near misses from the city list, closest first and
// larger cities before smaller ones.
func suggestCities(norm string, have []string, limit int) []string {
	type near struct{ city, dist int }
	maxDist := 1
	if len(norm) > 6 {
		maxDist = 2
	}
	if len(norm) < 4 || len(norm) > 40 {
		return have
	}
	var found []near
	for _, k := range cityKeys {
		if abs(len(k.key)-len(norm)) > maxDist {
			continue
		}
		d := levenshtein(norm, k.key)
		if n := len(found); n > 0 && found[n-1].city == k.city {
			found[n-1].dist = min(found[n-1].dist, d)
		} else if d <= maxDist {
			found = append(found, near{k.city, d})
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].dist < found[j].dist })
	for _, n := range found {
		if len(have) >= limit {
			break
		}
		if s := cities[n.city].slug(); !slices.Contains(have, s) {
			have = append(have, s)
		}
	}
	return have
}
