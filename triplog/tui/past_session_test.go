// Tests for opening a finished session from History and correcting it. Made-up data only.

package main

import (
	"context"
	"strings"
	"testing"
)

// pastSession is a session from 9:00 to 11:00 with a pickup at 9:30, opened from History at 15:00.
func pastSession(t *testing.T) *session {
	ss := newSession(t)
	ss.press("s", "enter") // start 9:00
	ss.at(30)
	ss.press("p", "enter")
	ss.at(120)
	ss.press("S", "enter") // end 11:00
	ss.at(360)
	ss.press("tab", "enter")
	if !ss.m.reviewing() || ss.m.session == nil || len(ss.m.entries) != 1 {
		t.Fatalf("not reviewing: %+v", ss.m.session)
	}
	return ss
}

func (ss *session) replace(with string) {
	for range 40 {
		ss.press("backspace")
	}
	ss.typ(with)
}

func (ss *session) storedSession(t *testing.T) Session {
	t.Helper()
	all, err := ss.s.EndedSessions()
	if err != nil || len(all) != 1 {
		t.Fatalf("sessions: %v %v", all, err)
	}
	return all[0]
}

func TestAPastSessionsEntryCanBeEditedAndEscReturnsToHistory(t *testing.T) {
	ss := pastSession(t)
	if v := ss.m.View(); !strings.Contains(v, "from history") || !strings.Contains(v, "esc back to history") {
		t.Fatalf("view:\n%s", v)
	}
	ss.press("e", "tab", "tab") // action, carrier, vendor
	ss.typ("CVS")
	ss.press("enter")
	got, _ := ss.s.Entries(ss.m.session.ID)
	if len(got) != 1 || got[0].Vendor == nil || *got[0].Vendor != "CVS" || !got[0].OccurredAt.Equal(at(30)) {
		t.Fatalf("entry = %+v (%s)", got, ss.m.status)
	}
	ss.press("esc")
	if ss.m.mode != modeHistory || ss.m.reviewing() || ss.m.session != nil {
		t.Fatalf("mode %v, session %+v", ss.m.mode, ss.m.session)
	}
}

func TestANewEntryInAPastSessionBelongsToThatTimeNotNow(t *testing.T) {
	ss := pastSession(t)
	ss.m.obd = func(context.Context) (float64, error) { t.Fatal("the car was read"); return 0, nil }
	miles := 5000.0
	ss.m.obdMiles = &miles // an earlier reading of the car
	ss.press("d")
	if ss.m.odo.Value() != "" || !ss.m.whenAt.Equal(at(120)) {
		t.Fatalf("defaults: odometer %q, time %v; want blank and the session's end", ss.m.odo.Value(), ss.m.whenAt)
	}
	ss.press("up")
	ss.replace(at(150).Local().Format("3:04 PM")) // half an hour after the end
	ss.press("enter")
	if ss.m.mode != modeEntry || !strings.Contains(ss.m.status, "outside the session") {
		t.Fatalf("a time after the end was taken: %q", ss.m.status)
	}
	ss.replace(at(45).Local().Format("3:04 PM"))
	ss.press("enter")
	if len(ss.m.entries) != 2 || !ss.m.entries[1].OccurredAt.Equal(at(45)) {
		t.Fatalf("entries = %+v (%s)", ss.m.entries, ss.m.status)
	}
	ss.press("h", "enter")
	if ss.m.mode != modeView {
		t.Fatalf("logging home in a finished session asked to end it: mode %v", ss.m.mode)
	}
	ss.press("x", "y")
	if got, _ := ss.s.Entries(ss.m.session.ID); len(got) != 2 {
		t.Fatalf("delete: %d entries", len(got))
	}
}

func TestSessionDetailsCanBeCorrected(t *testing.T) {
	ss := pastSession(t)
	before := ss.storedSession(t)
	ss.press("s", "tab") // end
	ss.replace(at(150).Local().Format(sessionTimeLayout))
	ss.press("tab")
	ss.typ("1000")
	ss.press("tab")
	ss.replace("1042")
	ss.press("tab", "right", "tab")
	ss.typ("Prius v")
	ss.press("tab")
	ss.typ("23.50")
	ss.press("enter")
	s := ss.storedSession(t)
	if ss.m.mode != modeView || !s.StartedAt.Equal(before.StartedAt) || !s.EndedAt.Equal(at(150)) || *s.StartOdometer != 1000 ||
		*s.EndOdometer != 1042 || s.Carrier == nil || s.Vehicle == nil || *s.Vehicle != "Prius v" || s.PayCents != 2350 {
		t.Fatalf("session = %+v (%s)", s, ss.m.status)
	}
}

func TestSessionDetailsThatMakeNoSenseAreRefused(t *testing.T) {
	ss := pastSession(t)
	before := ss.storedSession(t)
	for _, c := range []struct {
		field         int
		value, reason string
	}{
		{1, at(15).Local().Format(sessionTimeLayout), "after the end"},
		{0, at(60).Local().Format(sessionTimeLayout), "before the start"},
		{1, at(-60).Local().Format(sessionTimeLayout), "end after it starts"},
		{1, at(600).Local().Format(sessionTimeLayout), "in the future"},
		{6, "lots", ""},
	} {
		ss.press("s")
		for range c.field {
			ss.press("tab")
		}
		ss.replace(c.value)
		ss.press("enter")
		if ss.m.mode != modeSession || !strings.Contains(ss.m.status, c.reason) || ss.m.status == "" {
			t.Errorf("field %d = %q: mode %v, status %q", c.field, c.value, ss.m.mode, ss.m.status)
		}
		ss.press("esc")
	}
	if after := ss.storedSession(t); !after.EndedAt.Equal(*before.EndedAt) || !after.StartedAt.Equal(before.StartedAt) || after.PayCents != 0 {
		t.Fatalf("something was saved: %+v", after)
	}
}

func TestTheOpenSessionsFormHasNoEndAndKeepsItOpen(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "s")
	if v := ss.m.View(); ss.m.mode != modeSession || strings.Contains(v, "End odometer") {
		t.Fatalf("mode %v:\n%s", ss.m.mode, v)
	}
	ss.press("tab")
	ss.typ("900")
	ss.press("enter")
	if ss.m.session == nil || ss.m.session.EndedAt != nil || *ss.m.session.StartOdometer != 900 {
		t.Fatalf("session = %+v (%s)", ss.m.session, ss.m.status)
	}
}

func TestAReviewedSessionDeletedElsewhereIsLeft(t *testing.T) {
	ss := pastSession(t)
	if err := ss.s.DeleteSession(ss.m.session.ID); err != nil {
		t.Fatal(err)
	}
	ss.m.reload()
	if ss.m.reviewing() || ss.m.session != nil || !strings.Contains(ss.m.status, "deleted") {
		t.Fatalf("review %q, status %q", ss.m.reviewID, ss.m.status)
	}
}

// emptyPast is a finished session with no entries, with History open on it.
func emptyPast(t *testing.T) *session {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.at(60)
	ss.press("S", "enter")
	ss.press("tab")
	return ss
}

func (ss *session) count(t *testing.T) int {
	t.Helper()
	all, err := ss.s.EndedSessions()
	if err != nil {
		t.Fatal(err)
	}
	open, err := ss.s.OpenSessions()
	if err != nil {
		t.Fatal(err)
	}
	return len(all) + len(open)
}

func TestAnEmptySessionCanBeDeletedFromHistoryOrItsScreenAfterAYes(t *testing.T) {
	ss := emptyPast(t)
	ss.press("x")
	if v := ss.m.View(); !strings.Contains(v, "Delete the empty session") {
		t.Fatalf("no question:\n%s", v)
	}
	ss.press("n")
	if ss.m.mode != modeHistory || ss.count(t) != 1 {
		t.Fatalf("a no: mode %v, %d sessions", ss.m.mode, ss.count(t))
	}
	ss.press("x", "y")
	if ss.m.mode != modeHistory || ss.count(t) != 0 || !strings.Contains(ss.m.View(), "no finished sessions") {
		t.Fatalf("a yes: mode %v, %d sessions:\n%s", ss.m.mode, ss.count(t), ss.m.View())
	}

	ss = emptyPast(t)
	ss.press("enter", "x", "y")
	if ss.m.mode != modeHistory || ss.m.reviewing() || ss.count(t) != 0 {
		t.Fatalf("from its screen: mode %v, %d sessions", ss.m.mode, ss.count(t))
	}

	ss = newSession(t)
	ss.press("s", "enter", "x", "y") // the open one
	if ss.m.mode != modeView || ss.m.session != nil || ss.count(t) != 0 {
		t.Fatalf("open: mode %v, %d sessions", ss.m.mode, ss.count(t))
	}
}

func TestASessionWithEntriesCannotBeDeleted(t *testing.T) {
	ss := pastSession(t)
	ss.press("esc", "x")
	if ss.m.mode != modeHistory || !strings.Contains(ss.m.status, "only an empty session") || ss.count(t) != 1 {
		t.Fatalf("mode %v, status %q", ss.m.mode, ss.m.status)
	}
}

func TestAnEntryArrivingBeforeTheYesKeepsTheSession(t *testing.T) {
	ss := emptyPast(t)
	ss.press("x")
	s := ss.m.doomed
	if err := ss.s.PutEntry(Entry{ID: NewID(), SessionID: s.ID, OccurredAt: at(5), Action: ActionPickup}); err != nil {
		t.Fatal(err)
	}
	ss.press("y")
	if ss.count(t) != 1 || !strings.Contains(ss.m.status, "has entries now") {
		t.Fatalf("%d sessions, status %q", ss.count(t), ss.m.status)
	}
}
