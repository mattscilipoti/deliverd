package core

import (
	"testing"
	"time"
)

func fp(v float64) *float64 { return &v }

func tripEntry(min int, odo *float64, action string) Entry {
	return Entry{ID: action + time.Duration(min).String(), OccurredAt: time.Date(2026, 11, 19, 9, min, 0, 0, time.UTC), Odometer: odo, Action: action}
}

func TestTripsRunFromReadingToReadingAndEstimateMissingOnes(t *testing.T) {
	s := Session{StartOdometer: fp(100)}
	es := []Entry{
		tripEntry(10, fp(105), ActionPickup),
		tripEntry(20, nil, ActionDelivery), // the reading was skipped
		tripEntry(30, fp(120), ActionDelivery),
		tripEntry(35, nil, ActionExpense),    // a toll: not a place
		tripEntry(40, fp(118), ActionReturn), // misread backwards
	}
	es[3].EntryID = &es[2].ID
	es[3].ExpenseCents = 450
	trips := TripsOf(s, es)
	if len(trips) != 4 {
		t.Fatalf("%d trips, want 4 (the expense is not a stop)", len(trips))
	}
	if trips[0].From != nil || trips[0].Miles == nil || *trips[0].Miles != 5 {
		t.Errorf("first trip starts at the session start: %+v", trips[0])
	}
	if !trips[1].Complete() || !trips[2].Complete() || !trips[1].Estimated || !trips[2].Estimated || *trips[1].Miles != 7.5 {
		t.Errorf("a missing reading is estimated from the time and the trip says so: %+v %+v", trips[1], trips[2])
	}
	if trips[0].Estimated {
		t.Errorf("the first trip uses written readings only")
	}
	if len(trips[2].Expenses) != 1 || trips[2].ExpenseCents() != 450 {
		t.Errorf("the toll belongs to the trip that ended at its delivery: %+v", trips[2].Expenses)
	}
	if trips[3].Complete() {
		t.Errorf("a backwards reading leaves the trip incomplete")
	}
	if trips[3].From == nil || trips[3].From.Action != ActionDelivery {
		t.Errorf("last trip begins at the delivery, not at the expense")
	}
}

func TestSessionCategoryGuess(t *testing.T) {
	cases := []struct {
		name    string
		actions []string
		want    string
	}{
		{"deliveries, a break and a gas stop, ending at home", []string{ActionPickup, ActionDelivery, ActionBreak, ActionGas, ActionPickup, ActionDelivery, ActionReturn, ActionHome}, CategoryBusiness},
		{"starts at home", []string{ActionHome, ActionPickup, ActionDelivery}, CategoryUnknown},
		{"home in the middle", []string{ActionPickup, ActionDelivery, ActionHome, ActionPickup, ActionDelivery}, CategoryUnknown},
		{"ends on a break", []string{ActionPickup, ActionDelivery, ActionBreak}, CategoryUnknown},
		{"nothing", nil, CategoryUnknown},
	}
	for _, c := range cases {
		var es []Entry
		for i, a := range c.actions {
			es = append(es, tripEntry(i, nil, a))
		}
		if g := GuessSessionCategory(es); g.Category != c.want {
			t.Errorf("%s: %s (%s), want %s", c.name, g.Category, g.Why, c.want)
		}
	}
}

func TestAnOfferWithOnlyATimeGetsAnEstimatedReadingAndTheRawEntryIsUntouched(t *testing.T) {
	s := Session{StartedAt: time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC), StartOdometer: fp(100)}
	es := []Entry{
		tripEntry(10, nil, ActionAccepted),   // accepted at 09:10, no reading
		tripEntry(30, fp(110), ActionPickup), // 09:30 at 110
	}
	got := Estimates(s, es)
	if len(got) != 1 || got[0].Index != 0 || got[0].Odometer != 103.3 || got[0].Why == "" {
		t.Fatalf("estimates = %+v (one third of the way from 100 at 09:00 to 110 at 09:30 is 103.3)", got)
	}
	if es[0].Odometer != nil {
		t.Error("the raw entry must not be changed")
	}
	// Nothing to go on after the entry: no estimate.
	if got := Estimates(s, es[:1]); len(got) != 0 {
		t.Errorf("no reading after it, so no estimate: %+v", got)
	}
}
