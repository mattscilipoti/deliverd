// Package dtc turns the recorder's stored trouble-code readings into a history:
// which codes were present, on which list (stored, pending, permanent), and
// when each was first and last seen. Misfire codes P0300 to P0304 are tagged,
// but a misfire code has many causes and is never a head-gasket verdict.
package dtc

import (
	"sort"
	"strings"
	"time"

	"obdx/store"
)

// Lists are the three recorder channels, in the order they are reported.
var Lists = []string{"dtc_stored", "dtc_pending", "dtc_permanent"}

// Code is one trouble code on one list.
type Code struct {
	Code      string
	List      string    // dtc_stored, dtc_pending or dtc_permanent
	FirstSeen time.Time // earliest reading that listed it
	LastSeen  time.Time // latest reading that listed it
	Readings  int       // how many readings listed it
	Present   bool      // listed in the most recent reading of that list
}

// History is every code seen, plus how much of the period was actually read.
type History struct {
	Codes    []Code
	Reads    map[string]int       // readings of each list in the period (count channel), including clean ones
	LastRead map[string]time.Time // latest reading of each list
}

// IsMisfire reports whether code is P0300 to P0304 (random or cylinder 1 to 4).
func IsMisfire(code string) bool {
	return len(code) == 5 && strings.HasPrefix(code, "P030") && code[4] >= '0' && code[4] <= '4'
}

// Build makes a history from the count series (one reading per read, 0 when
// clean) and the detail texts (code lists, only when not clean) of each list.
func Build(counts map[string][]store.Reading, details map[string][]store.Detail) History {
	h := History{Reads: map[string]int{}, LastRead: map[string]time.Time{}}
	for _, list := range Lists {
		cs := counts[list]
		h.Reads[list] = len(cs)
		if n := len(cs); n > 0 {
			h.LastRead[list] = cs[n-1].Time
		}
		byCode := map[string]*Code{}
		for _, d := range details[list] {
			for _, c := range strings.Fields(d.Text) {
				x := byCode[c]
				if x == nil {
					x = &Code{Code: c, List: list, FirstSeen: d.Time}
					byCode[c] = x
				}
				x.LastSeen = d.Time
				x.Readings++
			}
		}
		for _, x := range byCode {
			// present when the latest reading of the list still held it
			x.Present = !h.LastRead[list].After(x.LastSeen)
			h.Codes = append(h.Codes, *x)
		}
	}
	sort.Slice(h.Codes, func(i, j int) bool {
		if h.Codes[i].FirstSeen.Equal(h.Codes[j].FirstSeen) {
			return h.Codes[i].Code < h.Codes[j].Code
		}
		return h.Codes[i].FirstSeen.Before(h.Codes[j].FirstSeen)
	})
	return h
}

// Load reads the three lists from the store, from since onward.
func Load(r *store.Reader, since time.Time) (History, error) {
	counts := map[string][]store.Reading{}
	details := map[string][]store.Detail{}
	for _, l := range Lists {
		c, err := r.Series(l, since)
		if err != nil {
			return History{}, err
		}
		d, err := r.Details(l, since)
		if err != nil {
			return History{}, err
		}
		counts[l], details[l] = c, d
	}
	return Build(counts, details), nil
}
