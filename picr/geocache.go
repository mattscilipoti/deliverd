// What the map cache remembers about use, so it can forget. Every cached point, drive and shop in .geo.json has a
// record of when it was first and last used and on how many different days, and the cache drops what has not been
// used for long enough: a place you use every week stays a year, one you used on two days three months, one you used
// once (a one-off pickup) two weeks. The home's own entries are never dropped, nothing lives past a year (so the
// map's updates are picked up), and past GeoMaxEntries the least recently used go first. A drive with a coordinate
// at either end (Here from the phone) is never saved: it lives in memory for the session. A place the map could not
// find is remembered for GeoMissFor, in memory only, so a bad place is not asked about again and again.

package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// The cache's keeping rules. They are variables so tests can change them.
var (
	GeoRegularKeep    = 365 // days since last use for an entry used on 3 or more different days
	GeoOccasionalKeep = 90  // ... used on 2 different days
	GeoOneOffKeep     = 14  // ... used on just one
	GeoMaxAge         = 365 // days since first use, whatever the use (not for the home's entries)
	GeoMaxEntries     = 20000
	GeoMissFor        = 10 * time.Minute
)

// useStat is how an entry has been used, in days since 1970 (a day is enough: the rules count days).
type useStat struct {
	First int `json:"f"`
	Last  int `json:"l"`
	Days  int `json:"d"` // different days it was used on
}

// The kinds of entry, the first part of a key in Uses.
const (
	usePoint = "p"
	useLeg   = "l"
	useVenue = "v"
)

func (g *Geo) day() int { return int(g.now().Unix() / 86400) }

// touch records a use of an entry, in memory; it is written with the next save.
func (g *Geo) touch(kind, key string) {
	if g.Uses == nil {
		g.Uses = map[string]useStat{}
	}
	k := kind + "|" + key
	today := g.day()
	st, ok := g.Uses[k]
	if !ok {
		st = useStat{First: today}
	}
	if !ok || st.Last != today {
		st.Days++
		st.Last = today
	}
	g.Uses[k] = st
}

// pinned is true for an entry about the home, which is never dropped.
func (g *Geo) pinned(key string) bool {
	key = strings.ToLower(key)
	for _, p := range g.Pins {
		if p != "" && strings.Contains(key, p) {
			return true
		}
	}
	return false
}

// HomePins are the texts that mark a cache key as about the home: its address, city and ZIP, lower case.
func HomePins(home Place) []string {
	var pins []string
	for _, s := range []string{home.Street, home.City, home.Zip} {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
			pins = append(pins, s)
		}
	}
	return pins
}

// keep is how many days since its last use an entry with this use is kept.
func keepDays(st useStat) int {
	switch {
	case st.Days >= 3:
		return GeoRegularKeep
	case st.Days == 2:
		return GeoOccasionalKeep
	}
	return GeoOneOffKeep
}

// prune drops what has not been used long enough and, over GeoMaxEntries, the least recently used; entries from before
// uses were kept are taken as regular, from now, so an upgrade loses nothing at once. It returns how many it dropped.
func (g *Geo) prune() int {
	today := g.day()
	if g.Uses == nil {
		g.Uses = map[string]useStat{}
	}
	type entry struct {
		kind, key string
		st        useStat
	}
	var all []entry
	for kind, keys := range map[string][]string{usePoint: pointKeys(g.Points), useLeg: legKeys(g.Legs), useVenue: venueKeys(g.Venues)} {
		for _, key := range keys {
			k := kind + "|" + key
			st, ok := g.Uses[k]
			if !ok {
				st = useStat{First: today, Last: today, Days: 3}
				g.Uses[k] = st
			}
			all = append(all, entry{kind, key, st})
		}
	}
	drop := func(e entry) {
		switch e.kind {
		case usePoint:
			delete(g.Points, e.key)
		case useLeg:
			delete(g.Legs, e.key)
		case useVenue:
			delete(g.Venues, e.key)
		}
		delete(g.Uses, e.kind+"|"+e.key)
	}
	dropped := 0
	var kept []entry
	for _, e := range all {
		if !g.pinned(e.key) && (today-e.st.Last > keepDays(e.st) || today-e.st.First > GeoMaxAge) {
			drop(e)
			dropped++
			continue
		}
		kept = append(kept, e)
	}
	if over := len(kept) - GeoMaxEntries; over > 0 {
		sort.SliceStable(kept, func(i, j int) bool { return kept[i].st.Last < kept[j].st.Last })
		for _, e := range kept {
			if over == 0 {
				break
			}
			if !g.pinned(e.key) {
				drop(e)
				dropped++
				over--
			}
		}
	}
	for k := range g.Uses { // a record of something that is gone
		kind, key, _ := strings.Cut(k, "|")
		var there bool
		switch kind {
		case usePoint:
			_, there = g.Points[key]
		case useLeg:
			_, there = g.Legs[key]
		case useVenue:
			_, there = g.Venues[key]
		}
		if !there {
			delete(g.Uses, k)
		}
	}
	return dropped
}

func pointKeys(m map[string]Point) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
func legKeys(m map[string]Leg) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
func venueKeys(m map[string]Venue) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// miss is a place the map could not find, remembered in memory for GeoMissFor.
type miss struct {
	until time.Time
	err   error
}

func (g *Geo) knownMiss(key string) error {
	if m, ok := g.misses[key]; ok && g.now().Before(m.until) {
		return m.err
	}
	return nil
}

func (g *Geo) rememberMiss(key string, err error) {
	if g.misses == nil {
		g.misses = map[string]miss{}
	}
	g.misses[key] = miss{until: g.now().Add(GeoMissFor), err: err}
}

// errNotFound makes the error for a place the map does not have.
func errNotFound(text string) error { return fmt.Errorf("couldn't find %q on the map", text) }

// legsFor is the table a drive between from and to is kept in, and whether it is saved: a drive with a coordinate at
// an end (the phone's fix) is kept in memory only.
func (g *Geo) legsFor(from, to Place) (legs map[string]Leg, saved bool) {
	if from.Coord || to.Coord {
		if g.memLegs == nil {
			g.memLegs = map[string]Leg{}
		}
		return g.memLegs, false
	}
	return g.Legs, true
}
