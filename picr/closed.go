package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// toggleClosed marks route i closed (asking when) or, if it is already closed, reopens it.
func (m model) toggleClosed(i int) (tea.Model, tea.Cmd) {
	if m.routes[i].Closed() {
		m.routes[i].ClosedAt, m.routes[i].Reopened = time.Time{}, true // reopened: not closed by the day ending again
		m.follow(i)
		m.status = "Reopened (u closes it again)"
		return m, nil
	}
	now := m.now()
	prefill := now.Format("3:04pm")
	if c := m.routes[i].PostedAt; !c.IsZero() && FormatWhen(now, c) != now.Format("3:04pm") {
		prefill = now.Format("2006-01-02 3:04pm") // posted on another day: say which
	}
	m.closeRoute = i
	m.closeInput.SetValue(prefill)
	m.closeInput.CursorEnd()
	m.err = nil
	m.mode = modeClose
	return m, m.closeInput.Focus()
}

// follow keeps the highlight on route i after the order changed.
func (m *model) follow(i int) {
	for pos, j := range Ranked(m.routes, m.sort, m.filter, m.settings) {
		if j == i {
			m.sel = pos
		}
	}
}

func (m model) updateClose(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc":
		m.err = nil
		m.enterCommandMode()
		return m, nil
	case "enter":
		r := m.routes[m.closeRoute]
		base := r.PostedAt
		if base.IsZero() {
			base = m.now()
		}
		text := strings.TrimSpace(m.closeInput.Value())
		at := m.now()
		if text != "" {
			var err error
			if at, err = ParseWhen(text, base); err != nil {
				m.err = err
				return m, nil
			}
		}
		if !r.PostedAt.IsZero() && at.Before(r.PostedAt.Truncate(time.Minute)) {
			m.err = fmt.Errorf("%s is before the route was posted (%s)", FormatWhen(at, r.PostedAt), FormatWhen(r.PostedAt, at))
			return m, nil
		}
		m.err = nil
		m.routes[m.closeRoute].ClosedAt = at
		m.follow(m.closeRoute)
		m.status = "Marked closed at " + FormatWhen(at, r.PostedAt) + " (u again to reopen it)"
		m.enterCommandMode()
		return m, nil
	}
	var cmd tea.Cmd
	m.closeInput, cmd = m.closeInput.Update(key)
	return m, cmd
}

// autoClose closes, at the end of the day each was posted, every open route whose day is over,
// and says how many it closed. The change is not counted as an unsaved edit: it would be made
// again, the same, on the next load, and is kept whenever the set is next saved.
func (m *model) autoClose() int {
	wasDirty := m.dirty()
	n := 0
	for i := range m.routes {
		if m.routes[i].AutoClose(m.now()) {
			n++
		}
	}
	if n > 0 && !wasDirty {
		m.savedKey = routesKey(m.routes)
	}
	return n
}

// dayTickMsg wakes the model once a minute, to close the routes whose day has just ended.
type dayTickMsg struct{}

func dayTick() tea.Cmd {
	return tea.Tick(time.Minute, func(time.Time) tea.Msg { return dayTickMsg{} })
}
