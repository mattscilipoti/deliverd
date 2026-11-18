// Tests for a gig's own note: the form field, the saved key, the table column and the short terminal.

package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mattn/go-runewidth"
)

func TestAGigsNoteRoundTripsThroughTheFormAndASavedSet(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	m := newModel(s)
	m.now = func() time.Time { return posted }
	m.loadForm(Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Fit: FitEasy, Notes: "  ask for Dana at the back door  "})
	if m.inputs[fNotes].Value() != "  ask for Dana at the back door  " {
		t.Fatalf("loaded: %q", m.inputs[fNotes].Value())
	}
	m.submit()
	if len(m.routes) != 1 || m.routes[0].Notes != "ask for Dana at the back door" {
		t.Fatalf("route: %+v (err %v)", m.routes, m.err)
	}
	if err := s.Save("x", m.routes); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Load("x")
	if got[0].Notes != "ask for Dana at the back door" {
		t.Errorf("saved: %+v", got[0])
	}
	raw, _ := readFile(s.Dir + "/x.json")
	if !strings.Contains(raw, `"notes": "ask for Dana at the back door"`) {
		t.Errorf("saved as notes:\n%s", raw)
	}
	// A route with none saves no key.
	s.Save("y", []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2}})
	if raw, _ := readFile(s.Dir + "/y.json"); strings.Contains(raw, "notes") {
		t.Errorf("no note, no key:\n%s", raw)
	}
	// An edit keeps it, and it can be changed or cleared in the form.
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fPay].SetValue("41")
	m.submit()
	if m.routes[0].Notes != "ask for Dana at the back door" || m.routes[0].Pay != 41 {
		t.Errorf("edit: %+v", m.routes[0])
	}
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fNotes].SetValue("")
	m.submit()
	if m.routes[0].Notes != "" {
		t.Errorf("cleared: %+v", m.routes[0])
	}
	// Copy and paste keep it.
	m.routes[0].Notes = "keep me"
	m.enterCommandMode()
	m = typeInto(m, "y")
	m = typeInto(m, "P")
	if last := m.routes[len(m.routes)-1]; last.Notes != "keep me" {
		t.Errorf("paste: %+v", last)
	}
}

func TestTheNotesFieldIsLastTakesSpacesAndALongNoteAndTheRouteAddsFromIt(t *testing.T) {
	m := newModel(Store{})
	m.now = func() time.Time { return posted }
	if fNotes != numFields-1 {
		t.Fatalf("Notes is field %d of %d", fNotes, numFields)
	}
	m.loadForm(Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Fit: FitEasy})
	m.mode = modeForm
	m.setFocus(fToHome)
	m = press(m, tea.KeyTab)
	if m.focus != fHere {
		t.Fatalf("Tab from To home reaches Here: %d", m.focus)
	}
	m = press(m, tea.KeyTab) // From here and To here only show a value: the cursor skips them
	if m.focus != fNotes {
		t.Fatalf("Tab from Here reaches Notes: %d", m.focus)
	}
	long := strings.Repeat("gate code 4521, call on arrival; ", 8) // 264 characters
	m = typeInto(m, long)
	if got := m.inputs[fNotes].Value(); got != long {
		t.Errorf("a long note with spaces is kept whole: %d of %d characters", len(got), len(long))
	}
	m = press(m, tea.KeyEnter) // past Deliveries, Enter adds the route
	if len(m.routes) != 1 || m.routes[0].Notes != strings.TrimSpace(long) {
		t.Fatalf("added: %d routes (err %v)", len(m.routes), m.err)
	}
	if m.inputs[fNotes].Value() != "" {
		t.Error("the next form starts without a note")
	}
}

func TestTheFormShowsTheNoteOnALineOfItsOwnAndAShortTerminalDropsIt(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Notes: "ask for Dana"}}
	m.enterCommandMode()
	lines := strings.Split(strings.TrimRight(plainText(m.formView()), "\n"), "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, "Notes") || !strings.Contains(last, "ask for Dana") {
		t.Errorf("the last line of the form is the note: %q", last)
	}
	m.routes[0].Notes = ""
	if l := plainText(m.formView()); !strings.Contains(l, "anything to remember about this gig") {
		t.Errorf("an empty note shows its hint:\n%s", l)
	}
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	short := next.(model)
	if v := plainText(short.View()); strings.Contains(v, "anything to remember") || len(strings.Split(strings.TrimRight(v, "\n"), "\n")) > 24 {
		t.Errorf("a 24-line terminal drops the Notes line to fit")
	}
	tall, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 49})
	if v := plainText(tall.(model).View()); !strings.Contains(v, "anything to remember") {
		t.Error("a tall terminal shows it")
	}
}

func TestTheTableShowsTheNoteLastInTheNotesColumnCutToFit(t *testing.T) {
	r := Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, HeaviestLb: 20, Notes: "ask for Dana"}
	got := noteTexts(r)
	if len(got) < 2 || got[len(got)-1] != NoteMark+" ask for Dana" || !strings.Contains(strings.Join(got[:len(got)-1], ","), "20lb max") {
		t.Errorf("notes = %q: yours is last", got)
	}
	r.Notes = strings.Repeat("a long note ", 12)
	last := noteTexts(r)
	cell := strings.TrimPrefix(last[len(last)-1], NoteMark+" ")
	if runewidth.StringWidth(cell) > NoteMaxCells || !strings.HasSuffix(cell, "…") {
		t.Errorf("cut to %d cells with an ellipsis: %q (%d)", NoteMaxCells, cell, runewidth.StringWidth(cell))
	}
	r.Notes = ""
	if strings.Contains(strings.Join(noteTexts(r), ","), NoteMark) {
		t.Error("no note, no mark")
	}
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Notes: "ask for Dana"}}
	if table := plainText(m.table()); !strings.Contains(table, NoteMark+" ask for Dana") {
		t.Errorf("the table:\n%s", table)
	}
}
