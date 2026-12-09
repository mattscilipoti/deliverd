package main

import (
	"io"
	"math/rand"
	"testing"

	"triplog/core"
)

func TestSeedDev(t *testing.T) {
	ss := newSession(t)
	ss.cur = at(0).AddDate(0, 0, 30) // any day: the data is relative
	if err := seedDev(ss.s, ss.cur, rand.New(rand.NewSource(1)), io.Discard, nil); err != nil {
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
		if r.Summary.Miles > r.Session.EndedAt.Sub(r.Session.StartedAt).Hours()*20.5 {
			t.Errorf("session with %.0f miles in %s", r.Summary.Miles, r.Session.EndedAt.Sub(r.Session.StartedAt))
		}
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
	exp, err := core.BuildExpenses(ss.s)
	if err != nil {
		t.Fatal(err)
	}
	if exp.Count[core.Received] == 0 || exp.Count[core.ToRequest] == 0 || len(exp.ToProcess) == 0 {
		t.Errorf("expense states: %v", exp.Count)
	}
	kinds := map[string]bool{}
	for _, e := range exp.All {
		kinds[expenseKind(e)] = true
		if k := expenseKind(e); k == "toll" && (e.ExpenseCents < 200 || e.ExpenseCents > 1000) || k == "parking" && (e.ExpenseCents < 300 || e.ExpenseCents > 3000) {
			t.Errorf("%s of %d cents is outside its range", k, e.ExpenseCents)
		}
		if e.ReimbursedAt != nil && (e.ReimbursedAt.After(ss.cur) || e.RequestedAt == nil || e.RequestedAt.After(*e.ReimbursedAt)) {
			t.Errorf("bad dates: %+v", e)
		}
	}
	for _, e := range exp.All {
		if e.Action == ActionExpense && (e.EntryID == nil || exp.Entries[*e.EntryID].ID == "") {
			t.Errorf("an entry expense with no entry: %+v", e)
		}
		if e.Action == ActionGas && !e.NotReimbursable {
			t.Errorf("seeded gas should not be reimbursable: %+v", e)
		}
	}
	if !kinds["gas"] || !kinds["toll"] || !kinds["parking"] {
		t.Errorf("expense kinds seeded: %v", kinds)
	}
	if err := seedDev(ss.s, ss.cur, rand.New(rand.NewSource(1)), io.Discard, nil); err == nil {
		t.Error("seeding a non-empty database should fail")
	}
	asked := 0
	if err := seedDev(ss.s, ss.cur, rand.New(rand.NewSource(1)), io.Discard, func(int) bool { asked++; return false }); err == nil || asked != 1 {
		t.Errorf("a no should leave it alone: err=%v asked=%d", err, asked)
	}
	before := len(h.Rows)
	var n int
	if err := seedDev(ss.s, ss.cur, rand.New(rand.NewSource(2)), io.Discard, func(c int) bool { n = c; return true }); err != nil {
		t.Fatal(err)
	}
	if n != before+1 { // the finished sessions and the open one
		t.Errorf("asked about %d sessions, want %d", n, before+1)
	}
	ss.m.reload()
	ss.press("esc")
	ss.m.openHistory()
	open, _ := ss.s.OpenSessions()
	if len(open) != 1 || len(ss.m.hist.Rows) == 0 {
		t.Errorf("after replacing: %d open, %d finished", len(open), len(ss.m.hist.Rows))
	}
}
