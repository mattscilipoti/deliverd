// Comparing two routes: c marks the highlighted route, c on another opens a screen with the two side
// by side, their raw values next to each other and the difference (B - A) after them. In it the up and
// down keys step B through the other routes and x swaps the two.

package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

// A cmpPick is a route marked for comparison: its place in m.routes and how it looked when marked, so
// an edit, a cut or another set shows up as the pick no longer matching and clears it.
type cmpPick struct {
	set bool
	idx int
	key string
}

func pickOf(routes []Route, i int) cmpPick {
	return cmpPick{set: true, idx: i, key: fmt.Sprint(routes[i])}
}

// pickedRoute is the route a pick still stands for.
func (m model) pickedRoute(p cmpPick) (Route, bool) {
	if !p.set || p.idx < 0 || p.idx >= len(m.routes) || fmt.Sprint(m.routes[p.idx]) != p.key {
		return Route{}, false
	}
	return m.routes[p.idx], true
}

// markedA is true for the route that is marked A and waiting for a second.
func (m model) markedA(i int) bool {
	_, ok := m.pickedRoute(m.cmpA)
	return ok && m.cmpA.idx == i
}

func (m *model) clearCompare() { m.cmpA, m.cmpB = cmpPick{}, cmpPick{} }

// markCompare is the c key in the table: the first press marks A, a press on another route marks B and
// opens the comparison, and a press on A again cancels.
func (m *model) markCompare(order []int) {
	if len(order) == 0 {
		return
	}
	i := order[m.sel]
	name := routeName(m.routes[i], i+1, m.routeMode, m.settings.HomeState)
	if _, ok := m.pickedRoute(m.cmpA); !ok {
		m.cmpA = pickOf(m.routes, i)
		m.status = info("Compare: A is " + name + ". Press c on another route (c here again cancels)")
		return
	}
	if m.cmpA.idx == i {
		m.clearCompare()
		m.status = info("Compare cancelled")
		return
	}
	m.cmpB = pickOf(m.routes, i)
	m.mode = modeCompare
}

// updateCompare is the key handler of the comparison screen.
func (m model) updateCompare(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	back := func() (tea.Model, tea.Cmd) {
		m.clearCompare()
		m.mode = modeCommand
		return m, nil
	}
	a, aok := m.pickedRoute(m.cmpA)
	_, bok := m.pickedRoute(m.cmpB)
	_ = a
	if !aok || !bok {
		m.status = info("A route being compared changed, so the comparison ended")
		return back()
	}
	switch key.String() {
	case "esc", "q", "c":
		return back()
	case "x": // swap A and B
		m.cmpA, m.cmpB = m.cmpB, m.cmpA
	case "up", "k", "down", "j":
		step := 1
		if key.String() == "up" || key.String() == "k" {
			step = -1
		}
		order := Ranked(m.routes, m.sort, m.filter, m.settings)
		p := -1
		for i, idx := range order {
			if idx == m.cmpB.idx {
				p = i
			}
		}
		for n := p + step; n >= 0 && n < len(order); n += step {
			if order[n] != m.cmpA.idx { // B steps over A
				m.cmpB = pickOf(m.routes, order[n])
				m.sel = n
				break
			}
		}
	}
	return m, nil
}

// A cmpRow is one line of the comparison: a label, the two raw values, and B - A.
type cmpRow struct {
	label, a, b, delta string
	better             int // -1: A is better, 1: B is, 0: neither or no judgement
}

// numRow compares one number. format writes it with its unit; higherBetter says which way is better.
func numRow(label string, fa, fb float64, format func(float64) string, higherBetter bool) cmpRow {
	if math.IsNaN(fa) || math.IsInf(fa, 0) || math.IsNaN(fb) || math.IsInf(fb, 0) {
		return cmpRow{label: label, a: "n/a", b: "n/a"}
	}
	row := cmpRow{label: label, a: format(fa), b: format(fb)}
	d, differs := delta(fa, fb, func(f float64) string { return format(math.Abs(f)) })
	row.delta = strings.TrimPrefix(d, "Δ ")
	if differs {
		row.better = -1
		if (fb > fa) == higherBetter {
			row.better = 1
		}
	}
	return row
}

func textRow(label, a, b string) cmpRow {
	dash := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return "-"
		}
		return s
	}
	return cmpRow{label: label, a: dash(a), b: dash(b)}
}

func bidWords(r Route) string {
	switch {
	case r.Denied():
		return "denied"
	case r.Accepted():
		return "accepted"
	case r.Offered():
		return "offered"
	}
	return "none"
}

// compareRows are the lines of the comparison for routes ra and rb under the settings s.
func compareRows(ra, rb Route, s Settings) []cmpRow {
	cols := map[string]column{}
	for _, c := range tableColumns(s) {
		cols[c.name] = c
	}
	// A table column: its own format, and the ranking's idea of better (the fewest miles, the shortest time).
	col := func(label, name string) cmpRow {
		c := cols[name]
		higher := c.key != SortMiles && c.key != SortDuration && c.key != SortDeliveries
		return numRow(label, c.num(ra), c.num(rb), c.format, higher)
	}
	hours := func(f float64) string { return FormatDuration(time.Duration(f * float64(time.Hour))) }
	miles := func(f float64) string { return fmt.Sprintf("%.1f mi", f) }
	rows := []cmpRow{
		col("Net/hr", "Net/hr"), col("Net pay", "Net Pay"), col("Pay", "Pay"), col("$/hr", "$/hr"), col("Route/hr", "Rte/hr"),
		col("Miles", "Miles"),
		numRow("Travel", ra.TravelMiles, rb.TravelMiles, miles, false),
		numRow("Driven", s.DrivenMiles(ra), s.DrivenMiles(rb), miles, false),
		col("Duration", "Dur"),
		numRow("Travel time", ra.TravelDuration.Hours(), rb.TravelDuration.Hours(), hours, false),
		numRow("Driven time", s.DrivenDuration(ra).Hours(), s.DrivenDuration(rb).Hours(), hours, false),
		col("Deliveries", "Del"), col("$/mile", "$/mi"), col("$/delivery", "$/del"),
	}
	if ra.Items > 0 || rb.Items > 0 {
		rows = append(rows, numRow("Items", float64(ra.ItemCount()), float64(rb.ItemCount()), count, true))
		rows[len(rows)-1].better = 0
	}
	for _, w := range []struct {
		label string
		a, b  float64
	}{{"Heaviest lb", ra.HeaviestLb, rb.HeaviestLb}, {"Total lb", ra.TotalLb, rb.TotalLb}} {
		if w.a > 0 || w.b > 0 {
			r := numRow(w.label, w.a, w.b, func(f float64) string { return fmt.Sprintf("%g", f) }, false)
			r.better = 0
			rows = append(rows, r)
		}
	}
	posted := func(r Route) string {
		if r.PostedAt.IsZero() {
			return ""
		}
		return FormatWhen(r.PostedAt, time.Time{})
	}
	pickups := func(r Route) string {
		if r.MultiPickup {
			return "multi"
		}
		return "single"
	}
	return append(rows,
		textRow("Fit", ra.Fit.String(), rb.Fit.String()),
		textRow("Pickups", pickups(ra), pickups(rb)),
		textRow("Carrier", ra.Carrier, rb.Carrier),
		textRow("Vendor", ra.Vendor, rb.Vendor),
		textRow("Origin", ra.Origin, rb.Origin),
		textRow("Destination", ra.Destination, rb.Destination),
		textRow("Posted", posted(ra), posted(rb)),
		textRow("Bid", bidWords(ra), bidWords(rb)),
	)
}

// compareView is the comparison screen: a bold title and a dim line, the headings as a reversed band,
// then a row for each fact with the better value of a pair in green.
func (m model) compareView() string {
	ra, aok := m.pickedRoute(m.cmpA)
	rb, bok := m.pickedRoute(m.cmpB)
	if !aok || !bok {
		return dimStyle.Render("Nothing to compare.") + "\n"
	}
	width := 80
	if m.width > 0 {
		width = m.width - 1
	}
	const labelW, deltaW = 12, 19
	maxVal := max((width-labelW-deltaW-3)/2, 10) // the most a value column may take
	rows := compareRows(ra, rb, m.settings)
	valW := min(18, maxVal)  // room for the two routes' names in the headings
	for _, r := range rows { // as wide as the widest value, within the screen
		valW = max(valW, min(max(runewidth.StringWidth(r.a), runewidth.StringWidth(r.b)), maxVal))
	}
	nameA := routeName(ra, m.cmpA.idx+1, m.routeMode, m.settings.HomeState)
	nameB := routeName(rb, m.cmpB.idx+1, m.routeMode, m.settings.HomeState)
	cell := func(s string, w int, right bool) string {
		s = runewidth.Truncate(s, w, "…")
		if right {
			return padLeft(s, w)
		}
		return padRight(s, w)
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render("Compare two routes") + "\n")
	b.WriteString(dimStyle.Render("Raw values side by side, then B − A. Green is the better of a pair.") + "\n\n")
	head := cell("", labelW, false) + " " + cell("A "+nameA, valW, true) + " " + cell("B "+nameB, valW, true) + " " + cell("B − A", deltaW, true)
	b.WriteString(lipgloss.NewStyle().Reverse(true).Bold(true).Render(padRight(head, lipgloss.Width(head))) + "\n")
	more := 0
	if m.height > 0 { // on a short terminal the last rows (the text ones) are dropped, and the count says so
		if room := m.height - 11; room >= 5 && len(rows) > room {
			more, rows = len(rows)-(room-1), rows[:room-1]
		}
	}
	for _, r := range rows {
		a, bb := cell(r.a, valW, true), cell(r.b, valW, true)
		switch r.better {
		case -1:
			a = okStyle.Render(a)
		case 1:
			bb = okStyle.Render(bb)
		}
		b.WriteString(dimStyle.Render(cell(r.label, labelW, false)) + " " + a + " " + bb + " " + dimStyle.Render(cell(r.delta, deltaW, true)) + "\n")
	}
	if more > 0 {
		b.WriteString(dimStyle.Render(fmt.Sprintf("… %d more rows: a taller terminal shows them", more)) + "\n")
	}
	return b.String()
}
