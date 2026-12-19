package main

import (
	"strings"
	"testing"
	"time"
)

func TestTheDemoSetsShowOffTheAlertsAndTheEdgeCases(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	sets := DevSeedSets(now)
	s := DefaultSettings()
	kinds := map[AlertKind]bool{}
	for name, routes := range sets {
		if _, err := ValidateSetPath(name); err != nil || len(routes) == 0 {
			t.Errorf("%s: a valid name and some routes: %v", name, err)
		}
		order := make([]int, len(routes))
		for i := range order {
			order[i] = i
		}
		for _, w := range Warnings(routes, order, s) {
			kinds[w.Kind] = true
		}
	}
	for _, k := range []AlertKind{AlertNoFit, AlertHeavy, AlertFit} {
		if !kinds[k] {
			t.Errorf("the demo data raises alert kind %v", k)
		}
	}
	if len(sets["demo-week"]) < 20 || len(sets["demo-older"]) < 20 {
		t.Error("enough offers that a vendor has several")
	}
	if n := WithWeight(sets["demo-week"]); n == 0 || n == len(sets["demo-week"]) {
		t.Errorf("some offers have a weight and some do not: %d of %d", n, len(sets["demo-week"]))
	}
}

func TestSeedingOnlyWritesDevelopmentDataAndNeverOverwrites(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	now := time.Now()
	if _, err := SeedDev(store, false, now, true, false); err == nil {
		t.Error("real data is refused")
	}
	if rep, err := SeedDev(store, true, now, false, false); err != nil || strings.Contains(strings.Join(rep, "\n"), "saved ") {
		t.Errorf("without --write only a report: %v %v", rep, err)
	}
	if names, _ := store.List(); len(names) != 0 {
		t.Errorf("nothing written yet: %v", names)
	}
	if _, err := SeedDev(store, true, now, true, false); err != nil {
		t.Fatal(err)
	}
	names, _ := store.List()
	if len(names) != len(DevSeedNames) {
		t.Errorf("the demo sets are saved: %v", names)
	}
	vs, _ := store.LoadVehicles()
	if len(vs) != 2 {
		t.Errorf("two vehicles: %+v", vs)
	}
	rep, _ := SeedDev(store, true, now, true, false)
	if !strings.Contains(strings.Join(rep, "\n"), "already saved") {
		t.Errorf("a second run leaves them alone: %v", rep)
	}
}

func TestForceReplacesTheDemoSetsAndTheVehiclesEachOnItsOwn(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	now := time.Now()
	SeedDev(store, true, now, true, false)
	store.Save("mine", []Route{{Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 1}})
	store.Save("demo-week", []Route{{Pay: 99, Miles: 1, Duration: time.Hour, Deliveries: 1}}) // a changed demo set
	rep, _ := SeedDev(store, true, now, true, false)
	if got := strings.Join(rep, "\n"); strings.Contains(got, "replaced") {
		t.Errorf("without --force nothing is replaced: %s", got)
	}
	if rs, _ := store.Load("demo-week"); len(rs) != 1 {
		t.Error("demo-week is left alone without --force")
	}
	rep, _ = SeedDev(store, true, now, false, true)
	if got := strings.Join(rep, "\n"); !strings.Contains(got, "demo-week: would replace") || !strings.Contains(got, DevSeedVehiclesName+": would replace") {
		t.Errorf("--force without --write only reports: %s", got)
	}
	rep, _ = SeedDev(store, true, now, true, true)
	if got := strings.Join(rep, "\n"); !strings.Contains(got, "demo-week: replaced") || !strings.Contains(got, DevSeedVehiclesName+": replaced") {
		t.Errorf("--force replaces: %s", got)
	}
	if rs, _ := store.Load("demo-week"); len(rs) < 5 {
		t.Errorf("demo-week is the demo set again: %d routes", len(rs))
	}
	if rs, _ := store.Load("mine"); len(rs) != 1 {
		t.Error("another set is never touched")
	}
}

func TestEveryDemoSetLoadsBackAfterBeingSaved(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	for name, routes := range DevSeedSets(time.Now()) {
		if err := store.Save(name, routes); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Load(name); err != nil { // a set Load refuses shows an empty table and one alert
			t.Errorf("%s: %v", name, err)
		}
	}
}
