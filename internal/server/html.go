package server

import (
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/admk-studio/timetools.io/internal/render"
	"github.com/admk-studio/timetools.io/internal/solar"
	"github.com/admk-studio/timetools.io/internal/tz"
)

//go:embed templates/*.html
var templateFS embed.FS

func parseTemplates() (*template.Template, error) {
	return template.New("").Funcs(template.FuncMap{
		"code": inlineCode,
		"spaced": func(slug string) string {
			words := strings.Fields(strings.NewReplacer("_", " ", ",", ", ").Replace(slug))
			for i, w := range words {
				r := []rune(w)
				words[i] = strings.ToUpper(string(r[:1])) + string(r[1:])
			}
			return strings.Join(words, " ")
		},
	}).ParseFS(templateFS, "templates/*.html")
}

// pageData feeds every HTML page; unused fields stay zero.
type pageData struct {
	Title       string
	Desc        string
	BaseURL     string
	RepoName    string // "github.com/x/y", as shown
	RepoHref    string // with scheme, for the href
	LinkText    string
	LinkURL     string
	Version     string
	Cities      []cityView
	Query       string
	Suggestions []string
	Limit       int    // error page: most places one address can compare
	Several     string // error page: country or state with more than one time
	Heading     string
	Fixed       bool          // the moment came from ?at=, so clocks stand still
	Doc         *docPage      // documentation pages
	Terminal    template.HTML // what curl prints for this page
	Elsewhere   []otherPlace  // single-city pages: the time in other cities
	Namesakes   []zoneLink    // single-city pages: other cities of that name
	Canonical   string        // address search engines should keep for this page
	Converter   *converterData
	Countdown   string     // home page: the date in the countdown example
	Country     string     // single-city pages: the zone's country
	Related     []zoneLink // single-city pages: other zones in that country
}

// zoneLink is a link to another zone's page.
type zoneLink struct {
	Href  string
	Label string
}

// cityView is one city pre-formatted for the template. The clock on the
// page runs on OffsetSecs and, from NextAt (unix seconds) on, NextOffset.
// It never asks the browser for zone rules, which are often out of date.
type cityView struct {
	Name       string
	Zone       string
	OffsetSecs int
	NextAt     int64
	NextOffset int
	Time       string
	Minute     string // the time without seconds
	Path       string // address of this place
	Date       string
	Offset     string
	Abbrev     string
	Status     string
	Sunrise    string
	Sunset     string
	Daylight   string
	Change     string
	Convert    string // converter link with this place preselected
}

func (s *Server) pageBase(title, desc string) pageData {
	href := s.cfg.RepoURL
	if href != "" && !strings.Contains(href, "://") {
		href = "https://" + href
	}
	return pageData{
		Title:    title,
		Desc:     desc,
		BaseURL:  s.cfg.BaseURL,
		RepoName: s.cfg.RepoURL,
		RepoHref: href,
		LinkText: s.cfg.LinkText,
		LinkURL:  s.cfg.LinkURL,
		Version:  s.cfg.Version,
	}
}

// pageURL is the public address of a path on this site.
func (s *Server) pageURL(path string) string {
	scheme := "https://"
	if strings.Contains(s.cfg.BaseURL, ":") { // a port: somebody's own machine
		scheme = "http://"
	}
	return scheme + s.cfg.BaseURL + path
}

// cityPath is the one address for a place that can be written in several
// ways: the zone name when the place is the zone's own city ("/tokyo" is
// "/Asia/Tokyo"), the city's name otherwise ("/miami").
func cityPath(c render.City) string {
	if c.Zone == "UTC" {
		return "/gmt" // "/utc" is the bare timestamp, not a page
	}
	if z := c.Zone[strings.LastIndexByte(c.Zone, '/')+1:]; z != c.Zone &&
		strings.ReplaceAll(z, "_", " ") == c.Name {
		return "/" + c.Zone
	}
	return nameSegment(c)
}

// nameSegment is a place's name as a path segment, such as "/new_york".
func nameSegment(c render.City) string {
	name := c.Slug
	if name == "" {
		name, _, _ = strings.Cut(c.Name, " (") // "Scotland (Edinburgh)"
		name = strings.ToLower(strings.ReplaceAll(tz.ASCII(name), " ", "_"))
	}
	return "/" + strings.ReplaceAll(url.PathEscape(name), "%2C", ",")
}

func (s *Server) landingData() pageData {
	d := s.pageBase(s.cfg.BaseURL+" — time from your terminal",
		"A curl-able world clock: current time, time zones, DST changes and sunrise for cities and time zones worldwide.")
	d.Canonical = s.pageURL("/")
	d.Countdown = render.NextChristmas(s.now())
	opts := render.Options{BaseURL: s.cfg.BaseURL}
	if tokyo, err := tz.Resolve("tokyo"); err == nil {
		d.Terminal = terminalHTML(strings.Trim(render.Card(s.buildCity(tokyo), opts), "\n"))
	}
	return d
}

func (s *Server) citiesData(cities []render.City) pageData {
	names := make([]string, len(cities))
	views := make([]cityView, len(cities))
	for i, c := range cities {
		names[i] = c.Name
		views[i] = newCityView(c)
	}
	var d pageData
	if len(cities) == 1 {
		c := cities[0]
		d = s.pageBase("Current Time in "+c.Name+" — "+s.cfg.BaseURL,
			"Current local time in "+c.Name+" ("+c.Zone+"): UTC offset, daylight saving status, the next clock change, and today's sunrise and sunset.")
		country, others := tz.SameCountry(c.Zone)
		if len(others) > 0 {
			d.Country = country
			for _, z := range others {
				d.Related = append(d.Related, zoneLink{Href: "/" + z.Name, Label: z.Label()})
			}
		}
	} else {
		d = s.pageBase(strings.Join(names, ", ")+" — "+s.cfg.BaseURL,
			"Current local time in "+strings.Join(names, ", ")+", side by side: UTC offsets, time differences, daylight saving status and the next clock changes.")
	}
	d.Cities = views
	if len(cities) == 1 {
		d.Canonical = s.pageURL(cityPath(cities[0]))
	} else {
		for _, c := range cities {
			d.Canonical += nameSegment(c)
		}
		d.Canonical = s.pageURL(d.Canonical)
		d.Heading = "Current time in " + strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
		d.Terminal = terminalHTML(strings.Trim(render.Table(cities, render.Options{}), "\n"))
	}
	return d
}

func (s *Server) errorData(query string, suggestions []string) pageData {
	d := s.pageBase("not found — "+s.cfg.BaseURL, "")
	d.Query = render.Echo(query)
	d.Suggestions = suggestions
	return d
}

func newCityView(c render.City) cityView {
	_, offset := c.Now.Zone()
	v := cityView{
		Name:       c.Name,
		Zone:       c.Zone,
		OffsetSecs: offset,
		Time:       c.Now.Format("15:04:05"),
		Minute:     c.Now.Format("15:04"),
		Path:       nameSegment(c),
		Date:       c.Now.Format("Monday, 2 January 2006"),
		Offset:     "UTC" + fmtOffsetHTML(offset),
	}
	// Prefill the converter with this place. IANA names always resolve;
	// fixed offsets resolve by their display name. The converter's default
	// destination is New York, so New York itself converts to London.
	from := c.Name
	if c.Slug != "" {
		from = c.Slug
	} else if strings.Contains(c.Zone, "/") {
		from = c.Zone
	}
	v.Convert = "/timezone-converter?from=" + url.QueryEscape(from)
	if c.Zone == "America/New_York" {
		v.Convert += "&to=London"
	}
	if c.Next != nil {
		v.NextAt, v.NextOffset = c.Next.At.Unix(), c.Next.After
	}
	if name, _ := c.Now.Zone(); name != "" && name[0] != '+' && name[0] != '-' && name != c.Zone {
		v.Abbrev = name
	}
	switch {
	case c.Now.IsDST():
		v.Status = "daylight saving time"
	case c.Next != nil:
		v.Status = "standard time"
	}
	if c.Sun != nil {
		switch c.Sun.K {
		case solar.Normal:
			v.Sunrise = c.Sun.Rise.Add(30 * time.Second).Format("15:04") // nearest minute
			v.Sunset = c.Sun.Set.Add(30 * time.Second).Format("15:04")
			v.Daylight = formatDaylight(c.Sun.Daylight())
		case solar.MidnightSun:
			v.Daylight = "midnight sun — no sunset today"
		case solar.PolarNight:
			v.Daylight = "polar night — no sunrise today"
		}
	}
	if c.Next != nil {
		wall := time.Unix(c.Next.At.Unix(), 0).In(time.FixedZone("", c.Next.Before))
		dir := "forward"
		delta := c.Next.Delta()
		if delta < 0 {
			dir = "back"
			delta = -delta
		}
		v.Change = "clocks go " + dir + " " + formatDaylight(delta) +
			" on " + wall.Format("Monday, 2 January 2006 at 15:04")
	}
	return v
}

func fmtOffsetHTML(seconds int) string {
	sign := "+"
	if seconds < 0 {
		sign = "-"
		seconds = -seconds
	}
	h, m := seconds/3600, seconds%3600/60
	if m == 0 {
		return fmt.Sprintf("%s%d", sign, h)
	}
	return fmt.Sprintf("%s%d:%02d", sign, h, m)
}

func formatDaylight(d time.Duration) string {
	d = d.Round(time.Minute)
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	switch {
	case h == 0:
		return fmt.Sprintf("%dm", m)
	case m == 0:
		return fmt.Sprintf("%dh", h)
	default:
		return fmt.Sprintf("%dh %02dm", h, m)
	}
}

func (s *Server) renderPage(w http.ResponseWriter, name string, data pageData) {
	s.renderPageStatus(w, http.StatusOK, name, data)
}

func (s *Server) renderPageStatus(w http.ResponseWriter, status int, name string, data pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Vary", "Accept, User-Agent")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	// Everything is inlined and the pages make no outbound requests.
	w.Header().Set("Content-Security-Policy",
		"default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src data:")
	w.WriteHeader(status)
	if err := s.tmpl.ExecuteTemplate(w, name, data); err != nil {
		s.log.Error("template render failed", "template", name, "err", err)
	}
}
