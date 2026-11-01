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
