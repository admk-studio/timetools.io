package server

import (
	"fmt"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/admk-studio/timetools.io/internal/render"
	"github.com/admk-studio/timetools.io/internal/tz"
)

// docSection is one part of a documentation page. The same text serves the
// browser and the terminal.
type docSection struct {
	ID, Title string
	Text      []string
	Code      string
	After     []string
}

type docPage struct {
	Title, Heading, Lead, Desc string
	Sections                   []docSection
}

// handleDocs serves /examples and /api.
func (s *Server) handleDocs(w http.ResponseWriter, r *http.Request, name string) {
	page := examplesPage(s.cfg.BaseURL)
	if name == "api" {
		page = apiPage(s.cfg.BaseURL, s.cfg.RateRPM, s.cfg.RateBurst)
	}
	if negotiate(r) != formatHTML {
		s.writeText(w, http.StatusOK, page.text())
		return
	}
	d := s.pageBase(page.Title, page.Desc)
	d.Canonical = s.pageURL("/" + name)
	d.Doc = &page
	s.renderPage(w, "docs", d)
}

func (p docPage) text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n  %s\n\n", p.Heading)
	writeWrapped(&b, p.Lead)
	for _, sec := range p.Sections {
		fmt.Fprintf(&b, "\n  %s\n  %s\n", sec.Title, strings.Repeat("-", len([]rune(sec.Title))))
		for _, t := range sec.Text {
			b.WriteString("\n")
			writeWrapped(&b, t)
		}
		if sec.Code != "" {
			b.WriteString("\n")
			for _, line := range strings.Split(sec.Code, "\n") {
				b.WriteString(strings.TrimRight("    "+line, " ") + "\n")
			}
		}
		for _, t := range sec.After {
			b.WriteString("\n")
			writeWrapped(&b, t)
		}
	}
	b.WriteString("\n")
	return b.String()
}

// writeWrapped writes a paragraph, indented, at most 76 columns wide.
func writeWrapped(b *strings.Builder, text string) {
	width := 0
	for _, word := range strings.Fields(strings.ReplaceAll(text, "`", "")) {
		n := len([]rune(word))
		switch {
		case width == 0:
			b.WriteString("  ")
			width = 2
		case width+1+n > 76:
			b.WriteString("\n  ")
			width = 2
		default:
			b.WriteString(" ")
			width++
		}
		b.WriteString(word)
		width += n
	}
	b.WriteString("\n")
}

var codeSpan = regexp.MustCompile("`([^`]+)`")

// inlineCode escapes a paragraph and turns `backticks` into code elements.
func inlineCode(text string) template.HTML {
	return template.HTML(codeSpan.ReplaceAllString(html.EscapeString(text), "<code>$1</code>"))
}

var ansiCode = regexp.MustCompile("\x1b\\[(\\d+)m")

// terminalHTML turns this program's own terminal output into markup with
// the same colors.
func terminalHTML(text string) template.HTML {
	classes := map[string]string{"1": "b", "2": "c", "32": "g", "33": "y", "36": "cy"}
	open := 0
	out := ansiCode.ReplaceAllStringFunc(html.EscapeString(text), func(code string) string {
		class, ok := classes[code[2:len(code)-1]]
		if ok {
			open++
			return `<span class="` + class + `">`
		}
		closing := strings.Repeat("</span>", open)
		open = 0
		return closing
	})
	return template.HTML(out + strings.Repeat("</span>", open))
}

// handleGo sends the search box on the home page to the address for what
// was typed.
func (s *Server) handleGo(w http.ResponseWriter, r *http.Request) {
	var path strings.Builder
	for _, part := range strings.Split(r.URL.Query().Get("q"), "/") {
		if part = strings.TrimSpace(part); part != "" {
			path.WriteString("/" + url.PathEscape(strings.ReplaceAll(part, " ", "_")))
		}
	}
	target := path.String()
	if target == "" {
		target = "/"
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.Redirect(w, r, target, http.StatusFound)
}

// elsewhere are the cities a place is compared with on its page.
var elsewhere = []string{"los angeles", "new york", "london", "dubai", "delhi", "tokyo", "sydney"}

type otherPlace struct {
	Name, Href, Time, Difference string
}

// addContext fills what a single-city page says around the clock.
func (d *pageData) addContext(query string, p tz.Place, c render.City) {
	d.Heading = "Current time in " + c.Name
	if d.Fixed {
		d.Heading = "Time in " + c.Name
	}
	_, offset := c.Now.Zone()
	for _, name := range elsewhere {
		o, err := tz.Resolve(name)
		if err != nil || o.Display == c.Name {
			continue
		}
		loc, err := o.Location()
		if err != nil {
			continue
		}
		there := c.Now.In(loc)
		_, other := there.Zone()
		diff := "the same time"
		if delta := other - offset; delta > 0 {
			diff = formatDaylight(time.Duration(delta)*time.Second) + " ahead"
		} else if delta < 0 {
			diff = formatDaylight(time.Duration(-delta)*time.Second) + " behind"
		}
		clock := there.Format("15:04")
		if there.YearDay() != c.Now.YearDay() {
			clock += there.Format(" on Monday")
		}
		q := url.Values{"from": {converterName(p)}, "to": {converterName(o)}}
		d.Elsewhere = append(d.Elsewhere, otherPlace{
			Name: o.Display, Href: "/timezone-converter?" + q.Encode(), Time: clock, Difference: diff,
		})
	}
	if !strings.Contains(query, "/") {
		for _, n := range tz.Namesakes(query, p, 12) {
			label := n.Name
			if n.Region != "" {
				label += ", " + n.Region
			}
			d.Namesakes = append(d.Namesakes, zoneLink{Href: n.Path(), Label: label + ", " + n.CountryName()})
		}
	}
}

func examplesPage(host string) docPage {
	site := "https://" + host
	return docPage{
		Title:   "World time in bash, zsh, tmux, cron and PowerShell — " + host,
		Heading: "Examples to copy",
		Desc:    "Show the time in another city from bash, zsh, tmux, a status bar or PowerShell, and run cron, systemd and GitHub Actions jobs in another time zone.",
		Lead:    "Each block works as it stands. Change the city and it is yours.",
		Sections: []docSection{
			{
				ID: "shell", Title: "bash and zsh",
				Text: []string{"Put this function in `~/.bashrc` or `~/.zshrc` and open a new terminal."},
				Code: "t() {\n  local IFS=_\n  curl -sL \"" + site + "/${*// /_}\"\n}",
				After: []string{
					"Then `t tokyo`, `t new york`, `t nyc/london/tokyo` and `t 5pm nyc in tokyo` all work.",
					"When you type an address with a question mark yourself, put quotes around it. Without them zsh looks for a file of that name and stops with “no matches found”.",
				},
			},
			{
				ID: "tmux", Title: "tmux",
				Text: []string{"Two cities at the right of the status line, asked once a minute. This goes in `~/.tmux.conf`."},
				Code: "set -g status-interval 60\nset -g status-right-length 60\nset -g status-right '#(curl -sfm 5 \"" + site + "/tokyo/london?line\" | paste -sd \" \" -)'",
				After: []string{
					"If the computer knows the zone anyway, this does the same without the internet. tmux needs the percent signs doubled.",
				},
			},
			{
				ID: "tmux-offline", Title: "tmux, without the internet",
				Code: "set -g status-interval 60\nset -g status-right 'Tokyo #(TZ=Asia/Tokyo date +%%H:%%M)'",
			},
			{
				ID: "bar", Title: "Waybar, Polybar, i3blocks and other bars",
				Text:  []string{"Any bar that can run a command can show this one. Once a minute is enough."},
				Code:  "curl -sfm 5 '" + site + "/tokyo?line=%N+%a+%H:%M' || TZ=Asia/Tokyo date '+Tokyo %a %H:%M'",
				After: []string{"The plus signs become spaces. The part after `||` is for when the network is down."},
			},
			{
				ID: "cron", Title: "cron at a time in another zone",
				Text: []string{
					"Debian’s and Ubuntu’s cron only knows the computer’s own zone. Let it look every 15 minutes and start the job when the clock in the other place says so. This runs at 09:00 in Tokyo all year, whatever the clocks do where the computer is.",
				},
				Code:  "*/15 * * * * [ \"$(TZ=Asia/Tokyo date +\\%H:\\%M)\" = 09:00 ] && /path/to/job",
				After: []string{"cron reads a bare percent sign as a line break, hence the backslashes. Choose a minute that is a multiple of 15."},
			},
			{
				ID: "systemd", Title: "systemd timer in another zone",
				Text:  []string{"A timer takes the zone at the end of the line."},
				Code:  "[Timer]\nOnCalendar=*-*-* 09:00 Asia/Tokyo",
				After: []string{"`systemd-analyze calendar '*-*-* 09:00 Asia/Tokyo'` shows when that is on your computer."},
			},
			{
				ID: "github-actions", Title: "GitHub Actions in another zone",
				Text:  []string{"Scheduled workflows run in UTC unless the schedule names a zone."},
				Code:  "on:\n  schedule:\n    - cron: '30 9 * * 1-5'\n      timezone: 'Europe/Madrid'",
				After: []string{"On the day the clocks go forward, a run planned for the skipped hour starts at the next valid time, according to GitHub’s documentation."},
			},
			{
				ID: "powershell", Title: "PowerShell",
				Text:  []string{"The first line prints unix time. The function goes in your `$PROFILE`, and then `t tokyo` and `t 5pm nyc in tokyo` work as above."},
				Code:  "Invoke-RestMethod " + site + "/unix\n\nfunction t { Invoke-RestMethod \"" + site + "/$($args -join '_' -replace ' ', '_')\" }",
				After: []string{"PowerShell turns times in JSON into its own date type in your local zone. Use the `unix` field when you need to be sure."},
			},
			{
				ID: "jq", Title: "One value from the JSON",
				Text: []string{"When do the clocks change next in Berlin?"},
				Code: "curl -s '" + site + "/berlin?format=json' | jq -r '.locations[0].next_change.at'",
			},
			{
				ID: "javascript", Title: "JavaScript, in a page or in Node.js",
				Code: "const answer = await fetch('" + site + "/tokyo?format=json');\nconst { locations: [tokyo] } = await answer.json();\nconsole.log(tokyo.time, tokyo.utc_offset);",
			},
			{
				ID: "python", Title: "Python",
				Code: "import json, urllib.request\n\nwith urllib.request.urlopen('" + site + "/tokyo?format=json', timeout=5) as r:\n    tokyo = json.load(r)['locations'][0]\nprint(tokyo['time'], tokyo['utc_offset'])",
			},
			{
				ID: "fallback", Title: "When the network is down",
				Text: []string{"A script should not stop because a website does. `-f` makes curl fail on an error answer and `-m 5` stops it after five seconds, so the computer’s own clock can step in."},
				Code: "now=$(curl -sfm 5 " + site + "/unix || date +%s)\necho \"$now\"",
			},
		},
	}
}

func apiPage(host string, perMinute, burst int) docPage {
	site := "https://" + host
	return docPage{
		Title:   "Time API without a key: cities, time zones, DST, sunrise — " + host,
		Heading: "A time API without a key",
		Desc:    "Free time API with no key and no sign-up: current time by city or IANA time zone, UTC offset, next clock change, sunrise and sunset, as JSON or plain text.",
		Lead:    "Ask for a place, get its time as JSON or text. No key, no account, and you can call it from a web page.",
		Sections: []docSection{
			{
				ID: "first", Title: "The time in a place",
				Text: []string{"Add `?format=json` or send `Accept: application/json`. Up to ten places go in one address."},
				Code: "curl -s '" + site + "/tokyo?format=json'\ncurl -s '" + site + "/America/New_York?format=json'\ncurl -s '" + site + "/nyc/london/tokyo?format=json'",
				After: []string{
					"`locations` has one entry for each place: `name`, `timezone`, `time` (RFC 3339), `unix`, `utc_offset`, `abbreviation`, `dst`, `sun` with `sunrise`, `sunset` and `daylight_minutes`, and `next_change` with the moment and the offsets before and after. `abbreviation` is missing where a zone has none, `next_change` where no change is due in the next 15 months, and `sun` for zones that are not a city. Fields may be added. None will be renamed or removed.",
				},
			},
			{
				ID: "places", Title: "Names of places",
				Text: []string{
					"You can write a city with more than 15,000 people, a country, a US state or Canadian province, an IANA zone such as `Asia/Tokyo`, an abbreviation such as `pst`, or an offset such as `utc+5:30`. Where several cities share a name, the largest usually answers, and the name in the answer tells you which one it is. Add the state or country to choose: `/paris,texas`, `/valencia,venezuela`.",
					"A country with more than one time, such as Canada, answers 404 with a city for each.",
				},
				Code:  "curl -s '" + site + "/places?q=san+jose&format=json'",
				After: []string{"This finds every place of a name, each with the address that leads to it."},
			},
			{
				ID: "convert", Title: "Convert a time",
				Code:  "curl -s '" + site + "/5pm_nyc_in_tokyo'\ncurl -s '" + site + "/2027-03-14_9:30_london_in_los_angeles/tokyo?format=json'",
				After: []string{"Without a date it means today where the time was given. A time that the clocks skip answers 400. One that comes twice answers with the first and says so; `?occurrence=later` gives the second. An abbreviation with several meanings is read as the place that uses it most, `ist` as India for example, and the answer says so. In JSON these remarks are in `notes`."},
			},
			{
				ID: "at", Title: "Another moment",
				Text: []string{fmt.Sprintf("`?at=` takes unix seconds or an RFC 3339 time, from %d to %d, and works everywhere on this page except for conversions, which have their own time. Future answers follow today’s rules. Governments change them, sometimes at a few weeks’ notice.", firstYear, lastYear)},
				Code: "curl -s '" + site + "/tokyo?at=1798761600&format=json'\ncurl -s '" + site + "/utc?at=1798761600'\ncurl -s '" + site + "/unix?at=2027-01-01T00:00:00Z'",
			},
			{
				ID: "bare", Title: "One value, nothing else",
				Code:  "curl -s '" + site + "/unix'                       # 1798761600\ncurl -s '" + site + "/utc'                        # 2027-01-01T00:00:00Z\ncurl -s '" + site + "/week/tokyo'                 # 2026-W53, the ISO 8601 week\ncurl -s '" + site + "/until/2027-12-25/tokyo'     # 358, days to a date\ncurl -s '" + site + "/tokyo?line=%H:%M'           # 09:00",
				After: []string{"`?line=` takes the letters of the `date` command: `%H %M %S %I %p %a %A %b %B %d %e %m %y %Y %F %T %R %j %G %V %u %s %z %Z`, and `%N` for the name of the place. `/week` and `/until` use UTC when you leave the place out."},
			},
			{
				ID: "limits", Title: "Limits and errors",
				Text: []string{
					fmt.Sprintf("One address (for IPv6 one /64 network) can ask %d times at once and %d times a minute. Past that the answer is 429 with `Retry-After`.", burst, perMinute),
					"404 means the place is unknown, and the answer suggests names that are close. 400 means a date, a time or `?at=` could not be read.",
					"Answers are marked `no-store`, because a stored time is a wrong one, and `Access-Control-Allow-Origin: *`, so scripts on any page can read them.",
				},
			},
			{
				ID: "trust", Title: "What you can rely on",
				Text: []string{
					"Addresses and JSON fields stay as they are. Nobody promises that the service is always up: give your script a time limit and a fallback, as in the last of the examples.",
					"The clock answers in whole seconds, and the way to you takes time as well. To set a computer’s clock, use NTP.",
					"Clock rules come from the IANA time zone database, release " + tz.DataVersion() + ". Sunrise and sunset are calculated and agree with the US Naval Observatory to about a minute, for a flat horizon.",
					"The program keeps the address you call from in memory to count requests, and writes no log of what was asked. Cloudflare and the hosting server pass the request on and see the address, as on any website.",
					"City names, positions and zones come from GeoNames (geonames.org), under the licence CC BY 4.0 (creativecommons.org/licenses/by/4.0). A few zones are corrected.",
				},
			},
		},
	}
}
