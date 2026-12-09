package main

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"strings"
	"testing"
	"time"
)

// insightDay is the day the next offer from insightOffers is posted on: more than a day apart, so none of them is taken for
// an offer entered twice (the same vendor, three of pay, miles, time and deliveries alike, within a day).
var insightDay = 1

func insightOffers(vendor, carrier string, pays ...float64) []Route {
	var rs []Route
	for _, p := range pays { // 1 h, 10 mi: net = pay - 2 on the simple basis
		r := offer(vendor, 10, 1, p)
		r.Carrier = carrier
		insightDay += 2
		r.PostedAt = time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local).AddDate(0, 0, insightDay)
		rs = append(rs, r)
	}
	return rs
}

func TestRouteInsightComparesWithTheVendorAndTheCarrierHereAndInAll(t *testing.T) {
	s := simpleSettings()
	s.NetHrTarget = 20
	insightDay = 1
	mine := insightOffers("Walmart", "Roadie", 40)[0]
	set := append([]Route{mine}, insightOffers("Walmart", "Roadie", 20, 25, 30)...) // here: Walmart median net 23
	all := append(append([]Route(nil), set...), insightOffers("Walmart", "Roadie", 10, 12, 14, 16)...)
	all = append(all, insightOffers("CVS", "DoorDash", 60, 70, 80)...)
	lines := RouteInsight(mine, set, all, s, Bands{}, nil)
	text := strings.Join(lines, "\n")
	// The route is never compared with itself: it is in both lists, and the vendor's other offers are 3 here, 7 in all.
	for _, want := range []string{"Net $38.00/hr", "net #1 of 4 here", "Walmart median: Δ +$24.00/hr · here $23.00/hr (3) · all $14.00/hr (7)", "Roadie median: Δ +$24.00/hr · here $23.00/hr (3) · all $14.00/hr (7)"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if !strings.HasPrefix(lines[0], "Take") {
		t.Errorf("a route far over its vendor and the good line: %q", lines[0])
	}
	for _, l := range lines {
		if strings.Contains(l, "..") {
			t.Errorf("a doubled full stop: %q", l)
		}
	}
}

func TestTheVerdictFollowsTheGoodLineAndNotBeingMateriallyUnderWhatIsUsual(t *testing.T) {
	s := simpleSettings()
	insightDay = 1
	vendor := insightOffers("V", "C", 50, 52, 54, 56) // net 48 to 54: median 51, lower quartile 49.5
	verdictOf := func(s Settings, pay float64, kinds ...AlertKind) string {
		r := offer("V", 10, 1, pay)
		r.Carrier = "C"
		return RouteInsight(r, vendor, vendor, s, Bands{}, kinds)[0]
	}
	s.NetHrTarget = 30
	for pay, want := range map[float64]string{
		60: "Take: over the good line", 40: "Take: over the good line", // under what the vendor usually pays, but over the line
		20: "Skip: under the good line and under $49.50/hr, the low end of its vendor's offers",
	} {
		if got := verdictOf(s, pay); !strings.HasPrefix(got, want) {
			t.Errorf("target 30, pay %v: %q, want %q", pay, got, want)
		}
	}
	s.NetHrTarget = 60 // nothing is over the line: the quartile decides between Fair and Skip
	for pay, want := range map[float64]string{
		55: "Fair: under the good line, but over $49.50/hr, the low end of its vendor's offers", 51.5: "Fair", 50: "Skip",
	} {
		if got := verdictOf(s, pay); !strings.HasPrefix(got, want) {
			t.Errorf("target 60, pay %v: %q, want %q", pay, got, want)
		}
	}
	// A tight cluster: a few cents under the middle (and under the quartile) is still Fair, because the dollar floor holds.
	insightDay = 1
	vendor = insightOffers("V", "C", 50, 50.10, 50.20, 50.30)
	if got := verdictOf(s, 49.95); !strings.HasPrefix(got, "Fair") {
		t.Errorf("five cents under the lower quartile of a tight cluster: %q", got)
	}
	if got := verdictOf(s, 48.5); !strings.HasPrefix(got, "Skip") { // over a dollar under the median
		t.Errorf("well under: %q", got)
	}
	// A vendor with too few offers is judged against all offers, and with none anywhere against the $14 minimum.
	if got := RouteInsight(offer("New", 10, 1, 10), nil, nil, s, Bands{}, nil)[0]; !strings.HasPrefix(got, "Skip") || !strings.Contains(got, "minimum") { // net $8
		t.Errorf("alone and under the minimum: %q", got)
	}
	s.NetHrTarget = 100
	if got := RouteInsight(offer("New", 10, 1, 20), nil, nil, s, Bands{}, nil)[0]; !strings.HasPrefix(got, "Fair") || !strings.Contains(got, "minimum") { // net $18
		t.Errorf("alone and over the minimum: %q", got)
	}
}

func TestAlertsStopLowerOrOnlyNoteTheVerdict(t *testing.T) {
	s := simpleSettings()
	s.Miles = MilesFrom // so the travel alert has a drive to measure
	s.NetHrTarget = 10  // so the money alone is a Take
	insightDay = 1
	vendor := insightOffers("V", "C", 50, 52, 54, 56)
	advice := func(mod func(*Route), kinds ...AlertKind) RowAdvice {
		r := offer("V", 10, 1, 60)
		r.Carrier = "C"
		r.FitConfirmedAt = time.Now() // a confirmed fit unless a case says otherwise
		if mod != nil {
			mod(&r)
		}
		a, ok := RouteAdvice(r, vendor, vendor, s, kinds)
		if !ok {
			t.Fatal("not rated")
		}
		return a
	}
	line := func(a RowAdvice) string { return a.V.String() + ": " + a.Text }
	same := func(got, want []string) bool { return strings.Join(got, "|") == strings.Join(want, "|") }
	if a := advice(nil); line(a) != "Take: over the good line" || len(a.Stops)+len(a.Lowers)+len(a.Notes) != 0 {
		t.Fatalf("no alerts: %+v", a)
	}
	// Stops: Skip whatever the money; the first line only says so, the alerts line says which.
	for kind, why := range map[AlertKind]string{AlertNoFit: "does not fit", AlertInconsistent: "details do not add up"} {
		if a := advice(nil, kind); line(a) != "Skip: stopped by alerts" || !same(a.Stops, []string{why}) {
			t.Errorf("%v: %+v", kind, a)
		}
	}
	// Lowers one step: an unknown fit (until confirmed), a fit that contradicts the load, many deliveries, red travel, a very heavy item.
	unknown := func(r *Route) { r.FitConfirmedAt = time.Time{} }
	for _, c := range []struct {
		name string
		mod  func(*Route)
		kind AlertKind
		why  string
	}{
		{"fit not known", unknown, AlertFitUnsure, "fit not known"},
		{"fit contradicts", nil, AlertFit, "fit contradicts the load"},
		{"many deliveries", nil, AlertMany, "many deliveries"},
		{"travel", func(r *Route) { r.Pay, r.TravelMiles, r.TravelDuration = 900, 100, 5*time.Hour }, AlertTravel, "travel eats the pay"}, // the pay is high so the money stays over the line with the drive counted
		{"very heavy", func(r *Route) { r.HeaviestLb = 120 }, AlertHeavy, "an item over 100 lb"},
	} {
		a := advice(c.mod, c.kind)
		if line(a) != "Fair: over the good line · lowered by alerts" || !same(a.Lowers, []string{c.why}) || len(a.Notes) != 0 {
			t.Errorf("%s: %+v", c.name, a)
		}
	}
	if a := advice(nil, AlertFitUnsure); a.V != verdictTake || len(a.Lowers) != 0 {
		t.Errorf("a confirmed fit still lowers it: %+v", a)
	}
	// Once, however many: Take goes to Fair, not to Skip, and both are listed.
	if a := advice(unknown, AlertFitUnsure, AlertMany); a.V != verdictFair || !same(a.Lowers, []string{"fit not known", "many deliveries"}) {
		t.Errorf("two lowers: %+v", a)
	}
	// Notes only: the verdict stays and the alerts line lists them.
	tight := func(r *Route) { r.Fit, r.FitConfirmedAt = FitTight, time.Time{} } // tight and not yet confirmed
	if a := advice(tight, AlertTight); line(a) != "Take: over the good line" || !same(a.Notes, []string{"tight fit"}) {
		t.Errorf("tight fit: %+v", a)
	}
	if a := advice(tight, AlertTight, AlertOutlier, AlertSpeed, AlertHeavy); !same(a.Notes, []string{"tight fit", "pay far above the others", "speed", "heavy item"}) || a.V != verdictTake {
		t.Errorf("notes: %+v", a)
	}
	if a := advice(nil, AlertTight); len(a.Notes) != 0 {
		t.Errorf("a confirmed tight fit is not a note: %+v", a)
	}
	// A Fair is lowered to Skip.
	s.NetHrTarget = 60
	if a := advice(unknown, AlertFitUnsure); a.V != verdictSkip || !strings.HasSuffix(a.Text, "lowered by alerts") {
		t.Errorf("fair with an unknown fit: %+v", a)
	}
}

func TestTheAnalysisTabHasAnAlertsLineUnderTheVerdictWithTheIconsAndWhatBrokeIt(t *testing.T) {
	m := newModel(Store{})
	m.settings = simpleSettings()
	m.settings.NetHrTarget = 10
	insightDay = 1
	m.routes = insightOffers("V", "C", 50, 52, 54, 56)
	for i := range m.routes {
		m.routes[i].Fit = FitEasy
		m.routes[i].Miles = 10 + 7*float64(i) // not alike, so none is a possible duplicate of another
		m.routes[i].HeaviestLb = 5            // and nothing is missing from a top route
	}
	m.routes[0].Fit = FitNo // one route does not fit: an alert that stops the verdict
	m = press(m, tea.KeyEsc)
	for i, idx := range m.ranked() {
		if idx == 0 {
			m.sel = i
		}
	}
	m = typeInto(m, "1")
	lines := m.panelLines()
	if len(lines) < 3 || !strings.HasPrefix(plainText(lines[0]), "Skip: stopped by alerts") {
		t.Fatalf("the verdict: %v", lines)
	}
	if want := "Alerts 1: " + AlertNoFit.Symbol() + " · stopped by: does not fit"; plainText(lines[1]) != want {
		t.Errorf("the alerts line %q, want %q", plainText(lines[1]), want)
	}
	// A route with no alerts has no alerts line: the second line is the standing.
	m.sel = 1
	if lines = m.panelLines(); strings.HasPrefix(plainText(lines[1]), "Alerts") || !strings.HasPrefix(plainText(lines[1]), "Net ") {
		t.Errorf("a clean route: %q", plainText(lines[1]))
	}
}

func TestRouteInsightSaysNothingItHasTooFewOffersFor(t *testing.T) {
	s := simpleSettings()
	mine := offer("Lone", 10, 1, 40)
	lines := RouteInsight(mine, []Route{mine}, nil, s, Bands{}, nil)
	text := strings.Join(lines, "\n")
	if strings.Contains(text, "median") || strings.Contains(text, "beats") || strings.Contains(text, "Length") || strings.Contains(text, "Posted around") {
		t.Errorf("a lone route is compared with nothing:\n%s", text)
	}
	if !strings.Contains(text, "Lone: no other offers") && !strings.Contains(text, "Vendor Lone: no other offers to compare with") {
		t.Errorf("it should say the vendor has no other offers:\n%s", text)
	}
	if got := RouteInsight(Route{}, nil, nil, s, Bands{}, nil); len(got) != 1 || !strings.Contains(got[0], "needs a pay") {
		t.Errorf("an unfinished route: %v", got)
	}
}

func TestTheAnalysisTabIsKey4ReadsTheSavedOffersAndGoesBackOnTheSameKey(t *testing.T) {
	m := analysisModel(t) // two saved sets: Delta in "one", Omaha Steaks in "two"
	m.routes, _ = m.store.Load("one")
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "1")
	if m.panelTab != tabAnalysis || len(m.allOffers) != 8 {
		t.Fatalf("tab %v, %d saved offers read", m.panelTab, len(m.allOffers))
	}
	v := squash(plainText(m.View()))
	for _, want := range []string{"1 Analysis", "net #1 of", "Vendor Delta median: Δ", "all"} {
		if !strings.Contains(v, want) {
			t.Errorf("the tab lacks %q:\n%s", want, v)
		}
	}
	m = typeInto(m, "1")
	if m.panelTab != tabAlerts {
		t.Errorf("the same key did not go back to Alerts: %v", m.panelTab)
	}
}

func TestDeltasAreColouredBadGoodAndReallyGoodAndTheTakeWordIsBold(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(profile)
	base := lipgloss.NewStyle()
	for _, c := range []struct {
		line, want string
		not        string
	}{
		{"Vendor X median: here $14.00/hr (3) · Δ -$2.50/hr", "\x1b[31m-$2.50/hr", ""},          // a loss: red
		{"Vendor X median: here $14.00/hr (3) · Δ +$2.50/hr", "\x1b[32m+$2.50/hr", "46"},        // a gain: green
		{"Vendor X median: here $14.00/hr (3) · Δ +$13.83/hr", "\x1b[1;38;5;46m+$13.83/hr", ""}, // a big gain: bright green, bold
		{"Vendor X median: here $14.00/hr (3) · Δ +$4.99/hr", "\x1b[32m+$4.99/hr", "46"},        // just under InsightGreat
		{"Vendor X median: here $14.00/hr (3) · Δ +$5.00/hr", "\x1b[1;38;5;46m+$5.00/hr", ""},   // at it
		{"Net -$3.20/hr · #4 of 9 here", "", "\x1b[31m"},                                        // a negative net is not a delta
	} {
		got := styleDeltas(c.line, base)
		if c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%q: %q does not contain %q", c.line, got, c.want)
		}
		if c.not != "" && strings.Contains(got, c.not) {
			t.Errorf("%q: %q contains %q", c.line, got, c.not)
		}
	}
	if plainText(styleDeltas("a · Δ +$1.00/hr · b", base)) != "a · Δ +$1.00/hr · b" {
		t.Error("colouring changed the text")
	}
	// In the tab: the advice's Take is bold and the rest of it is not.
	m := analysisModel(t)
	m.routes, _ = m.store.Load("one")
	m.settings.NetHrTarget = 10 // a low good line: this route is a Take
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "1")
	lines := m.panelLines()
	last := lines[0] // the conclusion is the first line
	if !strings.HasPrefix(plainText(last), "Take") || !strings.HasPrefix(last, "\x1b[1;38;5;46mTake") || strings.Contains(strings.TrimPrefix(last, "\x1b[1;38;5;46mTake"), "\x1b[1;") {
		t.Errorf("the advice: %q", last)
	}
}

func TestTheAnalysisTabShowsTheVerdictInItsColourWhicheverTabIsShown(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(profile)
	insightDay = 1
	vendor := insightOffers("V", "C", 50, 52, 54, 56, 20) // net 48 to 54, and a poor one at 18
	m := newModel(Store{})
	m.settings = simpleSettings()
	m.routes = vendor
	m = press(m, tea.KeyEsc)
	// The route highlighted decides: the last row is the poor one.
	for _, c := range []struct {
		row    int
		target float64
		word   string
		colour string
	}{
		{0, 10, "Take", "\x1b[1;38;5;46m▲ Take"},  // over the good line and over its vendor's usual
		{0, 60, "Fair", "\x1b[1;38;5;220m► Fair"}, // under the good line, over its vendor's median
		{4, 30, "Skip", "\x1b[1;38;5;203m▼ Skip"}, // under the good line and under its vendor's usual
	} {
		m.settings.NetHrTarget, m.sel = c.target, c.row
		strip := m.panelStrip(6)
		if !strings.Contains(plainText(strip), "1 Analysis "+adviceIconFor(c.word)+" "+c.word) || !strings.Contains(strip, c.colour) {
			t.Errorf("row %d target %v: %q", c.row, c.target, strip)
		}
		if m.activeTab() != tabAlerts {
			t.Fatal("the indicator should show with another tab open")
		}
	}
	// Nothing to say about no route.
	m.routes = nil
	if strip := plainText(m.panelStrip(6)); strings.ContainsAny(strip, "▲►▼") {
		t.Errorf("an indicator with no route: %q", strip)
	}
	// And it is the same word the tab itself opens with.
	m.routes, m.settings.NetHrTarget, m.sel = vendor, 10, 0
	m = typeInto(m, "1")
	if first := plainText(m.panelLines()[0]); !strings.HasPrefix(first, m.adviceWord()) {
		t.Errorf("the tab says %q, the indicator %q", first, m.adviceWord())
	}
}
