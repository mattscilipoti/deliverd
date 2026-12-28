package main

import (
	"strings"
	"testing"
	"time"
)

func TestHistoryTab(t *testing.T) {
	ss := newSession(t)
	ss.press("tab")
	if !strings.Contains(ss.m.View(), "no finished sessions") {
		t.Fatalf("empty history:\n%s", ss.m.View())
	}
	ss.press("esc")

	pay := 4550
	roadie := "roadie"
	for i, id := range []string{"11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"} {
		start := at(i * 600)
		e := start.Add(3 * time.Hour)
		if err := ss.s.PutSession(Session{ID: id, StartedAt: start, EndedAt: &e, StartOdometer: f(100), EndOdometer: f(130), Carrier: &roadie}); err != nil {
			t.Fatal(err)
		}
		if err := ss.s.PutEntry(Entry{ID: NewID(), SessionID: id, OccurredAt: start.Add(time.Hour), Action: ActionDelivery, PayCents: pay}); err != nil {
			t.Fatal(err)
		}
	}
	reason := "no-show"
	if err := ss.s.PutEntry(Entry{ID: NewID(), SessionID: "22222222-2222-4222-8222-222222222222", OccurredAt: at(600 + 90), Action: ActionCancel,
		Vendor: sp("CVS"), Reason: &reason, PayCents: 500}); err != nil {
		t.Fatal(err)
	}
	ss.press("tab")
	v := ss.m.View()
	for _, want := range []string{"Canc", "Expenses", "Notes", "expenses $", "✗1", "1 canceled", "✗ Canceled", "CVS, no-show, fee $5.00", "History", "By carrier", "roadie", "All", "$96.00", "30.0 mi", "Day ", " session", "roadie · 1 delivery", "From ", ": Dur: 3h 00m - 0m (break) = 3h 00m (Net)", "First origin: ", "Final Destination: ", "Deliv", "esc back"} {
		if !strings.Contains(v, want) {
			t.Errorf("history lacks %q:\n%s", want, v)
		}
	}
	ss.press("down")
	if ss.m.histCursor != 1 {
		t.Errorf("cursor = %d", ss.m.histCursor)
	}
	ss.press("tab")
	if ss.m.mode != modeExpenses {
		t.Errorf("tab from history should open the expenses screen")
	}
	ss.press("tab")
	if ss.m.mode != modeAnalysis {
		t.Errorf("tab from expenses should open the analysis")
	}
	ss.press("tab")
	if ss.m.mode != modeSync {
		t.Errorf("tab from analysis should open the sync page")
	}
	ss.press("tab")
	if ss.m.mode != modeAbout {
		t.Fatalf("tab from the sync page: mode %v, want about", ss.m.mode)
	}
	ss.press("tab")
	if ss.m.mode != modeView {
		t.Errorf("tab from the about page should return to the session")
	}
}

func TestHistoryScrollsWithTheTopKeptInPlace(t *testing.T) {
	ss := newSession(t)
	roadie := "roadie"
	for i := 0; i < 30; i++ {
		start := at(i * 300)
		end := start.Add(2 * time.Hour)
		if err := ss.s.PutSession(Session{ID: NewID(), StartedAt: start, EndedAt: &end, Carrier: &roadie}); err != nil {
			t.Fatal(err)
		}
	}
	ss.m.height = 30
	ss.press("tab")
	lines := func() int { return strings.Count(ss.m.View(), "\n") + 1 } // the renderer counts the empty line after the last newline
	if n := lines(); n > 30 {
		t.Fatalf("view is %d lines in a 30-line window:\n%s", n, ss.m.View())
	}
	v := ss.m.View()
	if !strings.Contains(v, "1-") || !strings.Contains(v, "of 30 ↓") || strings.Contains(v, "\n  30  ") {
		t.Errorf("first page:\n%s", v)
	}
	for i := 0; i < 29; i++ {
		ss.press("down")
	}
	v = ss.m.View()
	if lines() > 30 || !strings.Contains(v, "> 30  ") || !strings.Contains(v, "By carrier") || !strings.Contains(v, "↑") {
		t.Errorf("last page (cursor at 30):\n%s", v)
	}
	ss.press("home")
	if ss.m.histCursor != 0 || !strings.Contains(ss.m.View(), "> ") {
		t.Errorf("home did not return to the first row")
	}
	ss.m.height = 0 // size unknown: show every row
	if !strings.Contains(ss.m.View(), "\n  30  ") {
		t.Error("with no window size every row should show")
	}
}

func TestDropState(t *testing.T) {
	for _, c := range []struct{ place, home, want string }{
		{"CVS, Bowie, MD", "MD", "CVS, Bowie"},
		{"Alexandria, VA", "MD", "Alexandria, VA"},
		{"Bowie, MD", "", "Bowie, MD"},
		{"CVS", "MD", "CVS"},
		{"", "MD", ""},
	} {
		if got := dropState(c.place, c.home); got != c.want {
			t.Errorf("dropState(%q, %q) = %q, want %q", c.place, c.home, got, c.want)
		}
	}
}

func TestTheTitleCarriesARedBarOnDevelopmentData(t *testing.T) {
	ss := newSession(t)
	if strings.Contains(ss.m.View(), "DEV DATA") {
		t.Error("real data must not say DEV DATA")
	}
	ss.m.dev = true
	first := strings.SplitN(ss.m.View(), "\n", 2)[0]
	if !strings.Contains(first, "triplog") || !strings.Contains(first, "DEV DATA") || strings.Index(first, "triplog") > strings.Index(first, "DEV DATA") {
		t.Errorf("the bar belongs on the title line, after triplog: %q", first)
	}
}
