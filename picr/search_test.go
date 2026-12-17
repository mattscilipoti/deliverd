package main

import (
	"testing"
	"time"
)

func TestSearchFindsPartialVendorsNumbersAndPlaces(t *testing.T) {
	a := Route{Vendor: "Walmart", Origin: "Austin, TX", Destination: "Round Rock, TX", Pay: 45, Miles: 12.5, Deliveries: 3}
	b := Route{Vendor: "CVS", Origin: "Dallas, TX", Destination: "Austin, TX", Pay: 120, Miles: 30, Deliveries: 1, Notes: "side door"}
	for _, c := range []struct {
		q    string
		a, b bool
	}{
		{"", true, true},
		{"walm", true, false},
		{"WALM cvs", false, false},
		{"45", true, false},
		{"$120", false, true},
		{"12.5", true, false},
		{"austin", true, true},
		{"from:austin", true, false},
		{"to:austin", false, true},
		{`to:"round rock"`, true, false},
		{"from:austin 45", true, false},
		{"vendor:cvs", false, true},
		{"side", false, true},
		{"nomatch", false, false},
	} {
		f := Filter{Search: c.q}
		if got := f.Match(a); got != c.a {
			t.Errorf("%q on Walmart = %v, want %v", c.q, got, c.a)
		}
		if got := f.Match(b); got != c.b {
			t.Errorf("%q on CVS = %v, want %v", c.q, got, c.b)
		}
	}
	if (Filter{Search: "  "}).Active() || !(Filter{Search: "x"}).Active() {
		t.Error("Active should follow the search text")
	}
}

func TestFilteredByLineNamesEachFilterAndEveryKey(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{{Vendor: "Walmart", Pay: 10, Miles: 1}, {Vendor: "CVS", Pay: 10, Miles: 1}}
	if m.filteredByLine(2) != "" {
		t.Error("no filter, no line")
	}
	m.filter = Filter{Search: "walm", PostedWithin: 90 * time.Minute}
	got := m.filteredByLine(1)
	want := `Filtered by (search "walm", filter "1h:30m"): showing 1 of 2 routes. Keys: / f D alt-v`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
