// The analysis screen (A in the table): the arithmetic of analysis.go laid out as a summary, the advice
// (take, watch for, best time, route length) and a breakdown table with a tab per dimension. It reads
// every saved set when opened, so it shows the saved routes, not unsaved changes on screen. Its net $/hr
// basis is its own (x), starting at the default one, so leaving does not change the table's basis.

package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

// tabMatrix is the tab after the dimensions: the vendor-by-length matrix.
const tabMatrix = int(NumDims)

// analysisView is the analysis screen's state.
type analysisView struct {
	routes   []Route // every saved offer, duplicates left out, before the filters
	sets     int     // how many saved sets they came from
	dropped  int     // routes left out as the same offer entered twice
	failed   []string
	settings Settings // the costs, with the basis this screen is on
	filter   AnalysisFilter
	tab      int
	sort     GroupSort
	bands    Bands
	scroll   int
}

// openAnalysis loads every saved set and shows the screen.
func (m model) openAnalysis() (tea.Model, tea.Cmd) {
	if err := m.storeAvailable(); err != nil {
		m.err = err
		return m, nil
	}
	names, err := allSets(m.store)
	if err != nil {
		m.err = err
		return m, nil
	}
	a := analysisView{settings: m.settings, sort: SortGroupMedian}
	a.settings.Basis, a.settings.Miles = DefaultBasis, DefaultMiles // the screen starts on the default basis and miles, whatever the table is on
	var all []Route
	for _, name := range names {
		routes, err := m.store.Load(name)
		if err != nil {
			a.failed = append(a.failed, name)
			continue
		}
		a.sets++
		for _, r := range routes {
			r.Set = name // so an offer can be found again: its set and its number in it
			all = append(all, r)
		}
	}
	if len(all) == 0 {
		m.status = "No saved routes to analyse"
		return m, nil
	}
	a.routes, a.dropped = Dedupe(all)
	m.analysis = a
	m.err = nil
	if len(a.failed) > 0 {
		m.err = fmt.Errorf("couldn't read %s", strings.Join(a.failed, ", "))
	}
	m.mode = modeAnalysis
	return m, nil
}

func (m model) updateAnalysis(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	a := &m.analysis
	switch k := key.String(); k {
	case "esc", "q", "A":
		m.enterCommandMode()
	case "x":
		scope := a.settings.Scope()
		a.settings.Basis, a.settings.Miles = a.settings.Basis.Next(), scope
		a.scroll = 0
	case "m":
		a.settings.Miles = a.settings.Scope().Next()
		if a.settings.Miles == MilesHere { // there is no Here for saved offers
			a.settings.Miles = a.settings.Scope().Next()
		}
		a.scroll = 0
	case "f":
		a.filter.Status = a.filter.Status.Next()
		a.scroll = 0
	case "r":
		a.filter.Range = a.filter.Range.Next()
		a.scroll = 0
	case "s":
		a.sort = (a.sort + 1) % NumGroupSorts
	case "l":
		a.bands.Hours = !a.bands.Hours
	case "1", "2", "3", "4", "5", "6", "7", "8":
		a.tab, a.scroll = int(k[0]-'1'), 0
	case "right", "tab":
		a.tab, a.scroll = (a.tab+1)%(tabMatrix+1), 0
	case "left", "shift+tab":
		a.tab, a.scroll = (a.tab+tabMatrix)%(tabMatrix+1), 0
	case "down", "j":
		a.scroll++
	case "up", "k":
		a.scroll = max(a.scroll-1, 0)
	case "pgdown":
		a.scroll += 10
	case "pgup":
		a.scroll = max(a.scroll-10, 0)
	}
	return m, nil
}

var tabNames = [...]string{"Carrier", "Vendor", "Origin", "Hour", "Weekday", "Length", "Heaviest item", "Vendor × length"}

// fit cuts s to width cells and pads it.
func fit(s string, width int) string {
	s = runewidth.Truncate(s, width, "…")
	return s + strings.Repeat(" ", max(width-runewidth.StringWidth(s), 0))
}

func rjust(s string, width int) string {
	return strings.Repeat(" ", max(width-runewidth.StringWidth(s), 0)) + s
}

func openText(g Group) string {
	if g.OpenN == 0 {
		return "-"
	}
	return FormatDuration(g.MedianOpen.Round(time.Minute))
}

// analysisLines is the whole screen as lines, before it is cut to the window.
func (m model) analysisLines() []string {
	a := m.analysis
	s := a.settings
	routes := FilterRoutes(a.routes, a.filter, m.now())
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }

	out = append(out, titleStyle.Render("Analysis")+dimStyle.Render(fmt.Sprintf("  %d offers from %d saved sets", len(a.routes), a.sets)+
		map[bool]string{true: fmt.Sprintf(", %d repeats left out", a.dropped), false: ""}[a.dropped > 0]))
	out = append(out, dimStyle.Render("Showing: "+a.filter.String()+" · Basis: "+s.BasisName()))
	out = append(out, "")
	if len(routes) == 0 {
		return append(out, "No offers match this filter (f and r change it).")
	}

	sum := Summarize(routes, s)
	add("Offers %d · a typical offer pays %s (median %s) for %.1f h and %.0f mi", sum.Offers, money(sum.AvgPay), money(sum.MedianPay), sum.AvgHours, sum.AvgMiles)
	add("$/hr %s · net $/hr %s · median net $/hr %s · pay per mile %s", money(sum.PerHour), money(sum.NetPerHour), money(sum.MedianNPH), money(sum.PerMile))
	add("Net pay per offer %s, after %s of driving cost%s", money(sum.AvgNet), money((sum.Pay-sum.Net-taxIf(s, sum))/float64(sum.Offers)), taxNote(s))
	goodLine := fmt.Sprintf("Good job: net $/hr of %s or more (%s): %d of %d offers, %s", money(sum.Good), sum.GoodRule, sum.GoodOffers, sum.Offers, Pct(float64(sum.GoodOffers)/float64(sum.Offers)))
	if s.NetHrTarget == 0 {
		goodLine += ". g sets a target"
	}
	out = append(out, goodLine)
	taxWord := "Tax if you took them all"
	if a.filter.Status == StatusAccepted {
		taxWord = "Tax owed on these accepted gigs"
	}
	t := sum.Tax
	out = append(out, warnStyle.Render(fmt.Sprintf("%s: %s, %s of the pay", taxWord, money(t.Total()), Pct(t.Rate()))))
	out = append(out, dimStyle.Render(fmt.Sprintf("  self-employment %s + federal %s + MD %s + county %s, on %s profit (pay less %s of IRS mileage deduction)",
		money(t.SE), money(t.Fed), money(t.State), money(t.County), money(t.Profit), money(t.Deduction))))
	out = append(out, dimStyle.Render(fmt.Sprintf("  Set aside about %s of what you earn. Rates: federal %s, MD %s, county %s (g to change). An estimate, not tax advice.",
		Pct(t.Rate()), RatePct(s.FedRate), RatePct(s.StateRate), RatePct(s.CountyRate))))
	out = append(out, "")

	adv := BuildAdvice(routes, s, sum.Good, a.bands)
	section := func(title string, lines []string, empty string) {
		out = append(out, titleStyle.Render(title))
		if len(lines) == 0 {
			out = append(out, dimStyle.Render("  "+empty))
		}
		for _, l := range lines {
			out = append(out, "  • "+l)
		}
	}
	few := fmt.Sprintf("nothing yet: a group needs %d offers", MinGroupN)
	section("Take", adv.Take, few)
	section("Watch for", adv.Watch, few)
	section("Best time to look", adv.Time, few)
	section("Route length ("+a.bands.unit()+" of the route itself)", adv.Length, few)
	out = append(out, "")

	top, worst := BestAndWorst(routes, s)
	out = append(out, titleStyle.Render("Best offers, by net $/hr"))
	for i, r := range top {
		out = append(out, okStyle.Render(fmt.Sprintf("  %d. ", i+1))+offerLine(r, s))
	}
	if worst != nil {
		out = append(out, titleStyle.Render("Worst offer"), badStyle.Render("  ↓  ")+offerLine(*worst, s))
	}
	out = append(out, "")

	// The tabs.
	var tabs []string
	for i, n := range tabNames {
		label := fmt.Sprintf("%d %s", i+1, n)
		if i == a.tab {
			label = lipgloss.NewStyle().Reverse(true).Render(" " + label + " ")
		} else {
			label = dimStyle.Render(" " + label + " ")
		}
		tabs = append(tabs, label)
	}
	out = append(out, strings.Join(tabs, ""))
	if a.tab == tabMatrix {
		return append(out, m.matrixLines(routes, sum.Good)...)
	}
	return append(out, m.groupLines(routes, sum.Good)...)
}

// offerLine describes one offer on a line: its net $/hr, vendor, where it went, pay, miles, time, when it was
// posted, what became of it, and the set and number to find it by.
func offerLine(r Route, s Settings) string {
	vendor := strings.TrimSpace(r.Vendor)
	if vendor == "" {
		vendor = "(no vendor)"
	}
	where := strings.TrimSpace(r.Origin)
	if d := strings.TrimSpace(r.Destination); where != "" && d != "" {
		where += " → " + d
	} else if d != "" {
		where = "→ " + d
	}
	parts := []string{money(s.NetPerHour(r)) + "/hr net", vendor}
	if where != "" {
		parts = append(parts, where)
	}
	parts = append(parts, money(r.Pay), fmt.Sprintf("%.0f mi", r.Miles), FormatDuration(r.Duration))
	if !r.PostedAt.IsZero() {
		parts = append(parts, "posted "+r.PostedAt.Format("01-02 "+clockLayout()))
	}
	switch {
	case r.Accepted():
		parts = append(parts, "accepted")
	case r.Denied():
		parts = append(parts, "bid denied")
	case r.Offered():
		parts = append(parts, "bid offered")
	}
	if r.Set != "" {
		ref := r.Set
		if r.Entry > 0 {
			ref += fmt.Sprintf(" #%d", r.Entry)
		}
		parts = append(parts, ref)
	}
	return strings.Join(parts, " · ")
}

// taxIf is the tax in the net pay: only the after-tax basis takes it off.
func taxIf(s Settings, sum Summary) float64 {
	if s.Basis == BasisAfterTax {
		return sum.Tax.Total()
	}
	return 0
}

func taxNote(s Settings) string {
	if s.Basis == BasisAfterTax {
		return " and tax"
	}
	return " (tax not taken off: x for a basis with tax)"
}

func (m model) groupLines(routes []Route, good float64) []string {
	a := m.analysis
	d := Dim(a.tab)
	groups := GroupBy(routes, a.settings, good, d, a.bands)
	SortGroups(groups, d, a.sort)
	nameW := len(d.String())
	for _, g := range groups {
		nameW = max(nameW, min(runewidth.StringWidth(g.Name), 28))
	}
	// The sorted column's heading ends in the arrow the Routes table uses, drawn in the same amber; a dimension in its own
	// order (the clock, the week) has none until a column is asked for.
	arrow, arrowBy := "▼", a.sort // biggest first
	if a.sort == SortGroupName || (d.natural() && a.sort == SortGroupMedian) {
		arrow, arrowBy = "▲", SortGroupName // a to z, or the dimension's own order: both are the first column, smallest first
	}
	col := func(label string, w int, by GroupSort) string {
		if arrowBy == by && by != SortGroupName {
			label += arrow
		}
		return rjust(label, w) + " " // and the slot for the rank mark
	}
	nameHead := d.String()
	if arrowBy == SortGroupName {
		nameHead += arrow
	}
	nameW = max(nameW, runewidth.StringWidth(nameHead))
	head := fit(nameHead, nameW) + " " + col("offers", 7, SortGroupCount) + " " + col("avg pay", 8, -1) + " " + col("med pay", 8, -1) + " " + col("$/hr", 7, -1) + " " + col("net/hr", 7, SortGroupNetHr) + " " + col("median", 7, SortGroupMedian) + " " + col("% good", 7, SortGroupGood) + " " + rjust("open", 7)
	band := lipgloss.NewStyle().Reverse(true).Bold(true)
	headLine := band.Render(head)
	if i := strings.Index(head, arrow); i >= 0 {
		headLine = band.Render(head[:i]) + band.Background(sortArrowColour).Render(arrow) + band.Render(head[i+len(arrow):])
	}
	out := []string{headLine}
	// A gray superscript after a value ranks the 3 best groups (with enough offers) in that column, whatever the sort, like the
	// Routes table. The top 3 median net $/hr also has a gray row, a bar and green text (topRowStyle).
	ranks := func(val func(Group) float64) map[int]int { return topGroups(groups, val) }
	rOffers := ranks(func(g Group) float64 { return float64(g.N) })
	rAvg, rMed := ranks(func(g Group) float64 { return g.AvgPay }), ranks(func(g Group) float64 { return g.MedianPay })
	rHr, rNet := ranks(func(g Group) float64 { return g.PerHour }), ranks(func(g Group) float64 { return g.NetPerHour })
	rMedian, rGood := ranks(func(g Group) float64 { return g.MedianNPH }), ranks(func(g Group) float64 { return g.GoodShare })
	for i, g := range groups {
		// The row's style: dim without enough offers, the gray tint for a top 3 row. It is applied
		// to each piece, not to the whole row, because a piece that is styled already (a gray rank, a highlighted cell) ends the
		// style around it, which left only the part of the row before the first rank coloured.
		var rs *lipgloss.Style
		switch {
		case !g.Enough():
			rs = &dimStyle
		case rMedian[i] > 0:
			st := topRowStyle(rMedian[i])
			rs = &st
		}
		paint := func(text string) string {
			if rs == nil {
				return text
			}
			return rs.Render(text)
		}
		mark := func(r map[int]int) string {
			if n := r[i]; n > 0 {
				if rs != nil {
					return paint(Superscript(n))
				}
				return rankStyle.Render(Superscript(n))
			}
			return paint(" ")
		}
		name := paint(fit(g.Name, nameW))
		prefix := paint(" ") // a bar in front of a top 3 row, one cell wide, in the green of its median net $/hr
		if r := rMedian[i]; r > 0 {
			prefix = topGreen(r).Inherit(topRowStyle(r)).Render("▌")
		}
		name = prefix + paint(fit(g.Name, nameW-1))
		median := paint(rjust(money(g.MedianNPH), 7))
		if rank := rMedian[i]; rank > 0 { // bold green text, greener the better, on the row's tint
			median = topGreen(rank).Inherit(topRowStyle(rank)).Render(rjust(money(g.MedianNPH), 7))
		}
		sp := paint(" ")
		out = append(out, name+sp+paint(rjust(fmt.Sprint(g.N), 7))+mark(rOffers)+sp+paint(rjust(money(g.AvgPay), 8))+mark(rAvg)+sp+paint(rjust(money(g.MedianPay), 8))+mark(rMed)+sp+
			paint(rjust(money(g.PerHour), 7))+mark(rHr)+sp+paint(rjust(money(g.NetPerHour), 7))+mark(rNet)+sp+median+mark(rMedian)+sp+paint(rjust(Pct(g.GoodShare), 7))+mark(rGood)+sp+paint(rjust(openText(g), 7)))
	}
	return out
}

// topGroups maps the index of each of the 3 best groups with enough offers, by val (biggest first), to its rank 1-3.
func topGroups(groups []Group, val func(Group) float64) map[int]int {
	var idx []int
	for i, g := range groups {
		if g.Enough() && val(g) > 0 { // nothing to rank at zero (a 0% good share)
			idx = append(idx, i)
		}
	}
	sort.SliceStable(idx, func(a, b int) bool { return val(groups[idx[a]]) > val(groups[idx[b]]) })
	out := map[int]int{}
	for r, i := range idx {
		if r >= TopRoutesMarked {
			break
		}
		out[i] = r + 1
	}
	return out
}

// The top 3 groups by median net $/hr stand out whatever the sort, by three things that agree: a soft gray background behind
// the whole row, lighter the lower the rank; a green bar in front of the name; and the median net $/hr itself in bold green,
// greener the better. The row has no green of its own (that was tried in 13 other ways; see the README).
var (
	topTint   = [3]lipgloss.AdaptiveColor{{Light: "250", Dark: "240"}, {Light: "252", Dark: "238"}, {Light: "254", Dark: "236"}}
	topGreens = [3]lipgloss.AdaptiveColor{{Light: "28", Dark: "46"}, {Light: "64", Dark: "71"}, {Light: "101", Dark: "108"}}
)

// topRowStyle is the style of a whole top 3 row (rank 1-3).
func topRowStyle(rank int) lipgloss.Style {
	return lipgloss.NewStyle().Background(topTint[min(max(rank, 1), 3)-1])
}

// topGreen is bold green text, greener the better the rank (1-3).
func topGreen(rank int) lipgloss.Style {
	return lipgloss.NewStyle().Bold(true).Foreground(topGreens[min(max(rank, 1), 3)-1])
}

// analysisFoot is the notes under a breakdown table (how it is sorted, what dim rows mean, and for the weight tab how many
// offers have a weight): kept under the scroll line, so they stay in view whatever is scrolled.
func (m model) analysisFoot() []string {
	a := m.analysis
	routes := FilterRoutes(a.routes, a.filter, m.now())
	if len(routes) == 0 || a.tab == tabMatrix {
		return nil
	}
	d := Dim(a.tab)
	out := []string{dimStyle.Render(fmt.Sprintf("%s · dim rows have under %d offers · open: median time before you closed them by hand", sortNote(d, a.sort), MinGroupN))}
	n, what, rest := knownCount(d, routes, a.bands)
	return append(out, dimStyle.Render(fmt.Sprintf("%d of %d offers %s; the rest %s", n, len(routes), what, rest)))
}

// knownCount is how many of the offers carry the value the dimension groups by, in words, and what becomes of the rest. Most
// of the optional details are missing from many offers, so a tab says how much of the data it is made from.
func knownCount(d Dim, routes []Route, b Bands) (n int, what, rest string) {
	count := func(has func(Route) bool) int {
		c := 0
		for _, r := range routes {
			if has(r) {
				c++
			}
		}
		return c
	}
	named := func(s string) bool { return strings.TrimSpace(s) != "" }
	grouped := "are grouped as (none)"
	switch d {
	case DimCarrier:
		return count(func(r Route) bool { return named(r.Carrier) }), "name a carrier", grouped
	case DimVendor:
		return count(func(r Route) bool { return named(r.Vendor) }), "name a vendor", grouped
	case DimOrigin:
		return count(func(r Route) bool { return named(r.Origin) }), "name an origin", grouped
	case DimHour, DimWeekday:
		return count(func(r Route) bool { return !r.PostedAt.IsZero() }), "have a posted time", "are left out"
	case DimLength:
		if b.Hours {
			return count(func(r Route) bool { return r.Duration > 0 }), "have a route time", "count in the shortest band"
		}
		return count(func(r Route) bool { return r.Miles > 0 }), "have route miles", "count in the shortest band"
	case DimWeight:
		return WithWeight(routes), "say how heavy their heaviest item is", "are left out (bands: 50 lb is heavy, 100 lb very heavy)"
	}
	return len(routes), "", ""
}

// sortNote says how the table is ordered: by the column s chose, or in the dimension's own order.
func sortNote(d Dim, by GroupSort) string {
	if d.natural() && by == SortGroupMedian {
		return "in the order of its first column (s sorts by another)"
	}
	return "sorted by " + by.String() + " (s)"
}

func (m model) matrixLines(routes []Route, good float64) []string {
	a := m.analysis
	rows := VendorLength(routes, a.settings, a.bands)
	labels := a.bands.labels()
	vw := len("Vendor")
	for _, r := range rows {
		vw = max(vw, min(runewidth.StringWidth(r.Vendor), 24))
	}
	const cw = 14
	head := fit("Vendor", vw) + " " + rjust("offers", 6)
	for _, l := range labels {
		head += " " + rjust(l, cw)
	}
	out := []string{lipgloss.NewStyle().Reverse(true).Bold(true).Render(head),
		dimStyle.Render(fmt.Sprintf("each cell: median net $/hr (offers) · green is the vendor's best length · dim cells have under %d offers (l: miles or hours)", MinGroupN))}
	for _, r := range rows {
		line := fit(r.Vendor, vw) + " " + rjust(fmt.Sprint(r.N), 6)
		for i, c := range r.Cells {
			cell := "-"
			if c.N > 0 {
				cell = fmt.Sprintf("%s (%d)", money(c.MedianNPH), c.N)
			}
			cell = rjust(cell, cw)
			switch {
			case c.N == 0:
				cell = dimStyle.Render(cell)
			case c.N < MinGroupN:
				cell = dimStyle.Render(cell)
			case i == r.Best:
				cell = okStyle.Render(cell)
			}
			line += " " + cell
		}
		out = append(out, line)
	}
	return out
}

// analysisView draws the screen cut to the window, scrolled.
func (m model) analysisScreen() string {
	lines := m.analysisLines()
	avail := len(lines)
	if m.height > 0 {
		avail = max(m.height-6, 8) // the picr heading, the footer and a spare line are not ours
	}
	foot := m.analysisFoot()
	if m.height > 0 {
		avail = max(avail-len(foot), 4)
	}
	scroll := m.analysis.scroll
	if scroll > len(lines)-avail {
		scroll = max(len(lines)-avail, 0)
	}
	end := min(scroll+avail, len(lines))
	var b strings.Builder
	b.WriteString(strings.Join(lines[scroll:end], "\n") + "\n")
	if len(lines) > avail {
		b.WriteString(dimStyle.Render(fmt.Sprintf("lines %d-%d of %d (↑↓ PgUp PgDn scroll)", scroll+1, end, len(lines))) + "\n")
	}
	for _, l := range foot { // under the scroll line, so they stay in view
		b.WriteString(l + "\n")
	}
	if m.err != nil {
		b.WriteString(badStyle.Render(m.err.Error()) + "\n")
	}
	return b.String()
}
