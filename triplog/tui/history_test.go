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
		if err := ss.s.PutEntry(Entry{ID: NewID(), SessionID: id, OccurredAt: start.Add(time.Hour), Action: ActionDeliver, PayCents: pay}); err != nil {
			t.Fatal(err)
		}
	}
	ss.press("tab")
	v := ss.m.View()
	for _, want := range []string{"History", "By carrier", "roadie", "All", "$91.00", "30.0 mi", "Day ", " session", "Started", "Ended", "tab/esc back"} {
		if !strings.Contains(v, want) {
			t.Errorf("history lacks %q:\n%s", want, v)
		}
	}
	ss.press("down")
	if ss.m.histCursor != 1 {
		t.Errorf("cursor = %d", ss.m.histCursor)
	}
	ss.press("tab")
	if ss.m.mode != modeView {
		t.Errorf("tab should return to the session")
	}
}
