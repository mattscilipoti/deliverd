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
	if _, err := SeedDev(store, false, now, true); err == nil {
		t.Error("real data is refused")
	}
	if rep, err := SeedDev(store, true, now, false); err != nil || strings.Contains(strings.Join(rep, "\n"), "saved ") {
		t.Errorf("without --write only a report: %v %v", rep, err)
	}
	if names, _ := store.List(); len(names) != 0 {
		t.Errorf("nothing written yet: %v", names)
	}
	if _, err := SeedDev(store, true, now, true); err != nil {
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
	rep, _ := SeedDev(store, true, now, true)
	if !strings.Contains(strings.Join(rep, "\n"), "already saved") {
		t.Errorf("a second run leaves them alone: %v", rep)
	}
}
