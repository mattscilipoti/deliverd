package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// toggleGone marks route i gone (asking when) or, if it is already gone, available again.
func (m model) toggleGone(i int) (tea.Model, tea.Cmd) {
	if m.routes[i].Gone() {
		m.routes[i].GoneAt = time.Time{}
		m.follow(i)
		m.status = "Available again"
		return m, nil
	}
	now := m.now()
	prefill := now.Format("3:04pm")
	if c := m.routes[i].Created; !c.IsZero() && FormatWhen(now, c) != now.Format("3:04pm") {
		prefill = now.Format("2006-01-02 3:04pm") // posted on another day: say which
	}
	m.goneRoute = i
	m.goneInput.SetValue(prefill)
	m.goneInput.CursorEnd()
	m.err = nil
	m.mode = modeGone
	return m, m.goneInput.Focus()
}

// follow keeps the highlight on route i after the order changed.
func (m *model) follow(i int) {
	for pos, j := range Ranked(m.routes, m.sort, m.filter, m.settings) {
		if j == i {
			m.sel = pos
		}
	}
}

func (m model) updateGone(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc":
		m.err = nil
		m.enterCommandMode()
		return m, nil
	case "enter":
		r := m.routes[m.goneRoute]
		base := r.Created
		if base.IsZero() {
			base = m.now()
		}
		text := strings.TrimSpace(m.goneInput.Value())
		at := m.now()
		if text != "" {
			var err error
			if at, err = ParseWhen(text, base); err != nil {
				m.err = err
				return m, nil
			}
		}
		if !r.Created.IsZero() && at.Before(r.Created.Truncate(time.Minute)) {
			m.err = fmt.Errorf("%s is before the route was posted (%s)", FormatWhen(at, r.Created), FormatWhen(r.Created, at))
			return m, nil
		}
		m.err = nil
		m.routes[m.goneRoute].GoneAt = at
		m.follow(m.goneRoute)
		m.status = "Marked gone at " + FormatWhen(at, r.Created) + " (u again to make it available)"
		m.enterCommandMode()
		return m, nil
	}
	var cmd tea.Cmd
	m.goneInput, cmd = m.goneInput.Update(key)
	return m, cmd
}
