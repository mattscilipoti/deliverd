package main

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The memo's key hashes routes as JSON plus Set and Here, the fields JSON leaves out. A new field JSON leaves out would
// not be in the key, and a screen could show alerts from before it changed: this says so.
func TestTheViewKeyCoversEveryRouteField(t *testing.T) {
	handled := map[string]bool{"Set": true, "Here": true}
	rt := reflect.TypeOf(Route{})
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		tag := strings.Split(f.Tag.Get("json"), ",")[0]
		if !f.IsExported() || tag == "-" {
			if !handled[f.Name] {
				t.Errorf("Route.%s is not saved as JSON: add it to routesHash (framememo.go)", f.Name)
			}
		}
	}
}

func memoModel(t *testing.T) model {
	t.Helper()
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{
		{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "CVS"},
		{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "CVS"}, // a duplicate of the first
		{Pay: 12, Miles: 30, Duration: 2 * time.Hour, Deliveries: 1, Vendor: "Omaha Steaks"},
	}
	m.enterCommandMode()
	return m
}

func TestAScreenReusesTheRankingAndAlertsUntilARouteChanges(t *testing.T) {
	m := memoModel(t)
	m.View()
	first := m.vview.memo
	if first == nil || first.warnings == nil || first.ranked == nil {
		t.Fatal("drawing a screen keeps its ranking and alerts")
	}
	m.View()
	if m.vview.memo != first {
		t.Error("a screen with nothing changed works them out again")
	}
	for name, change := range map[string]func(*model){
		"a note (not in the cheap fingerprint)": func(m *model) { m.routes[2].Notes = "call ahead" },
		"the set (not saved)":                   func(m *model) { m.routes[0].Set = "other" },
		"the legs from Here (not saved)":        func(m *model) { m.routes[1].Here.ToMiles = 3 },
		"the pay":                               func(m *model) { m.routes[2].Pay = 90 },
		"the sort":                              func(m *model) { m.sort = SortPay },
		"the filter":                            func(m *model) { m.filter.Vendor = "CVS" },
		"the settings":                          func(m *model) { m.settings.HomeCity = "Annapolis, MD" },
	} {
		before := m.vview.memo
		change(&m)
		m.View()
		if m.vview.memo == before {
			t.Errorf("changing %s kept the old ranking and alerts", name)
		}
	}
}

func TestTheMemoIsRenewedEachMinuteForTheClock(t *testing.T) {
	now := time.Date(2026, 11, 26, 9, 0, 10, 0, time.Local)
	old := filterNow
	filterNow = func() time.Time { return now }
	defer func() { filterNow = old }()
	m := memoModel(t)
	m.View()
	first := m.vview.memo
	now = now.Add(30 * time.Second)
	m.View()
	if m.vview.memo != first {
		t.Error("within the minute the memo is kept")
	}
	now = now.Add(time.Minute)
	m.View()
	if m.vview.memo == first {
		t.Error("a new minute renews it: the posted filter and the Posted column read the clock")
	}
}

// What the memo serves is what working it out fresh gives, screen after screen, through changes.
func TestTheScreenFromTheMemoIsTheScreenWorkedOutFresh(t *testing.T) {
	m := memoModel(t)
	fresh := func(m model) string { m.vview = nil; return m.View() }
	steps := []func(*model){
		func(m *model) {},
		func(m *model) { m.sel = 1 },
		func(m *model) { m.routes[1].Deliveries = 9 },
		func(m *model) {
			m.routes = append(m.routes, Route{Pay: 70, Miles: 5, Duration: time.Hour, Deliveries: 1, Vendor: "CVS"})
		},
		func(m *model) { m.sort = SortNet },
		func(m *model) { m.routes[0].ClosedAt = time.Now() },
	}
	for i, step := range steps {
		step(&m)
		m.View() // fill or reuse the memo
		if got, want := m.View(), fresh(m); got != want {
			t.Fatalf("step %d: the screen from the memo differs from a fresh one", i)
		}
	}
}

func TestARouteWithANaNStillChangesTheKey(t *testing.T) {
	a := []Route{{Pay: math.NaN(), Miles: 1}}
	b := []Route{{Pay: math.NaN(), Miles: 2}}
	if routesKey(a) == routesKey(b) {
		t.Error("routes JSON cannot encode still differ: otherwise an edit would look saved")
	}
}
