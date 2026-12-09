package core

import (
	"strings"
	"testing"
	"time"
)

var aT0 = time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)

func aAt(min int) time.Time { return aT0.Add(time.Duration(min) * time.Minute) }
func aS(v string) *string   { return &v }
func aF(v float64) *float64 { return &v }

func aEntry(min int, action string, odo float64) Entry {
	return Entry{ID: NewID(), OccurredAt: aAt(min), Action: action, Odometer: aF(odo), Carrier: aS("roadie")}
}

func aSession() Session {
	return Session{ID: NewID(), StartedAt: aAt(0), StartOdometer: aF(100), Carrier: aS("roadie")}
}

func TestFindGapsGuessesDelayWithAJobInHandAndAClosureNote(t *testing.T) {
	p := aEntry(10, ActionPickup, 105)
	d := aEntry(130, ActionDelivery, 107)
	d.Note = aS("I-95 closed, stuck")
	gaps := FindGaps(aSession(), []Entry{p, d})
	if len(gaps) != 1 || gaps[0].Index != 1 || gaps[0].Minutes != 120 || gaps[0].Miles != 2 || gaps[0].Undelivered != 1 {
		t.Fatalf("gaps = %+v", gaps)
	}
	if g := gaps[0].Guess; g.Kind != "delay" || g.Conf != 90 {
		t.Errorf("guess = %+v, want delay 90", g)
	}
}

func TestFindGapsSkipsShortStretchesAndOpenBreaks(t *testing.T) {
	b := aEntry(10, ActionBreak, 105)
	next := aEntry(200, ActionPickup, 105) // a break with no end runs to here: not a gap by itself
	short := aEntry(250, ActionDelivery, 106)
	if gaps := FindGaps(aSession(), []Entry{b, next, short}); len(gaps) != 0 {
		t.Fatalf("gaps = %+v, want none", gaps)
	}
	// A decided short stretch stays listed.
	short.GapKind = aS("waiting")
	if gaps := FindGaps(aSession(), []Entry{b, next, short}); len(gaps) != 1 {
		t.Fatalf("a decided gap should stay listed, got %+v", gaps)
	}
}

func TestGuessGapWithNoJob(t *testing.T) {
	cases := []struct {
		g    Gap
		kind string
	}{
		{Gap{Minutes: 300, Miles: 0.5}, GapOff},
		{Gap{Minutes: 100, Miles: 12}, "relocating"},
		{Gap{Minutes: 100, Miles: 1}, "waiting"},
		{Gap{Minutes: 100, Miles: 5}, "waiting"},
	}
	for _, c := range cases {
		if got := GuessGap(c.g).Kind; got != c.kind {
			t.Errorf("%+v guessed %s, want %s", c.g, got, c.kind)
		}
	}
}

func TestExpenseTarget(t *testing.T) {
	p1 := aEntry(1, ActionPickup, 100)
	p1.Vendor = aS("Nando's")
	d1 := aEntry(2, ActionDelivery, 101)
	if got := ExpenseTarget([]Entry{p1, d1}, 0); got != 1 {
		t.Errorf("one delivery after the pickup: target %d, want 1", got)
	}
	// Stacked pickups: the delivery with the same vendor.
	p2 := aEntry(3, ActionPickup, 102)
	p2.Vendor = aS("Other")
	d2 := aEntry(4, ActionDelivery, 103)
	d2.Vendor = aS(" nando's ")
	d3 := aEntry(5, ActionDelivery, 104)
	d3.Vendor = aS("Other")
	if got := ExpenseTarget([]Entry{p1, p2, d2, d3}, 0); got != 2 {
		t.Errorf("stacked, same vendor: target %d, want 2", got)
	}
	if got := ExpenseTarget([]Entry{p1, p2, d2, d3}, 1); got != 3 {
		t.Errorf("stacked, same vendor: target %d, want 3", got)
	}
	// Unclear: two deliveries follow and no vendor.
	q := aEntry(1, ActionPickup, 100)
	if got := ExpenseTarget([]Entry{q, aEntry(2, ActionDelivery, 101), aEntry(3, ActionDelivery, 102)}, 0); got != -1 {
		t.Errorf("unclear: target %d, want -1", got)
	}
}

func TestCheckRules(t *testing.T) {
	s := aSession()
	s.Carrier = nil
	p := aEntry(10, ActionPickup, 105)
	p.Carrier = nil // no carrier on the pickup or the session
	p.ExpenseCents, p.ExpenseKind = 300, aS("toll")
	d := aEntry(5, ActionDelivery, 90) // earlier than the pickup, odometer below it
	d.Carrier = nil
	got := Check(s, []Entry{p, d})
	var texts []string
	for _, f := range got {
		texts = append(texts, f.Text)
	}
	all := strings.Join(texts, "|")
	for _, want := range []string{"a pickup needs a carrier", "expense on a pickup: move it to its delivery (row 2)", "is before the row above", "odometer 90.0 is below", "no carrier: it helps"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in %q", want, all)
		}
	}
	for _, f := range got {
		if strings.HasPrefix(f.Text, "no carrier") && !f.Warning {
			t.Errorf("a delivery without a carrier is only a warning")
		}
	}
}

func TestAnalyzeCountsUndecidedGapsAndFollowUps(t *testing.T) {
	p := aEntry(10, ActionPickup, 105)
	p.FollowUp = aS("assign the toll")
	d := aEntry(200, ActionDelivery, 106)
	a := Analyze(aSession(), []Entry{p, d}, aAt(300))
	if a.Undecided != 1 || a.FollowUps != 1 || len(a.Gaps) != 1 {
		t.Errorf("analysis = undecided %d, follow-ups %d, gaps %d", a.Undecided, a.FollowUps, len(a.Gaps))
	}
	if a.Summary.DurationSec != 300*60 {
		t.Errorf("summary duration = %d", a.Summary.DurationSec)
	}
}

func TestACancelWithAPickupInHandExpectsAReturn(t *testing.T) {
	s := aSession()
	p := aEntry(10, ActionPickup, 105)
	c := aEntry(20, ActionCancel, 110)
	has := func(es []Entry) bool {
		for _, f := range Check(s, es) {
			if strings.Contains(f.Text, "expected a return") {
				return true
			}
		}
		return false
	}
	if !has([]Entry{p, c}) {
		t.Error("a cancel after a pickup, with no return, should be questioned")
	}
	if has([]Entry{p, c, aEntry(30, ActionReturn, 115)}) {
		t.Error("a return after the cancel answers it")
	}
	if has([]Entry{c}) {
		t.Error("a cancel before any pickup needs no return")
	}
}

func TestAnExpenseEntryOnAPickupIsQuestioned(t *testing.T) {
	p := aEntry(10, ActionPickup, 105)
	d := aEntry(20, ActionDelivery, 110)
	x := aEntry(10, ActionExpense, 0)
	x.Odometer, x.ExpenseCents, x.EntryID = nil, 400, &p.ID
	if !ExpenseOnPickup([]Entry{p, d, x}, 0) || ExpenseOnPickup([]Entry{p, d, x}, 1) {
		t.Error("only the pickup that has an expense is questioned")
	}
	x.EntryID = &d.ID
	if ExpenseOnPickup([]Entry{p, d, x}, 0) {
		t.Error("an expense on the delivery is fine")
	}
}

func TestSuspectGapsNeedALongStretchWithNothingInHand(t *testing.T) {
	es := []Entry{
		aEntry(10, ActionPickup, 105),
		aEntry(40, ActionDelivery, 110),  // delivered: nothing in hand
		aEntry(200, ActionPickup, 130),   // 160 min later: suspect
		aEntry(400, ActionDelivery, 140), // 200 min, but a pickup is in hand: not suspect
		aEntry(450, ActionDelivery, 150), // 50 min: short
	}
	got := SuspectGaps(es)
	if len(got) != 1 || got[0] != 2 {
		t.Errorf("suspect gaps = %v, want [2]", got)
	}
}

func TestAStartOrEndTakenFromTheEntriesIsAFindingUntilConfirmed(t *testing.T) {
	s := aSession()
	es := []Entry{aEntry(10, ActionPickup, 105)}
	has := func(sub string) bool {
		for _, f := range Check(s, es) {
			if strings.Contains(f.Text, sub) && f.Warning {
				return true
			}
		}
		return false
	}
	if has("no start") || has("no end") {
		t.Error("a start and end as written are not findings")
	}
	s.StartFrom, s.EndFrom = aS(FromFirstEntry), aS(FromLastEntry)
	if !has("no start") || !has("no end") {
		t.Error("a start or end set from the entries should be a finding")
	}
}
