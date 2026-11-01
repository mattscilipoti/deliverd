// Tests for the command palette: ranking, filtering, running a command, and Ctrl+P handling.

package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func ctrl(m model, k tea.KeyType) model { return press(m, k) }

func TestPaletteRankPrefersRunsThenLetters(t *testing.T) {
	if _, ok := paletteRank("zzz", "Save the set"); ok {
		t.Error("no match expected")
	}
	run, _ := paletteRank("save", "Open a saved set")
	loose, ok := paletteRank("ost", "Open a saved set")
	if !ok || run >= loose {
		t.Errorf("a run (%d) should beat letters in order (%d)", run, loose)
	}
	if r, ok := paletteRank("", "anything"); !ok || r != 0 {
		t.Error("an empty query matches everything")
	}
	if early, _ := paletteRank("set", "Set up"); early >= 3 {
		t.Errorf("earlier matches rank better: %d", early)
	}
}

func TestCtrlPOpensThePaletteFromTheFormAndCommandMode(t *testing.T) {
	for _, start := range []mode{modeForm, modeCommand} {
		m := newModel(Store{})
		m.mode = start
		m = ctrl(m, tea.KeyCtrlP)
		if m.mode != modePalette || !strings.Contains(m.View(), "Commands") || !strings.Contains(m.View(), "Add a route") {
			t.Fatalf("from mode %v: %v\n%s", start, m.mode, m.View())
		}
		m = press(m, tea.KeyEsc)
		if m.mode != start {
			t.Errorf("Esc should return to mode %v, got %v", start, m.mode)
		}
	}
	m := newModel(Store{})
	m.enterCommandMode()
	if m = typeInto(m, ":"); m.mode != modePalette {
		t.Error(": should open the palette in command mode")
	}
}

func TestPaletteFiltersAndRunsTheCommandsKey(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{{Pay: 50, Miles: 10, Duration: time.Hour, Deliveries: 2}}
	m.enterCommandMode()
	m = ctrl(m, tea.KeyCtrlP)
	m = typeInto(m, "basis")
	if got := m.paletteMatches(); len(got) == 0 || got[0].key != "x" {
		t.Fatalf("matches = %v", got)
	}
	before := m.settings.Basis
	m = press(m, tea.KeyEnter)
	if m.mode != modeCommand || m.settings.Basis == before {
		t.Errorf("running 'basis' should switch the net pay basis: mode %v, basis %v -> %v", m.mode, before, m.settings.Basis)
	}
	// Commands that open another mode work from the palette too.
	m = ctrl(m, tea.KeyCtrlP)
	m = typeInto(m, "costs")
	if m = press(m, tea.KeyEnter); m.mode != modeCosts {
		t.Errorf("costs should open the costs screen, mode %v", m.mode)
	}
}

func TestPaletteHidesCommandsThatNeedARouteAndMovesTheChoice(t *testing.T) {
	m := newModel(Store{})
	m.enterCommandMode()
	m = ctrl(m, tea.KeyCtrlP)
	for _, c := range m.paletteMatches() {
		if c.needsRoute {
			t.Errorf("%q needs a route, and there is none", c.name)
		}
	}
	m = typeInto(m, "zzzz")
	if !strings.Contains(m.View(), "no command matches") {
		t.Error("an unmatched query should say so")
	}
	if m = press(m, tea.KeyEnter); m.mode != modePalette {
		t.Error("Enter with no match should stay in the palette")
	}
	m = newModel(Store{})
	m.routes = []Route{{Pay: 50, Miles: 10, Duration: time.Hour, Deliveries: 2}}
	m.enterCommandMode()
	m = ctrl(m, tea.KeyCtrlP)
	m = press(m, tea.KeyDown)
	if m.paletteSel != 1 {
		t.Errorf("down should move the choice: %d", m.paletteSel)
	}
	m = typeInto(m, "e")
	if m.paletteSel != 0 {
		t.Errorf("typing should return the choice to the best match: %d", m.paletteSel)
	}
}

func TestEveryPaletteCommandIsAKeyCommandsKnow(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range paletteCommands {
		if seen[c.key] {
			t.Errorf("key %q is listed twice", c.key)
		}
		seen[c.key] = true
		m := newModel(Store{})
		m.routes = []Route{{Pay: 50, Miles: 10, Duration: time.Hour, Deliveries: 2}}
		m.enterCommandMode()
		before := m
		next, _ := m.updateCommand(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(c.key)})
		after := next.(model)
		if after.mode == before.mode && after.status == before.status && after.err == before.err &&
			after.sort == before.sort && len(after.routes) == len(before.routes) && after.norm == before.norm &&
			after.routeMode == before.routeMode && after.alertsAll == before.alertsAll &&
			after.filter == before.filter && after.hideBreakdown == before.hideBreakdown && after.settings == before.settings {
			t.Errorf("%q (%s) does nothing in command mode", c.name, c.key)
		}
	}
}

func TestDevModeInVSCodeLeavesCtrlPToVSCode(t *testing.T) {
	for _, c := range []struct {
		term, exe string
		want      bool
	}{
		{"vscode", "/tmp/go-build123/b001/exe/picr", true},
		{"vscode", "/home/me/bin/picr", false},
		{"xterm", "/tmp/go-build123/b001/exe/picr", false},
		{"", "", false},
	} {
		if got := devInVSCode(c.term, c.exe); got != c.want {
			t.Errorf("devInVSCode(%q, %q) = %v, want %v", c.term, c.exe, got, c.want)
		}
	}
	m := newModel(Store{})
	m.noCtrlP = true
	m.mode = modeForm
	if m = ctrl(m, tea.KeyCtrlP); m.mode == modePalette {
		t.Error("Ctrl+P should do nothing with noCtrlP")
	}
	m.enterCommandMode()
	if m = typeInto(m, ":"); m.mode != modePalette {
		t.Error(": should still open the palette")
	}
	m = press(m, tea.KeyEsc)
	if f := m.footer(); strings.Contains(f, "Ctrl+P") || !strings.Contains(f, ": all commands") {
		t.Errorf("the footer should offer only the colon:\n%s", f)
	}
	m.mode = modeForm
	if f := m.footer(); strings.Contains(f, "Ctrl+P") || !strings.Contains(f, "then : for the command palette") {
		t.Errorf("the form footer should say how to reach the palette:\n%s", f)
	}
}
