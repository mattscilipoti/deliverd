// The panel under the table: a strip of tabs, one with a count and, where it has something new, a
// blinking mark, and under it the body of the tab chosen, which scrolls. Below the panel the last
// message is always shown, whatever tab is open.

package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// CountMark leads a tab's count (`Alerts ·45`) and NewMark a count of what is new (a diamond, in yellow text):
// the arrows are the sort's, the superscripts the ranks'.
const (
	CountMark = "·"
	NewMark   = "◆"
)

// A panelTab is one of the panel's tabs. Alerts, the default, is the zero value.
type panelTab int

const (
	tabAlerts   panelTab = iota // what to review about the routes
	tabActivity                 // the messages, newest first
	tabWorking                  // how the highlighted route's net pay is worked out
	tabAnalysis                 // the Analysis tab: the verdict for the highlighted route, its alerts, and how it compares with its vendor's and carrier's other offers
)

// panelTabs are the tabs in the order of the strip, each with the key that chooses it.
var panelTabs = []struct {
	tab  panelTab
	key  string
	name string
}{
	{tabAnalysis, "1", "Analysis"}, // the most important tab: first, and the one shown at start; it gives the verdict
	{tabAlerts, "2", "Alerts"},
	{tabActivity, "3", "Activity"},
	{tabWorking, "4", "Working"},
}

// ProductionTab is the tab shown at start: Analysis, which gives the verdict. DefaultTab is a variable only so the older
// tests, which were written for the Alerts tab, can keep it (main_test.go).
const ProductionTab = tabAnalysis

// DefaultTab is the tab shown at start, and the one the key of the tab shown goes back to.
var DefaultTab = ProductionTab

// The lines of the panel's body: with no terminal height known, wanted on a terminal of known height,
// and the least it is squeezed to before the form's legend and the net pay working give way.
const (
	panelBodyNoHeight = 6
	panelBodyWanted   = 8
	panelBodyLeast    = 3
)

func (m model) activeTab() panelTab { return m.panelTab }

// wantedBody is how many lines of body the panel would like: more when v made it taller.
func (m model) wantedBody() int {
	switch {
	case m.height <= 0:
		return panelBodyNoHeight
	case m.alertsAll:
		return max(panelBodyWanted, m.height*2/5)
	}
	return panelBodyWanted
}

// textWidth is the width lines are wrapped to.
func (m model) textWidth() int {
	if m.width > 0 {
		return m.width - 1
	}
	return 99
}

// panelCount is the number shown on a tab's label.
func (m model) panelCount(t panelTab) int {
	switch t {
	case tabAlerts:
		return len(m.warnings())
	case tabActivity:
		return len(m.activity)
	}
	return 0
}

// warnings are the alerts for the routes shown, in row order.
func (m model) warnings() []Warning {
	return Warnings(m.routes, m.ranked(), m.settings)
}

// selectedRow is the highlighted row's position from 1, or 0 when no row is selected (typing a route).
func (m model) selectedRow() int {
	if m.mode == modeCommand || m.pointing() {
		return m.sel + 1
	}
	return 0
}

// chooseTab is a digit key: it shows that tab, or, if it is the tab already shown, goes back to Alerts.
func (m *model) chooseTab(key string) {
	for _, t := range panelTabs {
		if t.key == key {
			if m.panelTab == t.tab {
				m.panelTab = DefaultTab // the key of the tab shown goes back to the one shown at start
			} else {
				m.panelTab = t.tab
			}
			m.panelTop = 0
			if m.panelTab == tabAnalysis { // the comparison with every saved offer is read when the tab is chosen
				m.allOffers, _ = savedOffers(m.store)
			}
			m.followAlerts()
			return
		}
	}
}

// followAlerts scrolls the Alerts tab so the first alert about the highlighted row is at its top.
func (m *model) followAlerts() {
	if m.panelTab != tabAlerts {
		return
	}
	sel := m.selectedRow()
	for i, l := range m.alertLineList(sel) {
		if l.about {
			m.panelTop = i
			break
		}
	}
	m.scrollPanel(0, m.wantedBody())
}

// alertLine is one line of the Alerts tab, and whether it is about the highlighted row.
type alertLine struct {
	text  string
	about bool
}

// alertLineList lists the alerts, one line each (a long one is wrapped), for the highlighted row sel.
func (m model) alertLineList(sel int) []alertLine {
	ws := m.warnings()
	var out []alertLine
	for _, w := range ws {
		about := false
		for _, r := range w.Ranks {
			about = about || r == sel
		}
		one := alertLines([]Warning{w}, true, boolRow(about, sel)) // bold when about
		one = strings.TrimRight(one, "\n")
		for _, l := range strings.Split(ansi.Wrap(one, m.textWidth(), ""), "\n") {
			out = append(out, alertLine{text: l, about: about})
		}
	}
	return out
}

// boolRow is sel when about, else 0 (no row), for asking alertLines to bold one warning.
func boolRow(about bool, sel int) int {
	if about {
		return sel
	}
	return 0
}

// panelLines are the lines of the active tab's body, before scrolling.
func (m model) panelLines() []string {
	switch m.activeTab() {
	case tabAlerts:
		list := m.alertLineList(m.selectedRow())
		if len(list) == 0 {
			return []string{dimStyle.Render("No alerts: nothing to review.")}
		}
		out := make([]string, len(list))
		for i, l := range list {
			out[i] = l.text
		}
		return out
	case tabActivity:
		return m.activityLines()
	case tabWorking:
		return m.workingLines()
	case tabAnalysis:
		return m.analysisPanelLines()
	}
	return nil
}

// panelRoute is the route the Working and Analysis tabs are about: the highlighted one in command mode, or the route
// as far as it is typed.
func (m model) panelRoute() (Route, bool) {
	if m.mode == modeCommand {
		if order := m.ranked(); m.sel >= 0 && m.sel < len(order) {
			return m.routes[order[m.sel]], true
		}
		return Route{}, false
	}
	if pr, err := m.parseForm(); err == nil {
		return pr, true
	}
	return Route{}, false
}

// adviceRE finds the word the advice starts with; adviceStyle (advicecolours.go) is the colour of its line: good, fair or poor.
var adviceRE = regexp.MustCompile(`^(Take|Fair|Skip)`)

// splitLabel cuts an insight line into its label and the rest: the label runs to the first colon ("Vendor X median:"),
// and the first line's is "Net".
func splitLabel(line string) (label, rest string) {
	if strings.HasPrefix(line, "Net ") {
		return "Net", strings.TrimPrefix(line, "Net")
	}
	if i := strings.Index(line, ":"); i >= 0 {
		return line[:i+1], line[i+1:]
	}
	return "", line
}

var (
	deltaBadStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	deltaGoodStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	deltaGreatStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Bold(true)
)

// deltaRE finds the difference against a median, as the insight lines write it: "Δ +$13.83/hr".
var deltaRE = regexp.MustCompile(`Δ ([+-])\$([0-9,]+\.[0-9]{2})/hr`)

// styleDeltas draws a line in base, with each "Δ +$13.83/hr" difference in a colour for how good it is: red when
// it is a loss, green for a gain, bright green and bold for a gain of InsightGreat or more.
func styleDeltas(line string, base lipgloss.Style) string {
	var b strings.Builder
	last := 0
	for _, loc := range deltaRE.FindAllStringSubmatchIndex(line, -1) {
		sign, num := line[loc[2]:loc[3]], strings.ReplaceAll(line[loc[4]:loc[5]], ",", "")
		v, _ := strconv.ParseFloat(num, 64)
		style := deltaGoodStyle
		switch {
		case sign == "-":
			style = deltaBadStyle
		case v >= InsightGreat:
			style = deltaGreatStyle
		}
		b.WriteString(base.Render(line[last:loc[0]]+"Δ ") + style.Render(line[loc[2]:loc[1]]))
		last = loc[1]
	}
	return b.String() + base.Render(line[last:])
}

// panelKinds are the alerts on screen for the route the panel is about: the highlighted row's, or, while a route is typed,
// the ones it has by itself (those that compare it with the others need it to be in the table).
func (m model) panelKinds() []AlertKind {
	if m.mode == modeCommand {
		return RowAlerts(Warnings(m.routes, m.ranked(), m.settings))[m.sel+1]
	}
	if r, err := m.parseForm(); err == nil {
		return RowAlerts(Warnings([]Route{r}, []int{0}, m.settings))[1]
	}
	return nil
}

// alertsLine is the line under the verdict: how many alerts the row has, their icons in the colours of the ⚠ column, and in
// words the ones that stopped the verdict (red) or lowered it one step (yellow); the others are only the icons.
func (m model) alertsLine(r Route, kinds []AlertKind, adv RowAdvice) string {
	seen := map[AlertKind]bool{}
	var badges []Badge
	for _, k := range kinds {
		if !seen[k] {
			seen[k] = true
			badges = append(badges, Badge{Text: k.Symbol(), Level: LevelFor(k, r, m.settings)})
		}
	}
	sort.SliceStable(badges, func(a, b int) bool { return badges[a].Level == LevelBad && badges[b].Level != LevelBad }) // red first
	var icons []string
	for _, b := range badges {
		icons = append(icons, b.Level.style().Render(b.Text))
	}
	line := dimStyle.Render(fmt.Sprintf("Alerts %d:", len(badges))) + " " + strings.Join(icons, " ")
	if best, c, ok := m.bestPossible(r, kinds); ok {
		line += dimStyle.Render(fmt.Sprintf(" · best possible net %s/hr", money(best)))
		if v, rated := RouteVerdict(c, m.routes, m.allOffers, m.settings, kinds); rated { // the verdict it would have
			line += " " + adviceStyle(v.String()).Bold(true).Render(adviceIcon(v))
		}
		line += dimStyle.Render(fmt.Sprintf(" (now %s/hr)", money(m.settings.NetPerHour(r))))
	}
	if len(adv.Stops) > 0 {
		line += dimStyle.Render(" · ") + badStyle.Render("stopped by: "+strings.Join(adv.Stops, ", "))
	}
	if len(adv.Lowers) > 0 {
		line += dimStyle.Render(" · ") + warnStyle.Render("lowered by: "+strings.Join(adv.Lowers, ", "))
	}
	return line
}

// bestPossible is the highest net $/hr the route could have if its time were within the norm, for a route whose speed or time
// alert says the time is too long: at the slowest plausible speed (MinPlausibleMph), or at the typical (median) time of the
// routes shown when the time is outside their norm, and the route as it would be then. ok is false when there is no such alert, or nothing would make it better.
func (m model) bestPossible(r Route, kinds []AlertKind) (best float64, at Route, ok bool) {
	var times []time.Duration
	if hasKind(kinds, AlertSpeed) {
		if hi := time.Duration(r.Miles / MinPlausibleMph * float64(time.Hour)); hi > 0 && r.Duration > hi {
			times = append(times, hi)
		}
	}
	if hasKind(kinds, AlertDeviation) && len(m.routes) >= DeviationMinRoutes {
		hours := make([]float64, len(m.routes))
		for i, o := range m.routes {
			hours[i] = o.Duration.Hours()
		}
		if med := time.Duration(median(hours) * float64(time.Hour)); med > 0 && r.Duration > med {
			times = append(times, med)
		}
	}
	best, at = m.settings.NetPerHour(r), r
	for _, d := range times {
		c := r
		c.Duration = d
		if nph := m.settings.NetPerHour(c); nph > best {
			best, at, ok = nph, c, true
		}
	}
	return best, at, ok
}

// analysisPanelLines is the Analysis tab: RouteInsight for the route, wrapped to the width, the first line and the
// advice standing out.
func (m model) analysisPanelLines() []string {
	r, ok := m.panelRoute()
	if !ok {
		return []string{dimStyle.Render("Highlight a route, or finish typing one, to compare it with its vendor's and carrier's other offers.")}
	}
	kinds := m.panelKinds()
	lines := RouteInsight(r, m.routes, m.allOffers, m.settings, Bands{}, kinds)
	var out []string
	plain := lipgloss.NewStyle()
	for i, l := range lines {
		if i == 1 && len(kinds) > 0 { // the alerts of the row, under the verdict they shaped
			if adv, ok := RouteAdvice(r, m.routes, m.allOffers, m.settings, kinds); ok {
				out = append(out, strings.Split(ansi.Wrap(m.alertsLine(r, kinds, adv), m.textWidth(), ""), "\n")...)
			}
		}
		for j, w := range strings.Split(ansi.Wrap(l, m.textWidth(), ""), "\n") {
			switch {
			case i == 0 && j == 0 && adviceRE.MatchString(w): // the conclusion: its word in bold, in the colour of the advice
				word := adviceRE.FindString(w)
				style := adviceStyle(word)
				out = append(out, style.Bold(true).Render(word)+style.Render(strings.TrimPrefix(w, word)))
			case j == 0: // a label (up to its colon, or "Net") dim, then the figures
				label, rest := splitLabel(w)
				out = append(out, dimStyle.Render(label)+styleDeltas(rest, plain))
			default:
				out = append(out, styleDeltas(w, plain))
			}
		}
	}
	if len(m.allOffers) == 0 && m.store.Dir != "" {
		out = append(out, dimStyle.Render("(No saved offers were read: press 4 again for the comparison with all of them.)"))
	}
	return out
}

// workingLines show how the net pay is worked out for the highlighted route, or, while a route is being
// typed, for the route as far as it is typed.
func (m model) workingLines() []string {
	r, ok := m.panelRoute()
	if !ok {
		return []string{dimStyle.Render("Highlight a route, or finish typing one, to see how its net pay is worked out.")}
	}
	lines := breakdownLines(r, m.settings)
	for i, l := range lines {
		if i != 0 && i < len(lines)-2 { // the headline and the two results stand out
			lines[i] = dimStyle.Render(l)
		}
	}
	return lines
}

// activityLines lists the messages newest first, each with the time it was said, wrapped to the width.
func (m model) activityLines() []string {
	if len(m.activity) == 0 {
		return []string{dimStyle.Render("No messages yet.")}
	}
	var out []string
	for i := len(m.activity) - 1; i >= 0; i-- {
		e := m.activity[i]
		stamp := fmt.Sprintf("%-13s", FormatWhen(e.At, m.now()))
		style := lipgloss.NewStyle()
		if e.Bad {
			style = badStyle
		}
		wrapped := strings.Split(ansi.Wrap(e.Text, max(m.textWidth()-len(stamp)-1, 20), ""), "\n")
		for j, l := range wrapped {
			prefix := strings.Repeat(" ", len(stamp))
			if j == 0 {
				prefix = dimStyle.Render(stamp)
			}
			out = append(out, prefix+" "+style.Render(l))
		}
	}
	return out
}

// scrollPanel moves the body by n lines (negative up), within its lines.
func (m *model) scrollPanel(n, body int) {
	m.panelTop = min(max(m.panelTop+n, 0), max(len(m.panelLines())-body, 0))
}

// rowVerdict is the advice for one row of the table.
type rowVerdict struct {
	v  verdict
	ok bool
}

// rowVerdicts is the advice for every row, by its displayed position from 1, for the table's advice column.
func (m model) rowVerdicts(order []int) map[int]rowVerdict {
	cached := m.verdictState().verdicts
	out := make(map[int]rowVerdict, len(order))
	for pos, i := range order {
		out[pos+1] = cached[i]
	}
	return out
}

// adviceWord is the first word of the Analysis tab's advice for the route the panel is about (Take, Fair or Skip), or
// "" when there is no such route.
func (m model) adviceWord() string {
	r, ok := m.panelRoute()
	if !ok {
		return ""
	}
	lines := RouteInsight(r, m.routes, m.allOffers, m.settings, Bands{}, m.panelKinds())
	if len(lines) == 0 {
		return ""
	}
	return adviceRE.FindString(lines[0])
}

// panelStrip is the tab strip: each tab's key, name and count, unread messages after the Activity
// count (blinking when new), the active tab reversed, and where the body is cut, which lines show.
func (m model) panelStrip(body int) string {
	var parts []string
	for _, t := range panelTabs {
		label := fmt.Sprintf("%s %s", t.key, t.name)
		active := t.tab == m.activeTab()
		style := dimStyle
		switch {
		case active:
			style = lipgloss.NewStyle().Reverse(true)
		case t.tab == tabActivity && m.tabFlash > 0 && m.tabFlash%2 == 1:
			style = reviewStyle // blinks while a new message has just come
		}
		cell := style.Render(" " + label)
		if t.tab == tabWorking || t.tab == tabAnalysis { // these have no count: they are about one route
			cell += style.Render(" ")
			if t.tab == tabAnalysis { // its conclusion for the highlighted route, in the colour the tab gives it, whichever tab is shown
				if word := m.adviceWord(); word != "" {
					cell += adviceStyle(word).Bold(true).Render(adviceIconFor(word)+" "+word) + " "
				}
			}
			parts = append(parts, cell)
			continue
		}
		cell += style.Render(fmt.Sprintf(" %s%d ", CountMark, m.panelCount(t.tab)))
		if t.tab == tabActivity && m.unreadActivity() > 0 {
			cell += reviewStyle.Render(fmt.Sprintf("%s%d ", NewMark, m.unreadActivity())) // a diamond and the count, in yellow
		}
		if t.tab == tabAlerts && m.added.valid {
			cell += m.added.drawn() + " "
		}
		parts = append(parts, cell)
	}
	strip := strings.Join(parts, " ")
	if lines := m.panelLines(); len(lines) > body && body > 0 {
		top := min(m.panelTop, len(lines)-body)
		strip += dimStyle.Render(fmt.Sprintf("  lines %d-%d of %d (PgUp/PgDn)", top+1, top+body, len(lines)))
	}
	return strip
}

// panelView is the strip and body lines of the panel, the body exactly `body` lines.
func (m model) panelView(body int) string {
	var b strings.Builder
	b.WriteString(m.panelStrip(body) + "\n")
	lines := m.panelLines()
	top := min(m.panelTop, max(len(lines)-body, 0))
	for i := 0; i < body; i++ {
		if top+i < len(lines) {
			b.WriteString(lines[top+i])
		}
		b.WriteString("\n")
	}
	return b.String()
}

// lastMessage is the line under the panel: the lookups under way, else the error being shown, else what
// was just said, else the newest entry of the log; always one line.
func (m model) lastMessage() string {
	return ansi.Truncate(m.lastMessageFull(), m.textWidth(), "…")
}

func (m model) lastMessageFull() string {
	withMark := func(s string) string { // the blue information mark, then the text: the format of every informational line
		if strings.HasPrefix(s, InfoMark) {
			return s
		}
		return info(s)
	}
	switch {
	case m.mode == modeConfirm:
		return "" // the question's footer says it
	case m.travelProgress() != "":
		return styled(okStyle, info(m.travelProgress()))
	case m.err != nil && m.mode != modeForm:
		return badStyle.Render(m.err.Error())
	case m.status != "":
		return styled(okStyle, withMark(m.status)) // the colour is the message's: green for what was done
	case len(m.activity) > 0:
		e := m.activity[len(m.activity)-1]
		if e.Bad {
			return dimStyle.Render(FormatWhen(e.At, m.now())+"  ") + badStyle.Render(e.Text)
		}
		return styled(lipgloss.NewStyle(), info("")) + dimStyle.Render(FormatWhen(e.At, m.now())+"  ") + e.Text // the text in normal, not dim, type
	}
	return ""
}

// formFeedback is the line under the form's legend: why what was typed does not read, or that a route is
// being edited. It is about the form only and is not kept in the activity log.
func (m model) formFeedback() string {
	switch {
	case m.err != nil && m.mode == modeForm:
		return badStyle.Render(m.err.Error())
	case m.payNote() != "":
		return warnStyle.Render("⚠ " + m.payNote()) // a pay that reads but looks wrong: never blocks, only says
	case m.editing >= 0:
		return warnStyle.Render("editing a route — Enter saves, Esc cancels")
	}
	return ""
}

// payNote is what to say about the Pay field as it stands: that it was read as cents, and when the pay in
// dollars is outside the offers seen so far, which it says whether the pay was typed or read as cents.
func (m model) payNote() string {
	v := strings.TrimSpace(m.inputs[fPay].Value())
	if v == "" {
		return ""
	}
	f, err := ParseMoney(v)
	if err != nil {
		return ""
	}
	note := PayUnusual(f)
	read := m.payRead != "" && v == m.payReadAs // still the value that was read as cents, not retyped since
	if read && note != "" {
		note = strings.Replace(note, "Pay "+money(f), "Pay "+money(f)+" (read "+m.payRead+" as cents)", 1)
	} else if read {
		note = "Pay: read " + m.payRead + " as " + money(f) + " (cents). Type $" + m.payRead + " to mean dollars"
	}
	return note
}

// addedAlerts is the count of alerts about the route just added or edited, shown after the Alerts count
// as a diamond and the number: red if any is red, yellow otherwise, dim for none. It stays until another
// route is added, the highlight moves to another route, or the routes change.
type addedAlerts struct {
	valid bool
	route int  // the route, an index into the routes
	total int  // how many routes there were, so a delete or paste clears it
	n     int  // alerts about it
	red   bool // any of them red
}

func (a addedAlerts) drawn() string {
	text := fmt.Sprintf("%s%d", NewMark, a.n)
	switch {
	case a.n == 0:
		return dimStyle.Render(text)
	case a.red:
		return badStyle.Render(text)
	}
	return reviewStyle.Render(text)
}

// noteAdded counts the alerts about route idx (which was just added or edited).
func (m *model) noteAdded(idx int) {
	m.added = addedAlerts{}
	order := m.ranked()
	pos := -1
	for p, i := range order {
		if i == idx {
			pos = p
		}
	}
	if pos < 0 { // hidden by the filter: nothing to say about a row not shown
		return
	}
	a := addedAlerts{valid: true, route: idx, total: len(m.routes)}
	for _, w := range Warnings(m.routes, order, m.settings) {
		for _, r := range w.Ranks {
			if r == pos+1 {
				a.n++
				a.red = a.red || w.Level == LevelBad
				break
			}
		}
	}
	m.added = a
}

// clearStaleAdded drops the marker once the highlight is on another route or the routes have changed.
func (m *model) clearStaleAdded() {
	if !m.added.valid {
		return
	}
	if len(m.routes) != m.added.total {
		m.added = addedAlerts{}
		return
	}
	if m.mode == modeCommand {
		order := m.ranked()
		if m.sel < 0 || m.sel >= len(order) || order[m.sel] != m.added.route {
			m.added = addedAlerts{}
		}
	}
}

// pointing is true while the form is the one being typed in but the table points at a route: the one just
// added or updated, or the one being edited.
func (m model) pointing() bool {
	return m.mode == modeForm && len(m.routes) > 0 && (m.pointer || m.editing >= 0)
}

// adviceIconFor is the icon of the set being tried for the word Take, Fair or Skip.
func adviceIconFor(word string) string {
	for v, w := range [...]string{"Skip", "Fair", "Take"} {
		if w == word {
			return adviceIcon(verdict(v))
		}
	}
	return ""
}

// ranked is the order the table shows: the routes (indexes into routes) that pass the filter, best first on the sort. Every
// sort is a plain Ranked except the verdict, which needs the other offers and the alerts: the routes are put Take, Fair,
// Skip with net $/hr deciding within a verdict (verdictcache.go), closed routes and ones that do not fit still sinking.
func (m model) ranked() []int {
	if m.sort != SortVerdict {
		return Ranked(m.routes, m.sort, m.filter, m.settings)
	}
	return append([]int(nil), m.verdictState().order...) // a copy: callers sort and cut what they get
}

// formVerdict is the verdict of the route the form shows: the highlighted row's, from the cache the advice column uses, or, in
// the form, the route as typed (when it reads) against the other offers; ok is false when there is none.
func (m model) formVerdict() (verdict, bool) {
	if m.mode == modeCommand {
		order := m.ranked()
		if m.sel < 0 || m.sel >= len(order) {
			return verdictSkip, false
		}
		rv := m.verdictState().verdicts[order[m.sel]]
		return rv.v, rv.ok
	}
	r, ok := m.panelRoute()
	if !ok {
		return verdictSkip, false
	}
	return RouteVerdict(r, m.routes, m.allOffers, m.settings, m.panelKinds())
}
