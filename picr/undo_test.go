// Tests for autosaving the table's actions and for undo: each action saves the open set at once while autosave is on,
// U puts back the routes as they were before the last saved action and saves again, nothing is saved (or undoable)
// with autosave off or no name, and an undone accept withdraws its gig record.

package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// savedModel is a table of two routes in a set that has been saved by hand ("today"), with autosave on.
func savedModel(t *testing.T) model {
	t.Helper()
	m := newModel(Store{Dir: t.TempDir()})
	m.now = func() time.Time { return posted.Add(time.Hour) }
	m.routes = []Route{
		{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Carrier: "Roadie", Vendor: "CVS", Origin: "Largo, MD", Destination: "Bowie, MD", PostedAt: posted},
		{Fit: FitTight, Pay: 50, Miles: 12, Duration: time.Hour, Deliveries: 2, Carrier: "Roadie", Vendor: "Walmart", Origin: "Bowie, MD", PostedAt: posted},
	}
	if err := m.saveTo("today"); err != nil {
		t.Fatal(err)
	}
	m.enterCommandMode()
	return m
}

// onDisk is the saved set, as the next run would open it.
func onDisk(t *testing.T, m model) []Route {
	t.Helper()
	got, err := m.store.Load(m.setName)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// act presses keys, answering a bid time with Enter and a question with y.
func act(m model, keys ...string) model {
	for _, k := range keys {
		m = typeInto(m, k)
		if m.mode == modeBid {
			m = press(m, tea.KeyEnter)
		}
		if m.mode == modeConfirm {
			m = typeInto(m, "y")
		}
	}
	return m
}

func TestEveryTableActionThatChangesARouteSavesTheNamedSetAtOnce(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []string
		want func(t *testing.T, saved []Route)
	}{
		{"delete", []string{"d"}, func(t *testing.T, s []Route) {
			if len(s) != 1 {
				t.Errorf("%d routes saved after a delete", len(s))
			}
		}},
		{"cut", []string{"X"}, func(t *testing.T, s []Route) {
			if len(s) != 1 {
				t.Errorf("%d routes saved after a cut", len(s))
			}
		}},
		{"paste", []string{"y", "P"}, func(t *testing.T, s []Route) {
			if len(s) != 3 {
				t.Errorf("%d routes saved after a paste", len(s))
			}
		}},
		{"bid offered", []string{"b"}, func(t *testing.T, s []Route) {
			if !s[0].Offered() && !s[1].Offered() {
				t.Errorf("the offer was not saved")
			}
		}},
		{"bid accepted", []string{"B"}, func(t *testing.T, s []Route) {
			if !s[0].Accepted() && !s[1].Accepted() {
				t.Errorf("the acceptance was not saved")
			}
		}},
		{"bid denied", []string{"z"}, func(t *testing.T, s []Route) {
			if !s[0].Denied() && !s[1].Denied() {
				t.Errorf("the denial was not saved")
			}
		}},
		{"bid cleared", []string{"b", "b"}, func(t *testing.T, s []Route) {
			if s[0].Offered() || s[1].Offered() {
				t.Errorf("the clear was not saved")
			}
		}},
		{"fit confirmed", []string{"F"}, func(t *testing.T, s []Route) {
			if !s[0].FitConfirmed() && !s[1].FitConfirmed() {
				t.Errorf("the fit confirmation was not saved")
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := act(savedModel(t), tc.keys...)
			if m.unsaved() {
				t.Errorf("unsaved after the action: quitting would ask")
			}
			if !strings.Contains(m.status, `Saved "today"`) || !strings.Contains(m.status, "(U undoes it)") {
				t.Errorf("status = %q", m.status)
			}
			tc.want(t, onDisk(t, m))
			if len(m.undoStack) == 0 {
				t.Errorf("nothing to undo")
			}
		})
	}
}

func TestUUndoesTheLastSavedActionAndSavesAgainStepByStep(t *testing.T) {
	m := savedModel(t)
	before := onDisk(t, m)
	m = act(m, "B") // accept: one saved action
	m = act(m, "d") // delete: another
	if len(onDisk(t, m)) != 1 {
		t.Fatal("setup: the delete was not saved")
	}
	m = typeInto(m, "U")
	got := onDisk(t, m)
	if len(got) != 2 || len(m.routes) != 2 || m.unsaved() || !strings.Contains(m.status, "Undid: delete of") || !strings.Contains(m.status, "1 more to undo") {
		t.Fatalf("after one undo: %d on disk, %d routes, unsaved %v, status %q", len(got), len(m.routes), m.unsaved(), m.status)
	}
	if !got[0].Accepted() && !got[1].Accepted() {
		t.Errorf("the accept came back with the delete's undo?: it should still be there")
	}
	m = typeInto(m, "U") // the accept
	got = onDisk(t, m)
	if got[0].Accepted() || got[1].Accepted() || !strings.Contains(m.status, "Undid: bid accepted on") {
		t.Errorf("after two undos: %+v, status %q", got, m.status)
	}
	if len(got) != len(before) || got[0].Pay != before[0].Pay {
		t.Errorf("back to how it was saved: %+v vs %+v", got, before)
	}
	m = typeInto(m, "U")
	if !strings.Contains(m.status, "Nothing to undo") {
		t.Errorf("nothing left: %q", m.status)
	}
}

func TestAnEditOrAdditionInTheFormCanBeUndoneToo(t *testing.T) {
	m := savedModel(t)
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fPay].SetValue("99")
	m.mode, m.focus = modeForm, fFit
	m = press(m, tea.KeyEnter)
	if onDisk(t, m)[0].Pay != 99 || len(m.undoStack) != 1 {
		t.Fatalf("the edit was not saved as an undoable action: %+v", onDisk(t, m))
	}
	m.enterCommandMode()
	m = typeInto(m, "U")
	if onDisk(t, m)[0].Pay != 40 || m.routes[0].Pay != 40 {
		t.Errorf("the edit was not undone: %+v", onDisk(t, m))
	}
}

func TestNothingIsSavedOrUndoableWithAutosaveOffOrNoName(t *testing.T) {
	m := savedModel(t)
	m = press(m, tea.KeyCtrlA) // autosave off
	m = act(m, "d")
	if !m.unsaved() || len(onDisk(t, m)) != 2 || len(m.undoStack) != 0 {
		t.Errorf("autosave off: unsaved %v, %d saved, %d undo", m.unsaved(), len(onDisk(t, m)), len(m.undoStack))
	}
	m = typeInto(m, "U")
	if !strings.Contains(m.status, "Nothing to undo") {
		t.Errorf("status = %q", m.status)
	}
	// No name: the same.
	n := newModel(Store{Dir: t.TempDir()})
	n.routes = savedModel(t).routes
	n.enterCommandMode()
	n = act(n, "d")
	if !n.unsaved() || len(n.undoStack) != 0 {
		t.Errorf("no name: unsaved %v, undo %d", n.unsaved(), len(n.undoStack))
	}
}

func TestTheUndoListIsKeptToItsDepthAndForgottenWithANewSession(t *testing.T) {
	old := UndoDepth
	UndoDepth = 3
	defer func() { UndoDepth = old }()
	m := savedModel(t)
	for i := 0; i < 5; i++ {
		m = act(m, "b", "b") // an offer and its clear: two saved actions each time
	}
	if len(m.undoStack) != 3 {
		t.Errorf("%d kept, want %d", len(m.undoStack), UndoDepth)
	}
	m = act(m, "N")
	if len(m.undoStack) != 0 {
		t.Errorf("a new session keeps the undo list")
	}
}

func TestUndoingAnAcceptWithdrawsTheGigRecord(t *testing.T) {
	m, path := gigModel(t)
	m.setName = ""
	if err := m.saveTo("today"); err != nil {
		t.Fatal(err)
	}
	clockAt(&m, 16, 10)
	m = act(m, "B")
	if lines := gigLines(t, path); len(lines) != 1 || lines[0].Deleted {
		t.Fatalf("setup: %+v", lines)
	}
	m = typeInto(m, "U")
	lines := gigLines(t, path)
	if m.routes[0].Accepted() || len(lines) != 2 || !lines[1].Deleted || lines[1].ID != lines[0].ID {
		t.Errorf("accepted %v, lines %+v: want the accept undone and a tombstone", m.routes[0].Accepted(), lines)
	}
}
