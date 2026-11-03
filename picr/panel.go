// The panel under the table: a strip of tabs, one with a count and, where it has something new, a
// blinking mark, and under it the body of the tab chosen, which scrolls. Below the panel the last
// message is always shown, whatever tab is open.

package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// A panelTab is one of the panel's tabs. Alerts, the default, is the zero value.
type panelTab int

const (
	tabAlerts   panelTab = iota // what to review about the routes
	tabActivity                 // the messages, newest first
	tabWorking                  // how the highlighted route's net pay is worked out
)

// panelTabs are the tabs in the order of the strip, each with the key that chooses it.
var panelTabs = []struct {
	tab  panelTab
	key  string
	name string
}{
	{tabAlerts, "1", "Alerts"},
	{tabActivity, "2", "Activity"},
	{tabWorking, "3", "Working"},
}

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
	return Warnings(m.routes, Ranked(m.routes, m.sort, m.filter, m.settings), m.settings)
}

// selectedRow is the highlighted row's position from 1, or 0 when no row is selected (typing a route).
func (m model) selectedRow() int {
	if m.mode == modeCommand {
		return m.sel + 1
	}
	return 0
}

// chooseTab is a digit key: it shows that tab, or, if it is the tab already shown, goes back to Alerts.
func (m *model) chooseTab(key string) {
	for _, t := range panelTabs {
		if t.key == key {
			if m.panelTab == t.tab {
				m.panelTab = tabAlerts
			} else {
				m.panelTab = t.tab
			}
			m.panelTop = 0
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
	}
	return nil
}

// workingLines show how the net pay is worked out for the highlighted route, or, while a route is being
// typed, for the route as far as it is typed.
func (m model) workingLines() []string {
	var r Route
	ok := false
	if m.mode == modeCommand {
		if order := Ranked(m.routes, m.sort, m.filter, m.settings); m.sel >= 0 && m.sel < len(order) {
			r, ok = m.routes[order[m.sel]], true
		}
	} else if pr, err := m.parseForm(); err == nil {
		r, ok = pr, true
	}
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

// panelStrip is the tab strip: each tab's key, name and count, unread messages after the Activity
// count (blinking when new), the active tab reversed, and where the body is cut, which lines show.
func (m model) panelStrip(body int) string {
	var parts []string
	for _, t := range panelTabs {
		label := fmt.Sprintf("%s %s", t.key, t.name)
		if t.tab != tabWorking { // the working has no count: it is about one route
			label += fmt.Sprintf(" %d", m.panelCount(t.tab))
		}
		unread := ""
		if t.tab == tabActivity && m.unreadActivity() > 0 {
			unread = fmt.Sprintf("+%d", m.unreadActivity())
		}
		style := dimStyle
		switch {
		case t.tab == m.activeTab():
			style = lipgloss.NewStyle().Reverse(true)
		case t.tab == tabActivity && m.tabFlash > 0 && m.tabFlash%2 == 1:
			style = reviewStyle // blinks while a new message has just come
		}
		parts = append(parts, style.Render(" "+label+" ")+reviewStyle.Render(unread))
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
	switch {
	case m.mode == modeConfirm:
		return "" // the question's footer says it
	case m.travelProgress() != "":
		return styled(okStyle, info(m.travelProgress()))
	case m.err != nil && m.mode != modeForm:
		return badStyle.Render(m.err.Error())
	case m.status != "":
		return styled(okStyle, m.status)
	case len(m.activity) > 0:
		e := m.activity[len(m.activity)-1]
		style := dimStyle
		if e.Bad {
			style = badStyle
		}
		return dimStyle.Render(FormatWhen(e.At, m.now())+"  ") + style.Render(e.Text)
	}
	return ""
}

// formFeedback is the line under the form's legend: why what was typed does not read, or that a route is
// being edited. It is about the form only and is not kept in the activity log.
func (m model) formFeedback() string {
	switch {
	case m.err != nil && m.mode == modeForm:
		return badStyle.Render(m.err.Error())
	case m.editing >= 0:
		return warnStyle.Render("editing a route — Enter saves, Esc cancels")
	}
	return ""
}
