// Tests for the input area: it opens above the routes table, the pencil beside it blinks for a while and
// then stays lit, and the footer keeps only the keys. A prompt must still fit a 24-row screen.

package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTheInputAreaIsAboveTheTableWithTheKeysInTheFooter(t *testing.T) {
	m := bidModel()
	m.width, m.height = 100, 40
	m = typeInto(m, "b")
	m.askFlash = 0 // the blink is over
	view := plainText(m.View())
	lines := strings.Split(view, "\n")
	find := func(s string) int {
		for i, l := range lines {
			if strings.Contains(l, s) {
				return i
			}
		}
		return -1
	}
	area, input, table, keys := find("bid time"), find("Offered at:"), find("#   A Route"), find("Enter set it")
	if area < 0 || input != area+1 || table < 0 || !(input < table) || keys < table {
		t.Fatalf("title %d, input %d, table %d, keys %d:\n%s", area, input, table, keys, view)
	}
	if !strings.Contains(lines[area], AskPencil) {
		t.Errorf("the pencil is beside the title: %q", lines[area])
	}
}

func TestThePencilBlinksWhenTheAreaOpensThenStaysLit(t *testing.T) {
	m := bidModel()
	m.width, m.height = 100, 40
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	m = next.(model)
	if m.askFlash != flashFrames || cmd == nil {
		t.Fatalf("opening the area starts the blink: %d frames, cmd %v", m.askFlash, cmd != nil)
	}
	hidden, shown := 0, 0
	for m.askFlash > 0 {
		if strings.Contains(plainText(m.askArea()), AskPencil) {
			shown++
		} else {
			hidden++
		}
		m.stepFlash()
	}
	if hidden == 0 || shown == 0 {
		t.Errorf("the pencil blinks: shown %d, hidden %d", shown, hidden)
	}
	if !strings.Contains(plainText(m.askArea()), AskPencil) {
		t.Errorf("after the blink the pencil stays")
	}
	// Typing in the area does not start it again.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'5'}})
	if next.(model).askFlash != 0 {
		t.Errorf("typing does not blink it")
	}
}

func TestEveryQuestionUsesTheAreaAndFitsASmallScreen(t *testing.T) {
	for name, open := range map[string]func(m model) model{
		"bid":     func(m model) model { return typeInto(m, "b") },
		"confirm": func(m model) model { m.askConfirm("Delete it? (y/n)", nil); return m },
		"save":    func(m model) model { m.store = Store{Dir: t.TempDir()}; m.beginSaveAs(); return m },
		"filter":  func(m model) model { return typeInto(m, "f") },
	} {
		m := bidModel()
		m.width, m.height = 80, 24
		m = open(m)
		if !m.asking() {
			t.Errorf("%s: not asking (mode %v)", name, m.mode)
			continue
		}
		view := plainText(m.View())
		if n := strings.Count(view, "\n"); n > 24 {
			t.Errorf("%s: %d lines for 24 rows:\n%s", name, n, view)
		}
		if !strings.Contains(view, "▌") {
			t.Errorf("%s: no input area:\n%s", name, view)
		}
	}
}

func TestThePaletteTheCostsAndOpenUseTheInputAreaFormat(t *testing.T) {
	for key, name := range map[rune]string{':': "palette", 'g': "costs", 'o': "open"} {
		m := bidModel()
		m.store = Store{Dir: t.TempDir()}
		if err := m.store.Save("saved", m.routes); err != nil { // Open needs a set to choose from
			t.Fatal(err)
		}
		m.width, m.height = 80, 24
		next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
		m = next.(model)
		if m.askFlash != flashFrames || cmd == nil {
			t.Errorf("%s: the pencil should blink when it opens (mode %v)", name, m.mode)
		}
		m.askFlash = 0
		view := plainText(m.View())
		found := false
		for _, l := range strings.Split(view, "\n") {
			if strings.HasPrefix(l, "▌ "+AskPencil) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no input-area heading:\n%s", name, view)
		}
	}
}

func TestANewSessionLeavesTheCursorInTheFormReadyForARoute(t *testing.T) {
	// Nothing unsaved: N starts at once.
	m := newModel(Store{Dir: t.TempDir()})
	m.enterCommandMode()
	m = typeInto(m, "N")
	if m.mode != modeForm || m.focus != fVendor {
		t.Fatalf("mode %v focus %d: want the form, on Vendor", m.mode, m.focus)
	}
	// With unsaved routes it asks first, and y lands in the form too; n stays on the table.
	m = bidModel()
	if !m.unsaved() {
		t.Fatal("setup: the route should be unsaved")
	}
	m = typeInto(m, "N")
	if m.mode != modeConfirm {
		t.Fatalf("mode %v: want the question", m.mode)
	}
	declined := typeInto(m, "n")
	if declined.mode != modeCommand || len(declined.routes) != 1 {
		t.Errorf("n: mode %v, %d routes", declined.mode, len(declined.routes))
	}
	m = typeInto(m, "y")
	if m.mode != modeForm || m.focus != fVendor || len(m.routes) != 0 {
		t.Errorf("y: mode %v focus %d routes %d: want a new session with the cursor in the form", m.mode, m.focus, len(m.routes))
	}
	// And typing goes into the form.
	m = typeInto(m, "Walmart")
	if m.inputs[fVendor].Value() != "Walmart" {
		t.Errorf("typing goes to Vendor: %q", m.inputs[fVendor].Value())
	}
}

func TestAskedTimesNameTheRouteTheyApplyTo(t *testing.T) {
	m := bidModel()
	m.width, m.height = 80, 24
	want := routeName(m.routes[m.bidRoute], m.bidRoute+1, m.routeMode, m.settings.HomeState)
	m = typeInto(m, "b")
	if !strings.Contains(plainText(m.askHeading("x")+m.timeForSuffix()), want) {
		t.Errorf("the bid heading should name %q", want)
	}
	m.mode = modeCommand
	if m.timeForSuffix() != "" {
		t.Error("nothing is asked, so no route is named")
	}
}
