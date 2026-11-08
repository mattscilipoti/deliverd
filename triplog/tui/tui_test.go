// Tests for the TUI model, driven with key presses against a real SQLite store in a temp dir.

package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// session drives a model with a fake clock.
type session struct {
	t   *testing.T
	m   model
	cur time.Time
	s   *SQLiteStore
}

func newSession(t *testing.T) *session {
	s, _ := testStore(t)
	ss := &session{t: t, cur: t0, s: s}
	ss.m = newModel(s, func() time.Time { return ss.cur })
	return ss
}

func (ss *session) press(keys ...string) {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "backspace":
			msg = tea.KeyMsg{Type: tea.KeyBackspace}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		next, _ := ss.m.Update(msg)
		ss.m = next.(model)
	}
}

func (ss *session) typ(s string) {
	for _, r := range s {
		ss.press(string(r))
	}
}

func (ss *session) at(min int) { ss.cur = at(min) }

func TestStartLogAndEnd(t *testing.T) {
	ss := newSession(t)
	if ss.m.session != nil || !strings.Contains(ss.m.View(), "No session open") {
		t.Fatal("expected idle screen")
	}

	ss.press("s")
	ss.typ("1000")
	ss.press("enter")
	if ss.m.session == nil || *ss.m.session.StartOdometer != 1000 {
		t.Fatalf("session not started: %+v", ss.m.session)
	}

	ss.at(30)
	ss.press("n") // pickup first, vendor none yet
	ss.press("tab", "tab")
	ss.press("backspace", "backspace", "backspace", "backspace")
	ss.typ("1010")
	ss.press("enter")
	if len(ss.m.entries) != 1 || ss.m.entries[0].Action != ActionPickup || *ss.m.entries[0].Odometer != 1010 {
		t.Fatalf("pickup not logged: %+v", ss.m.entries)
	}

	ss.at(60)
	ss.press("n") // follows a pickup, so deliver
	if ss.m.action != ActionDeliver {
		t.Fatalf("action = %s, want deliver", ss.m.action)
	}
	if ss.m.odo.Value() != "1010" {
		t.Errorf("odometer prefill = %q", ss.m.odo.Value())
	}
	ss.press("tab", "tab", "tab") // vendor, odometer, pay
	ss.typ("15.50")
	ss.press("enter")
	if got := ss.m.entries; len(got) != 2 || got[1].PayCents != 1550 {
		t.Fatalf("deliver not logged: %+v", got)
	}

	ss.at(120)
	ss.press("h", "enter") // home, then confirm the end prompt
	if ss.m.mode != modeEnd {
		t.Fatalf("home should offer to end, mode = %v", ss.m.mode)
	}
	ss.press("enter")
	if ss.m.session != nil {
		t.Error("session should have ended")
	}
	if open, _ := ss.s.OpenSessions(); len(open) != 0 {
		t.Errorf("still open: %+v", open)
	}
}

func TestHomeEntryCanKeepSessionOpen(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.press("h", "enter")
	ss.press("esc")
	if ss.m.session == nil {
		t.Error("esc should keep the session open")
	}
}

func TestBadInputShowsErrorAndKeepsForm(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.press("d")
	ss.press("tab", "tab", "tab")
	ss.typ("abc")
	ss.press("enter")
	if ss.m.mode != modeEntry || !ss.m.statusIn || len(ss.m.entries) != 0 {
		t.Errorf("mode %v, status %q, entries %d", ss.m.mode, ss.m.status, len(ss.m.entries))
	}
}

func TestEscCancelsEntry(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "p", "esc")
	if ss.m.mode != modeView || len(ss.m.entries) != 0 {
		t.Errorf("mode %v entries %d", ss.m.mode, len(ss.m.entries))
	}
}

func TestDeleteNeedsConfirmation(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "p", "enter")
	ss.press("x", "n")
	if len(ss.m.entries) != 1 {
		t.Fatal("entry deleted without y")
	}
	ss.press("x", "y")
	if len(ss.m.entries) != 0 {
		t.Errorf("entries = %+v", ss.m.entries)
	}
}

func TestVendorPrefillsFromLastEntry(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "p")
	ss.press("tab", "right") // vendor: none -> roadie
	ss.press("enter")
	ss.press("n")
	if ss.m.vendor != "roadie" {
		t.Errorf("vendor = %q", ss.m.vendor)
	}
}

func TestActionLetterPicksAction(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "p")
	ss.press("g")
	if ss.m.action != ActionGas {
		t.Errorf("action = %s", ss.m.action)
	}
	if v := ss.m.visible(); v[len(v)-2] != fExpense {
		t.Errorf("visible = %v, want expense before note", v)
	}
}

func TestSecondOpenSessionIsSurfaced(t *testing.T) {
	ss := newSession(t)
	ss.s.PutSession(Session{ID: NewID(), StartedAt: t0})
	ss.s.PutSession(Session{ID: NewID(), StartedAt: at(10)})
	ss.cur = at(60)
	ss.m.reload()
	if ss.m.extra != 1 || !strings.Contains(ss.m.View(), "1 more open session") {
		t.Errorf("extra = %d\n%s", ss.m.extra, ss.m.View())
	}
	if !ss.m.session.StartedAt.Equal(at(10)) {
		t.Error("should show the newest session")
	}
}

func TestViewShowsRates(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "d")
	ss.press("tab", "tab", "tab")
	ss.typ("20")
	ss.press("enter")
	ss.at(120)
	ss.press("e") // just to be in a stable mode
	ss.press("esc")
	if v := ss.m.View(); !strings.Contains(v, "$20.00") {
		t.Errorf("view lacks gross:\n%s", v)
	}
}
