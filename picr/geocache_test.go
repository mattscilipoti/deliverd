// Tests for the map cache's forgetting: use is recorded, entries unused for long enough are dropped by how much they
// were used, the home's are kept, the size is capped, drives with a coordinate are never saved, and a place the map
// does not have is not asked about again at once.

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// cacheGeo is a Geo with a clock the test moves, and a cache file in a temporary folder.
func cacheGeo(t *testing.T, now *time.Time) *Geo {
	t.Helper()
	g := NewGeo(t.TempDir())
	g.Now = func() time.Time { return *now }
	g.load()
	return g
}

func TestUseIsRecordedByDayAndCountedInDays(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	g := cacheGeo(t, &now)
	g.touch(useLeg, "a > b")
	g.touch(useLeg, "a > b") // the same day: one day
	now = now.Add(48 * time.Hour)
	g.touch(useLeg, "a > b")
	st := g.Uses["l|a > b"]
	if st.Days != 2 || st.First != int(time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC).Unix()/86400) || st.Last != st.First+2 {
		t.Errorf("use = %+v", st)
	}
}

func TestEntriesAreDroppedByHowMuchTheyWereUsedAndTheHomesAreNot(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	g := cacheGeo(t, &now)
	g.Pins = HomePins(Place{Street: "975 Waterview Dr", City: "Crownsville, MD", Zip: "21032"})
	put := func(key string, days int) { // an entry used on `days` different days, the last one now
		g.Legs[key] = Leg{Miles: 5, Time: 10 * time.Minute}
		g.Uses[useLeg+"|"+key] = useStat{First: g.day(), Last: g.day(), Days: days}
	}
	put("regular > x", 3)
	put("twice > x", 2)
	put("once > x", 1)
	put("crownsville, md 21032 > x", 1) // about the home
	// Move on 15 days: the one-off goes, the others stay.
	now = now.Add(15 * 24 * time.Hour)
	if n := g.prune(); n != 1 || g.Legs["once > x"] != (Leg{}) {
		t.Fatalf("15 days: dropped %d, once-used still there %v", n, g.Legs)
	}
	if _, ok := g.Legs["regular > x"]; !ok || g.Legs["twice > x"] == (Leg{}) || g.Legs["crownsville, md 21032 > x"] == (Leg{}) {
		t.Errorf("the others should stay: %v", g.Legs)
	}
	// 91 days: the twice-used goes too.
	now = now.Add(76 * 24 * time.Hour)
	g.prune()
	if _, ok := g.Legs["twice > x"]; ok {
		t.Errorf("the twice-used drive outlived %d days", GeoOccasionalKeep)
	}
	// A year and a day since last use: the regular one goes; the home's never does.
	now = now.Add(366 * 24 * time.Hour)
	g.prune()
	if _, ok := g.Legs["regular > x"]; ok {
		t.Errorf("a regular drive unused for over a year is kept")
	}
	if _, ok := g.Legs["crownsville, md 21032 > x"]; !ok {
		t.Errorf("the home's entry was dropped")
	}
	for k := range g.Uses {
		if !strings.Contains(k, "crownsville") {
			t.Errorf("a record of something gone: %q", k)
		}
	}
}

func TestNothingOutlivesAYearButTheHomeAndAnUpgradeLosesNothingAtOnce(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	g := cacheGeo(t, &now)
	g.Legs["daily > x"] = Leg{Miles: 1}
	g.Uses["l|daily > x"] = useStat{First: g.day() - 400, Last: g.day(), Days: 300} // used yesterday, but first used over a year ago
	g.Legs["old format > x"] = Leg{Miles: 2}                                        // no use record: from before they were kept
	g.prune()
	if _, ok := g.Legs["daily > x"]; ok {
		t.Errorf("an entry older than %d days since first use is kept", GeoMaxAge)
	}
	if _, ok := g.Legs["old format > x"]; !ok || g.Uses["l|old format > x"].Days < 3 {
		t.Errorf("an entry from before uses were kept is dropped or not taken as regular: %+v", g.Uses["l|old format > x"])
	}
}

func TestOverTheCapTheLeastRecentlyUsedGoFirst(t *testing.T) {
	old := GeoMaxEntries
	GeoMaxEntries = 3
	defer func() { GeoMaxEntries = old }()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	g := cacheGeo(t, &now)
	for i, key := range []string{"a", "b", "c", "d", "e"} {
		g.Legs[key] = Leg{Miles: float64(i)}
		g.Uses["l|"+key] = useStat{First: g.day() - 10, Last: g.day() - 5 + i, Days: 3} // a is the oldest
	}
	g.prune()
	if len(g.Legs) != 3 || g.Legs["a"] != (Leg{}) || g.Legs["b"] != (Leg{}) {
		t.Errorf("kept %v", g.Legs)
	}
	if _, ok := g.Legs["e"]; !ok {
		t.Errorf("the newest was dropped: %v", g.Legs)
	}
}

func TestUseIsSavedAndPruningHappensWhenTheFileIsRead(t *testing.T) {
	var calls atomic.Int32
	srv := fakeOSM(t, &calls)
	defer srv.Close()
	dir := t.TempDir()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	g := testGeo(srv, dir)
	g.Now = func() time.Time { return now }
	if _, err := g.Drive(context.Background(), Place{City: "Glen Burnie, MD", Zip: "21061"}, Place{City: "Baltimore, MD"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, geoFile))
	var disk struct {
		Uses map[string]useStat `json:"uses"`
		Legs map[string]Leg     `json:"legs"`
	}
	if err := json.Unmarshal(data, &disk); err != nil || len(disk.Uses) == 0 || len(disk.Legs) != 1 {
		t.Fatalf("file: %s (%v)", data, err)
	}
	// Three weeks later a fresh run reads it, and the one-off drive and its points are gone.
	later := testGeo(srv, dir)
	later.Now = func() time.Time { return now.Add(21 * 24 * time.Hour) }
	later.load()
	if len(later.Legs) != 0 || len(later.Points) != 0 {
		t.Errorf("entries used once, 21 days ago, are kept: %d legs, %d points", len(later.Legs), len(later.Points))
	}
	// With the home pinned, the drive that mentions it is kept.
	pinned := testGeo(srv, dir)
	pinned.Pins = HomePins(Place{City: "Glen Burnie, MD", Zip: "21061"})
	pinned.Now = func() time.Time { return now.Add(21 * 24 * time.Hour) }
	pinned.load()
	if len(pinned.Legs) != 1 {
		t.Errorf("the home's drive was dropped: %d legs", len(pinned.Legs))
	}
}

func TestADriveWithACoordinateIsNeverSavedAndIsReusedInTheSession(t *testing.T) {
	var calls atomic.Int32
	srv := fakeOSM(t, &calls)
	defer srv.Close()
	dir := t.TempDir()
	g := testGeo(srv, dir)
	here := Place{Coord: true, Lat: 39.16, Lon: -76.62}
	leg, err := g.Drive(context.Background(), here, Place{City: "Baltimore, MD"})
	if err != nil || leg.Miles == 0 {
		t.Fatalf("drive: %+v %v", leg, err)
	}
	n := calls.Load()
	if _, err := g.Drive(context.Background(), here, Place{City: "Baltimore, MD"}); err != nil || calls.Load() != n {
		t.Errorf("the same drive in the same session asked the map again: %d -> %d", n, calls.Load())
	}
	data, _ := os.ReadFile(filepath.Join(dir, geoFile))
	if strings.Contains(string(data), "39.16000") {
		t.Errorf("a drive from a coordinate was saved: %s", data)
	}
	if len(g.memLegs) != 1 {
		t.Errorf("memory legs: %v", g.memLegs)
	}
}

func TestAPlaceTheMapDoesNotHaveIsNotAskedAboutAgainAtOnce(t *testing.T) {
	var calls atomic.Int32
	srv := fakeOSM(t, &calls)
	defer srv.Close()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	g := testGeo(srv, t.TempDir())
	g.Now = func() time.Time { return now }
	_, err := g.locate(context.Background(), "city", "Nowhereville, ZZ")
	if err == nil {
		t.Fatal("found")
	}
	n := calls.Load()
	if _, err2 := g.locate(context.Background(), "city", "Nowhereville, ZZ"); err2 == nil || err2.Error() != err.Error() || calls.Load() != n {
		t.Errorf("asked again at once: %d -> %d (%v)", n, calls.Load(), err2)
	}
	now = now.Add(GeoMissFor + time.Second)
	g.locate(context.Background(), "city", "Nowhereville, ZZ")
	if calls.Load() == n {
		t.Errorf("never asked again")
	}
}
