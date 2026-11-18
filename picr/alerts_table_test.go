// Tests for the alerts column, the table's layout and alignment, the footers, and the duplicates
// filter.

package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func warningLines(table string) int {
	n := 0
	for _, l := range strings.Split(table, "\n") {
		for k := AlertKind(0); k < numAlertKinds; k++ {
			if strings.HasPrefix(l, k.Symbol()+" ") {
				n++
				break
			}
		}
		if strings.HasPrefix(l, "⚠ …and") {
			n++
		}
	}
	return n
}

func duplicateLines(table string) int {
	n := 0
	for _, l := range strings.Split(table, "\n") {
		if strings.HasPrefix(l, AlertDuplicate.Symbol()+" ") {
			n++
		}
	}
	return n
}

func TestHiddenRoutesAreNotCheckedAndDuplicatesStayInTheList(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	recent, stale := recentClock(t)
	m.routes = []Route{
		dup(40, 12.3, 70*time.Minute, 3),
		dup(40.2, 12.3, 70*time.Minute, 3),
		dup(40, 12.3, 3*time.Hour, 3), // would be a pair with the others on three values, but the filter hides it
	}
	m.routes[0].PostedAt, m.routes[1].PostedAt, m.routes[2].PostedAt = recent, recent, stale
	m.filter = Filter{PostedWithin: 2 * time.Hour}
	table := m.table()
	if n := duplicateLines(table); n != 1 {
		t.Errorf("%d warnings, want 1 (the hidden route is not checked):\n%s", n, table)
	}
	// A warning is a review prompt, not an error: both routes are still listed and counted.
	if strings.Count(table, "$40") < 2 {
		t.Errorf("both routes should still be listed:\n%s", table)
	}
	if !strings.Contains(table, "#1 and #2 may be duplicates") {
		t.Errorf("table: %s", table)
	}
	m.filter = Filter{}
	if n := duplicateLines(m.table()); n != 3 {
		t.Errorf("unfiltered, all three pairs match on three values: %d warnings\n%s", n, m.table())
	}
}

func TestNoWarningsWhenRoutesDiffer(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{clean(dup(40, 12.3, 70*time.Minute, 3)), clean(dup(25, 5, 30*time.Minute, 2))}
	if table := m.table(); warningLines(table) != 0 || strings.Contains(table, alertHeader) {
		t.Errorf("no warning expected (not even an alert column):\n%s", table)
	}
}

func TestRowAlignmentWithTheAlertColumnAndManyRoutes(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	for i := 0; i < 12; i++ { // two digits; the first two are a pair
		r := dup(100+float64(i)*20, 5+float64(i), time.Duration(60+i*7)*time.Minute, 1+i%3)
		r.Origin, r.Destination = "A", "B"
		m.routes = append(m.routes, r)
	}
	m.routes[1] = m.routes[0]
	rows := tableLines(m.table())
	col := lipgloss.Width(rows[2][:strings.Index(rows[2], "Route")])
	if col != rankWidth(12) {
		t.Errorf("Route should start at cell %d, header puts it at %d", rankWidth(12), col)
	}
	head := lipgloss.Width(strings.TrimSuffix(rows[2], "Notes"))
	for _, row := range rows[3:15] {
		// Display cells, not bytes: the symbols are several bytes wide.
		if got := lipgloss.Width(row[:strings.Index(row, "A→B")]); got != col {
			t.Errorf("Route should start at cell %d, is at %d: %q", col, got, row)
		}
		if got := lipgloss.Width(row); got < head {
			t.Errorf("row is %d cells, shorter than the %d before Notes: %q", got, head, row)
		}
	}
}

func TestWarningsAreCapped(t *testing.T) {
	m := newModel(Store{})
	for i := 0; i < 6; i++ { // six identical routes: 15 pairs
		m.routes = append(m.routes, clean(dup(40, 12.3, 70*time.Minute, 3)))
	}
	total := len(Warnings(m.routes, Ranked(m.routes, m.sort, m.filter, m.settings), m.settings))
	table := m.table()
	if n := warningLines(table); n != maxWarningLines+1 {
		t.Errorf("%d warning lines, want %d plus the summary:\n%s", n, maxWarningLines, table)
	}
	if want := fmt.Sprintf("…and %d more to review", total-maxWarningLines); !strings.Contains(table, want) {
		t.Errorf("summary line %q missing:\n%s", want, table)
	}
}

func TestRowsWithAnAlertShowItsSymbolInTheAlertColumn(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{
		clean(dup(40, 12.3, 70*time.Minute, 3)),   // the pair
		clean(dup(40.2, 12.3, 70*time.Minute, 3)), // the pair
		clean(dup(90, 3, 20*time.Minute, 1)),      // on its own
	}
	rows := tableLines(m.table())
	head := []rune(rows[2])
	alertCol := -1
	for i, r := range head {
		if string(r) == alertHeader {
			alertCol = i
		}
	}
	if alertCol < 0 {
		t.Fatalf("the alert column needs its heading: %q", rows[2])
	}
	if !(strings.Index(rows[2], "Route") < strings.Index(rows[2], alertHeader) && strings.Index(rows[2], alertHeader) < strings.Index(rows[2], "Net/hr")) {
		t.Errorf("the alert column belongs between Route and Net/hr: %q", rows[2])
	}
	with := 0
	for _, row := range rows[3:6] {
		got := []rune(row)[alertCol]
		if got == []rune(AlertDuplicate.Symbol())[0] {
			with++
			continue
		}
		if strings.Contains(row, "$90.00") && got != ' ' {
			t.Errorf("the unrelated route has an alert: %q", row)
		}
	}
	if with != 2 {
		t.Errorf("%d rows show the duplicate symbol, want the two in the pair:\n%s", with, strings.Join(rows[3:6], "\n"))
	}
}

func TestDuplicatesOnlyFilter(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{
		dup(40, 12.3, 70*time.Minute, 3),
		dup(40.2, 12.3, 70*time.Minute, 3),
		dup(90, 3, 20*time.Minute, 1),
		dup(55, 8, 45*time.Minute, 2),
	}
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "D")
	if !m.filter.DuplicatesOnly || !strings.Contains(m.status, "duplicates") {
		t.Fatalf("D should switch the filter on: %+v, status %q", m.filter, m.status)
	}
	order := Ranked(m.routes, m.sort, m.filter, m.settings)
	if len(order) != 2 || order[0] > 1 || order[1] > 1 {
		t.Errorf("shown = %v, want just routes 0 and 1", order)
	}
	table := m.table()
	if !strings.Contains(table, "(2 hidden by filter)") || !strings.Contains(table, "#1 and #2 may be duplicates") {
		t.Errorf("table:\n%s", table)
	}
	if !strings.Contains(m.setLine(), "possible duplicates only") {
		t.Errorf("header line: %q", m.setLine())
	}
	// Turning it off again shows everything.
	m = typeInto(m, "D")
	if m.filter.DuplicatesOnly || len(Ranked(m.routes, m.sort, m.filter, m.settings)) != 4 {
		t.Error("a second D should show all routes")
	}
}

func TestDuplicatesOnlyWithNothingToShow(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{dup(40, 12.3, 70*time.Minute, 3), dup(90, 3, 20*time.Minute, 1)}
	m.filter.DuplicatesOnly = true
	table := m.table()
	if !strings.Contains(table, "No possible duplicates") || strings.Contains(table, "hidden by the filter") {
		t.Errorf("table:\n%s", table)
	}
}

func TestDuplicatesOnlyCombinesWithTheTimeFilterAndSurvivesEditingIt(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	recent, stale := recentClock(t)
	m.routes = []Route{
		dup(40, 12.3, 70*time.Minute, 3),
		dup(40.2, 12.3, 70*time.Minute, 3),
		dup(40, 12.3, 3*time.Hour, 3), // three values match both, but the posted filter hides it
	}
	m.routes[0].PostedAt, m.routes[1].PostedAt, m.routes[2].PostedAt = recent, recent, stale
	m.filter = Filter{PostedWithin: 2 * time.Hour, DuplicatesOnly: true}
	if got := Ranked(m.routes, m.sort, m.filter, m.settings); len(got) != 2 {
		t.Fatalf("shown = %v", got)
	}
	// Changing the time with f must not turn the duplicates switch off.
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "f")
	m.filterInput.SetValue("90m")
	m = press(m, tea.KeyEnter)
	if !m.filter.DuplicatesOnly || m.filter.PostedWithin != 90*time.Minute {
		t.Errorf("filter = %+v, want both kept", m.filter)
	}
	// Clearing the time leaves the duplicates switch alone.
	m = typeInto(m, "f")
	m.filterInput.SetValue("")
	m = press(m, tea.KeyEnter)
	if !m.filter.DuplicatesOnly || m.filter.PostedWithin != 0 {
		t.Errorf("filter = %+v", m.filter)
	}
	if got := m.filter.String(); got != "possible duplicates only" {
		t.Errorf("String = %q", got)
	}
}

func TestTheTwoMoneyAlertsAreBothADollarToldApartByColour(t *testing.T) {
	ds := routeOnlySettings()
	loss := RowBadges(dup(5, 30, 90*time.Minute, 2), []AlertKind{AlertLowNet}, ds) // nets far under $10 an hour
	poor := RowBadges(dup(70, 40, 5*time.Hour, 3), []AlertKind{AlertLowNet}, ds)   // about $12 an hour
	good := RowBadges(Route{}, []AlertKind{AlertOutlier}, ds)
	if len(loss) != 1 || loss[0].Text != "$" || loss[0].Level != LevelBad {
		t.Errorf("losing money should be a red $: %+v", loss)
	}
	if len(poor) != 1 || poor[0].Text != "$" || poor[0].Level != LevelReview {
		t.Errorf("$12 an hour is under the minimum but not under the red line: a yellow $, got %+v", poor)
	}
	if len(good) != 1 || good[0].Text != "$" || good[0].Level != LevelCheck {
		t.Errorf("pay that looks too good should be a gold $: %+v", good)
	}
	// Both on one row: two dollar signs, one cell each, in their own colours.
	both := RowBadges(Route{}, []AlertKind{AlertLowNet, AlertOutlier}, ds)
	if BadgesWidth(both) != 2 || both[0].Text+both[1].Text != "$$" {
		t.Errorf("both = %+v", both)
	}
	// The lines under the table start with the same symbol.
	m := newModel(Store{})
	m.settings = routeOnlySettings()
	m.routes = []Route{
		clean(dup(30, 10, time.Hour, 3)), clean(dup(32, 10, time.Hour, 3)), clean(dup(35, 12, 70*time.Minute, 4)),
		clean(dup(90, 8, 15*time.Minute, 4)), // huge $/hr, but net is positive
	}
	if table := m.table(); !strings.Contains(table, "\n$ #1 pays far above the others") {
		t.Errorf("the pay-above-others line should start with $:\n%s", table)
	}
}

func TestMoneyAlertColoursOnTheRow(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := newModel(Store{})
	m.settings = routeOnlySettings()
	m.routes = []Route{
		clean(dup(90, 8, 15*time.Minute, 4)), // $360/hr: too good
		clean(dup(30, 10, time.Hour, 3)), clean(dup(32, 10, time.Hour, 3)), clean(dup(35, 12, 70*time.Minute, 4)),
		clean(dup(5, 30, 90*time.Minute, 2)), // loses money
	}
	red, yellow, gold := "\x1b[1;31m$\x1b[0m", "\x1b[1;33m$\x1b[0m", "\x1b[1;38;5;178m$\x1b[0m"
	rows := tableLines(m.table())
	var goodRow, losingRow string
	for _, r := range rows[3:8] {
		if strings.Contains(plainText(r), "$90.00") {
			goodRow = r
		}
		if strings.Contains(plainText(r), "$5.00 ") {
			losingRow = r
		}
	}
	if !strings.Contains(goodRow, gold) || strings.Contains(goodRow, red) || strings.Contains(goodRow, yellow) {
		t.Errorf("the too-good route should have a gold $: %q", goodRow)
	}
	if !strings.Contains(losingRow, red) || strings.Contains(losingRow, yellow) || strings.Contains(losingRow, gold) {
		t.Errorf("the losing route should have a red $: %q", losingRow)
	}
	// The selected row (the first) can't be coloured, since reversed it is a block: the symbol is just bold.
	m = press(m, tea.KeyEsc)
	first := tableLines(m.table())[3]
	if strings.Contains(first, yellow) || strings.Contains(first, red) || strings.Contains(first, gold) {
		t.Errorf("the selected row's money symbol must not be coloured: %q", first)
	}
	if !strings.Contains(first, "$") {
		t.Errorf("the selected row still shows its money symbol: %q", first)
	}
}

func TestTheTableCutsAFullRowAndTheLinesHaveTheRest(t *testing.T) {
	m := newModel(Store{})
	m.settings = routeOnlySettings()
	r := clean(dup(4, 90, 15*time.Minute, 14)) // speed, loses money, pace, plus the next two
	r.Fit, r.HeaviestLb, r.MultiPickup = FitEasy, 150, true
	r.Origin, r.Destination = "Arlington, VA", "Arlington Virginia"
	m.routes = []Route{r}
	m.alertsAll = true
	table := m.table()
	rows := tableLines(table)
	col := -1
	for i, c := range []rune(rows[2]) {
		if string(c) == alertHeader {
			col = i
		}
	}
	if col < 0 {
		t.Fatalf("no alerts column: %q", rows[2])
	}
	// The two red alerts (the 150 lb barbell and $) come first, then the first yellow one; four are left out.
	if got := string([]rune(rows[3])[col : col+5]); got != "☍$↯⁺⁴" {
		t.Errorf("alerts cell = %q, want the two red symbols, one more and a count of the 4 left out", got)
	}
	// Nothing was lost: every alert has its line under the table.
	for _, sym := range []string{"☍", "↯", "$", "⧖", "☈", "↻"} {
		if !strings.Contains(table, "\n"+sym+" #1 ") {
			t.Errorf("the line for %s is missing:\n%s", sym, table)
		}
	}
}

func TestFootersFitAnEightyColumnTerminalAndMentionThePalette(t *testing.T) {
	m := newModel(Store{})
	for _, mode := range []mode{modeCommand, modeForm} {
		m.mode = mode
		lines := strings.Split(m.footer(), "\n")
		for _, l := range lines {
			if w := lipgloss.Width(l); w > 80 {
				t.Errorf("mode %v: footer line is %d cells, wider than 80: %q", mode, w, l)
			}
		}
	}
	m.mode = modeCommand
	f := m.footer()
	for _, key := range []string{"↑↓", "e edit", "d delete", "a add", "s/S sort", "f filter", "Ctrl+P all commands",
		"g costs", "x basis", "r route", "w save", "W save as", "o open", "N new", "? help", "q quit"} {
		if !strings.Contains(f, key) {
			t.Errorf("the command footer is missing %q:\n%s", key, f)
		}
	}
	// The palette hint is on the first row, so a narrow terminal that clips the second still shows it.
	if first := strings.Split(f, "\n")[0]; !strings.Contains(first, "Ctrl+P") {
		t.Errorf("the palette should be on the first footer row: %q", first)
	}
	m.mode = modeForm
	if !strings.Contains(m.footer(), "Ctrl+P") {
		t.Errorf("the form footer should mention the palette: %q", m.footer())
	}
}

func TestPickupAndAlertColumnsSitSideBySideBetweenRouteAndNetHr(t *testing.T) {
	m := newModel(Store{})
	m.settings = routeOnlySettings()
	r1 := clean(dup(40, 12.3, 70*time.Minute, 3))
	r2 := clean(dup(40.2, 12.3, 70*time.Minute, 3))
	r2.MultiPickup = true
	m.routes = []Route{r1, r2}
	h := tableLines(m.table())[2]
	order := []string{"Route", MultiPickupMark, alertHeader, "Net/hr"}
	last := -1
	for _, c := range order {
		i := strings.Index(h, c)
		if i <= last {
			t.Fatalf("column %q is out of order in %q", c, h)
		}
		last = i
	}
	// Side by side: exactly one space between the two columns.
	if !strings.Contains(h, MultiPickupMark+" "+alertHeader) {
		t.Errorf("the two columns should be one space apart: %q", h)
	}
}

func TestPickupColumnGrowsAndShrinksAndThereIsNoFitColumn(t *testing.T) {
	header := func(routes []Route) string {
		m := newModel(Store{})
		m.settings = Settings{}
		m.routes = routes
		return tableLines(m.table())[2]
	}
	bare := func() Route { r := dup(40, 12.3, 70*time.Minute, 3); r.Origin, r.Destination = "A", "B"; return r }
	withFit, withPickup := bare(), bare()
	withFit.Fit = FitEasy
	withPickup.MultiPickup = true
	both := bare()
	both.Fit, both.MultiPickup = FitTight, true
	cases := []struct {
		name   string
		routes []Route
		p      bool
	}{
		{"neither", []Route{bare()}, false},
		{"fit only", []Route{withFit, bare()}, false},
		{"pickup only", []Route{withPickup, bare()}, true},
		{"both", []Route{both, bare()}, true},
	}
	for _, c := range cases {
		h := header(c.routes)
		if got := strings.Contains(h, MultiPickupMark); got != c.p {
			t.Errorf("%s: pickup column shown = %v, want %v: %q", c.name, got, c.p, h)
		}
		if strings.Contains(h, "F") {
			t.Errorf("%s: the fit column is gone, but the header has an F: %q", c.name, h)
		}
	}
}

func TestHeavyJoinsTheAlertsAndIsRedOverTheLimit(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	light, mid, heavy := clean(dup(48, 14, 90*time.Minute, 4)), clean(dup(36, 11, 60*time.Minute, 3)), clean(dup(30, 8, 55*time.Minute, 2))
	light.HeaviestLb, mid.HeaviestLb, heavy.HeaviestLb = 20, 60, 120
	heavy.Fit = FitUnknown // not "easy", so a 120 lb item draws no fit-contradiction alert of its own
	m.routes = []Route{light, mid, heavy}
	rows := tableLines(m.table())
	if !strings.Contains(rows[2], alertHeader) {
		t.Fatalf("a heavy item alone should open the alert column: %q", rows[2])
	}
	count := 0
	for _, row := range rows[3:6] {
		if strings.Contains(row, HeavyMark) && strings.Index(row, HeavyMark) < strings.Index(row, "$") {
			count++
		}
	}
	if count != 2 {
		t.Errorf("%d rows show the barbell, want the 60 lb and 120 lb routes:\n%s", count, strings.Join(rows[3:6], "\n"))
	}

	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	rows = tableLines(m.table())
	red := 0
	for _, row := range rows[3:6] {
		if strings.Contains(row, "\x1b[1;31m"+HeavyMark+"\x1b[0m") {
			red++
		}
	}
	if red != 1 {
		t.Errorf("only the 120 lb route's H should be red, %d rows have a red H:\n%q", red, rows[3:6])
	}
}

func TestAlertColumnGrowsAndShrinksWithTheAlerts(t *testing.T) {
	header := func(routes []Route) string {
		m := newModel(Store{})
		m.settings = routeOnlySettings()
		m.routes = routes
		return tableLines(m.table())[2]
	}
	quiet := []Route{clean(dup(48, 14, 90*time.Minute, 4)), clean(dup(36, 11, 60*time.Minute, 3))}
	one := []Route{clean(dup(40, 12.3, 70*time.Minute, 3)), clean(dup(40.2, 12.3, 70*time.Minute, 3))}
	many := append(append([]Route(nil), one...), clean(dup(4, 90, 15*time.Minute, 14)))
	hq, h1, h3 := header(quiet), header(one), header(many)
	if strings.Contains(hq, alertHeader) {
		t.Errorf("with nothing to review the column is gone: %q", hq)
	}
	if !(lipgloss.Width(hq) < lipgloss.Width(h1) && lipgloss.Width(h1) < lipgloss.Width(h3)) {
		t.Errorf("header widths = %d (no alerts), %d (one), %d (several): want it to grow", lipgloss.Width(hq), lipgloss.Width(h1), lipgloss.Width(h3))
	}
}

func TestSelectedRowAlertsAreBoldNotYellow(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{
		clean(dup(40, 12.3, 70*time.Minute, 3)),
		clean(dup(40.2, 12.3, 70*time.Minute, 3)),
	}
	yellowDup := "\x1b[1;33m" + AlertDuplicate.Symbol() + "\x1b[0m"
	rows := tableLines(m.table())
	if !strings.Contains(rows[3], yellowDup) || !strings.Contains(rows[4], yellowDup) {
		t.Fatalf("both rows should show a yellow symbol:\n%q\n%q", rows[3], rows[4])
	}
	m = press(m, tea.KeyEsc) // selects the first row
	rows = tableLines(m.table())
	if strings.Contains(rows[3], yellowDup) || !strings.Contains(rows[3], AlertDuplicate.Symbol()) {
		t.Errorf("the selected row keeps its symbol but not the colour: %q", rows[3])
	}
	if !strings.Contains(rows[4], yellowDup) {
		t.Errorf("other rows stay yellow: %q", rows[4])
	}
}

func TestVKeyListsEveryAlertDescription(t *testing.T) {
	m := newModel(Store{})
	for i := 0; i < 6; i++ { // six identical routes: 15 duplicate pairs
		m.routes = append(m.routes, clean(dup(40, 12.3, 70*time.Minute, 3)))
	}
	total := len(Warnings(m.routes, Ranked(m.routes, m.sort, m.filter, m.settings), m.settings))
	if total <= maxWarningLines {
		t.Fatalf("test needs more than %d warnings, has %d", maxWarningLines, total)
	}
	if n := warningLines(m.table()); n != maxWarningLines+1 {
		t.Errorf("by default %d lines, want %d plus the summary", n, maxWarningLines)
	}
	if !strings.Contains(m.table(), "(v shows all)") {
		t.Error("the summary should say how to see the rest")
	}
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "v")
	if !m.alertsAll || !strings.Contains(m.status, "taller") {
		t.Fatalf("v should switch to all: alertsAll=%v status %q", m.alertsAll, m.status)
	}
	table := m.table()
	if n := duplicateLines(table); n != total {
		t.Errorf("%d duplicate lines listed, want all %d", n, total)
	}
	if strings.Contains(table, "more to review") {
		t.Errorf("nothing should be summarised when everything is listed:\n%s", table)
	}
	m = typeInto(m, "v")
	if m.alertsAll || warningLines(m.table()) != maxWarningLines+1 {
		t.Error("a second v should go back to the first few")
	}
}

func TestTheCappedListShowsTheTopRowsFirst(t *testing.T) {
	routes, _ := (Store{Dir: "testdata"}).Load("alerts-demo")
	m := newModel(Store{})
	m.routes = routes
	table := m.table()
	var lines []string
	for _, l := range strings.Split(table, "\n") {
		for k := AlertKind(0); k < numAlertKinds; k++ {
			if strings.HasPrefix(l, k.Symbol()+" #") {
				lines = append(lines, l)
				break // two kinds can share a symbol: count the line once
			}
		}
	}
	if len(lines) != maxWarningLines {
		t.Fatalf("%d lines listed, want %d:\n%s", len(lines), maxWarningLines, table)
	}
	// Everything shown is about the first rows: the demo's row-1 and row-2 problems are not pushed out by kind.
	for _, l := range lines {
		var row int
		fmt.Sscanf(l[strings.Index(l, "#")+1:], "%d", &row)
		if row > 4 {
			t.Errorf("a line about row %d made the capped list while earlier rows have more: %q", row, l)
		}
	}
}

func TestHeavyIsYellowUntilOverTheLimitAndTheFitContradictionIsYellow(t *testing.T) {
	plain := RowBadges(Route{HeaviestLb: 60}, []AlertKind{AlertHeavy}, Settings{})[0]
	red := RowBadges(Route{HeaviestLb: 120}, []AlertKind{AlertHeavy}, Settings{})[0]
	fit := RowBadges(Route{HeaviestLb: 20}, []AlertKind{AlertFit}, Settings{})[0]
	if plain.Text != HeavyMark || plain.Level != LevelReview {
		t.Errorf("a 60 lb heavy flag should be a yellow barbell: %+v", plain)
	}
	if red.Text != HeavyMark || red.Level != LevelBad {
		t.Errorf("a 120 lb heavy flag should be a red barbell: %+v", red)
	}
	if fit.Text != "☈" || fit.Level != LevelReview {
		t.Errorf("the fit contradiction should be a yellow ☈: %+v", fit)
	}
	// A very heavy easy-fit route has the flag and the alert: a red barbell, then a yellow ☈.
	both := RowBadges(Route{HeaviestLb: 140}, []AlertKind{AlertHeavy, AlertFit}, Settings{})
	if len(both) != 2 || both[0].Text != HeavyMark || both[0].Level != LevelBad || both[1].Text != "☈" || both[1].Level != LevelReview {
		t.Errorf("both = %+v, want a red barbell then a yellow ☈", both)
	}

	m := newModel(Store{})
	m.settings = Settings{}
	easy := clean(dup(60, 12, time.Hour, 3)) // easy fit...
	easy.HeaviestLb = 140                    // ...with a very heavy item: flag and alert
	m.routes = []Route{easy, clean(dup(50, 10, time.Hour, 3)), clean(dup(40, 9, time.Hour, 3)), clean(dup(30, 8, time.Hour, 3))}

	// Every symbol in the column has a line under the table (read without colour).
	noColour := m.table()
	for _, want := range []string{"\n" + HeavyMark + " #1 has a 140 lb heaviest item", "\n☈ #1 is marked an easy fit"} {
		if !strings.Contains(noColour, want) {
			t.Errorf("missing line %q:\n%s", want, noColour)
		}
	}

	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	row := tableLines(m.table())[3]
	if want := "\x1b[1;31m" + HeavyMark + "\x1b[0m" + "\x1b[1;33m☈\x1b[0m"; !strings.Contains(row, want) {
		t.Errorf("the row should show a red barbell then a yellow ☈: %q", row)
	}
}

func TestEverySymbolInTheAlertsColumnHasALine(t *testing.T) {
	// The column is built only from the warnings, so a route's own fields add no symbol of their own.
	if bs := RowBadges(Route{HeaviestLb: 200, MultiPickup: true, Fit: FitEasy}, nil, Settings{}); len(bs) != 0 {
		t.Errorf("a heavy route with no warnings shows %+v: every symbol must come from a warning with a line", bs)
	}

	routes, err := (Store{Dir: "testdata"}).Load("alerts-demo")
	if err != nil {
		t.Fatal(err)
	}
	s := routeOnlySettings()
	s.Basis, s.Miles = BasisEstimate, MilesFrom
	order := Ranked(routes, SortNetPerHour, Filter{}, s)
	ws := Warnings(routes, order, s)
	have := map[[2]int]bool{} // (row, kind) -> a line exists
	for _, w := range ws {
		for _, r := range w.Ranks {
			have[[2]int{r, int(w.Kind)}] = true
		}
	}
	for rank, kinds := range RowAlerts(ws) {
		for _, k := range kinds {
			if !have[[2]int{rank, int(k)}] {
				t.Errorf("row %d shows %v but no line explains it", rank, k)
			}
		}
	}

	// Each heavy route has a heavy line: the flag is no longer a silent one.
	heavyLines := map[int]bool{}
	for _, w := range ws {
		if w.Kind == AlertHeavy {
			heavyLines[w.Ranks[0]] = true
		}
	}
	for p, i := range order {
		if routes[i].Heavy() != heavyLines[p+1] {
			t.Errorf("row %d (%g lb): heavy line = %v, want %v", p+1, routes[i].HeaviestLb, heavyLines[p+1], routes[i].Heavy())
		}
	}
	if len(heavyLines) == 0 {
		t.Error("the demo set should have heavy routes")
	}

	// And in the table itself, with everything listed, row 5 (Severna Park) explains both of its symbols.
	m := newModel(Store{})
	m.settings.Basis, m.settings.Miles = BasisEstimate, MilesFrom // the rows are placed by the basis that counts travel
	m.routes = routes
	m.alertsAll = true
	table := m.table()
	for _, want := range []string{"\n" + HeavyMark + " #5 has a 130 lb heaviest item", "\n☈ #5 is a multi-pickup route with a 130 lb item"} {
		if !strings.Contains(table, want) {
			t.Errorf("missing %q:\n%s", want, table)
		}
	}
}

func TestListingSymbolsAreColouredAndTheTextIsDefault(t *testing.T) {
	m := newModel(Store{})
	m.settings = routeOnlySettings()
	heavy := clean(dup(48, 14, 90*time.Minute, 4))
	heavy.HeaviestLb = 140 // very heavy: a red barbell
	mid := clean(dup(36, 11, 60*time.Minute, 3))
	mid.HeaviestLb = 60 // heavy: a yellow barbell
	m.routes = []Route{
		heavy, mid,
		clean(dup(42, 9, 75*time.Minute, 5)),
		clean(dup(90, 8, 15*time.Minute, 4)), // pays far above the others: $
		clean(dup(5, 30, 90*time.Minute, 2)), // loses money: $
	}
	m.alertsAll = true

	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	table := m.table()
	const reset = "\x1b[0m"
	// A listing line is its symbol (in the symbol's colour), a space, then the text.
	line := func(sym, text string) string {
		for _, l := range strings.Split(table, "\n") {
			if strings.Contains(l, sym+reset+" #") && strings.Contains(l, text) {
				return l
			}
		}
		t.Fatalf("no listing line with %q and %q:\n%s", sym, text, table)
		return ""
	}
	red, yellow, gold := "\x1b[1;31m", "\x1b[1;33m", "\x1b[1;38;5;178m"
	for name, c := range map[string]struct{ sym, text string }{
		"losing money is red":               {red + "$", "loses money"},
		"too-good pay is gold":              {gold + "$", "pays far above"},
		"a very heavy item is red":          {red + HeavyMark, "140 lb heaviest item"},
		"a heavy item is yellow, not plain": {yellow + HeavyMark, "60 lb heaviest item"},
	} {
		l := line(c.sym, c.text)
		if !strings.HasPrefix(l, c.sym+reset) {
			t.Errorf("%s: the line should start with the coloured symbol %q: %q", name, c.sym, l)
		}
		// Nothing after the symbol is coloured: the text is the default colour.
		if rest := strings.SplitN(l, reset, 2)[1]; strings.Contains(rest, "\x1b") {
			t.Errorf("%s: the text should be the default colour, but has escape codes: %q", name, rest)
		}
	}

	// The table's own cells use the same colours.
	rows := strings.Join(tableLines(table)[3:8], "\n")
	for _, want := range []string{red + "$" + reset, gold + "$" + reset, red + HeavyMark + reset, yellow + HeavyMark + reset} {
		if !strings.Contains(rows, want) {
			t.Errorf("the table rows should use %q", want)
		}
	}

	// And the "…and N more" line: a yellow ⚠ and default text.
	m.alertsAll = false
	for i := 0; i < 8; i++ {
		m.routes = append(m.routes, clean(dup(60, 12.3, 70*time.Minute, 3)))
	}
	more := ""
	for _, l := range tableLines(m.table()) {
		if strings.Contains(l, "more to review") {
			more = l
		}
	}
	if !strings.HasPrefix(more, yellow+alertHeader+reset+" …and") {
		t.Errorf("the summary should start with a yellow ⚠ and have default text: %q", more)
	}
	if rest := strings.SplitN(more, reset, 2)[1]; strings.Contains(rest, "\x1b") {
		t.Errorf("the summary text should be the default colour: %q", rest)
	}
}

func TestTheFitContradictionIsFixedAtU2608(t *testing.T) {
	if FitMark != "☈" || AlertFit.Symbol() != "☈" {
		t.Fatalf("the fit contradiction should be U+2608 (☈): %q / %q", FitMark, AlertFit.Symbol())
	}
	// Whatever the t key is trying, it is not this: the fit contradiction stays put.
	m := newModel(Store{})
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "t")
	if AlertFit.Symbol() != "☈" {
		t.Errorf("t must not change the fit symbol, got %q", AlertFit.Symbol())
	}
}

// tableLines splits a rendered table into lines, without what sits between the "Basis(n/5), ..." line and
// the column headings (the typical-values row and, in command mode, the selected route's details),
// so a test can index the headings and the routes as before.
func tableLines(table string) []string {
	lines := strings.Split(table, "\n")
	for i, l := range lines {
		if strings.Contains(l, "Route") && strings.Contains(l, "Net/hr") && i >= 3 {
			// Find the description line above the headings and drop what is between.
			d := i - 1
			for d > 0 && !strings.Contains(lines[d], "Basis(") {
				d--
			}
			return append(lines[:d+1:d+1], lines[i:]...)
		}
	}
	return lines
}

// boldText is how a highlighted listing line's text starts: bold only, no colour.
const boldText = "\x1b[1m #"

func demoModel(t *testing.T) model {
	t.Helper()
	routes, err := (Store{Dir: "testdata"}).Load("alerts-demo")
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(Store{})
	m.settings.Basis, m.settings.Miles = BasisEstimate, MilesFrom // the demo's rows are placed by the basis that counts travel
	m.routes = routes
	return m
}

func TestTheSelectedRowsAlertLinesAreSetInBold(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := demoModel(t)
	m.alertsAll = true
	// Typing a form: no row is selected, so nothing is highlighted.
	if strings.Contains(m.table(), boldText) {
		t.Errorf("no row is selected, but a line is bold:\n%s", m.table())
	}

	m = press(m, tea.KeyEsc) // row 1 selected
	listing := func() []string {
		var out []string
		for _, l := range strings.Split(m.table(), "\n") {
			if strings.Contains(l, " #") && (strings.Contains(l, "\x1b[0m #") || strings.Contains(l, boldText)) {
				out = append(out, l)
			}
		}
		return out
	}
	boldFor := func() map[string]bool { // by the "#N" the line starts with
		got := map[string]bool{}
		for _, l := range listing() {
			rest := l[strings.Index(l, "#")+1:]
			n := rest[:strings.IndexAny(rest, " \x1b")]
			got[n] = got[n] || strings.Contains(l, boldText+n)
		}
		return got
	}
	bold := boldFor()
	if !bold["1"] || bold["2"] || bold["3"] || bold["4"] {
		t.Errorf("with row 1 selected only its lines should be bold: %v", bold)
	}

	// Move the highlight to row 3: its lines become bold and row 1's stop.
	m = typeInto(m, "j")
	m = typeInto(m, "j")
	bold = boldFor()
	if !bold["3"] || bold["1"] || bold["2"] {
		t.Errorf("with row 3 selected: %v", bold)
	}

	// A duplicate pair is about both its rows: the same line is bold on either one.
	pairLine := func() string {
		for _, l := range listing() {
			if strings.Contains(l, "may be duplicates") {
				return l
			}
		}
		return ""
	}
	m.sel = 3 // row 4
	if l := pairLine(); !strings.Contains(l, boldText+"4 and #6") {
		t.Errorf("selecting row 4 should highlight the duplicate line: %q", l)
	}
	m.sel = 5 // row 6
	if l := pairLine(); !strings.Contains(l, boldText+"4 and #6") {
		t.Errorf("selecting row 6 should highlight the same duplicate line: %q", l)
	}
	rows := RowAlerts(m.warnings())
	quiet := -1
	for p := 1; p <= len(m.routes); p++ {
		if len(rows[p]) == 0 {
			quiet = p
			break
		}
	}
	if quiet < 0 {
		t.Fatal("the demo should have a row with no alerts")
	}
	m.sel = quiet - 1
	if bold := boldFor(); len(bold) > 0 {
		for n, b := range bold {
			if b {
				t.Errorf("row %d has no alerts, but the line about #%s is bold", quiet, n)
			}
		}
	}

	// The symbol keeps its own colour; only the text is bold.
	m.sel = 0
	for _, l := range listing() {
		if strings.Contains(l, boldText+"1 ") && !strings.Contains(l, "\x1b[1;33m") && !strings.Contains(l, "\x1b[1;31m") && !strings.Contains(l, "\x1b[1;38;5;178m") {
			t.Errorf("a highlighted line should still start with its coloured symbol: %q", l)
		}
	}
}

func TestSelectingARowBringsItsHiddenAlertLinesIntoTheCappedList(t *testing.T) {
	m := demoModel(t)
	total := len(Warnings(m.routes, Ranked(m.routes, m.sort, m.filter, m.settings), m.settings))
	if total <= maxWarningLines+2 {
		t.Fatalf("the demo set should have more than %d warnings, has %d", maxWarningLines+2, total)
	}
	listed := func(table string) int {
		n := 0
		for _, l := range strings.Split(table, "\n") {
			if strings.Contains(l, " #") && !strings.Contains(l, "more to review") {
				for k := AlertKind(0); k < numAlertKinds; k++ {
					if strings.HasPrefix(l, k.Symbol()+" #") {
						n++
						break
					}
				}
			}
		}
		return n
	}
	// With nothing selected: the first six, then a count.
	if got := listed(m.table()); got != maxWarningLines {
		t.Fatalf("%d lines listed with no selection, want %d", got, maxWarningLines)
	}
	plain := m.table()
	if strings.Contains(plain, "\n"+HeavyMark+" #5 ") {
		t.Fatalf("row 5's lines should be hidden by the cap to begin with:\n%s", plain)
	}

	// Select row 5 (Severna Park: a heavy item, and a multi-pickup route with it).
	m = press(m, tea.KeyEsc)
	for i := 0; i < 4; i++ {
		m = typeInto(m, "j")
	}
	table := m.table()
	for _, want := range []string{"\n" + HeavyMark + " #5 has a 130 lb heaviest item", "\n☈ #5 is a multi-pickup route"} {
		if !strings.Contains(table, want) {
			t.Errorf("selecting row 5 should show %q even though the cap hides it:\n%s", want, table)
		}
	}
	if got := listed(table); got != maxWarningLines+3 {
		t.Errorf("%d lines listed, want the first %d plus row 5's three", got, maxWarningLines)
	}
	// The count of the rest drops by the three now shown.
	want := fmt.Sprintf("…and %d more to review", total-maxWarningLines-3)
	if !strings.Contains(table, want) {
		t.Errorf("the summary should say %q:\n%s", want, table)
	}
	// Moving back to row 1 returns to the plain list.
	m.sel = 0
	if got := listed(m.table()); got != maxWarningLines {
		t.Errorf("%d lines listed after returning to row 1, want %d", got, maxWarningLines)
	}
	// With everything listed, nothing is added or summarised.
	m.alertsAll = true
	if got := listed(m.table()); got != total || strings.Contains(m.table(), "more to review") {
		t.Errorf("v should list all %d lines, listed %d", total, got)
	}
}

// plainText drops the colour codes from a rendered line.
func plainText(s string) string {
	return regexp.MustCompile("\x1b\\[[0-9;]*m").ReplaceAllString(s, "")
}
