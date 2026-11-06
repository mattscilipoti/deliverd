package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTheHistoryIsBuiltFromTheSavedSetsOnceAndWritten(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	r := func(c, v, from, to string, at time.Time) Route {
		return Route{Pay: 10, Miles: 5, Duration: time.Hour, Deliveries: 1, Carrier: c, Vendor: v, Origin: from, Destination: to, PostedAt: at}
	}
	if err := s.Save("old", []Route{r("Roadie", "Walmart", "Bowie, MD", "Largo, MD", posted), r("Roadie", "walmart", "Laurel, MD", "Bowie, MD", posted.Add(time.Hour)), r("DoorDash", "CVS", "", "", posted.Add(2*time.Hour))}); err != nil {
		t.Fatal(err)
	}
	h := s.LoadHistory()
	if got := strings.Join(ranked(h.Vendors), "|"); got != "walmart|CVS" { // the spelling last typed wins
		t.Errorf("vendors = %q", got)
	}
	if got := strings.Join(ranked(h.Places), "|"); got != "Bowie, MD|Laurel, MD|Largo, MD" {
		t.Errorf("places = %q", got)
	}
	if h.LastCarrier != "DoorDash" || strings.Join(ranked(h.Carriers), "|") != "Roadie|DoorDash" {
		t.Errorf("carriers %q, last %q", ranked(h.Carriers), h.LastCarrier)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, historyFile)); err != nil {
		t.Fatalf("it was written: %v", err)
	}
	// Once written it stands on its own: the sets can go.
	os.Remove(filepath.Join(s.Dir, "old.json"))
	if got := strings.Join(ranked(s.LoadHistory().Vendors), "|"); got != "walmart|CVS" {
		t.Errorf("after the set is deleted: %q", got)
	}
	m := newModel(s)
	m.setFocus(fVendor)
	m = typeInto(m, "wal")
	if m.inputs[fVendor].CurrentSuggestion() != "walmart" || m.inputs[fCarrier].Value() != "DoorDash" {
		t.Errorf("suggestion %q, carrier %q", m.inputs[fVendor].CurrentSuggestion(), m.inputs[fCarrier].Value())
	}
	// Delete the file and it is built again from whatever sets there are.
	os.Remove(filepath.Join(s.Dir, historyFile))
	if n := len(s.LoadHistory().Vendors); n != 0 {
		t.Errorf("no sets, nothing to build from: %d", n)
	}
}

func TestEnteringARouteIsRecordedAndAnEditCountsOnlyWhatChanged(t *testing.T) {
	dir := t.TempDir()
	m := newModel(Store{Dir: dir})
	m.now = func() time.Time { return posted }
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Carrier: "Roadie", Vendor: "CVS", Origin: "Bowie", Destination: "Largo"})
	m.submit()
	h := (Store{Dir: dir}).LoadHistory()
	if h.Vendors["cvs"].Count != 1 || h.Carriers["roadie"].Count != 1 || h.Places["bowie, md"].Count != 1 || h.Places["largo, md"].Count != 1 || h.LastCarrier != "Roadie" {
		t.Fatalf("recorded: %+v", h)
	}
	// Editing the pay does not make CVS busier; a new vendor counts.
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fPay].SetValue("41")
	m.submit()
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fVendor].SetValue("Walmart")
	m.submit()
	h = (Store{Dir: dir}).LoadHistory()
	if h.Vendors["cvs"].Count != 1 || h.Vendors["walmart"].Count != 1 || h.Places["bowie, md"].Count != 1 {
		t.Errorf("an edit counts what changed: %+v", h.Vendors)
	}
	// The ranking in the field follows: used twice beats once.
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "Walmart"})
	m.submit()
	if got := m.savedVendors; len(got) < 2 || got[0] != "Walmart" {
		t.Errorf("most used first: %v", got)
	}
}

func TestTheHistoryKeepsTheMostRecentNamesWhenItGrowsTooLong(t *testing.T) {
	old := maxHistory
	maxHistory = 3
	defer func() { maxHistory = old }()
	h := emptyHistory()
	for i, v := range []string{"a", "b", "c", "d", "e"} {
		h.Record(Route{Vendor: v}, nil, posted.Add(time.Duration(i)*time.Hour))
	}
	if got := strings.Join(ranked(h.Vendors), "|"); got != "e|d|c" {
		t.Errorf("kept = %q", got)
	}
}

func TestAVendorsLastOriginIsRememberedAndBuiltFromTheSets(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	r := func(v, from string, at time.Time) Route {
		return Route{Pay: 10, Miles: 5, Duration: time.Hour, Deliveries: 1, Vendor: v, Origin: from, PostedAt: at}
	}
	// Stored out of order: the latest posted wins, not the last in the file.
	if err := s.Save("old", []Route{r("CVS", "Largo, MD", posted.Add(time.Hour)), r("cvs", "Bowie, MD", posted), r("Walmart", "", posted), r("", "Laurel, MD", posted)}); err != nil {
		t.Fatal(err)
	}
	h := s.LoadHistory()
	if h.OriginFor("CVS") != "Largo, MD" || h.OriginFor(" cvs ") != "Largo, MD" || h.OriginFor("Walmart") != "" || h.OriginFor("") != "" {
		t.Errorf("origins: %+v", h.VendorOrigins)
	}
	h.Record(r("CVS", "Odenton, MD", posted.Add(2*time.Hour)), nil, posted.Add(2*time.Hour))
	if h.OriginFor("CVS") != "Odenton, MD" {
		t.Errorf("a newer route moves it: %q", h.OriginFor("CVS"))
	}
	// An edit that changes nothing about the vendor or origin does not touch it; one that changes the origin does.
	old := r("CVS", "Odenton, MD", posted)
	h.Record(Route{Vendor: "CVS", Origin: "Odenton, MD", Pay: 99}, &old, posted.Add(5*time.Hour))
	n := h.VendorOrigins["cvs"].Count
	h.Record(Route{Vendor: "CVS", Origin: "Crofton, MD"}, &old, posted.Add(6*time.Hour))
	if h.VendorOrigins["cvs"].Count != n+1 || h.OriginFor("CVS") != "Crofton, MD" {
		t.Errorf("edit: %+v", h.VendorOrigins["cvs"])
	}
	// A history file from before this existed learns the origins from the sets once.
	os.Remove(filepath.Join(s.Dir, historyFile))
	os.WriteFile(filepath.Join(s.Dir, historyFile), []byte(`{"carriers":{},"vendors":{},"places":{}}`), 0o644)
	if got := s.LoadHistory().OriginFor("CVS"); got != "Largo, MD" {
		t.Errorf("an older file: %q", got)
	}
}

func TestLeavingTheVendorFieldStartsOriginWithWhereThatVendorWasLastPickedUp(t *testing.T) {
	dir := t.TempDir()
	m := newModel(Store{Dir: dir})
	m.now = func() time.Time { return posted }
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "CVS", Origin: "Largo"})
	m.submit()
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "Walmart", Origin: "Bowie"})
	m.submit() // the next form starts with Walmart and Bowie, carried over
	m.setFocus(fVendor)
	m = typeInto(m, "cvs") // replaces the carried-over Walmart
	m = press(m, tea.KeyTab)
	m = press(m, tea.KeyTab) // past the suggestion, out of the field
	if got := m.inputs[fOrigin].Value(); got != "Largo, MD" || !m.prefilled[fOrigin] {
		t.Fatalf("origin = %q (prefilled %v): CVS was last picked up in Largo", got, m.prefilled[fOrigin])
	}
	m.setFocus(fOrigin)
	m = typeInto(m, "Reston") // a starting value: typing replaces it
	if m.inputs[fOrigin].Value() != "Reston" {
		t.Errorf("typing replaces it: %q", m.inputs[fOrigin].Value())
	}
	// An origin you typed is kept when you then change the vendor.
	m.setFocus(fVendor)
	m = typeInto(m, "Walmart")
	m.setFocus(fPay)
	if m.inputs[fOrigin].Value() != "Reston, MD" {
		t.Errorf("a typed origin stays: %q", m.inputs[fOrigin].Value())
	}
	// An unknown vendor leaves it alone, and so does editing a route.
	m.setFocus(fVendor)
	m = typeInto(m, "Brand New Shop")
	m.setFocus(fPay)
	if m.inputs[fOrigin].Value() != "Reston, MD" {
		t.Errorf("a vendor with no history changes nothing: %q", m.inputs[fOrigin].Value())
	}
	m.editing = 0
	m.inputs[fOrigin].SetValue("")
	m.setFocus(fVendor)
	m.inputs[fVendor].SetValue("CVS")
	m.setFocus(fPay)
	if m.inputs[fOrigin].Value() != "" {
		t.Errorf("an edit is not given a default origin: %q", m.inputs[fOrigin].Value())
	}
}
