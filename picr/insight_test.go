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
	lines := RouteInsight(mine, set, all, s, Bands{})
	text := strings.Join(lines, "\n")
	// The route is never compared with itself: it is in both lists, and the vendor's other offers are 3 here, 7 in all.
	for _, want := range []string{"Net $38.00/hr", "#1 of 4 here", "Walmart median: here $23.00/hr (3) · all $14.00/hr (7) · this +$24.00/hr", "Roadie median: here $23.00/hr (3) · all $14.00/hr (7)"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if !strings.HasPrefix(lines[len(lines)-1], "Take") {
		t.Errorf("a route far over its vendor and the good line: %q", lines[len(lines)-1])
	}
	for _, l := range lines {
		if strings.Contains(l, "..") {
			t.Errorf("a doubled full stop: %q", l)
		}
	}
}

func TestRouteInsightAdviceFollowsTheGoodLineAndTheVendorsUsual(t *testing.T) {
	s := simpleSettings()
	s.NetHrTarget = 30
	insightDay = 1
	vendor := insightOffers("V", "C", 50, 52, 54, 56) // net 48 to 54
	last := func(pay float64) string {
		r := offer("V", 10, 1, pay)
		r.Carrier = "C"
		lines := RouteInsight(r, vendor, vendor, s, Bands{})
		return lines[len(lines)-1]
	}
	for pay, want := range map[float64]string{60: "Take: over the good line", 40: "Take, but below what this vendor usually pays", 20: "Skip unless nothing better turns up: under the good line and below its vendor's usual"} {
		if got := last(pay); !strings.HasPrefix(got, want) {
			t.Errorf("pay %v: %q, want %q", pay, got, want)
		}
	}
	s.NetHrTarget = 60
	if got := last(55); !strings.HasPrefix(got, "Fair") { // under the good line, over the vendor's median 51
		t.Errorf("under the good line but better than the vendor: %q", got)
	}
}

func TestRouteInsightSaysNothingItHasTooFewOffersFor(t *testing.T) {
	s := simpleSettings()
	mine := offer("Lone", 10, 1, 40)
	lines := RouteInsight(mine, []Route{mine}, nil, s, Bands{})
	text := strings.Join(lines, "\n")
	if strings.Contains(text, "median") || strings.Contains(text, "beats") || strings.Contains(text, "Length") || strings.Contains(text, "Posted around") {
		t.Errorf("a lone route is compared with nothing:\n%s", text)
	}
	if !strings.Contains(text, "Lone: no other offers") && !strings.Contains(text, "Vendor Lone: no other offers to compare with") {
		t.Errorf("it should say the vendor has no other offers:\n%s", text)
	}
	if got := RouteInsight(Route{}, nil, nil, s, Bands{}); len(got) != 1 || !strings.Contains(got[0], "needs a pay") {
		t.Errorf("an unfinished route: %v", got)
	}
}

func TestTheAnalysisTabIsKey4ReadsTheSavedOffersAndGoesBackOnTheSameKey(t *testing.T) {
	m := analysisModel(t) // two saved sets: Delta in "one", Omaha Steaks in "two"
	m.routes, _ = m.store.Load("one")
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "4")
	if m.panelTab != tabAnalysis || len(m.allOffers) != 8 {
		t.Fatalf("tab %v, %d saved offers read", m.panelTab, len(m.allOffers))
	}
	v := squash(plainText(m.View()))
	for _, want := range []string{"4 Analysis", "#1 of", "Vendor Delta median: here", "all"} {
		if !strings.Contains(v, want) {
			t.Errorf("the tab lacks %q:\n%s", want, v)
		}
	}
	m = typeInto(m, "4")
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
		{"Vendor X median: here $14.00/hr (3) · this -$2.50/hr", "\x1b[31m-$2.50/hr", ""},          // a loss: red
		{"Vendor X median: here $14.00/hr (3) · this +$2.50/hr", "\x1b[32m+$2.50/hr", "46"},        // a gain: green
		{"Vendor X median: here $14.00/hr (3) · this +$13.83/hr", "\x1b[1;38;5;46m+$13.83/hr", ""}, // a big gain: bright green, bold
		{"Vendor X median: here $14.00/hr (3) · this +$4.99/hr", "\x1b[32m+$4.99/hr", "46"},        // just under InsightGreat
		{"Vendor X median: here $14.00/hr (3) · this +$5.00/hr", "\x1b[1;38;5;46m+$5.00/hr", ""},   // at it
		{"Net -$3.20/hr · #4 of 9 here", "", "\x1b[31m"},                                           // a negative net is not a delta
	} {
		got := styleDeltas(c.line, base)
		if c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%q: %q does not contain %q", c.line, got, c.want)
		}
		if c.not != "" && strings.Contains(got, c.not) {
			t.Errorf("%q: %q contains %q", c.line, got, c.not)
		}
	}
	if plainText(styleDeltas("a · this +$1.00/hr · b", base)) != "a · this +$1.00/hr · b" {
		t.Error("colouring changed the text")
	}
	// In the tab: the advice's Take is bold and the rest of it is not.
	m := analysisModel(t)
	m.routes, _ = m.store.Load("one")
	m.settings.NetHrTarget = 10 // a low good line: this route is a Take
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "4")
	lines := m.panelLines()
	last := lines[len(lines)-1]
	if !strings.HasPrefix(plainText(last), "Take") || !strings.HasPrefix(last, "\x1b[1;32mTake") || strings.Contains(strings.TrimPrefix(last, "\x1b[1;32mTake"), "\x1b[1;") {
		t.Errorf("the advice: %q", last)
	}
}
