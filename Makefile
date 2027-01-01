VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build run test vet fmt generate cities docker clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/timetools ./cmd/timetools

run:
	TT_BASE_URL=localhost:8080 go run ./cmd/timetools

test:
	go test ./...
	node --test internal/server/clock_test.cjs

vet:
	go vet ./...

fmt:
	gofmt -l -w .

# Regenerates the bundled tz archive and the zone tables from a compiled
# IANA zoneinfo directory (it must contain tzdata.zi and zone1970.tab).
TZDIR ?= /usr/share/zoneinfo

generate:
	go run ./gen/tzzip -dir $(TZDIR) -out internal/tz/zoneinfo.zip
	go run ./gen/zones -tab $(TZDIR)/zone1970.tab > internal/tz/zones_gen.go
	go run ./gen/tznames > internal/tz/names_gen.go
	gofmt -w internal/tz/zones_gen.go internal/tz/names_gen.go

# Regenerates the city list from GeoNames (see CONTRIBUTING.md).
GEONAMES ?= geonames

cities:
	go run ./gen/cities -dir $(GEONAMES) -out internal/tz/cities.tsv.gz

docker:
	docker build --build-arg VERSION=$(VERSION) -t timetools .

clean:
	rm -rf bin
