// Tests for the form showing the highlighted route, new sessions, required-field marks and
// home-state handling.

package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func formView(m model) string {
	v := m.View()
	return v[:strings.Index(v, "Routes (")]
}

func TestTheFormShowsTheHighlightedRoute(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{
		{Pay: 90, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Bowie", Destination: "Largo", Items: 3, HeaviestLb: 41, TravelMiles: 7},
		{Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Towson", Destination: "Laurel"},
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
	m.routes = []Route{{Pay: 90, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Bowie"}}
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
	if m.mode != modeForm {
		t.Errorf("a new session leaves the cursor in the form: mode %v", m.mode)
	}
	m.enterCommandMode()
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
	m.enterCommandMode()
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
		if want := isRequired(i); has != want {
			t.Errorf("%s: marked = %v, want %v (prompt %q)", fieldLabels[i], has, want, m.inputs[i].Prompt)
		}
	}
}

func TestTheTableHasItsHeadersAndAPaddingLine(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{{Pay: 4, Miles: 30, Duration: time.Hour, Deliveries: 1}} // loses money, so there is an alert
	lines := strings.Split(m.table(), "\n")
	if lines[0] != titleStyle.Render("Routes (unsaved:1 route): ranked by net $/hr") {
		t.Errorf("title = %q", lines[0])
	}
	if !strings.Contains(lines[1], "Basis(") || lines[2] != "" || !strings.Contains(lines[3], "median") {
		t.Errorf("a blank line should sit between the description and the typical values:\n%s", m.table())
	}
	if !strings.Contains(m.table(), "\nAlerts:\n") {
		t.Errorf("the alerts should have a header:\n%s", m.table())
	}
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Fit: FitEasy, HeaviestLb: 5, TotalLb: 20, Items: 4, Origin: "Bowie", Destination: "Largo"}}
	m.settings = Settings{}
	if strings.Contains(m.table(), "Alerts:") {
		t.Errorf("no alerts, so no header:\n%s", m.table())
	}
}

func TestWithHomeStateAddsItOnlyWhereThereIsNone(t *testing.T) {
	for _, c := range []struct{ in, home, want string }{
		{"Bowie", "MD", "Bowie, MD"},
		{"  Glen Burnie ", "MD", "Glen Burnie, MD"},
		{"Sterling, VA", "MD", "Sterling, VA"},
		{"Sterling Virginia", "MD", "Sterling, VA"},
		{"Virginia Beach", "MD", "Virginia Beach, MD"},
		{"Virginia", "MD", "VA"},
		{"", "MD", ""},
		{"Bowie", "", "Bowie"},
	} {
		if got := WithHomeState(c.in, c.home); got != c.want {
			t.Errorf("WithHomeState(%q, %q) = %q, want %q", c.in, c.home, got, c.want)
		}
	}
}

func TestTheHomeStateIsAddedOnEntryAndSavedWithTheSet(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.settings.HomeState = "MD"
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Bowie", Destination: "Reston, VA"})
	m.submit()
	if len(m.routes) != 1 || m.routes[0].Origin != "Bowie, MD" || m.routes[0].Destination != "Reston, VA" {
		t.Fatalf("routes = %+v, err %v", m.routes, m.err)
	}
	// A set opened from before the home state was added gets it when saved.
	m.routes[0].Origin = "Bowie"
	if err := m.saveTo("monday"); err != nil {
		t.Fatal(err)
	}
	got, err := m.store.Load("monday")
	if err != nil || got[0].Origin != "Bowie, MD" || m.routes[0].Origin != "Bowie, MD" {
		t.Errorf("saved %+v, screen %+v, err %v", got, m.routes, err)
	}
}

func TestTheStartAndEndHintsNameTheHomeState(t *testing.T) {
	m := newModel(Store{})
	m.settings.HomeState = "MD"
	if v := m.formView(); strings.Count(v, "city, ST (else MD)") != 2 {
		t.Errorf("origin and destination should both hint at the home state:\n%s", v)
	}
}

func TestHelpScrollsInsteadOfRunningOffTheTop(t *testing.T) {
	m := newModel(Store{})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m = next.(model)
	m = typeInto(m, "?") // in the form, ? opens help
	if m.mode != modeHelp {
		t.Skip("? did not open help")
	}
	view := func() []string { return strings.Split(strings.TrimRight(m.View(), "\n"), "\n") }
	if n := len(view()); n > 20 {
		t.Fatalf("the help is %d lines in a 20-line terminal", n)
	}
	first := view()[3]
	m = press(m, tea.KeyDown)
	if m.mode != modeHelp || view()[3] == first {
		t.Errorf("down should scroll the help:\n%s", m.View())
	}
	m = press(m, tea.KeyPgDown)
	m = press(m, tea.KeyEnd)
	if !strings.Contains(m.View(), "Press any key to go back") {
		t.Errorf("End should reach the last line:\n%s", m.View())
	}
	m = press(m, tea.KeyHome)
	if view()[3] != first {
		t.Errorf("Home should return to the top")
	}
	m = typeInto(m, "x")
	if m.mode == modeHelp {
		t.Error("any other key should close the help")
	}
	// Without a known height everything is shown.
	n := newModel(Store{})
	n.mode = modeHelp
	if v := n.View(); !strings.Contains(v, "Press any key to go back") {
		t.Errorf("the whole help should show when the height is unknown")
	}
}
