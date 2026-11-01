package main

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// routesStash is what viewAll puts aside to come back to.
type routesStash struct {
	routes   []Route
	setName  string
	savedKey string
	sel      int
}

// toggleViewAll shows every saved set in one table, each route noting its set, with
// editing and saving off; pressed again it puts back the routes that were there.
func (m model) toggleViewAll() (tea.Model, tea.Cmd) {
	if m.viewAll {
		s := m.stash
		m.routes, m.setName, m.savedKey, m.sel = s.routes, s.setName, s.savedKey, s.sel
		m.viewAll, m.stash = false, nil
		m.status = "Back to your routes"
		return m, nil
	}
	if err := m.storeAvailable(); err != nil {
		m.err = err
		return m, nil
	}
	names, err := m.store.List()
	if err != nil {
		m.err = err
		return m, nil
	}
	return m.showSets(names, "all saved sets")
}

// showSets shows the named sets (paths from the sets directory) in one read-only table, putting
// the routes that were there aside to come back to. label says what is shown, for the set line.
func (m model) showSets(names []string, label string) (tea.Model, tea.Cmd) {
	var all []Route
	var failed []string
	for _, name := range names {
		routes, err := m.store.Load(name)
		if err != nil {
			failed = append(failed, name)
			continue
		}
		for _, r := range routes {
			r.Set = name
			all = append(all, r)
		}
	}
	if len(all) == 0 {
		m.status = "No saved routes to show"
		return m, nil
	}
	if !m.viewAll {
		m.stash = &routesStash{m.routes, m.setName, m.savedKey, m.sel}
	}
	m.routes, m.setName, m.sel, m.editing = all, "", 0, -1
	m.savedKey = routesKey(all) // nothing here is unsaved
	m.viewAll, m.viewLabel = true, label
	m.status = fmt.Sprintf("%d routes from %d sets, read-only (O goes back)", len(all), len(names)-len(failed))
	if len(failed) > 0 {
		m.err = fmt.Errorf("couldn't read %s", strings.Join(failed, ", "))
	}
	return m, nil
}

// unsaved reports routes that would be lost by quitting or replacing them: those on screen, or,
// while all the sets are shown, the ones put aside to come back to.
func (m model) unsaved() bool {
	if m.viewAll && m.stash != nil {
		return len(m.stash.routes) > 0 && routesKey(m.stash.routes) != m.stash.savedKey
	}
	return m.dirty() && len(m.routes) > 0
}

// leaveViewAll drops the all-sets view for good, along with the routes put aside; the caller then
// replaces the routes, having asked first if they were unsaved.
func (m *model) leaveViewAll() {
	m.viewAll, m.stash, m.viewLabel = false, nil, ""
}
