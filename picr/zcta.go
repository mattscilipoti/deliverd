// Offline ZIP lookup: the Census Bureau's ZCTA Gazetteer (data/zcta.csv.gz, built by
// data/build_zcta.py) embedded, giving each ZIP's centre and true land area without a network call.

package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"strconv"
	"strings"
	"sync"
)

//go:embed data/zcta.csv.gz
var zctaGz []byte

// degMiles is the length of a degree of latitude, in miles.
const degMiles = 69.17

var (
	zctaOnce  sync.Once
	zctaTable map[string]Point
)

// zctaPoint is a ZIP's centre and size from the embedded Census data. ok is false for a
// ZIP the table doesn't have (a new one, or one that is only a post office box).
func zctaPoint(zip string) (Point, bool) {
	zctaOnce.Do(func() {
		zctaTable = map[string]Point{}
		zr, err := gzip.NewReader(bytes.NewReader(zctaGz))
		if err != nil {
			return
		}
		defer zr.Close()
		sc := bufio.NewScanner(zr)
		for sc.Scan() {
			f := strings.Split(sc.Text(), ",")
			if len(f) != 4 {
				continue
			}
			lat, e1 := strconv.ParseFloat(f[1], 64)
			lon, e2 := strconv.ParseFloat(f[2], 64)
			sq, e3 := strconv.ParseFloat(f[3], 64)
			if e1 != nil || e2 != nil || e3 != nil {
				continue
			}
			zctaTable[f[0]] = Point{Lat: lat, Lon: lon, Area: sq / (degMiles * degMiles), Source: srcCensus}
		}
	})
	p, ok := zctaTable[strings.TrimSpace(zip)]
	return p, ok
}
