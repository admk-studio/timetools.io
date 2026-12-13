package tz

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"io"
	"sync"
	"time"
)

// zoneinfoZip holds the compiled IANA tz database (built by gen/tzzip).
// Zones load from it first, so a rule change ships with a regenerated
// archive instead of waiting for a Go release that carries it. The tz
// release is stored as the archive comment.
//
//go:embed zoneinfo.zip
var zoneinfoZip []byte

var (
	tzdataOnce    sync.Once
	tzdataFiles   map[string]*zip.File
	tzdataVersion string
)

func openTZData() {
	r, err := zip.NewReader(bytes.NewReader(zoneinfoZip), int64(len(zoneinfoZip)))
	if err != nil {
		return
	}
	tzdataVersion = r.Comment
	tzdataFiles = make(map[string]*zip.File, len(r.File))
	for _, f := range r.File {
		tzdataFiles[f.Name] = f
	}
}

// DataVersion reports the IANA tz release the service uses, e.g. "2026f".
func DataVersion() string {
	tzdataOnce.Do(openTZData)
	return tzdataVersion
}

// loadBundled returns the zone from the embedded archive, or false when
// the archive does not have it.
func loadBundled(name string) (*time.Location, bool) {
	tzdataOnce.Do(openTZData)
	f, ok := tzdataFiles[name]
	if !ok {
		return nil, false
	}
	rc, err := f.Open()
	if err != nil {
		return nil, false
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, false
	}
	loc, err := time.LoadLocationFromTZData(name, data)
	if err != nil {
		return nil, false
	}
	return loc, true
}
