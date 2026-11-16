// Tests for checking a home address on the costs screen before it is saved: a doubtful match keeps you on the
// screen with what the map matched and the choice (y keeps, n removes and saves, Esc goes on editing); an exact
// match, an unchanged home and a home with no address are saved at once.

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func addressResolution(kind, text string, rank int) Resolution {
	return Resolution{Used: 0, Candidates: []Candidate{{Kind: kind, Text: text,
		Point: Point{Lat: 39.067, Lon: -76.582, Area: 1e-9, Label: "975, Waterview Drive, Sunrise Beach, Arden on the Severn, Maryland, 21032", Rank: rank}}}}
}

func TestOnlyADoubtfulHomeAddressIsDoubted(t *testing.T) {
	home := Place{Street: "975 Waterview Dr", City: "Crownsville, MD", Zip: "21032"}
	for _, c := range []struct {
		name string
		res  Resolution
		pl   Place
		want string // a word of the reason, or "" for no doubt
	}{
		{"as typed, at a house", addressResolution("Address", "975 Waterview Dr, Crownsville, MD 21032", HouseRank), home, ""},
		{"rank unknown (an older cache)", addressResolution("Address", "975 Waterview Dr, Crownsville, MD 21032", 0), home, ""},
		{"found without the city", addressResolution("Address", "975 Waterview Dr, MD 21032", HouseRank), home, "without the city"},
		{"only the street", addressResolution("Address", "975 Waterview Dr, Crownsville, MD 21032", 26), home, "street"},
		{"not found: the city is used", addressResolution("City", "Crownsville, MD", 0), home, "could not find"},
		{"no address typed", addressResolution("City", "Crownsville, MD", 0), Place{City: "Crownsville, MD"}, ""},
		{"nothing could be looked up", Resolution{Used: -1}, home, ""},
	} {
		_, why := homeAddressDoubt(c.res, c.pl)
		if (c.want == "") != (why == "") || !strings.Contains(why, c.want) {
			t.Errorf("%s: doubt %q, want one mentioning %q", c.name, why, c.want)
		}
	}
}

// costsWithAddress is the costs screen with a home typed, on its last field, with a fake map that finds the
// address only by state and ZIP unless exact is set.
func costsWithAddress(t *testing.T, exact bool) model {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		house := `[{"lat":"39.0671","lon":"-76.5822","boundingbox":["39.0670","39.0672","-76.5823","-76.5821"],"display_name":"975, Waterview Drive, Sunrise Beach, Arden on the Severn","place_rank":30}]`
		switch {
		case q == "975 Waterview Dr, MD 21032" || exact && q == "975 Waterview Dr, Crownsville, MD 21032":
			fmt.Fprint(w, house)
		case strings.HasPrefix(q, "Crownsville"):
			fmt.Fprint(w, `[{"lat":"39.02","lon":"-76.59","boundingbox":["38.99","39.05","-76.63","-76.55"]}]`)
		default:
			fmt.Fprint(w, `[]`)
		}
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	m := newModel(Store{Dir: dir})
	m.travel = testGeo(srv, dir)
	m.mode = modeCommand
	m = typeInto(m, "g")
	m.costInputs[5].SetValue("Crownsville, MD")
	m.costInputs[6].SetValue("21032")
	m.costInputs[7].SetValue("975 Waterview Dr")
	m.focusCost(len(m.costInputs) - 1)
	return m
}

func enter(t *testing.T, m model) model {
	t.Helper()
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	return run(nm.(model), cmd)
}

func TestADoubtfulMatchKeepsYouOnTheCostsScreenWithWhatTheMapMatched(t *testing.T) {
	m := enter(t, costsWithAddress(t, false))
	if m.mode != modeCosts || !m.costsAsk || m.settings.HomeAddress != "" {
		t.Fatalf("mode %v ask %v saved %q: want the question, on the costs screen, nothing saved yet", m.mode, m.costsAsk, m.settings.HomeAddress)
	}
	view := plainText(m.View())
	for _, want := range []string{"Home address", "975 Waterview Dr", "Arden on the Severn", "without the city", "y keeps the address"} {
		if !strings.Contains(view, want) {
			t.Errorf("the screen shows the fields, the lookup and the question; missing %q:\n%s", want, view)
		}
	}
	// Esc goes back to editing, still on the screen, nothing saved.
	back := m
	nm, _ := back.Update(tea.KeyMsg{Type: tea.KeyEsc})
	back = nm.(model)
	if back.mode != modeCosts || back.costsAsk || back.settings.HomeAddress != "" || back.costInputs[7].Value() != "975 Waterview Dr" {
		t.Errorf("Esc: mode %v ask %v saved %q typed %q", back.mode, back.costsAsk, back.settings.HomeAddress, back.costInputs[7].Value())
	}
	// Other keys do nothing while it is up.
	idle := typeInto(m, "x")
	if !idle.costsAsk || idle.costInputs[7].Value() != "975 Waterview Dr" {
		t.Errorf("another key changed something")
	}
	// y keeps the address and saves.
	kept := typeInto(m, "y")
	if kept.mode == modeCosts || kept.settings.HomeAddress != "975 Waterview Dr" || kept.costsAsk {
		t.Errorf("y: mode %v saved %q", kept.mode, kept.settings.HomeAddress)
	}
	// n removes it and saves.
	gone := typeInto(m, "n")
	if gone.mode == modeCosts || gone.settings.HomeAddress != "" || gone.settings.HomeCity != "Crownsville, MD" {
		t.Errorf("n: mode %v address %q city %q", gone.mode, gone.settings.HomeAddress, gone.settings.HomeCity)
	}
	if again := newModel(Store{Dir: gone.store.Dir}); again.settings.HomeAddress != "" || again.settings.HomeCity != "Crownsville, MD" {
		t.Errorf("n is saved: %+v", again.settings)
	}
}

func TestAnExactMatchIsSavedAtOnceAfterTheLookup(t *testing.T) {
	m := costsWithAddress(t, true)
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	waiting := nm.(model)
	if waiting.mode != modeCosts || !waiting.savePending || cmd == nil {
		t.Fatalf("Enter with the home not looked up yet waits on the screen: mode %v pending %v", waiting.mode, waiting.savePending)
	}
	if !strings.Contains(plainText(waiting.View()), "Checking the home address") {
		t.Errorf("the wait is shown")
	}
	m = run(waiting, cmd)
	if m.mode == modeCosts || m.settings.HomeAddress != "975 Waterview Dr" || m.costsAsk {
		t.Errorf("an exact match saves without asking: mode %v ask %v saved %q", m.mode, m.costsAsk, m.settings.HomeAddress)
	}
}

func TestAKeyStopsTheWaitAndAHomeWithoutAnAddressOrChangeIsNotChecked(t *testing.T) {
	m := costsWithAddress(t, true)
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	waiting := nm.(model)
	nm, _ = waiting.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	if nm.(model).savePending {
		t.Errorf("a key of your own stops the waiting")
	}
	// No address: saved at once.
	m = costsWithAddress(t, false)
	m.costInputs[7].SetValue("")
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if nm.(model).mode == modeCosts || nm.(model).savePending {
		t.Errorf("a home with no address is saved at once")
	}
	// The same home again: saved at once.
	m = enter(t, costsWithAddress(t, false))
	m = typeInto(m, "y")
	m.mode = modeCommand
	m = typeInto(m, "g")
	m.focusCost(len(m.costInputs) - 1)
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if nm.(model).mode == modeCosts || nm.(model).costsAsk {
		t.Errorf("an unchanged home is not asked about again")
	}
}
