package main

import (
	"io"
	"math/rand"
	"testing"
)

func TestSeedDev(t *testing.T) {
	ss := newSession(t)
	ss.cur = at(0).AddDate(0, 0, 30) // any day: the data is relative
	if err := seedDev(ss.s, ss.cur, rand.New(rand.NewSource(1)), io.Discard); err != nil {
		t.Fatal(err)
	}
	ss.m.reload()
	if ss.m.session == nil || len(ss.m.entries) == 0 {
		t.Fatal("expected an open session with entries")
	}
	ss.press("tab")
	h := ss.m.hist
	days, perDay, carriers := map[string]int{}, map[int]bool{}, map[string]bool{}
	for _, r := range h.Rows {
		days[r.Session.StartedAt.Local().Format("2006-01-02")]++
		carriers[r.Carrier] = true
		if r.Session.EndedAt == nil || r.Summary.GrossCents < 0 {
			t.Errorf("bad row %+v", r)
		}
	}
	for _, n := range days {
		perDay[n] = true
	}
	if len(h.Rows) < 10 || len(days) >= seedDays || len(days) < 5 {
		t.Errorf("%d sessions on %d days of %d", len(h.Rows), len(days), seedDays)
	}
	if !perDay[1] || !perDay[2] || !perDay[3] || perDay[4] {
		t.Errorf("sessions per day = %v, want 1 to 3", perDay)
	}
	if !carriers["roadie"] || !carriers["doordash"] {
		t.Errorf("carriers = %v", carriers)
	}
	withBreak := 0
	for _, r := range h.Rows {
		if r.Summary.BreakSec > 0 {
			withBreak++
			if r.Summary.BreakSec > 30*60 {
				t.Errorf("break of %d s is over 30 minutes", r.Summary.BreakSec)
			}
		}
	}
	if withBreak == 0 || withBreak > len(h.Rows)/2 {
		t.Errorf("%d of %d sessions have a break; want some, but a minority", withBreak, len(h.Rows))
	}
	if err := seedDev(ss.s, ss.cur, rand.New(rand.NewSource(1)), io.Discard); err == nil {
		t.Error("seeding a non-empty database should fail")
	}
}
