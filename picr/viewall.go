package main

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// showAllSets is O: every saved set at the top level, opened together.
func (m model) showAllSets() (tea.Model, tea.Cmd) {
	if err := m.storeAvailable(); err != nil {
		m.err = err
		return m, nil
	}
	names, err := m.store.List()
	if err != nil {
		m.err = err
		return m, nil
	}
	return m.openGroup(names, "all saved sets")
}

// openGroup opens several sets together like any other open: the routes on screen are replaced,
// after asking if they have unsaved changes.
func (m model) openGroup(names []string, label string) (tea.Model, tea.Cmd) {
	open := func(m *model) tea.Cmd {
		m.showSets(names, label)
		return nil
	}
	if m.unsaved() {
		m.askConfirm(fmt.Sprintf("Discard unsaved routes and open %s? (y/n)", label), open)
		return m, nil
	}
	open(&m)
	return m, nil
}

// showSets puts the named sets (paths from the sets directory) in one read-only table, each route
// noting its set. label says what they are, for the set line and the header.
func (m *model) showSets(names []string, label string) {
	var all []Route
	var failed []string
	for _, name := range names {
		routes, err := m.store.Load(name)
		if err != nil {
			failed = append(failed, name)
			continue
		}
		numberEntries(routes) // from before the numbers were kept: stored order
		for _, r := range routes {
			r.Set = name
			all = append(all, r)
		}
	}
	m.enterCommandMode()
	if len(all) == 0 {
		m.status = "No saved routes to show"
		return
	}
	m.routes, m.setName, m.sel, m.editing = all, "", 0, -1
	m.savedKey = routesKey(all) // nothing here is unsaved
	m.viewAll, m.viewLabel = true, label
	m.status = fmt.Sprintf("%d routes from %d sets, read-only (o opens one to edit)", len(all), len(names)-len(failed))
	if n := m.autoClose(); n > 0 {
		m.status += fmt.Sprintf("; %d auto-closed", n)
	}
	if len(failed) > 0 {
		m.err = fmt.Errorf("couldn't read %s", strings.Join(failed, ", "))
	}
}

// unsaved reports routes on screen that quitting or opening something else would lose.
func (m model) unsaved() bool { return m.dirty() && len(m.routes) > 0 }

// leaveViewAll is for opening a single set or a new session over the read-only view.
func (m *model) leaveViewAll() { m.viewAll, m.viewLabel = false, "" }
