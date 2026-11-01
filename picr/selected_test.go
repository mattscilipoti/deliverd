package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func formView(m model) string {
	v := m.View()
	return v[:strings.Index(v, "Ranked by")]
}

func TestTheFormShowsTheHighlightedRoute(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{
		{Pay: 90, Miles: 10, Duration: time.Hour, Deliveries: 2, Start: "Bowie", End: "Largo", Items: 3, HeaviestLb: 41, TravelMiles: 7},
		{Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2, Start: "Towson", End: "Laurel"},
	}
	m.enterCommandMode()
	top := formView(m)
	for _, want := range []string{"90", "Bowie", "Largo", "41", "7"} {
		if !strings.Contains(top, want) {
			t.Errorf("the form should show %q for the best route:\n%s", want, top)
		}
	}
	m = press(m, tea.KeyDown)
	if f := formView(m); !strings.Contains(f, "Towson") || strings.Contains(f, "Bowie") {
		t.Errorf("the form should follow the highlight:\n%s", f)
	}
}

func TestTheFormStaysBlankForANewRoute(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{{Pay: 90, Miles: 10, Duration: time.Hour, Deliveries: 2, Start: "Bowie"}}
	m.enterCommandMode()
	m = typeInto(m, "a")
	if m.mode != modeForm {
		t.Fatalf("a should enter the form, mode = %v", m.mode)
	}
	if f := formView(m); strings.Contains(f, "Bowie") {
		t.Errorf("a new route starts blank:\n%s", f)
	}
}

func TestNewStartsASessionWithNoSetOpen(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{{Pay: 50, Miles: 10, Duration: time.Hour, Deliveries: 2}}
	if err := m.saveTo("monday"); err != nil {
		t.Fatal(err)
	}
	m.enterCommandMode()
	m = typeInto(m, "N")
	if len(m.routes) != 0 || m.setName != "" || m.dirty() {
		t.Fatalf("routes=%d set=%q dirty=%v", len(m.routes), m.setName, m.dirty())
	}
	// Saving now asks for a name instead of overwriting monday.
	m = typeInto(m, "w")
	if m.err == nil || !strings.Contains(m.err.Error(), "nothing to save") {
		t.Errorf("w with no routes should refuse: %v", m.err)
	}
	if got, _ := m.store.Load("monday"); len(got) != 1 {
		t.Errorf("monday was changed: %v", got)
	}
	// With unsaved routes it asks first, and a cancel keeps them.
	m.routes = []Route{{Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 1}}
	m = typeInto(m, "N")
	if m.mode != modeConfirm || len(m.routes) != 1 {
		t.Fatalf("mode=%v routes=%d", m.mode, len(m.routes))
	}
	m = typeInto(m, "y")
	if len(m.routes) != 0 {
		t.Error("y should clear")
	}
}

func TestRequiredFieldsAreMarked(t *testing.T) {
	m := newModel(Store{})
	for i := range m.inputs {
		has := strings.Contains(plainText(m.inputs[i].Prompt), RequiredMark)
		if want := i < fieldRequired; has != want {
			t.Errorf("%s: marked = %v, want %v (prompt %q)", fieldLabels[i], has, want, m.inputs[i].Prompt)
		}
	}
}
