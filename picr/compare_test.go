// Tests for comparing two routes: marking with c, the comparison screen's rows, the difference and
// which value is better, stepping B and swapping, and that a changed route ends the comparison.

package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func cmpModel(t *testing.T) model {
	t.Helper()
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{
		{Pay: 40, Miles: 20, Duration: time.Hour, Deliveries: 2, Origin: "Bowie, MD", Destination: "Largo, MD", Fit: FitEasy, Vendor: "Walmart"},
		{Pay: 60, Miles: 25, Duration: 90 * time.Minute, Deliveries: 3, Origin: "Glen Burnie, MD", Destination: "Annapolis, MD", Fit: FitTight, TravelMiles: 5, TravelDuration: 10 * time.Minute},
		{Pay: 30, Miles: 10, Duration: 40 * time.Minute, Deliveries: 1, Origin: "Laurel, MD", Destination: "Bowie, MD"},
	}
	m.mode = modeCommand
	return m
}

// rowOf is the screen's line that starts with label, with its spaces collapsed.
func rowOf(t *testing.T, v, label string) string {
	t.Helper()
	for _, l := range strings.Split(plainText(v), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), label+" ") {
			return strings.Join(strings.Fields(l), " ")
		}
	}
	t.Fatalf("no %q row in:\n%s", label, plainText(v))
	return ""
}

func TestCMarksThenOpensTheComparisonOnAnotherRoute(t *testing.T) {
	m := cmpModel(t)
	order := Ranked(m.routes, m.sort, m.filter, m.settings)
	m = typeInto(m, "c")
	if m.mode != modeCommand || !m.markedA(order[0]) || !strings.Contains(m.status, "A is") {
		t.Fatalf("mode=%v status=%q; want A marked and waiting", m.mode, m.status)
	}
	if v := plainText(m.View()); !strings.Contains(v, "A ") {
		t.Errorf("the table doesn't show the A mark:\n%s", v)
	}
	m = typeInto(m, "jc")
	if m.mode != modeCompare {
		t.Fatalf("mode = %v, want the comparison", m.mode)
	}
	if m.cmpA.idx == m.cmpB.idx {
		t.Error("A and B are the same route")
	}
}

func TestCOnTheMarkedRouteCancels(t *testing.T) {
	m := typeInto(cmpModel(t), "cc")
	if m.mode != modeCommand || m.cmpA.set || !strings.Contains(m.status, "cancelled") {
		t.Errorf("mode=%v cmpA=%v status=%q", m.mode, m.cmpA.set, m.status)
	}
}

func TestTheComparisonShowsRawValuesBesideEachOtherAndTheDifference(t *testing.T) {
	m := cmpModel(t)
	m.cmpA, m.cmpB = pickOf(m.routes, 0), pickOf(m.routes, 1) // $40 / 20 mi / 1h  against  $60 / 25 mi / 1h30
	m.mode = modeCompare
	v := m.View()
	if got := rowOf(t, v, "Pay"); got != "Pay $40.00 $60.00 +$20.00 (+50.0%)" {
		t.Errorf("Pay row = %q", got)
	}
	if got := rowOf(t, v, "Miles"); got != "Miles 20 25 +5 (+25.0%)" {
		t.Errorf("Miles row = %q", got)
	}
	if got := rowOf(t, v, "Duration"); got != "Duration 1h:00m 1h:30m +30m (+50.0%)" && !strings.HasPrefix(got, "Duration 1h:00m 1h:30m +") {
		t.Errorf("Duration row = %q", got)
	}
	if got := rowOf(t, v, "Travel"); !strings.HasPrefix(got, "Travel 0.0 mi 5.0 mi +5.0 mi") {
		t.Errorf("Travel row = %q", got)
	}
	for _, want := range []string{"Compare two routes", "B − A", "A B→Largo", "B GB→Annapolis"} {
		if !strings.Contains(plainText(v), want) {
			t.Errorf("screen is missing %q:\n%s", want, plainText(v))
		}
	}
	// Text rows put the two values next to each other.
	if got := rowOf(t, v, "Fit"); got != "Fit easy tight" {
		t.Errorf("Fit row = %q", got)
	}
	if got := rowOf(t, v, "Vendor"); got != "Vendor Walmart -" {
		t.Errorf("Vendor row = %q", got)
	}
}

func TestEqualValuesShowAZeroDifference(t *testing.T) {
	m := cmpModel(t)
	m.routes[1].Pay = 40
	m.cmpA, m.cmpB = pickOf(m.routes, 0), pickOf(m.routes, 1)
	m.mode = modeCompare
	if got := rowOf(t, m.View(), "Pay"); got != "Pay $40.00 $40.00 0 (0%)" {
		t.Errorf("Pay row = %q", got)
	}
}

func TestTheBetterValueOfAPairIsGreenAndFewerMilesBeatMore(t *testing.T) {
	rows := compareRows(Route{Pay: 40, Miles: 20, Duration: time.Hour, Deliveries: 2},
		Route{Pay: 60, Miles: 25, Duration: 90 * time.Minute, Deliveries: 3}, DefaultSettings())
	by := map[string]cmpRow{}
	for _, r := range rows {
		by[r.label] = r
	}
	for label, want := range map[string]int{"Pay": 1, "Miles": -1, "Duration": -1, "Deliveries": -1, "Net pay": 1} {
		if got := by[label].better; got != want {
			t.Errorf("%s: better = %d, want %d", label, got, want)
		}
	}
	if by["Fit"].better != 0 || by["Vendor"].better != 0 {
		t.Error("a text row has no better side")
	}
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(2) // ANSI256
	defer lipgloss.SetColorProfile(old)
	m := cmpModel(t)
	m.cmpA, m.cmpB = pickOf(m.routes, 0), pickOf(m.routes, 1)
	m.mode = modeCompare
	var payLine string
	for _, l := range strings.Split(m.View(), "\n") {
		if strings.Contains(plainText(l), "$40.00") {
			payLine = l
		}
	}
	if !strings.Contains(payLine, "1;32m") {
		t.Errorf("the better pay is not green: %q", payLine)
	}
}

func TestStepBAndSwapInTheComparison(t *testing.T) {
	m := cmpModel(t)
	order := Ranked(m.routes, m.sort, m.filter, m.settings)
	m.cmpA, m.cmpB = pickOf(m.routes, order[0]), pickOf(m.routes, order[1])
	m.mode = modeCompare
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(model)
	if m.cmpB.idx != order[2] || m.cmpA.idx != order[0] {
		t.Errorf("after down: A=%d B=%d, want B on the third ranked", m.cmpA.idx, m.cmpB.idx)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	next, _ = next.(model).Update(tea.KeyMsg{Type: tea.KeyUp}) // up over A is skipped: no route before the first
	m = next.(model)
	if m.cmpB.idx == m.cmpA.idx {
		t.Error("B stepped onto A")
	}
	a, b := m.cmpA.idx, m.cmpB.idx
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	m = next.(model)
	if m.cmpA.idx != b || m.cmpB.idx != a {
		t.Errorf("swap: A=%d B=%d, want A=%d B=%d", m.cmpA.idx, m.cmpB.idx, b, a)
	}
}

func TestLeavingTheComparisonClearsTheMarks(t *testing.T) {
	for _, k := range []tea.KeyMsg{{Type: tea.KeyEsc}, {Type: tea.KeyRunes, Runes: []rune("q")}, {Type: tea.KeyRunes, Runes: []rune("c")}} {
		m := typeInto(cmpModel(t), "cjc")
		next, _ := m.Update(k)
		m = next.(model)
		if m.mode != modeCommand || m.cmpA.set || m.cmpB.set {
			t.Errorf("%v: mode=%v marks=%v/%v", k, m.mode, m.cmpA.set, m.cmpB.set)
		}
	}
}

func TestAnEditedOrDeletedRouteEndsTheComparison(t *testing.T) {
	m := typeInto(cmpModel(t), "cjc")
	if m.mode != modeCompare {
		t.Fatal("not comparing")
	}
	m.routes[m.cmpB.idx].Pay += 5 // an edit changes what B looked like
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(model)
	if m.mode != modeCommand || !strings.Contains(m.status, "changed") {
		t.Errorf("mode=%v status=%q; want the comparison ended", m.mode, m.status)
	}
	// A mark on a route that was cut is gone too.
	m = typeInto(cmpModel(t), "c")
	m.routes = m.routes[1:]
	if m.markedA(m.cmpA.idx) {
		t.Error("a mark outlived its route")
	}
}

func TestTheComparisonFitsEightyColumns(t *testing.T) {
	m := cmpModel(t)
	m.routes[0].Origin = "A very long origin name that goes on, Maryland"
	m.routes[1].Vendor = "A vendor with a very long name indeed"
	m.cmpA, m.cmpB = pickOf(m.routes, 0), pickOf(m.routes, 1)
	m.mode = modeCompare
	m.width = 80
	for _, l := range strings.Split(plainText(m.compareView()), "\n") {
		if w := lipgloss.Width(l); w > 80 {
			t.Errorf("%d cells wide: %q", w, l)
		}
	}
}

func TestAShortTerminalDropsTheLastRowsAndSaysSo(t *testing.T) {
	m := cmpModel(t)
	m.cmpA, m.cmpB = pickOf(m.routes, 0), pickOf(m.routes, 1)
	m.mode = modeCompare
	m.width, m.height = 80, 24
	v := plainText(m.View())
	if !strings.Contains(v, "more rows") || strings.Contains(v, "Destination") || !strings.Contains(v, "Net/hr") {
		t.Errorf("short terminal:\n%s", v)
	}
	if n := strings.Count(v, "\n"); n > 24 {
		t.Errorf("%d lines on a 24-line terminal", n)
	}
	m.height = 60
	if v := plainText(m.View()); strings.Contains(v, "more rows") || !strings.Contains(v, "Destination") {
		t.Errorf("tall terminal:\n%s", v)
	}
}
