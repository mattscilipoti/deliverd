// Tests for the typical-values row and its statistics.

package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestStatsOf(t *testing.T) {
	s := statsOf([]float64{30, 60, 90})
	if s.n != 3 || s.mean != 60 || s.median != 60 || s.lo != 30 || s.hi != 90 || s.q1 != 45 || s.q3 != 75 {
		t.Errorf("stats = %+v", s)
	}
	// One extreme value drags the mean but hardly moves the median or the middle half.
	odd := statsOf([]float64{10, 11, 12, 13, 14, 15, 16, 17, 1000})
	if odd.mean < 100 || odd.median != 14 || odd.q1 != 12 || odd.q3 != 16 {
		t.Errorf("with an outlier: %+v", odd)
	}
	if s := statsOf([]float64{-4, 4}); s.mean != 0 || s.median != 0 || s.lo != -4 || s.hi != 4 {
		t.Errorf("negative values: %+v", s)
	}
	if s := statsOf(nil); s != (colStats{}) {
		t.Errorf("no values: %+v", s)
	}
	// Order doesn't matter, and the input is left alone.
	in := []float64{3, 1, 2}
	if statsOf(in).median != 2 || in[0] != 3 {
		t.Errorf("median of 3,1,2 = %v (input now %v)", statsOf(in).median, in)
	}
	// Percentiles interpolate: the median of four values is halfway between the middle two.
	if got := statsOf([]float64{1, 2, 3, 4}).median; got != 2.5 {
		t.Errorf("median of 1..4 = %v", got)
	}
}

func TestNormTextIsTheMedianByDefault(t *testing.T) {
	s := colStats{n: 5, mean: 70, median: 60, q1: 50, q3: 65, lo: 30, hi: 200}
	f := func(v float64) string { return money(v) }
	if got := normText(normMedian, s, f, 20); got != "$60.00" {
		t.Errorf("median view = %q", got)
	}
	if got := normText(normMean, s, f, 20); got != "$70.00" {
		t.Errorf("mean view = %q", got)
	}
	if got := normText(normMiddle, s, f, 20); got != "$50.00–$65.00" {
		t.Errorf("middle-half view with room = %q", got)
	}
	// "$50.00–$65.00" is 13 cells: in 10 the median is shown instead, not the mean.
	if got := normText(normMiddle, s, f, 10); got != "$60.00" {
		t.Errorf("middle-half view without room = %q, want the median", got)
	}
	if got := normText(normMiddle, s, f, 13); got != "$50.00–$65.00" {
		t.Errorf("a range that exactly fits should be shown: %q", got)
	}
}

func normRoutes() []Route {
	return []Route{
		{Pay: 30, Miles: 10, Duration: 60 * time.Minute, Deliveries: 1, Origin: "A", Destination: "B", Fit: FitEasy},
		{Pay: 60, Miles: 20, Duration: 90 * time.Minute, Deliveries: 2, Origin: "A", Destination: "B", Fit: FitEasy},
		{Pay: 90, Miles: 30, Duration: 120 * time.Minute, Deliveries: 6, Origin: "A", Destination: "B", Fit: FitEasy},
	}
}

func TestTheTypicalValuesRowSitsAboveTheHeadings(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = normRoutes()
	lines := tableTop(m.table())
	if !strings.Contains(lines[1], "Basis(") || !strings.Contains(lines[3], "Route") || !strings.Contains(lines[3], "Net/hr") {
		t.Fatalf("expected the description, then the typical-values row, then the headings:\n%s", m.table())
	}
	norm := lines[2]
	if !strings.HasPrefix(strings.TrimSpace(norm), "median") {
		t.Errorf("the row should be labelled median: %q", norm)
	}
	// Medians of the three routes, in the columns' own formats.
	for _, want := range []string{"$60.00", "20", "1h:30m", "3"} {
		if !strings.Contains(norm, want) {
			t.Errorf("the median row should contain %q: %q", want, norm)
		}
	}
	// No notes or ranks in it, and it is exactly as wide as the headings (Notes included), so the two make one band.
	head := lines[3]
	if lipgloss.Width(norm) != lipgloss.Width(head) {
		t.Errorf("the row is %d cells, the headings %d:\n%s\n%s", lipgloss.Width(norm), lipgloss.Width(head), norm, lines[3])
	}
}

func TestTypicalValuesAreRightAlignedUnderTheirHeadings(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = normRoutes()
	lines := tableTop(m.table())
	norm, head := lines[2], lines[3]
	// For each column the mean's right edge should be two cells short of the heading's: one for the
	// rank-mark cell the heading ends in, and one because the typical value sits under the values.
	end := func(row, text string) int { return lipgloss.Width(row[:strings.LastIndex(row, text)+len(text)]) }
	for _, c := range []struct{ heading, mean string }{{"Pay", "$60.00"}, {"Miles", "20"}, {"Dur", "1h:30m"}} {
		hEnd := end(head, c.heading)
		nEnd := end(norm, c.mean)
		if hEnd-1 != nEnd {
			t.Errorf("%s: the heading ends at cell %d but its mean ends at %d:\n%s\n%s", c.heading, hEnd, nEnd, head, norm)
		}
	}
}

func TestTheNormFollowsTheCostBasisAndTheRoutesShown(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{MPG: 10, GasPerGal: 3, Basis: BasisGas} // $0.30/mile
	m.routes = normRoutes()
	// Net = pay - 0.30 x miles: 27, 54, 81 -> median 54.
	if !strings.Contains(tableTop(m.table())[2], "$54.00") {
		t.Errorf("the Net median should be $54.00 on the gas basis:\n%s", tableTop(m.table())[2])
	}
	// A filter changes which routes are used: posted in the last 2 hours keeps the first two, median (30+60)/2.
	recent, stale := recentClock(t)
	m.routes[0].PostedAt, m.routes[1].PostedAt, m.routes[2].PostedAt = recent, recent, stale
	m.filter = Filter{PostedWithin: 2 * time.Hour}
	row := tableTop(m.table())[2]
	if !strings.Contains(row, "$45.00") || strings.Contains(row, "$60.00") {
		t.Errorf("only the routes shown should count: %q", row)
	}
}

func TestTheMedianIgnoresAnOddRouteWhereTheMeanDoesNot(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	for _, pay := range []float64{40, 42, 44, 46, 48, 50, 2000} { // one wild value
		m.routes = append(m.routes, Route{Pay: pay, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "A", Destination: "B", Fit: FitEasy})
	}
	row := tableTop(m.table())[2]
	if !strings.Contains(row, "$46.00") { // the median pay
		t.Errorf("the median pay should be $46.00, ignoring the $2000 route: %q", row)
	}
	m.norm = normMean
	if row := tableTop(m.table())[2]; strings.Contains(row, "$46.00") || !strings.Contains(row, "$324.29") {
		t.Errorf("the mean is dragged to $324.29 by the same route: %q", row)
	}
}

func TestMiddleHalfViewShowsTheRangeWhereItFits(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = normRoutes()
	m.norm = normMiddle
	row := tableTop(m.table())[2]
	if !strings.HasPrefix(strings.TrimSpace(row), "mid 50%") {
		t.Errorf("the row should be labelled mid 50%%: %q", row)
	}
	// Deliveries 1, 2, 6 have a middle half of 1.5 to 4: "1.5–4", which fits the 5-cell column. The
	// others are too narrow for a range, so they keep the median.
	if !strings.Contains(row, "1.5–4") {
		t.Errorf("deliveries should show its middle half: %q", row)
	}
	if !strings.Contains(row, "$60.00") || strings.Contains(row, "$45.00–") {
		t.Errorf("a dollar range does not fit, so the median is shown: %q", row)
	}
	if strings.Contains(row, "15.0–25.0") {
		t.Errorf("a range wider than its column must not be shown: %q", row)
	}
	lines := tableTop(m.table())
	if lipgloss.Width(lines[2]) != lipgloss.Width(lines[3]) {
		t.Errorf("the row is the wrong width:\n%s\n%s", lines[2], lines[3])
	}
}

// lineAboveTheHeadings is the line right above the column headings: the typical-values row when it is
// on, otherwise whatever precedes it (the selected route's details, or the "Basis(n/5), ..." line).
func lineAboveTheHeadings(table string) string {
	lines := strings.Split(table, "\n")
	for i, l := range lines {
		if strings.Contains(l, "Route") && strings.Contains(l, "Net/hr") && i > 0 {
			return lines[i-1]
		}
	}
	return ""
}

func TestNKeyCyclesTheTypicalValuesRow(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = normRoutes()
	if m.norm != normMedian {
		t.Fatalf("the row should start on the median, got %v", m.norm)
	}
	m = press(m, tea.KeyEsc)
	for _, want := range []normView{normMiddle, normMean, normOff, normMedian} {
		m = typeInto(m, "n")
		if m.norm != want || m.status == "" {
			t.Fatalf("n gave %v (status %q), want %v", m.norm, m.status, want)
		}
		above := strings.TrimSpace(lineAboveTheHeadings(m.table()))
		hasRow := strings.HasPrefix(above, "median") || strings.HasPrefix(above, "mid 50%") || strings.HasPrefix(above, "mean")
		if hasRow != (want != normOff) {
			t.Errorf("view %v: row present = %v, line above the headings is %q", want, hasRow, above)
		}
	}
	// With the row off, nothing is between the details and the headings.
	m.norm = normOff
	if above := lineAboveTheHeadings(m.table()); strings.HasPrefix(strings.TrimSpace(above), "median") || strings.Contains(above, "Route") {
		t.Errorf("with the row off the line above the headings is %q", above)
	}
}

func TestTheTypicalValuesRowLinesUpWhateverTheLayout(t *testing.T) {
	routes, err := (Store{Dir: "testdata"}).Load("alerts-demo")
	if err != nil {
		t.Fatal(err)
	}
	for _, view := range []normView{normMedian, normMiddle, normMean} {
		for _, mode := range []routeMode{routeInitials, routeSpaceless} {
			m := newModel(Store{})
			m.routes = routes
			m.norm, m.routeMode = view, mode
			lines := tableTop(m.table())
			if w, h := lipgloss.Width(lines[2]), lipgloss.Width(lines[3]); w != h {
				t.Errorf("%v / %v: the row is %d cells, the headings %d:\n%s\n%s", view, mode, w, h, lines[2], lines[3])
			}
		}
	}
}

func TestSideSaysWhichValuesAreFarFromTheMiddleHalf(t *testing.T) {
	s := statsOf([]float64{10, 11, 12, 13, 14, 15, 16, 17, 1000}) // middle half 12..16, so fences at 6 and 22
	for v, want := range map[float64]int{1000: 1, 22.5: 1, 22: 0, 17: 0, 14: 0, 6: 0, 5.9: -1, -50: -1} {
		if got := s.side(v); got != want {
			t.Errorf("side(%v) = %d, want %d", v, got, want)
		}
	}
	// Too few routes for quartiles to mean anything: nothing is marked.
	if few := statsOf([]float64{1, 2, 100}); few.side(100) != 0 || few.side(-100) != 0 {
		t.Error("three routes are too few to mark a deviation")
	}
	old := DeviationFence
	defer func() { DeviationFence = old }()
	DeviationFence = 0 // everything outside the middle half
	if s.side(17) != 1 || s.side(11) != -1 || s.side(14) != 0 {
		t.Errorf("with no fence: 17 -> %d, 11 -> %d, 14 -> %d", s.side(17), s.side(11), s.side(14))
	}
	// A column where everyone is alike has no spread, so the one that differs is marked.
	same := statsOf([]float64{3, 3, 3, 3, 3, 3, 75})
	if same.side(75) != 1 || same.side(3) != 0 {
		t.Errorf("no spread: 75 -> %d, 3 -> %d", same.side(75), same.side(3))
	}
}

// devRoutes are eight routes alike in everything but miles: six ordinary ones, one far above (400)
// and one far below (0.5). Pay, time and deliveries are the same, so the money columns have no spread.
func devRoutes() []Route {
	var rs []Route
	for _, miles := range []float64{10, 10.5, 11, 11.5, 12, 12.5, 400, 0.5} {
		rs = append(rs, Route{Pay: 40, Miles: miles, Duration: time.Hour, Deliveries: 2, Origin: "A", Destination: "B", Fit: FitEasy})
	}
	return rs
}

// tableTop is the table split into lines, without the blank line that pads it above the typical values.
func tableTop(table string) []string {
	lines := strings.Split(table, "\n")
	for i, l := range lines {
		if strings.Contains(l, "Basis(") && i+1 < len(lines) && (lines[i+1] == "" || strings.HasPrefix(lines[i+1], "Filtered by (")) {
			return append(lines[:i+1:i+1], lines[i+2:]...)
		}
	}
	return lines
}

// Deliveries are judged against the route's own vendor, not all vendors: a pharmacy's 12 stops are normal even
// where every other vendor has 1 or 2; a vendor with too few routes shown, or none, is not judged.
func TestDeliveriesAreJudgedAgainstTheirOwnVendor(t *testing.T) {
	mk := func(vendor string, n int) Route {
		r := dup(40, 10, time.Hour, n)
		r.Vendor = vendor
		return r
	}
	shown := []Route{mk("CVS", 12), mk("CVS", 11), mk("CVS", 12), mk("CVS", 13), mk("Omaha Steaks", 1), mk("Omaha Steaks", 2), mk("Omaha Steaks", 1), mk("Omaha Steaks", 1), mk("Omaha Steaks", 9), mk("Solo", 30), mk("", 50)}
	del := func(r Route) bool {
		for _, c := range tableColumns(Settings{}) {
			if c.name == "Del" {
				return vendorStats(shown, r, c.num).sideMin(c.num(r), 1) != 0
			}
		}
		t.Fatal("no Del column")
		return false
	}
	if del(shown[0]) {
		t.Error("12 deliveries is normal for CVS")
	}
	if !del(shown[8]) {
		t.Error("9 deliveries is far from Omaha Steaks' usual 1 or 2")
	}
	if del(shown[3]) || del(shown[9]) || del(shown[10]) {
		t.Error("13 for CVS, a lone vendor and no vendor are not judged")
	}
}

// Miles are judged against the vendor's own routes once it has enough of them, and the line says whose norm it is and
// what all routes say; with too few, against all routes as before.
func TestMilesAreJudgedAgainstTheirOwnVendorWhenItHasEnough(t *testing.T) {
	mk := func(vendor string, miles float64) Route {
		r := dup(40, miles, time.Hour, 2)
		r.Vendor = vendor
		return clean(r)
	}
	routes := []Route{mk("RoadieXD", 70), mk("RoadieXD", 72), mk("RoadieXD", 68), mk("RoadieXD", 71), mk("RoadieXD", 200), mk("Other", 10), mk("Other", 11), mk("Other", 12), mk("Other", 9), mk("Rare", 200)}
	order := make([]int, len(routes))
	for i := range order {
		order[i] = i
	}
	texts := map[int]string{}
	for _, w := range Warnings(routes, order, Settings{}) {
		if w.Kind == AlertDeviation {
			texts[w.Ranks[0]] = w.Text
		}
	}
	if texts[1] != "" {
		t.Errorf("70 mi is normal for RoadieXD: %q", texts[1])
	}
	if !strings.Contains(texts[5], "Miles 200 (typical 71 for RoadieXD, all: ") {
		t.Errorf("200 mi is far from RoadieXD's usual, and the line names the vendor and the all-routes median: %q", texts[5])
	}
	if texts[10] == "" || strings.Contains(texts[10], "for Rare") {
		t.Errorf("a vendor with one route is judged against all routes, without a vendor name: %q", texts[10])
	}
}

// A route whose items differ from its deliveries is outside the norm when the vendor's other routes (4 or more, both
// counts given) nearly always have them equal; a blank count, too few routes or a vendor that mixes is never flagged.
func TestItemsThatDifferFromDeliveriesAreOffTheVendorsNorm(t *testing.T) {
	at := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	mk := func(vendor string, items, deliveries, i int) Route {
		r := clean(dup(60+float64(i)*7, 20+float64(i)*3, time.Duration(2+i)*time.Hour, deliveries))
		r.Vendor, r.Items, r.PostedAt = vendor, items, at.Add(time.Duration(i)*time.Hour)
		return r
	}
	shown := []Route{mk("RoadieXD", 10, 10, 1), mk("RoadieXD", 12, 12, 2), mk("RoadieXD", 8, 8, 3), mk("RoadieXD", 20, 20, 4), mk("RoadieXD", 5, 5, 5),
		mk("RoadieXD", 12, 14, 6), mk("RoadieXD", 0, 9, 7),
		mk("Omaha Steaks", 6, 3, 8), mk("Omaha Steaks", 4, 2, 9), mk("Omaha Steaks", 5, 5, 10), mk("Omaha Steaks", 9, 3, 11), mk("Omaha Steaks", 8, 4, 12), mk("Omaha Steaks", 6, 6, 13),
		mk("Rare", 3, 4, 14)}
	if text, _ := itemsOffNorm(shown, shown[5]); !strings.Contains(text, "Items 12 for 14 deliveries (RoadieXD's other routes match: 5 of 5)") {
		t.Errorf("12 items for 14 deliveries on RoadieXD: %q", text)
	}
	for name, r := range map[string]Route{"equal": shown[0], "a blank items": shown[6], "a vendor that mixes": shown[7], "too few routes": shown[13]} {
		if text, _ := itemsOffNorm(shown, r); text != "" {
			t.Errorf("%s: %q", name, text)
		}
	}
}
