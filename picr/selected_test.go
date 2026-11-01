package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mattn/go-runewidth"
)

func TestSelectedLinesForARouteWithEverything(t *testing.T) {
	s := Settings{MPG: 10, GasPerGal: 3, Basis: BasisGas} // $0.30 a mile
	r := Route{Pay: 60, Miles: 14, Duration: 75 * time.Minute, Deliveries: 4, Fit: FitTight, MultiPickup: true,
		Start: "Pasadena, Maryland", End: "Severna Park VA", Items: 12, HeaviestLb: 45, TotalLb: 310.5, MaxDimIn: 52,
		TravelMiles: 20, TravelTime: 50 * time.Minute}
	summary, detail := selectedLines(r, s, 5)
	if want := "#5  Pasadena, MD → Severna Park, VA  ·  $60.00, 14.0 mi, 1h:15m, 4 deliveries"; summary != want {
		t.Errorf("summary = %q\nwant      %q", summary, want)
	}
	for _, want := range []string{
		"tight fit", "multi-pickup", "12 items", "heaviest 45 lb", "310.5 lb in all", "longest 52 in",
		"travel 20 mi, 50m keeps 41% of the pay", // the lower of the two shares: 14 of 34 miles
		"net $49.80, $23.90/hr with the travel",  // 60 - 34 mi x $0.30, over 125 minutes
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("the detail line should contain %q:\n%s", want, detail)
		}
	}
	// In the order the form asks for them, the net last.
	last := -1
	for _, part := range []string{"tight fit", "multi-pickup", "12 items", "heaviest", "in all", "longest", "travel", "net $"} {
		i := strings.Index(detail, part)
		if i <= last {
			t.Errorf("%q is out of order in %q", part, detail)
		}
		last = i
	}
}

func TestSelectedLinesForABareRouteMentionOnlyWhatWasEntered(t *testing.T) {
	s := Settings{} // no costs, so net is the pay
	summary, detail := selectedLines(Route{Pay: 40, Miles: 9, Duration: time.Hour, Deliveries: 1}, s, 1)
	if want := "#1  no start or end given  ·  $40.00, 9.0 mi, 1h:00m, 1 delivery"; summary != want {
		t.Errorf("summary = %q, want %q", summary, want)
	}
	if want := "net $40.00, $40.00/hr"; detail != want {
		t.Errorf("a bare route's detail is just its net: %q, want %q", detail, want)
	}
	for _, word := range []string{"fit", "multi", "item", "heaviest", "lb", "longest", "travel"} {
		if strings.Contains(detail, word) {
			t.Errorf("nothing about %q was entered: %q", word, detail)
		}
	}
	// One place only, and the singular for one item.
	if sum, _ := selectedLines(Route{Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 2, Start: "Bowie"}, s, 2); !strings.Contains(sum, "from Bowie") {
		t.Errorf("start only: %q", sum)
	}
	if sum, _ := selectedLines(Route{Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 2, End: "Largo"}, s, 2); !strings.Contains(sum, "to Largo") {
		t.Errorf("end only: %q", sum)
	}
	if _, d := selectedLines(Route{Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 1, Items: 1, Fit: FitNo}, s, 1); !strings.Contains(d, "1 item  ·") || !strings.Contains(d, "does not fit") {
		t.Errorf("one item and a fit of no: %q", d)
	}
	// Travel in distance alone, or in time alone.
	if _, d := selectedLines(Route{Pay: 1, Miles: 10, Duration: time.Hour, Deliveries: 1, TravelMiles: 10}, s, 1); !strings.Contains(d, "travel 10 mi keeps 50% of the pay") {
		t.Errorf("travel miles alone: %q", d)
	}
	if _, d := selectedLines(Route{Pay: 1, Miles: 10, Duration: time.Hour, Deliveries: 1, TravelTime: 30 * time.Minute}, s, 1); !strings.Contains(d, "travel 30m keeps 67% of the pay") {
		t.Errorf("travel time alone: %q", d)
	}
}

func panelModel() model {
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{
		{Pay: 90, Miles: 10, Duration: time.Hour, Deliveries: 2, Start: "Bowie, MD", End: "Largo", Fit: FitEasy, Items: 3},
		{Pay: 60, Miles: 12, Duration: time.Hour, Deliveries: 3, Start: "Laurel", End: "Odenton", Fit: FitTight},
		{Pay: 30, Miles: 8, Duration: time.Hour, Deliveries: 1, Start: "Towson", End: "Hunt Valley"},
	}
	return m
}

func TestTheDetailsAppearAboveTheTableAsTheHighlightMoves(t *testing.T) {
	m := panelModel()
	// Typing a route: no row is highlighted, so there is no panel.
	if strings.Contains(m.table(), "#1  Bowie") {
		t.Fatalf("no panel while typing a route:\n%s", m.table())
	}
	m = press(m, tea.KeyEsc)
	panel := func() (string, string) {
		lines := strings.Split(m.table(), "\n")
		// Right under the "Net = ..." line, above the typical-values row and the headings.
		if !strings.Contains(lines[1], "Net = ") {
			t.Fatalf("expected the description on line 2:\n%s", m.table())
		}
		return lines[2], lines[3]
	}
	l1, l2 := panel()
	if !strings.HasPrefix(l1, "#1  Bowie, MD → Largo") || !strings.Contains(l2, "easy fit") || !strings.Contains(l2, "3 items") {
		t.Errorf("row 1 selected:\n%s\n%s", l1, l2)
	}
	if next := strings.Split(m.table(), "\n")[4]; !strings.HasPrefix(strings.TrimSpace(next), "median") {
		t.Errorf("the typical-values row should come right after the panel: %q", next)
	}
	m = typeInto(m, "j")
	if l1, l2 = panel(); !strings.HasPrefix(l1, "#2  Laurel → Odenton") || !strings.Contains(l2, "tight fit") || strings.Contains(l2, "items") {
		t.Errorf("row 2 selected:\n%s\n%s", l1, l2)
	}
	m = typeInto(m, "j")
	if l1, l2 = panel(); !strings.HasPrefix(l1, "#3  Towson → Hunt Valley") || l2 != "net $30.00, $30.00/hr" {
		t.Errorf("row 3 selected:\n%s\n%s", l1, l2)
	}
	// Back to typing: the panel goes away.
	m = typeInto(m, "a")
	if strings.Contains(m.table(), "#3  Towson") {
		t.Errorf("the panel should go when the form is back:\n%s", m.table())
	}
}

func TestThePanelFollowsTheRankingAndTheFilterNotTheEntryOrder(t *testing.T) {
	m := panelModel()
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "s") // rank by $/hr: the same order here, so use miles instead
	m.sort = SortMiles   // fewest miles first: Towson (8), Bowie (10), Laurel (12)
	m.sel = 0
	if l1 := strings.Split(m.table(), "\n")[2]; !strings.HasPrefix(l1, "#1  Towson") {
		t.Errorf("the first row by miles is Towson: %q", l1)
	}
	m.sel = 2
	if l1 := strings.Split(m.table(), "\n")[2]; !strings.HasPrefix(l1, "#3  Laurel") {
		t.Errorf("the third row by miles is Laurel: %q", l1)
	}
	// With the miles filter on a shorter list, the panel's number is the position in what is shown.
	m.filter = Filter{MaxDuration: 90 * time.Minute}
	m.routes[0].Duration = 3 * time.Hour // Bowie is hidden by the time filter
	m.sel = 1
	if l1 := strings.Split(m.table(), "\n")[2]; !strings.HasPrefix(l1, "#2  Laurel") {
		t.Errorf("with Bowie filtered out, row 2 is Laurel: %q", l1)
	}
}

func TestThePanelNeverMovesTheTable(t *testing.T) {
	m := panelModel()
	m = press(m, tea.KeyEsc)
	height := len(strings.Split(m.table(), "\n"))
	for i := 0; i < len(m.routes); i++ {
		m.sel = i
		if got := len(strings.Split(m.table(), "\n")); got != height {
			t.Errorf("row %d selected: the table is %d lines, was %d", i+1, got, height)
		}
	}
	// Only the panel adds lines, and exactly two.
	m = typeInto(m, "a")
	if without := len(strings.Split(m.table(), "\n")); without != height-2 {
		t.Errorf("the panel should be exactly two lines: %d with, %d without", height, without)
	}
}

func TestThePanelIsCutToTheTerminalWidth(t *testing.T) {
	m := panelModel()
	m.routes[0].Start = "A very long place name that goes on, Maryland"
	m.routes[0].End = "Another very long place name that also goes on"
	m.routes[0].HeaviestLb, m.routes[0].TotalLb, m.routes[0].MaxDimIn = 45, 310.5, 52
	m = press(m, tea.KeyEsc)

	// Not known yet: nothing is cut.
	lines := strings.Split(m.table(), "\n")
	if strings.Contains(lines[2]+lines[3], "…") {
		t.Errorf("with the width unknown nothing should be cut: %q %q", lines[2], lines[3])
	}
	longest := max(runewidth.StringWidth(lines[2]), runewidth.StringWidth(lines[3]))

	next, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 30})
	m = next.(model)
	if m.width != 60 {
		t.Fatalf("width = %d, want 60", m.width)
	}
	lines = strings.Split(m.table(), "\n")
	for _, l := range lines[2:4] {
		if w := runewidth.StringWidth(l); w > 59 {
			t.Errorf("a panel line is %d cells in a 60-wide terminal (it would wrap): %q", w, l)
		}
	}
	if !strings.HasSuffix(lines[3], "…") {
		t.Errorf("a cut line should end in an ellipsis: %q", lines[3])
	}
	// Wide enough: whole again.
	next, _ = m.Update(tea.WindowSizeMsg{Width: longest + 5, Height: 30})
	m = next.(model)
	if lines = strings.Split(m.table(), "\n"); strings.Contains(lines[2]+lines[3], "…") {
		t.Errorf("a wide terminal needs no cut: %q %q", lines[2], lines[3])
	}
}

func TestNoPanelWithoutRoutes(t *testing.T) {
	m := newModel(Store{})
	m = press(m, tea.KeyEsc)
	if table := m.table(); strings.Contains(table, "#1 ") {
		t.Errorf("an empty list has nothing to describe:\n%s", table)
	}
}
