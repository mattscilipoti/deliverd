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

// newVendorModel is a form after saving a CVS route from Largo and then a Walmart route from Bowie, so the
// next form starts with Walmart and Bowie carried over.
func newVendorModel(t *testing.T) model {
	t.Helper()
	m := newModel(Store{Dir: t.TempDir()})
	m.now = func() time.Time { return posted }
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "CVS", Origin: "Largo"})
	m.submit()
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "Walmart", Origin: "Bowie"})
	m.submit()
	return m
}

func TestSameVendorSuggestsThePreviousOriginButDoesNotFillItIn(t *testing.T) {
	m := newVendorModel(t) // the form after a Walmart route from Bowie
	m.setFocus(fVendor)
	m = press(m, tea.KeyTab)
	m.setFocus(fOrigin)
	if m.inputs[fOrigin].Value() != "" || m.originSuggest != "Bowie, MD" || m.inputs[fOrigin].Position() != 0 {
		t.Fatalf("origin %q suggest %q cursor %d: want it empty with the gray suggestion", m.inputs[fOrigin].Value(), m.originSuggest, m.inputs[fOrigin].Position())
	}
	if !strings.Contains(plainText(m.formView()), "Bowie, MD") {
		t.Errorf("the suggestion is drawn in the empty field")
	}
	// Moving on without Tab saves nothing.
	m2 := m
	m2.setFocus(fDestination)
	if m2.inputs[fOrigin].Value() != "" {
		t.Errorf("an unaccepted suggestion is not saved: %q", m2.inputs[fOrigin].Value())
	}
	// Tab takes it, and the next Tab moves on without swapping in another city.
	m = press(m, tea.KeyTab)
	if m.inputs[fOrigin].Value() != "Bowie, MD" || m.originSuggest != "" {
		t.Fatalf("tab takes the suggestion: %q", m.inputs[fOrigin].Value())
	}
	m = press(m, tea.KeyTab)
	if got := m.inputs[fOrigin].Value(); got != "Bowie, MD" || m.focus == fOrigin {
		t.Errorf("the next Tab moves on and leaves it: %q, focus %d", got, m.focus)
	}
}

func TestChangedVendorSuggestsWhereThatVendorWasLastPickedUp(t *testing.T) {
	m := newVendorModel(t)
	m.setFocus(fVendor)
	m = typeInto(m, "cvs")
	m = press(m, tea.KeyTab) // takes the vendor suggestion
	m = press(m, tea.KeyTab) // on
	m.setFocus(fOrigin)
	if m.inputs[fOrigin].Value() != "" || m.originSuggest != "Largo, MD" {
		t.Fatalf("origin %q suggest %q: want empty with CVS's Largo", m.inputs[fOrigin].Value(), m.originSuggest)
	}
}

func TestASuggestionLeftFromEarlierTypingIsNotTakenInPlaceOfTheOrigin(t *testing.T) {
	m := newVendorModel(t)
	m.setFocus(fOrigin)
	m = typeInto(m, "La") // the field remembers a place suggestion, "Largo, MD"
	m.clearForm()         // as after adding a route
	m.setFocus(fOrigin)
	m = press(m, tea.KeyTab)
	if got := m.inputs[fOrigin].Value(); got != "Bowie, MD" {
		t.Errorf("Tab takes the origin suggested for this route, not an old match: %q", got)
	}
}

func TestTypingInAnEmptyOriginClearsTheGhostAndStartsSuggestingFromThatCharacter(t *testing.T) {
	m := newVendorModel(t)
	m.setFocus(fOrigin)
	m = typeInto(m, "L")
	if got := m.inputs[fOrigin].Value(); got != "L" || m.inputs[fOrigin].CurrentSuggestion() == "" {
		t.Errorf("typed %q, suggestion %q", got, m.inputs[fOrigin].CurrentSuggestion())
	}
	m = press(m, tea.KeyTab)
	if m.inputs[fOrigin].Value() != "Largo, MD" {
		t.Errorf("Tab takes the place suggestion: %q", m.inputs[fOrigin].Value())
	}
}

func TestARouteSavedWithoutAnOriginKeepsTheLastOneSuggested(t *testing.T) {
	m := newVendorModel(t)
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "Walmart"})
	m.submit() // no origin this time
	if m.originSuggest != "Bowie, MD" {
		t.Errorf("suggest = %q: the last origin is still the one before", m.originSuggest)
	}
}

func TestATypedOriginSurvivesLeavingVendorAndEditsGetNoDefault(t *testing.T) {
	m := newVendorModel(t)
	m.setFocus(fOrigin)
	m = typeInto(m, "Reston")
	m.setFocus(fVendor)
	m = typeInto(m, "cvs")
	m.setFocus(fPay)
	if m.inputs[fOrigin].Value() != "Reston, MD" {
		t.Errorf("a typed origin stays: %q", m.inputs[fOrigin].Value())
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
