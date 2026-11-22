// Tests for summarize: the same cases as triplog/api/summary_test.go, which is the shared spec for
// the Go, TUI and mobile ports of the rate math.

package core

import (
	"math"
	"testing"
	"time"
)

var t0 = time.Date(2026, 10, 30, 9, 0, 0, 0, time.UTC)

func at(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }
func f(v float64) *float64 { return &v }

func approx(p *float64, want float64) bool {
	return p != nil && math.Abs(*p-want) < 1e-9
}

func TestSummarize(t *testing.T) {
	end := at(240) // 4h session
	s := Session{StartedAt: t0, EndedAt: &end, StartOdometer: f(1000)}
	entries := []Entry{
		{OccurredAt: at(30), Action: ActionPickup, Odometer: f(1010)},
		{OccurredAt: at(60), Action: ActionDelivery, Odometer: f(1025), PayCents: 1500},
		{OccurredAt: at(90), Action: ActionBreak, Odometer: f(1025)},
		{OccurredAt: at(120), Action: ActionGas, Odometer: f(1026), ExpenseCents: 2000},
		{OccurredAt: at(180), Action: ActionDelivery, Odometer: f(1050), PayCents: 2500},
		{OccurredAt: at(240), Action: ActionHome, Odometer: f(1060)},
	}
	got := Summarize(s, entries, at(999))

	if got.DurationSec != 4*3600 {
		t.Errorf("duration = %d", got.DurationSec)
	}
	if got.BreakSec != 30*60 {
		t.Errorf("break = %d, want 1800", got.BreakSec)
	}
	if got.ActiveSec != 4*3600-30*60 {
		t.Errorf("active = %d", got.ActiveSec)
	}
	if got.GrossCents != 4000 || got.ExpenseCents != 2000 || got.NetCents != 2000 {
		t.Errorf("money = %d/%d/%d", got.GrossCents, got.ExpenseCents, got.NetCents)
	}
	if got.Miles != 60 {
		t.Errorf("miles = %v", got.Miles)
	}
	if !approx(got.GrossPerHour, 10) || !approx(got.NetPerHour, 5) {
		t.Errorf("per hour = %v / %v", got.GrossPerHour, got.NetPerHour)
	}
	if !approx(got.GrossPerMile, 40.0/60) || !approx(got.NetPerMile, 20.0/60) {
		t.Errorf("per mile = %v / %v", got.GrossPerMile, got.NetPerMile)
	}
}

func TestSummarizeOpenSessionUsesNow(t *testing.T) {
	s := Session{StartedAt: t0}
	got := Summarize(s, []Entry{{OccurredAt: at(30), Action: ActionDelivery, PayCents: 1000}}, at(120))
	if got.DurationSec != 2*3600 {
		t.Errorf("duration = %d", got.DurationSec)
	}
	if !approx(got.GrossPerHour, 5) {
		t.Errorf("gross/h = %v", got.GrossPerHour)
	}
}

func TestSummarizeTrailingBreakRunsToEnd(t *testing.T) {
	end := at(60)
	s := Session{StartedAt: t0, EndedAt: &end}
	got := Summarize(s, []Entry{{OccurredAt: at(40), Action: ActionBreak}}, at(999))
	if got.BreakSec != 20*60 {
		t.Errorf("break = %d, want 1200", got.BreakSec)
	}
}

func TestSummarizeNoRatesWithoutDenominator(t *testing.T) {
	s := Session{StartedAt: t0}
	got := Summarize(s, nil, t0) // zero duration, no odometer
	if got.GrossPerHour != nil || got.NetPerHour != nil || got.GrossPerMile != nil || got.NetPerMile != nil {
		t.Errorf("expected nil rates, got %+v", got)
	}
}

func TestSummarizeOdometerOnSessionOnly(t *testing.T) {
	end := at(60)
	s := Session{StartedAt: t0, EndedAt: &end, StartOdometer: f(500), EndOdometer: f(542.5)}
	if got := Summarize(s, nil, at(60)); got.Miles != 42.5 {
		t.Errorf("miles = %v", got.Miles)
	}
}

// gapSession is a 4h session with two paid deliveries. The second pickup (at 150) can be marked as after a gap.
func gapSession(gap *string) (Session, []Entry) {
	end := at(240)
	s := Session{StartedAt: t0, EndedAt: &end, StartOdometer: f(1000)}
	return s, []Entry{
		{OccurredAt: at(30), Action: ActionPickup, Odometer: f(1010)},
		{OccurredAt: at(60), Action: ActionDelivery, Odometer: f(1025), PayCents: 2000},
		{OccurredAt: at(150), Action: ActionPickup, Odometer: f(1045), GapKind: gap},
		{OccurredAt: at(180), Action: ActionDelivery, Odometer: f(1060), PayCents: 3000},
	}
}

func TestSummarizeAGapLeavesOutItsTimeAndMiles(t *testing.T) {
	off := GapOff
	s, entries := gapSession(&off)
	got := Summarize(s, entries, at(999))
	if got.GapSec != 90*60 || got.GapMiles != 20 {
		t.Errorf("gap = %ds, %v mi; want 5400s, 20 mi (60 to 150 minutes, 1025 to 1045)", got.GapSec, got.GapMiles)
	}
	if got.DurationSec != 4*3600 || got.Miles != 40 {
		t.Errorf("duration %d (still the whole session), miles %v (60 less the 20 in the gap)", got.DurationSec, got.Miles)
	}
	if !approx(got.GrossPerHour, 20) || !approx(got.GrossPerMile, 50.0/40) { // $50 over 2.5 h and 40 mi
		t.Errorf("rates = %v / %v", got.GrossPerHour, got.GrossPerMile)
	}
	if got.ActiveSec != (240-90)*60 {
		t.Errorf("active = %d, want the session less the gap", got.ActiveSec)
	}
}

func TestSummarizeAGapMarkedWorkedChangesNothing(t *testing.T) {
	worked := "worked"
	s, entries := gapSession(&worked)
	got := Summarize(s, entries, at(999))
	if got.GapSec != 0 || got.GapMiles != 0 || got.Miles != 60 || !approx(got.GrossPerHour, 12.5) {
		t.Errorf("a gap confirmed as worked must count: %+v", got)
	}
	s, entries = gapSession(nil)
	if got := Summarize(s, entries, at(999)); got.GapSec != 0 || got.Miles != 60 {
		t.Errorf("an undecided gap must count: %+v", got)
	}
}

func TestSummarizeABreakWithAnEndStopsThere(t *testing.T) {
	end := at(240)
	s := Session{StartedAt: t0, EndedAt: &end}
	stop := at(90)
	got := Summarize(s, []Entry{
		{OccurredAt: at(60), Action: ActionBreak, EndedAt: &stop},
		{OccurredAt: at(150), Action: ActionPickup},
	}, at(999))
	if got.BreakSec != 30*60 {
		t.Errorf("break = %d, want 1800: the 60 minutes after it ended are ordinary session time", got.BreakSec)
	}
	if got.GapSec != 0 || got.ActiveSec != (240-30)*60 {
		t.Errorf("gap %d, active %d", got.GapSec, got.ActiveSec)
	}
}

func TestSummarizeAGapAfterABreakStartsWhereTheBreakEnds(t *testing.T) {
	off := GapOff
	end := at(240)
	s := Session{StartedAt: t0, EndedAt: &end}
	stop := at(90)
	got := Summarize(s, []Entry{
		{OccurredAt: at(60), Action: ActionBreak, EndedAt: &stop},
		{OccurredAt: at(150), Action: ActionPickup, GapKind: &off},
	}, at(999))
	if got.BreakSec != 30*60 || got.GapSec != 60*60 {
		t.Errorf("break %d, gap %d; want 1800 and 3600, with no minute counted twice", got.BreakSec, got.GapSec)
	}
	if got.ActiveSec != (240-30-60)*60 {
		t.Errorf("active = %d", got.ActiveSec)
	}
}

func TestSummarizeAGapAfterABreakWithNoEndAddsNothing(t *testing.T) {
	off := GapOff
	end := at(240)
	s := Session{StartedAt: t0, EndedAt: &end}
	got := Summarize(s, []Entry{
		{OccurredAt: at(60), Action: ActionBreak},
		{OccurredAt: at(150), Action: ActionPickup, GapKind: &off},
	}, at(999))
	if got.BreakSec != 90*60 || got.GapSec != 0 {
		t.Errorf("break %d, gap %d; a break with no end already runs to the next entry", got.BreakSec, got.GapSec)
	}
}

func TestSummarizeAnEntryNeverRunsIntoTheNextOne(t *testing.T) {
	end := at(240)
	s := Session{StartedAt: t0, EndedAt: &end}
	long := at(200)
	got := Summarize(s, []Entry{
		{OccurredAt: at(60), Action: ActionBreak, EndedAt: &long},
		{OccurredAt: at(150), Action: ActionPickup},
	}, at(999))
	if got.BreakSec != 90*60 {
		t.Errorf("break = %d, want 5400: an end past the next entry is cut at it", got.BreakSec)
	}
}

func TestSummarizeAGapOnTheFirstEntryStartsAtTheSessionStart(t *testing.T) {
	off := GapOff
	end := at(120)
	s := Session{StartedAt: t0, EndedAt: &end, StartOdometer: f(500)}
	got := Summarize(s, []Entry{{OccurredAt: at(45), Action: ActionPickup, Odometer: f(530), GapKind: &off, PayCents: 1500}}, at(999))
	if got.GapSec != 45*60 || got.GapMiles != 30 {
		t.Errorf("gap = %ds, %v mi; want 2700 s, 30 mi", got.GapSec, got.GapMiles)
	}
}

func TestSummarizeAGapWithoutOdometerReadingsLeavesMilesAlone(t *testing.T) {
	off := GapOff
	end := at(120)
	s := Session{StartedAt: t0, EndedAt: &end}
	got := Summarize(s, []Entry{
		{OccurredAt: at(10), Action: ActionPickup, Odometer: f(100)},
		{OccurredAt: at(90), Action: ActionPickup, GapKind: &off}, // no reading here
		{OccurredAt: at(100), Action: ActionDelivery, Odometer: f(140)},
	}, at(999))
	if got.GapMiles != 0 || got.Miles != 40 {
		t.Errorf("gap miles %v, miles %v; a gap with no reading removes no miles", got.GapMiles, got.Miles)
	}
}

func TestSummarizeNoHourlyRateWhenEveryHourIsAGap(t *testing.T) {
	off := GapOff
	end := at(60)
	s := Session{StartedAt: t0, EndedAt: &end}
	got := Summarize(s, []Entry{{OccurredAt: at(60), Action: ActionHome, GapKind: &off, PayCents: 500}}, at(999))
	if got.GapSec != 3600 || got.GrossPerHour != nil || got.NetPerHour != nil {
		t.Errorf("all time in a gap: gap %d, rates %v / %v; want none", got.GapSec, got.GrossPerHour, got.NetPerHour)
	}
}

func TestSummarizeWorkedGapKindsStayInTheRatesAndAreTotalled(t *testing.T) {
	end := at(240)
	s := Session{StartedAt: t0, EndedAt: &end, StartOdometer: f(1000)}
	waiting, relocating, delay := "waiting", "relocating", "delay"
	got := Summarize(s, []Entry{
		{OccurredAt: at(30), Action: ActionPickup, Odometer: f(1010), GapKind: &waiting},                  // 0 to 30: waiting for a job
		{OccurredAt: at(60), Action: ActionDelivery, Odometer: f(1025), PayCents: 2000},                   //
		{OccurredAt: at(150), Action: ActionPickup, Odometer: f(1045), GapKind: &relocating},              // 60 to 150: driving to the next job
		{OccurredAt: at(180), Action: ActionDelivery, Odometer: f(1060), PayCents: 3000, GapKind: &delay}, // 150 to 180: stuck with the job
	}, at(999))
	if got.WaitingSec != 30*60 || got.RelocatingSec != 90*60 || got.DelaySec != 30*60 {
		t.Errorf("waiting %d, relocating %d, delay %d; want 1800, 5400, 1800", got.WaitingSec, got.RelocatingSec, got.DelaySec)
	}
	if got.GapSec != 0 || got.GapMiles != 0 || got.Miles != 60 {
		t.Errorf("only off is left out; gap %ds %v mi, miles %v", got.GapSec, got.GapMiles, got.Miles)
	}
	if !approx(got.GrossPerHour, 12.5) || !approx(got.GrossPerMile, 50.0/60) {
		t.Errorf("rates = %v / %v; every worked kind must stay in", got.GrossPerHour, got.GrossPerMile)
	}
}
