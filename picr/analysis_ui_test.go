package main

import (
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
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
	for _, want := range []string{"8 offers from 2 saved sets", "Basis: Vehicle · route only", "Tax if you took them all", "Take", "Watch for", "Best time to look", "Best offers, by net $/hr", "Worst offer", "1 Carrier", "8 Vendor × length"} {
		if !strings.Contains(v, want) {
			t.Errorf("screen is missing %q:\n%s", want, v)
		}
	}
	if !strings.Contains(v, "$39.41/hr net · Delta") || !strings.Contains(v, "$35.48/hr net · Omaha Steaks") || !strings.Contains(v, "posted 11-0") || !strings.Contains(v, "· one") || !strings.Contains(v, "· two") {
		t.Errorf("the best and worst lines do not say what and where:\n%s", v)
	}
	if !strings.Contains(v, "1-8 or ←→ tab") {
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
	m = typeInto(m, "8")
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

func TestTheAnalysisTableMarksItsSortedColumnWithTheRoutesArrows(t *testing.T) {
	m := typeInto(analysisModel(t), "A")
	view := func() string { return squash(plainText(m.View())) }
	if v := view(); !strings.Contains(v, "median▼") {
		t.Errorf("sorted by the median: biggest first, ▼:\n%s", v)
	}
	m = typeInto(m, "s") // net/hr
	if v := view(); !strings.Contains(v, "net/hr▼") || strings.Contains(v, "median▼") {
		t.Errorf("the arrow moves with the sort:\n%s", v)
	}
	m = typeInto(m, "s")
	m = typeInto(m, "s")
	m = typeInto(m, "s") // name: a to z
	if v := view(); !strings.Contains(v, "Carrier▲") {
		t.Errorf("by name the arrow is ▲ and in the first column:\n%s", v)
	}
	m = typeInto(m, "4") // the hours, in their own order until a column is asked for
	m.analysis.sort = SortGroupMedian
	if v := view(); !strings.Contains(v, "Hour posted▲") || strings.Contains(v, "▼") {
		t.Errorf("a dimension in its own order is sorted by its first column, ▲:\n%s", v)
	}
}

func TestTheWeightTabBandsTheHeaviestItemAndCountsWhoSaysIt(t *testing.T) {
	var routes []Route
	for _, lb := range []float64{10, 10, 10, 80, 80, 80, 120, 0} {
		r := offer("Delta", 20, 1, 45)
		r.HeaviestLb = lb
		routes = append(routes, r)
	}
	if got := WithWeight(routes); got != 7 {
		t.Errorf("seven offers have a weight: %d", got)
	}
	groups := GroupBy(routes, DefaultSettings(), 30, DimWeight, Bands{})
	SortGroups(groups, DimWeight, SortGroupMedian)
	var names []string
	for _, g := range groups {
		names = append(names, g.Name)
	}
	if strings.Join(names, ",") != "<25 lb,70-100 lb,100+ lb" {
		t.Errorf("bands in order, the offer with no weight left out: %v", names)
	}
	m := typeInto(analysisModel(t), "A")
	m = typeInto(m, "7")
	if v := squash(plainText(m.View())); !strings.Contains(v, "0 of 8 offers say how heavy") {
		t.Errorf("the screen says how many offers have a weight:\n%s", v)
	}
}

func TestTheSortNoteSitsUnderTheScrollLine(t *testing.T) {
	m := typeInto(analysisModel(t), "A")
	m.height = 20 // short enough to scroll
	v := plainText(m.View())
	note, last, scroll := strings.Index(v, "sorted by median net/hr (s)"), strings.LastIndex(v, "Roadie"), strings.Index(v, "lines ")
	if note < 0 || scroll < 0 || !(last < scroll && scroll < note) {
		t.Errorf("the table, then the scroll line, then the note (%d %d %d):\n%s", last, note, scroll, v)
	}
}

func TestEveryBreakdownTabSaysHowManyOffersItIsMadeFrom(t *testing.T) {
	m := typeInto(analysisModel(t), "A")
	for key, want := range map[string]string{
		"1": "8 of 8 offers name a carrier", "2": "8 of 8 offers name a vendor", "3": "0 of 8 offers name an origin; the rest are grouped as (none)",
		"4": "8 of 8 offers have a posted time", "5": "8 of 8 offers have a posted time", "6": "8 of 8 offers have route miles",
		"7": "0 of 8 offers say how heavy their heaviest item is",
	} {
		m = typeInto(m, key)
		if v := squash(plainText(m.View())); !strings.Contains(v, want) {
			t.Errorf("tab %s should say %q:\n%s", key, want, v)
		}
	}
}

func TestTheAnalysisTableRanksTheTopThreeInEachColumnWhateverTheSort(t *testing.T) {
	groups := []Group{{N: 3, MedianNPH: 10}, {N: 3, MedianNPH: 40}, {N: 3, MedianNPH: 30}, {N: 3, MedianNPH: 20}, {N: 2, MedianNPH: 99}, {N: 3, MedianNPH: 0}}
	got := topGroups(groups, func(g Group) float64 { return g.MedianNPH })
	if len(got) != 3 || got[1] != 1 || got[2] != 2 || got[3] != 3 {
		t.Errorf("the best three with enough offers (a group of 2 and a zero are left out): %v", got)
	}
	m := typeInto(analysisModel(t), "A")
	m = typeInto(m, "1")
	if v := plainText(m.View()); !strings.Contains(v, "¹") {
		t.Errorf("a ranked value has its superscript:\n%s", v)
	}
}

func TestTop3RowsAreGrayWithABarAndGreenMedianWhateverTheSort(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	styled := regexp.MustCompile(`\x1b\[[0-9;]*m[^\x1b]*\x1b\[0m`)
	m := typeInto(analysisModel(t), "A")
	m.analysis.tab = int(DimVendor)
	for sort := GroupSort(0); sort < NumGroupSorts; sort++ {
		m.analysis.sort = sort
		bars, tinted := 0, 0
		for _, line := range m.groupLines(m.analysis.routes, 30)[1:] {
			if strings.Contains(line, "▌") {
				bars++
				if rest := styled.ReplaceAllString(line, ""); rest != "" {
					t.Errorf("sort %d: part of a top row is not coloured: %q in %q", sort, rest, line)
				}
			}
			if strings.Contains(line, "48;5;") {
				tinted++
			}
		}
		if bars == 0 || bars > TopRoutesMarked || tinted != bars {
			t.Errorf("sort %d: %d bars, %d tinted rows; want the same number, 1 to %d", sort, bars, tinted, TopRoutesMarked)
		}
	}
}
