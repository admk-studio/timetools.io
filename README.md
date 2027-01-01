# timetools

**The time service you can curl.**

```
$ curl -L timetools.io/tokyo

  Tokyo — Asia/Tokyo

  18:52:04  Tuesday, 14 July 2026
  UTC+09:00 · JST · no seasonal clock changes

  sunrise 04:36 · sunset 18:58 · daylight 14h22m

  UTC 09:52 · unix 1784022724
```

No signup, no API key, no JavaScript required. One URL gives you the
current time, UTC offset, DST status, the next clock change, and sunrise
and sunset — for every city with more than 15,000 people and every IANA time
zone, in your terminal, as JSON, or in a browser.

`-L` makes curl follow the redirect to HTTPS. In scripts, write
`https://timetools.io/…` and leave it out. Put quotes around an address
with a `?` in it: zsh, the macOS default, refuses it otherwise.

[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
![Zero dependencies](https://img.shields.io/badge/dependencies-zero-brightgreen)

## Compare cities

Ask for several places at once and you get a comparison table plus a
working-hours chart — the fastest way to find a meeting slot across
time zones:

```
$ curl -L timetools.io/nyc/london/tokyo

  New York   05:53     Tue, Jul 14     UTC-04:00
  London     10:53     Tue, Jul 14     UTC+01:00   +5h
  Tokyo      18:53     Tue, Jul 14     UTC+09:00   +13h

  working hours, on New York's clock
             0  3  6  9  12 15 18 21
  New York   ·····┃···█████████······
  London     ····█┃███████···········
  Tokyo      █████┃··············████

  no shared working hours
```

The `┃` column is right now; the blocks are 09:00–18:00 in each city's
local day. The chart samples each labeled hour; a `-` marks an hour
skipped by DST, and repeated hours appear once. The overlap below it uses
exact minute boundaries. Drop Tokyo and it tells you `everyone is at work
09:00-13:00, New York time`.

## What it understands

| You type | You get |
| --- | --- |
| `/tokyo`, `/new_york`, `/são_paulo` | city names, spacing and accents forgiven |
| `/nyc`, `/sf`, `/kl` | common abbreviations |
| `/america/new_york` | any IANA zone name, any capitalization |
| `/paris,texas`, `/san_jose,costa_rica` | one of several cities with the same name; the state or country follows |
| `/ireland`, `/california` | a country, US state or Canadian province, if its clocks agree; otherwise you get a city for each time |
| `/5pm_nyc_in_tokyo` | a conversion; with a date: `/2027-03-14_9:30_london_in_nyc` |
| `/pst`, `/ist`, `/cet` | time zone abbreviations, as the place that uses them most: `/est` is New York, in summer too. For a fixed offset ask for `/utc-5`. A conversion says how it read one with several meanings |
| `/utc+5:30`, `/gmt-3` | fixed UTC offsets |
| `/miami`, `/geneva`, `/osaka` | cities that share a zone but not a sunrise — coordinates are per-city |
| `/unix` | `1784022724` — epoch seconds, nothing else |
| `/utc` | `2026-07-14T09:52:20Z` — nothing else |
| `/week`, `/week/tokyo` | `2026-W53` — the ISO 8601 week, nothing else |
| `/until/2027-12-25` | `358` — days to a date, nothing else |
| `/places?q=san+jose` | find a city and its address |
| `/zones?q=india` | search the zone list |

Typos get suggestions (`/tokio` → *did you mean tokyo?*), and everything
above also works in a browser — the same URLs render as live-updating
pages with a ticking clock.

## Time zone converter

[timetools.io/timezone-converter](https://timetools.io/timezone-converter)
converts a chosen date and local time between cities, IANA time zones, or
fixed UTC offsets. It shows both dates, the time difference, and daylight
saving status. You can swap the zones, use the current time, and share a
link to a specific conversion.

The form works without JavaScript. Times skipped by a clock change are
rejected; repeated times offer an explicit first/second occurrence choice.
The converter is an HTML endpoint; the city endpoints below provide JSON.

## JSON for scripts

Append `?format=json` or send `Accept: application/json`:

```
$ curl -s 'https://timetools.io/berlin?format=json'
{
  "generated": "2026-07-14T09:52:20Z",
  "locations": [
    {
      "name": "Berlin",
      "timezone": "Europe/Berlin",
      "time": "2026-07-14T11:52:20+02:00",
      "unix": 1784022740,
      "utc_offset": "+02:00",
      "abbreviation": "CEST",
      "dst": true,
      "sun": {
        "sunrise": "2026-07-14T05:00:36+02:00",
        "sunset": "2026-07-14T21:23:32+02:00",
        "daylight_minutes": 982
      },
      "next_change": {
        "at": "2026-10-25T02:00:00+01:00",
        "from": "+02:00",
        "to": "+01:00"
      }
    }
  ]
}
```

The JSON shape is a stable contract: fields get added, never renamed or
removed. It covers places, zones and comparisons; `/unix`, `/utc` and
`/zones` stay plain text. CORS is open, so you can fetch any of them
straight from a web page. Answers carry `Cache-Control: no-store`.

An unknown place answers 404, with suggestions when a name is close. More
than 120 requests a minute from one address answer 429 with `Retry-After`.

### Options

| Query | Effect |
| --- | --- |
| `?12` | 12-hour clock |
| `?plain` | no colors, pure ASCII — for pipes and logs |
| `?at=1798761600` | another moment, as unix seconds or RFC 3339, 1970 to 2100 |
| `?line` | one line per place, for status bars: `Tokyo 09:00` |
| `?line=%H:%M+%Z` | the same in your own format, with the letters of `date`, and `%N` for the name |
| `?format=json` / `?format=html` / `?format=text` | force a format |

[timetools.io/examples](https://timetools.io/examples) has blocks to copy
for bash, zsh, tmux, status bars, cron and systemd in another zone, GitHub
Actions, PowerShell, JavaScript and Python. `curl -L timetools.io/examples`
prints them.

### Handy aliases

```sh
alias now='curl -s https://timetools.io'
alias when='curl -s https://timetools.io/nyc/london/tokyo'
```

## Self-hosting

The limiter counts requests per IPv4 address or IPv6 /64 network and stores
at most 8,192 identities. At capacity, new
identities receive HTTP 429 until an idle bucket can be safely replaced;
existing clients retain their limits and health checks remain available.

The whole service is one static binary with **zero dependencies** — the
time zone database, the city list and the sunrise math are compiled in. The container
image is built `FROM scratch` and weighs about eleven megabytes.

```sh
git clone https://github.com/admk-studio/timetools.io && cd timetools.io
docker compose up -d
# or, without Docker:
make build && ./bin/timetools
```

Works out of the box on Coolify, CapRover, Fly.io, or a bare VPS: point
the platform at this repo, it builds the Dockerfile, and `/health` is
your health check. The image already trusts proxies on private networks and
Cloudflare; set `TT_TRUST_PROXY=false` if you expose the container directly.

Without the image, behind a reverse proxy, set `TT_TRUST_PROXY=true` and
`TT_TRUSTED_PROXIES` to its IP addresses or CIDRs (for example,
`127.0.0.1,::1` for a proxy on the same host). Two names stand for whole
lists: `private` for loopback and private networks, and `cloudflare` for
Cloudflare's published addresses, in which case `CF-Connecting-IP` names the
visitor. Startup fails if proxy
trust is enabled without this list. Use the actual proxy addresses as
seen by the server, including container network addresses where applicable.
Only listed peers may supply forwarded headers. The proxy must overwrite
or append the connecting client's IP to `X-Forwarded-For` and overwrite
`X-Forwarded-Proto`. The server walks the IP chain from right to left,
stopping at the first untrusted address. Keep trusted ranges limited to
networks controlled by your proxies.

### Configuration

Everything is optional; defaults give a working server.

| Variable | Default | Purpose |
| --- | --- | --- |
| `TT_ADDR` | `:8080` | listen address |
| `TT_BASE_URL` | `timetools.io` | hostname printed in examples and hints |
| `TT_RATE_RPM` | `120` | sustained requests/minute per client |
| `TT_RATE_BURST` | `30` | extra burst allowance |
| `TT_TRUST_PROXY` | `false` (`true` in the image) | enable forwarded headers from configured proxies |
| `TT_TRUSTED_PROXIES` | *(empty)* (`private,cloudflare` in the image) | comma-separated proxy IPs/CIDRs, `private`, `cloudflare`; required when proxy trust is enabled |
| `TT_REPO_URL` | this repo | source link in the footer |
| `TT_LINK_TEXT` / `TT_LINK_URL` | *(empty)* | optional footer link for your instance |

## How it works

- **Time zones** — the canonical zone list is generated from IANA's
  `zone1970.tab` and compiled in, with a curated alias table for the
  names people actually type. The zone rules themselves come from a
  bundled copy of the IANA tz database (`internal/tz/zoneinfo.zip`,
  currently release 2026f) embedded in the binary, so it is
  self-contained even in an empty container and picks up a tz release
  without waiting for a Go release.
- **Cities** — names people type most are a curated table
  (`internal/tz/aliases.go`), which always wins. Everything else comes from
  the GeoNames list of places with more than 15,000 inhabitants; among
  cities with the same name the largest answers.
- **Next clock change** — Go doesn't expose the zone transition table,
  so the server probes forward and binary-searches the exact second the
  offset changes. That's how it can say *clocks go back 1h on Sun,
  Oct 25 at 03:00*.
- **Sunrise/sunset** — the formulas of NOAA's solar calculator, within
  about a minute of the US Naval Observatory's tables. Aliased cities carry their own coordinates: Miami and New York
  share a zone, but not a sunrise.
- **Terminal vs browser** — content negotiation looks at `?format=`,
  then `Accept`, then the user agent. Search engines and link previews get
  the page. Unknown clients get text, because
  mangled text in a browser beats HTML soup in a terminal.

Standard library only. No frameworks, no third-party packages, no
`go.sum` at all.

## Development

```sh
make run    # local server on :8080
make test
make fmt vet
```

See [CONTRIBUTING.md](CONTRIBUTING.md) — adding a smaller city takes two
lines and its test.

## License

[MIT](LICENSE). Run your own, fork it, embed it — enjoy.

---

The public instance runs at **[timetools.io](https://timetools.io)**.
Time zone rules come from the public-domain
[IANA tz database](https://www.iana.org/time-zones). City names, positions and
zones (`internal/tz/cities.tsv.gz`) come from [GeoNames](https://www.geonames.org/)
under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/), not under the MIT
license of the code. The list is a selection of its fields, and `gen/cities` corrects
the zone of a few towns.
