// Tests for summarize: the same cases as triplog/api/summary_test.go, which is the shared spec for
// the Go, TUI and mobile ports of the rate math.

package main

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
		{OccurredAt: at(60), Action: ActionDeliver, Odometer: f(1025), PayCents: 1500},
		{OccurredAt: at(90), Action: ActionBreak, Odometer: f(1025)},
		{OccurredAt: at(120), Action: ActionGas, Odometer: f(1026), ExpenseCents: 2000},
		{OccurredAt: at(180), Action: ActionDeliver, Odometer: f(1050), PayCents: 2500},
		{OccurredAt: at(240), Action: ActionHome, Odometer: f(1060)},
	}
	got := summarize(s, entries, at(999))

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
	got := summarize(s, []Entry{{OccurredAt: at(30), Action: ActionDeliver, PayCents: 1000}}, at(120))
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
	got := summarize(s, []Entry{{OccurredAt: at(40), Action: ActionBreak}}, at(999))
	if got.BreakSec != 20*60 {
		t.Errorf("break = %d, want 1200", got.BreakSec)
	}
}

func TestSummarizeNoRatesWithoutDenominator(t *testing.T) {
	s := Session{StartedAt: t0}
	got := summarize(s, nil, t0) // zero duration, no odometer
	if got.GrossPerHour != nil || got.NetPerHour != nil || got.GrossPerMile != nil || got.NetPerMile != nil {
		t.Errorf("expected nil rates, got %+v", got)
	}
}

func TestSummarizeOdometerOnSessionOnly(t *testing.T) {
	end := at(60)
	s := Session{StartedAt: t0, EndedAt: &end, StartOdometer: f(500), EndOdometer: f(542.5)}
	if got := summarize(s, nil, at(60)); got.Miles != 42.5 {
		t.Errorf("miles = %v", got.Miles)
	}
}
