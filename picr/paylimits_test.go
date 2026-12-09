package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

// restoreLimits puts the pay limits back after a test that applies others.
func restoreLimits(t *testing.T) {
	t.Helper()
	was := CurrentPayLimits()
	t.Cleanup(was.Apply)
}

func paysOf(pays ...float64) []Route {
	var rs []Route
	for _, p := range pays {
		rs = append(rs, Route{Pay: p})
	}
	return rs
}

func TestComputePayLimits(t *testing.T) {
	restoreLimits(t)
	var pays []float64
	for i := 0; i < 25; i++ {
		pays = append(pays, 10+float64(i)*5) // 10 to 130
	}
	pays = append(pays, 1111.19, 0.5) // a typo and a stray: outside the limits in force, so not counted
	now := time.Date(2027, 5, 16, 0, 0, 0, 0, time.UTC)
	l, err := ComputePayLimits(paysOf(pays...), now)
	if err != nil {
		t.Fatal(err)
	}
	// high 130 x 2.5 = 325, up to a multiple of 50: 350; low 10 x 0.67 = 6.7, down: 6; median 70.
	if l.Offers != 25 || l.Low != 10 || l.High != 130 || l.Median != 70 || l.Max != 350 || l.Min != 6 || !l.Computed.Equal(now) {
		t.Errorf("%+v", l)
	}
	if _, err := ComputePayLimits(paysOf(20, 30, 40), now); err == nil || !strings.Contains(err.Error(), "only 3 offers") {
		t.Errorf("a few offers: %v", err)
	}
}

func TestRefreshPayLimitsSavesAppliesAndStartsUpFromTheFile(t *testing.T) {
	restoreLimits(t)
	store := Store{Dir: t.TempDir()}
	var rs []Route
	day := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	for i := 0; i < 25; i++ {
		rs = append(rs, Route{Pay: 20 + float64(i)*10, Miles: 20, Duration: time.Hour, Deliveries: 1, Vendor: "V", PostedAt: day.AddDate(0, 0, 2*i)})
	}
	if err := store.Save("set", rs); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 5, 17, 0, 0, 0, 0, time.UTC)
	old, next, err := RefreshPayLimits(store, now, false) // a report only
	if err != nil || old.Max != 500 || next.High != 260 || next.Max != 650 {
		t.Fatalf("old %+v next %+v err %v", old, next, err)
	}
	if PayMaxDollars != 500 {
		t.Error("a report changed the limits in force")
	}
	if _, ok, _ := store.LoadPayLimits(); ok {
		t.Error("a report saved a file")
	}
	if _, _, err := RefreshPayLimits(store, now, true); err != nil {
		t.Fatal(err)
	}
	if PayMaxDollars != 650 || PaySeenHigh != 260 || !PayLimitsDate.Equal(now) {
		t.Errorf("not applied: %v %v %v", PayMaxDollars, PaySeenHigh, PayLimitsDate)
	}
	l, ok, err := store.LoadPayLimits()
	if err != nil || !ok || l.Max != 650 {
		t.Errorf("loaded %+v %v %v", l, ok, err)
	}
	var out bytes.Buffer
	reportPayLimits(&out, old, next, nil, true)
	if s := out.String(); !strings.Contains(s, "ceiling") || !strings.Contains(s, "<- changes") || !strings.Contains(s, "Saved to .paylimits.json") {
		t.Errorf("report:\n%s", s)
	}
}

func TestThePayLimitsRowIsDueEverySixMonthsAndRunsItself(t *testing.T) {
	restoreLimits(t)
	m := newModel(Store{Dir: t.TempDir()})
	var row periodicRow
	for _, r := range m.periodicRows() {
		if r.Item.ID == payLimitsID {
			row = r
		}
	}
	if !row.Item.Auto || row.Next.Format("2006-01-02") != "2027-05-16" {
		t.Errorf("row %+v", row)
	}
	m.now = func() time.Time { return time.Date(2027, 5, 20, 9, 0, 0, 0, time.UTC) }
	if m.autoPayLimits() == nil {
		t.Error("due, and nothing starts")
	}
	m.applyPayLimits(payLimitsMsg{old: CurrentPayLimits(), next: PayLimits{Offers: 30, Max: 400, Min: 6}})
	if !m.checked[payLimitsID].Equal(m.now()) || !strings.Contains(m.status, "refreshed from 30 offers") {
		t.Errorf("checked %v status %q", m.checked[payLimitsID], m.status)
	}
	m.applyPayLimits(payLimitsMsg{err: errors.New("no sets")})
	if !strings.Contains(m.status, "Pay limits:") {
		t.Errorf("an error: %q", m.status)
	}
}
