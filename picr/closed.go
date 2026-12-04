package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// toggleClosed marks route i closed (asking when) or, if it is already closed, reopens it.
func (m model) toggleClosed(i int) (tea.Model, tea.Cmd) {
	if m.routes[i].Closed() {
		snap, label := m.snapshotRoutes(), m.actionLabel("reopen of", i)
		m.routes[i].ClosedAt, m.routes[i].Reopened = time.Time{}, true // reopened: not closed by the day ending again
		m.follow(i)
		m.status = "Reopened (u closes it again)"
		m.saveAction(snap, label)
		return m, nil
	}
	now := m.now()
	prefill := now.Format(clockLayout())
	if c := m.routes[i].PostedAt; !c.IsZero() && FormatWhen(now, c) != now.Format(clockLayout()) {
		prefill = now.Format("2006-01-02 " + clockLayout()) // posted on another day: say which
	}
	m.closeRoute = i
	m.closeInput.SetValue(prefill)
	m.closeInput.CursorEnd()
	m.err = nil
	m.mode = modeClose
	return m, m.closeInput.Focus()
}

// closeNowAndSave is ctrl+x: close the route at the current time and save the set. In the form it
// fills Closed with now and adds or updates the route first; in command mode it closes the
// highlighted route (one that is already closed keeps its time). With no set open, saving asks for a name.
func (m *model) closeNowAndSave() {
	if m.viewAll {
		m.err = errors.New("read-only while several sets are shown: o opens one to edit")
		return
	}
	snap := m.snapshotRoutes()
	if m.mode == modeForm {
		m.inputs[fClosed].SetValue(whenInput(m.now()))
		if m.submit(); m.err != nil {
			m.inputs[fClosed].SetValue("")
			return
		}
	} else {
		order := m.ranked()
		if m.sel < 0 || m.sel >= len(order) {
			return
		}
		if r := &m.routes[order[m.sel]]; !r.Closed() {
			r.ClosedAt = m.now()
			m.follow(order[m.sel])
		}
	}
	added := m.status
	m.saveCurrent()
	if m.err == nil && m.mode != modeSave && m.setName != "" {
		m.pushUndo(snap, "close of a route")
	}
	if m.err == nil && m.mode != modeSave {
		m.status = "Closed and " + strings.ToLower(m.status[:1]) + m.status[1:]
		if added != "" {
			m.status = "Route " + added + "; " + m.status
		}
	}
}

// follow keeps the highlight on route i after the order changed. It says whether the route is shown: a
// filter can hide it, and then the highlight stays where it was.
func (m *model) follow(i int) bool {
	for pos, j := range m.ranked() {
		if j == i {
			m.sel = pos
			return true
		}
	}
	return false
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
		snap, label := m.snapshotRoutes(), m.actionLabel("close of", m.closeRoute)
		m.routes[m.closeRoute].ClosedAt = at
		m.follow(m.closeRoute)
		m.status = "Marked closed at " + FormatWhen(at, r.PostedAt) + " (u again to reopen it)"
		m.saveAction(snap, label)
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
