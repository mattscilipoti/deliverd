package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestVendorsAreRankedByUseAndMergeCase(t *testing.T) {
	got := rankVendors([]string{"CVS", "Walmart", "walmart", "Walmart", " ", "Omaha Steaks", "cvs", ""})
	if strings.Join(got, "|") != "Walmart|CVS|Omaha Steaks" {
		t.Errorf("ranked = %v", got)
	}
}

func TestVendorsAreReadFromEverySavedSetIncludingFolders(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	r := func(v string) Route { return Route{Pay: 10, Miles: 5, Duration: time.Hour, Deliveries: 1, Vendor: v} }
	for name, routes := range map[string][]Route{
		"one": {r("Walmart"), r("CVS")}, "month/two": {r("Walmart")}, "three": {r("")},
	} {
		if err := s.Save(name, routes); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(s.Vendors(), "|"); got != "Walmart|CVS" {
		t.Errorf("vendors = %q", got)
	}
	if len((Store{}).Vendors()) != 0 {
		t.Error("no directory, no vendors")
	}
}

func TestTheVendorFieldSuggestsAndTabTakesIt(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := s.Save("old", []Route{{Pay: 10, Miles: 5, Duration: time.Hour, Deliveries: 1, Vendor: "Omaha Steaks"}}); err != nil {
		t.Fatal(err)
	}
	m := newModel(s)
	m.setFocus(fVendor)
	m = typeInto(m, "oma")
	if got := m.inputs[fVendor].CurrentSuggestion(); got != "Omaha Steaks" {
		t.Fatalf("suggestion = %q", got)
	}
	m = press(m, tea.KeyTab)
	if m.inputs[fVendor].Value() != "Omaha Steaks" || m.focus != fVendor {
		t.Errorf("the first Tab takes the suggestion: %q, focus %d", m.inputs[fVendor].Value(), m.focus)
	}
	m = press(m, tea.KeyTab)
	if m.focus != fPay {
		t.Errorf("the next Tab moves on, to Pay (the flags sit between Carrier and Vendor): focus %d", m.focus)
	}
}

func TestAVendorTypedOnceIsSuggestedBeforeAnythingIsSaved(t *testing.T) {
	m := newModel(Store{})
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "Walmart"})
	m.submit()
	m.inputs[fVendor].SetValue("wal")
	if got := m.inputs[fVendor].CurrentSuggestion(); got != "Walmart" {
		t.Errorf("suggestion = %q", got)
	}
}

func TestOriginAndDestinationSuggestPlacesUsedAsEither(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	r := func(from, to string) Route {
		return Route{Pay: 10, Miles: 5, Duration: time.Hour, Deliveries: 1, Origin: from, Destination: to}
	}
	if err := s.Save("old", []Route{r("Bowie, MD", "Largo, MD"), r("Laurel, MD", "Bowie, MD")}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(s.Places(), "|"); got != "Bowie, MD|Largo, MD|Laurel, MD" {
		t.Fatalf("places = %q", got)
	}
	m := newModel(s)
	for _, f := range []int{fOrigin, fDestination} {
		m.setFocus(f)
		m.inputs[f].SetValue("")
		m = typeInto(m, "lar")
		if got := m.inputs[f].CurrentSuggestion(); got != "Largo, MD" {
			t.Errorf("%s suggests %q: a place used as a destination is offered as an origin and the other way round", fieldLabels[f], got)
		}
	}
	m = press(m, tea.KeyTab)
	if m.inputs[fDestination].Value() != "Largo, MD" || m.focus != fDestination {
		t.Errorf("Tab takes the place: %q, focus %d", m.inputs[fDestination].Value(), m.focus)
	}
}

func TestFitSuggestsEasyTightAndNoAndTheDefaultIsReplacedByTyping(t *testing.T) {
	m := newModel(Store{})
	m.setFocus(fFit)
	m = typeInto(m, "t") // replaces the starting "easy"
	if m.inputs[fFit].Value() != "t" || m.inputs[fFit].CurrentSuggestion() != "tight" {
		t.Fatalf("value %q, suggestion %q", m.inputs[fFit].Value(), m.inputs[fFit].CurrentSuggestion())
	}
	m = press(m, tea.KeyTab)
	if m.inputs[fFit].Value() != "tight" {
		t.Errorf("Tab takes it: %q", m.inputs[fFit].Value())
	}
	m.inputs[fFit].SetValue("")
	m = typeInto(m, "n")
	if m.inputs[fFit].CurrentSuggestion() != "no" {
		t.Errorf("n suggests %q", m.inputs[fFit].CurrentSuggestion())
	}
}

func TestCarrierSuggestsFromSavedSetsAndStartsWithTheLatestUsed(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	r := func(c string, at time.Time) Route {
		return Route{Pay: 10, Miles: 5, Duration: time.Hour, Deliveries: 1, Carrier: c, PostedAt: at}
	}
	if err := s.Save("old", []Route{r("Roadie", posted), r("Roadie", posted), r("DoorDash", posted.Add(time.Hour)), r("", posted.Add(2*time.Hour))}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(s.Carriers(), "|"); got != "Roadie|DoorDash" {
		t.Fatalf("carriers = %q", got)
	}
	m := newModel(s)
	if m.inputs[fCarrier].Value() != "DoorDash" || !m.prefilled[fCarrier] {
		t.Fatalf("a new form starts with the latest carrier, not the most used: %q", m.inputs[fCarrier].Value())
	}
	m.setFocus(fCarrier)
	m = typeInto(m, "ro") // replaces the starting value
	if m.inputs[fCarrier].Value() != "ro" || m.inputs[fCarrier].CurrentSuggestion() != "Roadie" {
		t.Errorf("value %q, suggestion %q", m.inputs[fCarrier].Value(), m.inputs[fCarrier].CurrentSuggestion())
	}
	m = press(m, tea.KeyTab)
	if m.inputs[fCarrier].Value() != "Roadie" {
		t.Errorf("Tab takes it: %q", m.inputs[fCarrier].Value())
	}
	// Adding a route makes its carrier the one the next form starts with, and it is saved with the route.
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Carrier: "DoorDash"})
	m.submit()
	if m.routes[0].Carrier != "DoorDash" || m.inputs[fCarrier].Value() != "DoorDash" {
		t.Errorf("route %+v, next form carrier %q", m.routes[0], m.inputs[fCarrier].Value())
	}
	m.enterCommandMode()
	m = typeInto(m, "N")
	if m.inputs[fCarrier].Value() != "DoorDash" {
		t.Error("the carrier is not the kind of thing a new session forgets")
	}
}
