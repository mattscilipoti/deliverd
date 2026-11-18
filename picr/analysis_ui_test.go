package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func analysisModel(t *testing.T) model {
	t.Helper()
	dir := t.TempDir()
	store := Store{Dir: dir}
	day := time.Date(2026, 11, 2, 0, 0, 0, 0, time.Local)
	var one, two []Route
	for i := 0; i < 4; i++ {
		r := offer("Delta", 20, 1, 45)
		r.PostedAt = day.AddDate(0, 0, i).Add(9 * time.Hour)
		one = append(one, r)
		l := offer("Omaha Steaks", 120, 3, 140)
		l.PostedAt = day.AddDate(0, 0, i).Add(11 * time.Hour)
		two = append(two, l)
	}
	two[0].BidOfferedAt, two[0].BidAcceptedAt = two[0].PostedAt, two[0].PostedAt
	if err := store.Save("one", one); err != nil {
		t.Fatal(err)
	}
	if err := store.Save("two", two); err != nil {
		t.Fatal(err)
	}
	m := newModel(store)
	m.now = func() time.Time { return time.Date(2026, 11, 16, 12, 0, 0, 0, time.Local) }
	m = press(m, tea.KeyEsc) // to the table
	return m
}

func TestAnalysisScreenOpensWithAAndShowsTheSummary(t *testing.T) {
	m := analysisModel(t)
	m.settings.Basis = BasisRoute // the table is on another basis than the analysis starts on
	m = typeInto(m, "A")
	if m.mode != modeAnalysis {
		t.Fatalf("mode %v, err %v, status %q", m.mode, m.err, m.status)
	}
	if v := squash(plainText(m.View())); m.analysis.settings.Basis != DefaultBasis || !strings.Contains(v, "Basis: Vehicle + tax · route only") || !strings.Contains(v, "and tax") {
		t.Errorf("the analysis starts on the default basis, not the table's:\n%s", v)
	}
	m.analysis.settings.Basis = BasisRoute // the numbers below are worked on the vehicle-only basis
	v := squash(plainText(m.View()))
	for _, want := range []string{"8 offers from 2 saved sets", "Basis: Vehicle · route only", "Tax if you took them all", "Take", "Watch for", "Best time to look", "Best offers, by net $/hr", "Worst offer", "1 Carrier", "7 Vendor × length"} {
		if !strings.Contains(v, want) {
			t.Errorf("screen is missing %q:\n%s", want, v)
		}
	}
	if !strings.Contains(v, "$39.41/hr net · Delta") || !strings.Contains(v, "$35.48/hr net · Omaha Steaks") || !strings.Contains(v, "posted 11-0") || !strings.Contains(v, "· one") || !strings.Contains(v, "· two") {
		t.Errorf("the best and worst lines do not say what and where:\n%s", v)
	}
	if !strings.Contains(v, "1-7 or ←→ tab") {
		t.Errorf("footer:\n%s", v)
	}
}

func TestAnalysisKeysChangeBasisFilterTabsAndLeaveTheTableAlone(t *testing.T) {
	m := typeInto(analysisModel(t), "A")
	if v := squash(plainText(m.View())); m.analysis.settings.Basis != BasisAfterTax || !strings.Contains(v, "Vehicle + tax") || !strings.Contains(v, "and tax") {
		t.Fatalf("the analysis starts with tax:\n%s", v)
	}
	m = typeInto(m, "x") // the vehicle's own cost
	if v := squash(plainText(m.View())); m.analysis.settings.Basis != BasisEstimate || m.settings.Basis != DefaultBasis || !strings.Contains(v, "tax not taken off") {
		t.Fatalf("analysis basis %v, table basis %v:\n%s", m.analysis.settings.Basis, m.settings.Basis, v)
	}
	m = typeInto(m, "f") // bid on: the one accepted offer
	if v := squash(plainText(m.View())); !strings.Contains(v, "Showing: bid on, all time") || !strings.Contains(v, "Offers 1 ") {
		t.Errorf("bid-on filter:\n%s", v)
	}
	m = typeInto(m, "f")
	m = typeInto(m, "f") // back to all
	m = typeInto(m, "r") // the last 7 days: nothing posted since 11-05
	if v := squash(plainText(m.View())); !strings.Contains(v, "No offers match this filter") {
		t.Errorf("7-day filter:\n%s", v)
	}
	m = typeInto(m, "r")
	m = typeInto(m, "r") // all time again
	m = typeInto(m, "7")
	if v := squash(plainText(m.View())); !strings.Contains(v, "Vendor offers <30 mi 30-60 mi 60-100 mi 100+ mi") {
		t.Errorf("matrix tab:\n%s", v)
	}
	m = typeInto(m, "l") // hours
	if v := squash(plainText(m.View())); !strings.Contains(v, "<1 h") {
		t.Errorf("hour bands:\n%s", v)
	}
	m = press(m, tea.KeyEsc)
	if m.mode != modeCommand {
		t.Errorf("Esc left the analysis in mode %v", m.mode)
	}
}

func TestAnalysisNeedsSavedSets(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "A")
	if m.mode == modeAnalysis || !strings.Contains(m.status, "No saved routes") {
		t.Errorf("mode %v status %q", m.mode, m.status)
	}
}

func TestAnalysisScrollsWhenTheScreenIsShort(t *testing.T) {
	m := typeInto(analysisModel(t), "A")
	m.height = 20
	first := squash(plainText(m.View()))
	if !strings.Contains(first, "(↑↓ PgUp PgDn scroll)") {
		t.Fatalf("no scroll hint:\n%s", first)
	}
	for i := 0; i < 30; i++ {
		m = press(m, tea.KeyDown)
	}
	if last := squash(plainText(m.View())); last == first || !strings.Contains(last, "Delta") {
		t.Errorf("scrolling did not move to the table:\n%s", last)
	}
}
