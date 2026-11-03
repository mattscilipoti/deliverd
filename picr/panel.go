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

// A panelTab is one of the panel's tabs.
type panelTab int

const (
	tabActivity panelTab = iota // the messages, newest first
)

// panelTabs are the tabs in the order of their digit keys; the digit is the index plus one... for the
// tabs that exist so far, the key is given here.
var panelTabs = []struct {
	tab  panelTab
	key  string
	name string
}{
	{tabActivity, "2", "Activity"},
}

// panelBodyDefault and panelBodyEmpty are the lines of the panel's body: with no terminal height known,
// and wanted on a terminal of known height.
const (
	panelBodyNoHeight = 6
	panelBodyWanted   = 8
	panelBodyLeast    = 3
)

func (m model) activeTab() panelTab { return m.panelTab }

// wantedBody is how many lines of body the panel would like.
func (m model) wantedBody() int {
	if m.height <= 0 {
		return panelBodyNoHeight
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
	case tabActivity:
		return len(m.activity)
	}
	return 0
}

// panelLines are the lines of the active tab's body, before scrolling.
func (m model) panelLines() []string {
	switch m.activeTab() {
	case tabActivity:
		return m.activityLines()
	}
	return nil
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
		label := fmt.Sprintf("%s %s %d", t.key, t.name, m.panelCount(t.tab))
		unread := ""
		if t.tab == tabActivity && m.unreadActivity() > 0 {
			unread = fmt.Sprintf(" +%d", m.unreadActivity())
			if m.tabFlash > 0 && m.tabFlash%2 == 0 {
				unread = strings.Repeat(" ", len(unread)) // blinked out
			}
		}
		style := dimStyle
		if t.tab == m.activeTab() {
			style = lipgloss.NewStyle().Reverse(true)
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
