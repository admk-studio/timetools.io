// Command tzzip packs a compiled IANA zoneinfo directory into the archive
// embedded by internal/tz, so the zone rules the service uses follow the
// tz release chosen here rather than the one bundled with the Go
// toolchain that happens to build the binary.
//
// The input is any zic-compiled tree that contains tzdata.zi, for example
// /usr/share/zoneinfo or the zoneinfo folder of the "tzdata" package on
// PyPI. Only TZif files are kept; the posix/ and right/ variants are
// skipped. The tz release (for example "2026f") is stored as the archive
// comment.
//
// Usage:
//
//	go run ./gen/tzzip -dir /path/to/zoneinfo -out internal/tz/zoneinfo.zip
package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	dir := flag.String("dir", "/usr/share/zoneinfo", "compiled zoneinfo directory")
	out := flag.String("out", "internal/tz/zoneinfo.zip", "archive to write")
	flag.Parse()

	version, err := readVersion(filepath.Join(*dir, "tzdata.zi"))
	if err != nil {
		log.Fatal(err)
	}

	var names []string
	err = filepath.WalkDir(*dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(*dir, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "posix" || rel == "right" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() && d.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.HasPrefix(data, []byte("TZif")) && rel != "localtime" && rel != "posixrules" {
			names = append(names, rel)
		}
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
	sort.Strings(names)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(*dir, filepath.FromSlash(name)))
		if err != nil {
			log.Fatal(err)
		}
		// A fixed header without timestamps keeps the output reproducible.
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			log.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			log.Fatal(err)
		}
	}
	if err := zw.SetComment(version); err != nil {
		log.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, buf.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Fprintf(os.Stderr, "tzzip: %s, %d zones -> %s\n", version, len(names), *out)
}

// readVersion returns the release named on the "# version" line of tzdata.zi.
func readVersion(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("reading tz release: %w", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "# version "); ok {
			return strings.TrimSpace(v), nil
		}
	}
	return "", fmt.Errorf("%s has no version line", path)
}
