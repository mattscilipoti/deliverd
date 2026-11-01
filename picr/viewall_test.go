package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func viewAllModel(t *testing.T) model {
	t.Helper()
	m := newModel(Store{Dir: t.TempDir()})
	mk := func(pay float64, origin string) Route {
		return Route{Pay: pay, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: origin}
	}
	m.routes = []Route{mk(50, "Bowie, MD"), mk(40, "Largo, MD")}
	if err := m.saveTo("monday"); err != nil {
		t.Fatal(err)
	}
	m.routes = []Route{mk(60, "Laurel, MD")}
	if err := m.saveTo("tuesday"); err != nil {
		t.Fatal(err)
	}
	// What is on screen now is something unsaved.
	m.routes = []Route{mk(70, "Reston, VA")}
	m.setName = ""
	m.enterCommandMode()
	return m
}

func TestOShowsEverySavedSetTogetherAndOGoesBack(t *testing.T) {
	m := viewAllModel(t)
	m = typeInto(m, "O")
	if !m.viewAll || len(m.routes) != 3 {
		t.Fatalf("viewAll %v, %d routes, err %v", m.viewAll, len(m.routes), m.err)
	}
	v := plainText(m.View())
	for _, want := range []string{"in monday", "in tuesday", "all saved sets together, read-only"} {
		if !strings.Contains(v, want) {
			t.Errorf("the screen should contain %q:\n%s", want, v)
		}
	}
	if m.dirty() {
		t.Error("nothing shown is unsaved")
	}
	m = typeInto(m, "O")
	if m.viewAll || len(m.routes) != 1 || m.routes[0].Origin != "Reston, VA" || !m.dirty() {
		t.Errorf("going back should restore the unsaved route: viewAll %v, %+v, dirty %v", m.viewAll, m.routes, m.dirty())
	}
	if m.stash != nil || strings.Contains(m.table(), "in monday") {
		t.Error("the sets' names should be gone")
	}
}

func TestEditingAndSavingAreOffWhileAllTheSetsAreShown(t *testing.T) {
	m := viewAllModel(t)
	m = typeInto(m, "O")
	before := len(m.routes)
	for _, k := range []string{"a", "e", "d", "u", "w", "W"} {
		m = typeInto(m, k)
		if m.mode != modeCommand || len(m.routes) != before || !strings.Contains(m.status, "Read-only") {
			t.Errorf("%q should be refused: mode %v, %d routes, status %q", k, m.mode, len(m.routes), m.status)
		}
	}
	if m.routes[0].Gone() {
		t.Error("u must not mark anything gone")
	}
	// Underneath, the same: the form and save refuse.
	m.loadForm(Route{Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 1})
	m.submit()
	if len(m.routes) != before || m.err == nil {
		t.Errorf("submit must refuse: %d routes, err %v", len(m.routes), m.err)
	}
	if err := m.saveTo("everything"); err == nil {
		t.Error("saveTo must refuse")
	}
	if names, _ := m.store.List(); len(names) != 2 {
		t.Errorf("no file may be written: %v", names)
	}
	// Sorting, filtering and looking still work.
	s := m.sort
	if m = typeInto(m, "s"); m.sort == s {
		t.Error("s should still sort")
	}
	// q has nothing unsaved to ask about here: the routes put aside were a saved set's.
	m.stash.routes, m.stash.savedKey = nil, routesKey(nil)
	if _, cmd := m.updateCommand(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")}); cmd == nil {
		t.Error("q should quit without a confirmation when nothing is unsaved")
	}
}

func TestOWithNoSavedSetsSaysSo(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.enterCommandMode()
	m = typeInto(m, "O")
	if m.viewAll || !strings.Contains(m.status, "No saved routes") {
		t.Errorf("viewAll %v, status %q", m.viewAll, m.status)
	}
}
