package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/admk-studio/timetools.io/internal/render"
	"github.com/admk-studio/timetools.io/internal/tz"
)

// Years ?at= accepts. Older zone data has offsets with odd seconds, and
// nobody has decided the clock rules of the next century.
const firstYear, lastYear = 1970, 2100

var errAt = fmt.Errorf("?at= takes unix seconds (1798761600) or a UTC or offset time "+
	"(2027-01-01T00:00:00Z), from %d to %d", firstYear, lastYear)

// moment is the time a request asks about: ?at= when given, else now.
func (s *Server) moment(r *http.Request) (at time.Time, given bool, err error) {
	q := r.URL.Query()
	if !q.Has("at") {
		return s.now(), false, nil
	}
	// A plus sign in a query means a space: 2027-01-01T00:00:00+01:00.
	value := strings.ReplaceAll(strings.TrimSpace(q.Get("at")), " ", "+")
	if n, err := strconv.ParseInt(value, 10, 64); err == nil && n > -1e12 && n < 1e12 {
		at = time.Unix(n, 0)
	} else {
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04Z07:00"} {
			if at, err = time.Parse(layout, strings.ToUpper(value)); err == nil {
				break
			}
		}
		if at.IsZero() {
			return time.Time{}, true, errAt
		}
	}
	if y := at.UTC().Year(); y < firstYear || y > lastYear {
		return time.Time{}, true, errAt
	}
	return at, true, nil
}

// badRequest explains a request that cannot be answered as written.
func (s *Server) badRequest(w http.ResponseWriter, r *http.Request, message string) {
	if negotiate(r) == formatJSON {
		body, _ := json.Marshal(struct {
			Error string `json:"error"`
		}{message})
		s.writeJSON(w, http.StatusBadRequest, body)
		return
	}
	s.writeText(w, http.StatusBadRequest, message+"\n")
}

// rawParam reads a query parameter that may hold strftime directives.
// "%H:%M" is not valid percent-encoding, so the usual parser drops it;
// people type it anyway, and it is clear what they mean.
func rawParam(r *http.Request, name string) (value string, ok bool) {
	for _, pair := range strings.Split(r.URL.RawQuery, "&") {
		key, v, _ := strings.Cut(pair, "=")
		if key != name {
			continue
		}
		if decoded, err := url.QueryUnescape(v); err == nil {
			return decoded, true
		}
		v = strings.ReplaceAll(v, "+", " ")
		// Directives are letters, so %20 or %3A can only be an escape.
		v = digitEscape.ReplaceAllStringFunc(v, func(e string) string {
			n, _ := strconv.ParseUint(e[1:], 16, 8)
			return string(rune(n))
		})
		return v, true
	}
	return "", false
}

var digitEscape = regexp.MustCompile(`%[2-7][0-9A-Fa-f]`)

// maxLine caps the format of a one-line answer.
const maxLine = 200

// respondLine answers with one line per place, for status bars and prompts.
func (s *Server) respondLine(w http.ResponseWriter, r *http.Request, cities []render.City, layout string) {
	if len(layout) > maxLine {
		s.badRequest(w, r, fmt.Sprintf("?line= takes up to %d characters", maxLine))
		return
	}
	var b strings.Builder
	for _, c := range cities {
		b.WriteString(render.Line(c, layout, s.options(r)) + "\n")
	}
	s.writeText(w, http.StatusOK, b.String())
}

// handleWeek answers with the ISO 8601 week, in UTC or at a place:
// /week, /week/tokyo.
func (s *Server) handleWeek(w http.ResponseWriter, r *http.Request, where string) {
	local, ok := s.localMoment(w, r, where)
	if !ok {
		return
	}
	year, week := local.ISOWeek()
	name := fmt.Sprintf("%04d-W%02d", year, week)
	if negotiate(r) != formatJSON {
		s.writeText(w, http.StatusOK, name+"\n")
		return
	}
	weekday := (int(local.Weekday())+6)%7 + 1
	monday := local.AddDate(0, 0, 1-weekday)
	body, _ := json.Marshal(struct {
		Week    string `json:"week"`
		Year    int    `json:"year"`
		Number  int    `json:"number"`
		Date    string `json:"date"`
		Weekday int    `json:"weekday"`
		Starts  string `json:"starts"`
		Ends    string `json:"ends"`
	}{name, year, week, local.Format(time.DateOnly), weekday,
		monday.Format(time.DateOnly), monday.AddDate(0, 0, 6).Format(time.DateOnly)})
	s.writeJSON(w, http.StatusOK, body)
}

// handleUntil answers with the calendar days to a date, in UTC or at a
// place: /until/2027-12-25, /until/2027-12-25/tokyo. Past dates are
// negative.
func (s *Server) handleUntil(w http.ResponseWriter, r *http.Request, rest string) {
	date, where, _ := strings.Cut(rest, "/")
	target, err := time.Parse(time.DateOnly, date)
	if err != nil || target.Year() < 1 {
		s.badRequest(w, r, "that is not a date; write year-month-day, for example /until/2027-12-25")
		return
	}
	local, ok := s.localMoment(w, r, where)
	if !ok {
		return
	}
	y, m, d := local.Date()
	days := int((target.Unix() - time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix()) / 86400)
	if negotiate(r) != formatJSON {
		s.writeText(w, http.StatusOK, strconv.Itoa(days)+"\n")
		return
	}
	body, _ := json.Marshal(struct {
		Date  string `json:"date"`
		Today string `json:"today"`
		Days  int    `json:"days"`
	}{date, local.Format(time.DateOnly), days})
	s.writeJSON(w, http.StatusOK, body)
}

// localMoment is the requested moment on the clock of a place, or in UTC
// when the place is empty. It answers the request itself when it can't.
func (s *Server) localMoment(w http.ResponseWriter, r *http.Request, where string) (time.Time, bool) {
	at, _, err := s.moment(r)
	if err != nil {
		s.badRequest(w, r, err.Error())
		return time.Time{}, false
	}
	if where == "" {
		return at.UTC(), true
	}
	p, err := tz.Resolve(where)
	if err != nil {
		s.respondNotFound(w, r, err)
		return time.Time{}, false
	}
	loc, err := p.Location()
	if err != nil {
		s.log.Error("zone failed to load", "zone", p.Zone, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return time.Time{}, false
	}
	return at.In(loc), true
}

// handlePlaces searches the city list: /places?q=san+jose.
func (s *Server) handlePlaces(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		s.badRequest(w, r, "say what to look for, for example /places?q=san+jose")
		return
	}
	found := tz.Search(query, 20)
	status := http.StatusOK
	if len(found) == 0 {
		status = http.StatusNotFound
	}
	if negotiate(r) == formatJSON {
		s.writeJSON(w, status, render.PlacesJSON(query, found))
		return
	}
	s.writeText(w, status, render.PlacesText(query, found))
}

// conversion is a question such as "5pm nyc in tokyo".
type conversion struct {
	date, clock string // as 2027-03-14 and 17:00, date may be empty
	now         bool
	from        tz.Place
	to          []tz.Place
	names       []string // the places as typed, from first
}

var (
	conversionStart = regexp.MustCompile(`(?i)^(?:(\d{4}-\d{2}-\d{2})[ t]+)?(now|noon|midnight|\d{1,2}(?::\d{2})? ?[ap]\.?m\.?|\d{1,2}:\d{2}) +(?:in +)?(.+)$`)
	conversionJoin  = regexp.MustCompile(`(?i) +(?:in|to) +`)
	spacePlus       = regexp.MustCompile(`\+([^\d])`)
)

// parseConversion reads the path. ok is false when it is not a conversion
// at all; err says what is wrong with one.
func parseConversion(path string) (c conversion, ok bool, err error) {
	first, more, _ := strings.Cut(path, "/")
	text := strings.TrimSpace(spacePlus.ReplaceAllString(strings.ReplaceAll(first, "_", " "), " $1"))
	m := conversionStart.FindStringSubmatch(text)
	if m == nil || len(text) > 200 {
		return c, false, nil
	}
	joins := conversionJoin.FindAllStringIndex(m[3], -1)
	if joins == nil {
		return c, false, nil
	}
	c.date = m[1]
	if c.clock, c.now, err = parseClock(m[2]); err != nil {
		return c, true, err
	}

	// A place name can contain "in" or "to" itself: try every split.
	for _, j := range joins {
		from, e := tz.Resolve(m[3][:j[0]])
		if e != nil {
			err = cmpErr(err, e)
			continue
		}
		to, e := tz.Resolve(m[3][j[1]:])
		if e != nil {
			err = cmpErr(err, e)
			continue
		}
		c.from, c.to, err = from, []tz.Place{to}, nil
		c.names = []string{m[3][:j[0]], m[3][j[1]:]}
		break
	}
	if err != nil {
		return c, true, err
	}
	if more != "" {
		names := strings.Split(more, "/")
		if len(names)+2 > maxCities {
			return c, true, tooManyError(len(names) + 2)
		}
		for _, name := range names {
			p, e := tz.Resolve(name)
			if e != nil {
				return c, true, e
			}
			c.to, c.names = append(c.to, p), append(c.names, name)
		}
	}
	return c, true, nil
}

func cmpErr(first, next error) error {
	if first != nil {
		return first
	}
	return next
}

var errClock = errors.New("write the time as 5pm, 5:30pm, 17:30, noon, midnight or now")

// parseClock turns a typed time into 24-hour "15:04".
func parseClock(s string) (clock string, now bool, err error) {
	s = strings.ToLower(strings.NewReplacer(" ", "", ".", "").Replace(s))
	switch s {
	case "now":
		return "", true, nil
	case "noon":
		return "12:00", false, nil
	case "midnight":
		return "00:00", false, nil
	}
	for _, layout := range []string{"3pm", "3:04pm", "15:04"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("15:04"), false, nil
		}
	}
	return "", false, errClock
}

// handleConversion answers /5pm_nyc_in_tokyo. Browsers go to the converter
// page with the same question filled in.
func (s *Server) handleConversion(w http.ResponseWriter, r *http.Request, c conversion) {
	loc, err := c.from.Location()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	at, given, err := s.moment(r)
	if err != nil {
		s.badRequest(w, r, err.Error())
		return
	}
	if given {
		s.badRequest(w, r, "a conversion has its own time; leave out ?at=")
		return
	}
	date := c.date
	if date == "" {
		date = at.In(loc).Format(time.DateOnly)
	}
	var notes []string
	if c.now && c.date != "" {
		s.badRequest(w, r, "\"now\" goes without a date")
		return
	}
	if !c.now {
		wall, err := parseConverterTime(date, c.clock)
		if err != nil || wall.Year() < firstYear || wall.Year() > lastYear {
			s.badRequest(w, r, fmt.Sprintf("there is no date %s, or it is not between %d and %d", date, firstYear, lastYear))
			return
		}
		matches := wallTimeMatches(wall, loc)
		switch {
		case len(matches) == 0:
			s.badRequest(w, r, fmt.Sprintf("%s does not exist in %s on %s: the clocks go forward over it", c.clock, c.from.Display, date))
			return
		case len(matches) > 1 && r.URL.Query().Get("occurrence") == "later":
			notes = append(notes, fmt.Sprintf("%s comes twice in %s on %s. This is the second.", c.clock, c.from.Display, date))
			at = matches[len(matches)-1]
		case len(matches) > 1:
			notes = append(notes, fmt.Sprintf("%s comes twice in %s on %s. This is the first; add ?occurrence=later for the second.", c.clock, c.from.Display, date))
			at = matches[0]
		default:
			at = matches[0]
		}
	}

	if negotiate(r) == formatHTML {
		q := url.Values{"from": {converterName(c.from)}, "to": {converterName(c.to[0])}}
		if !c.now {
			q.Set("date", date)
			q.Set("time", c.clock)
			if v := r.URL.Query().Get("occurrence"); v != "" {
				q.Set("occurrence", v)
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Vary", "Accept, User-Agent")
		http.Redirect(w, r, "/timezone-converter?"+q.Encode(), http.StatusFound)
		return
	}
	cities := make([]render.City, 0, len(c.to)+1)
	for _, p := range append([]tz.Place{c.from}, c.to...) {
		city, err := buildCityAt(p, at)
		if err != nil {
			s.log.Error("zone failed to load", "zone", p.Zone, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		cities = append(cities, city)
	}
	if layout, ok := rawParam(r, "line"); ok {
		s.respondLine(w, r, cities, layout)
		return
	}
	for i, name := range c.names {
		if note := abbreviationNote(name, cities[i]); note != "" && !slices.Contains(notes, note) {
			notes = append(notes, note)
		}
	}
	if negotiate(r) == formatJSON {
		body, err := render.JSONWithNotes(cities, s.now(), notes)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		s.writeJSON(w, http.StatusOK, body)
		return
	}
	s.writeText(w, http.StatusOK, render.Conversion(cities, notes, s.options(r)))
}

// otherMeanings says who else uses an abbreviation.
var otherMeanings = map[string]string{
	"AST": "Arabia uses", "BST": "Bangladesh uses", "CDT": "Cuba uses",
	"CST": "China and Cuba use", "GST": "South Georgia uses",
	"IST": "Ireland and Israel use", "PST": "The Philippines use",
}

// abbreviationNote says how a time zone abbreviation was read, when it has
// several meanings or when that place is on other time at that moment
// ("noon est" in July).
func abbreviationNote(typed string, c render.City) string {
	abbrev := strings.ToUpper(strings.TrimSpace(typed))
	offset, known := 0, false
	for month := range 12 {
		name, off := c.Now.AddDate(0, month, 0).Zone()
		if name == abbrev {
			offset, known = off, true
			break
		}
	}
	note := ""
	if other := otherMeanings[abbrev]; other != "" {
		note = fmt.Sprintf("%s was read as the time in %s. %s the same letters.", abbrev, c.Name, other)
	}
	if name, now := c.Now.Zone(); known && name != abbrev && c.Zone != "UTC" {
		if note == "" {
			note = fmt.Sprintf("%s was read as the time in %s.", abbrev, c.Name)
		}
		note += fmt.Sprintf(" On that date it is %s (%s) there. For %s all year write %s.",
			name, converterOffset(now), abbrev, strings.ToLower(converterOffset(offset)))
	}
	return note
}

// converterName is a place as the converter form takes it.
func converterName(p tz.Place) string {
	if p.Slug != "" {
		return p.Slug
	}
	if strings.Contains(p.Zone, "/") && strings.HasSuffix(p.Zone, "/"+strings.ReplaceAll(p.Display, " ", "_")) {
		return p.Zone
	}
	return p.Display
}
