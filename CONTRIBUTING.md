# Contributing

Thanks for wanting to help! This is a small codebase on purpose — the
whole service is standard library Go, and we'd like to keep it that way.

## Getting started

Use Go 1.24 or newer. The browser clock regression tests also need Node.js
18 or newer; production builds still require only Go.

```sh
git clone https://github.com/admk-studio/timetools.io
cd timetools.io
make run      # server on localhost:8080
make test
```

## Adding your city

Cities with more than 15,000 people are found already. If yours is smaller,
or its name leads to another place, add it to `internal/tz/aliases.go` with
the IANA zone, the display name and the city's own coordinates (they are
used for sunrise and sunset):

```go
"my city": city("Europe/Somewhere", "My City", 12.34, 56.78),
```

Then add a line to `TestResolve` in `internal/tz/tz_test.go` and run
`make test`. An entry here changes what an existing address answers, so we
do not redirect a name that already leads somewhere else.

## Pull requests

- `make fmt vet test` must pass.
- No new dependencies. Seriously — the zero-dependency build is a
  feature. If something seems impossible without a library, open an
  issue first and we'll figure it out.
- Keep the output format stable. Scripts parse it; the JSON shape is a
  public contract (add fields, never rename or remove).
- One change per PR, with a test that would fail without it.

## Regenerating the zone table

The zone rules the service uses live in `internal/tz/zoneinfo.zip`,
built by `gen/tzzip` from a compiled IANA zoneinfo directory (one that
contains `tzdata.zi`, `zone.tab` and `zone1970.tab`, such as
`/usr/share/zoneinfo` or the `zoneinfo` folder of the `tzdata` package on
PyPI). `internal/tz/zones_gen.go` is
generated from that directory's `zone1970.tab`, `zone.tab` and `iso3166.tab`, and the
complete name/link index in `internal/tz/names_gen.go` from the archive.
After a tz release, point `TZDIR` at the new data and regenerate:

```sh
make generate TZDIR=/path/to/zoneinfo
make test
```

The city list `internal/tz/cities.tsv.gz` is built by `gen/cities` from two
files of [GeoNames](https://download.geonames.org/export/dump/) (CC BY 4.0),
`cities15000.txt` and `admin1CodesASCII.txt`:

```sh
make cities GEONAMES=/path/to/geonames
make test
```
