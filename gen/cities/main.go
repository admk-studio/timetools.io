// Command cities packs the GeoNames list of places with more than 15,000
// inhabitants into the archive embedded by internal/tz.
//
// Download cities15000.zip and admin1CodesASCII.txt from
// https://download.geonames.org/export/dump/ (CC BY 4.0), unpack them into
// one directory and run:
//
//	go run ./gen/cities -dir /path/to/geonames -out internal/tz/cities.tsv.gz
//
// Each line is: name, ASCII name (empty when it adds nothing), country
// code, region name, region code, latitude, longitude, zone, population,
// kind ("C" capital, "X" part of a city, empty otherwise). Lines are in
// order of population, parts of cities last.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type row struct {
	line string
	pop  int
	part bool
}

// zoneFixes corrects zones that contradict the tz database or the law, by
// GeoNames identifier.
var zoneFixes = map[string]string{
	// Mexican border towns whose clocks change with the United States
	// (time zone law of 28 October 2022, article 5).
	"3520271": "America/Matamoros", // Ciudad Río Bravo
	"3514868": "America/Matamoros", // Valle Hermoso
	"3530590": "America/Matamoros", // Ciudad Miguel Alemán
	"3995050": "America/Matamoros", // Nava
	"4018761": "America/Matamoros", // Allende, Coahuila

	"4029308": "America/Bahia_Banderas",    // San José del Valle, in that municipality
	"4266307": "America/Indiana/Vincennes", // Vincennes, Indiana
	"1516393": "Asia/Ulaanbaatar",          // Altai
	"1515007": "Asia/Ulaanbaatar",          // Uliastay
	"3393929": "America/Manaus",            // Nhamundá, in Amazonas
}

func main() {
	dir := flag.String("dir", ".", "directory with cities15000.txt and admin1CodesASCII.txt")
	out := flag.String("out", "internal/tz/cities.tsv.gz", "archive to write")
	flag.Parse()

	regions := map[string]string{}
	err := readTSV(filepath.Join(*dir, "admin1CodesASCII.txt"), func(f []string) error {
		if len(f) < 2 {
			return fmt.Errorf("short line")
		}
		regions[f[0]] = f[1]
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}

	var rows []row
	err = readTSV(filepath.Join(*dir, "cities15000.txt"), func(f []string) error {
		if len(f) < 18 {
			return fmt.Errorf("short line")
		}
		kind := ""
		switch f[7] {
		case "PPLH", "PPLQ", "PPLW": // historical, abandoned, destroyed
			return nil
		case "PPLC":
			kind = "C"
		case "PPLX":
			kind = "X"
		}
		pop, err := strconv.Atoi(f[14])
		if err != nil {
			return err
		}
		lat, err := strconv.ParseFloat(f[4], 64)
		if err != nil {
			return err
		}
		lon, err := strconv.ParseFloat(f[5], 64)
		if err != nil {
			return err
		}
		// A house or a claim to statehood entered as a seat of government.
		if f[7] == "PPLG" && pop < 1000 {
			return nil
		}
		if zone, ok := zoneFixes[f[0]]; ok {
			f[17] = zone
		}
		if f[17] == "" {
			return fmt.Errorf("no zone for %s", f[1])
		}
		ascii := f[2]
		if ascii == f[1] {
			ascii = ""
		}
		rows = append(rows, row{
			line: fmt.Sprintf("%s\t%s\t%s\t%s\t%s\t%.2f\t%.2f\t%s\t%d\t%s\n",
				f[1], ascii, f[8], regions[f[8]+"."+f[10]], f[10], lat, lon, f[17], pop, kind),
			pop:  pop,
			part: kind == "X",
		})
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].part != rows[j].part {
			return rows[j].part
		}
		if rows[i].pop != rows[j].pop {
			return rows[i].pop > rows[j].pop
		}
		return rows[i].line < rows[j].line
	})

	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		log.Fatal(err)
	}
	for _, r := range rows {
		if _, err := zw.Write([]byte(r.line)); err != nil {
			log.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, buf.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Fprintf(os.Stderr, "cities: %d places, %d bytes -> %s\n", len(rows), buf.Len(), *out)
}

func readTSV(path string, each func([]string) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for n := 1; sc.Scan(); n++ {
		if err := each(strings.Split(sc.Text(), "\t")); err != nil {
			return fmt.Errorf("%s:%d: %w", path, n, err)
		}
	}
	return sc.Err()
}
