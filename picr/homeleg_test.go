// Tests for the drive home from a route's destination: it is looked up, saved with the route, shown, kept
// when the route is edited, and looked up again when the destination changes. Also the first save's name.

package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// homeRun feeds a home lookup's messages back, the way the runtime does.
func homeRun(m model, cmd tea.Cmd) model {
	var drain func(tea.Cmd)
	drain = func(c tea.Cmd) {
		if c == nil {
			return
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			for _, sub := range msg {
				drain(sub)
			}
		case homeLegMsg:
			nm, next := m.Update(msg)
			m = nm.(model)
			drain(next)
		}
	}
	drain(cmd)
	return m
}

func homeModel() (model, *fakeTravel) {
	ft := &fakeTravel{miles: map[string]float64{
		"York, PA > Glen Burnie, MD 21061":   55,
		"Towson, MD > Glen Burnie, MD 21061": 20,
	}}
	m := newModel(Store{})
	m.travel = ft
	m.settings.HomeCity, m.settings.HomeZip = "Glen Burnie, MD", "21061"
	m.routes = []Route{{Fit: FitEasy, Pay: 40, Miles: 20, Duration: time.Hour, Deliveries: 2, Origin: "Baltimore, MD", Destination: "York, PA"}}
	return m, ft
}

func TestDriveHomeFromTheDestinationIsLookedUpAndSaved(t *testing.T) {
	m, ft := homeModel()
	m = homeRun(m, m.estimateHomeLegs())
	r := m.routes[0]
	if r.HomeMiles != 55 || r.HomeDuration != 55*time.Minute || r.HomeFrom != "York, PA" {
		t.Fatalf("route = %+v, want 55 mi home from York", r)
	}
	b, _ := json.Marshal(r)
	var back Route
	if err := json.Unmarshal(b, &back); err != nil || back.HomeMiles != 55 || back.HomeDuration != 55*time.Minute || back.HomeFrom != "York, PA" {
		t.Errorf("not persisted: %s (%v)", b, err)
	}
	n := len(ft.calls)
	m = homeRun(m, m.estimateHomeLegs()) // known now: not asked again
	if len(ft.calls) != n {
		t.Errorf("asked again: %v", ft.calls)
	}
	if got := strings.Join(noteTexts(m.routes[0]), "|"); !strings.Contains(got, HomeMark+" home ~55.0mi 55m") {
		t.Errorf("notes = %q", got)
	}
}

func TestDriveHomeNeedsADestinationAndAHome(t *testing.T) {
	m, ft := homeModel()
	m.routes[0].Destination = ""
	if cmd := m.estimateHomeLegs(); cmd != nil {
		t.Errorf("no destination, nothing to look up")
	}
	m.routes[0].Destination = "York, PA"
	m.settings.HomeCity, m.settings.HomeZip = "", ""
	if cmd := m.estimateHomeLegs(); cmd != nil || len(ft.calls) != 0 {
		t.Errorf("no home, nothing to look up")
	}
}

func TestEditingKeepsTheDriveHomeUntilTheDestinationChanges(t *testing.T) {
	m, _ := homeModel()
	m = homeRun(m, m.estimateHomeLegs())
	m.editing = 0
	m.loadForm(m.routes[0])
	m.submit()
	if m.err != nil {
		t.Fatal(m.err)
	}
	if m.routes[0].HomeMiles != 55 {
		t.Fatalf("an edit that leaves the destination keeps the drive home: %+v", m.routes[0])
	}
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fDestination].SetValue("Towson, MD")
	m.submit()
	if m.err != nil {
		t.Fatal(m.err)
	}
	if m.routes[0].HomeFrom != "" {
		t.Fatalf("a new destination clears the old drive home: %+v", m.routes[0])
	}
	m = homeRun(m, m.estimateHomeLegs())
	if m.routes[0].HomeMiles != 20 || m.routes[0].HomeFrom != "Towson, MD" {
		t.Errorf("looked up again: %+v", m.routes[0])
	}
}

func TestDriveHomeIsShownInTheFormAndBreakdown(t *testing.T) {
	m, _ := homeModel()
	m = homeRun(m, m.estimateHomeLegs())
	m.mode = modeCommand
	m.sel = 0
	if !strings.Contains(plainText(m.formView()), "To home ·····55 mi 55m") {
		t.Errorf("form does not show it:\n%s", plainText(m.formView()))
	}
	if got := strings.Join(breakdownLines(m.routes[0], m.settings), "\n"); !strings.Contains(got, "Home from") {
		t.Errorf("breakdown: %s", got)
	}
}

func TestFirstSaveSuggestsTodaysDate(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.now = func() time.Time { return time.Date(2026, 11, 12, 7, 0, 0, 0, time.UTC) }
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 1}}
	m.beginSaveAs()
	if m.nameInput.Value() != "" || m.nameInput.Placeholder != "20261112" {
		t.Fatalf("value %q ghost %q", m.nameInput.Value(), m.nameInput.Placeholder)
	}
	m = press(m, tea.KeyTab)
	if m.nameInput.Value() != "20261112" {
		t.Errorf("tab takes it: %q", m.nameInput.Value())
	}
	// Typed part of it, Tab finishes it.
	m.beginSaveAs()
	m = typeInto(m, "2026")
	m = press(m, tea.KeyTab)
	if m.nameInput.Value() != "20261112" {
		t.Errorf("tab after typing: %q", m.nameInput.Value())
	}
	// Not offered when the set already has a name.
	m.setName = "mine"
	m.beginSaveAs()
	if m.nameInput.Placeholder != "" || m.nameInput.Value() != "mine" {
		t.Errorf("named set: %q %q", m.nameInput.Placeholder, m.nameInput.Value())
	}
}

func TestNoHomeSaysWhyNothingIsLookedUp(t *testing.T) {
	m, _ := homeModel()
	m.settings.HomeCity, m.settings.HomeZip = "", ""
	m.estimateHomeLegs()
	if !strings.Contains(plainText(m.status), "set your home") {
		t.Errorf("status = %q", m.status)
	}
}

func TestTravelFieldsSayWhenAHomeIsNeeded(t *testing.T) {
	m := newModel(Store{})
	if !strings.Contains(plainText(m.formView()), NeedsHomeHint) {
		t.Errorf("no home: the travel fields say so:\n%s", plainText(m.formView()))
	}
	m.settings.HomeCity, m.settings.HomeZip = "Glen Burnie, MD", "21061"
	if strings.Contains(plainText(m.formView()), NeedsHomeHint) {
		t.Errorf("with a home the hint is gone")
	}
	m.settings.HomeCity, m.settings.HomeZip = "", ""
	m.here = "York, PA"
	if n := strings.Count(plainText(m.formView()), NeedsHomeHint); n != 2 {
		t.Errorf("somewhere else, From home can start there; only the drive home and Home itself need Home: %d", n)
	}
}

func TestAddingARouteWithAStartsOnVendor(t *testing.T) {
	m := newModel(Store{})
	m.setFocus(fDuration) // wherever the form was left
	m.enterCommandMode()
	m = typeInto(m, "a")
	if m.mode != modeForm || m.focus != fVendor {
		t.Errorf("mode %v focus %d: want the form, on Vendor", m.mode, m.focus)
	}
}
