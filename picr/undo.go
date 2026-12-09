// Autosave for the table's actions, and undo. While autosave is on (the set has a name and Ctrl+A has not turned it
// off) the actions that change a route save the set at once: a bid offered, accepted, denied or cleared, a fit
// confirmed or cleared, a route deleted, cut or pasted (adding or editing in the form already did). Each saved action
// keeps the routes as they were, and U undoes the last one: it puts those routes back and saves the set again, so
// the file and the screen agree. Only a saved action can be undone (with autosave off or no name, nothing is saved,
// so there is nothing to undo, and the usual unsaved-changes question covers it). The undo list is kept in memory,
// to UndoDepth actions, and is emptied by opening another set or starting a new session.

package main

import (
	"fmt"
	"strings"
)

// UndoDepth is how many saved actions U can step back through.
var UndoDepth = 20

// undoEntry is the routes as they were before a saved action, and what the action was.
type undoEntry struct {
	routes []Route
	label  string
}

// snapshotRoutes is a copy of the routes, to put back.
func (m model) snapshotRoutes() []Route { return append([]Route(nil), m.routes...) }

// canAutosave is true while an action saves the set: it has a name, it is not the read-only all-sets view, autosave
// is on and there is somewhere to save.
func (m model) canAutosave() bool {
	return m.setName != "" && !m.viewAll && !m.autosaveOff && m.store.Dir != ""
}

// saveAction saves the set after an action that changed the routes from snap, when autosave is on, and keeps snap
// for U. m.status holds the action's own message, which the saved message includes.
func (m *model) saveAction(snap []Route, label string) {
	note := m.gigNote // saveTo puts it on the status line, which this then rewrites: say it again at the end
	defer func() {
		if m.gigNote == "" {
			m.gigNote = note
		}
		m.appendGigNote()
	}()
	if !m.canAutosave() {
		return
	}
	verb := m.status
	if err := m.saveTo(m.setName); err != nil {
		m.err = fmt.Errorf("%s, but it was not saved: %w", verb, err)
		return
	}
	m.pushUndo(snap, label)
	m.status = fmt.Sprintf("Saved %q in %s: %s (U undoes it)", m.setName, m.savedDir(m.setName), verb)
}

func (m *model) pushUndo(snap []Route, label string) {
	m.undoStack = append(m.undoStack, undoEntry{routes: snap, label: label})
	if over := len(m.undoStack) - UndoDepth; over > 0 {
		m.undoStack = append([]undoEntry(nil), m.undoStack[over:]...)
	}
}

// clearUndo forgets the undo list: another set or a new session is a different list of routes.
func (m *model) clearUndo() { m.undoStack = nil }

// undoLast is U: put back the routes as they were before the last saved action, and save the set again.
func (m *model) undoLast() {
	if m.viewAll {
		m.status = "Read-only while several sets are shown: o opens one to edit."
		return
	}
	if len(m.undoStack) == 0 {
		m.status = info("Nothing to undo: only an action that was saved can be undone (autosave on, the set named)")
		return
	}
	last := m.undoStack[len(m.undoStack)-1]
	m.undoStack = m.undoStack[:len(m.undoStack)-1]
	// A gig recorded for triplog by the action is withdrawn if it is no longer there: a route that is gone from the
	// routes now (saving syncs every route that is there, accepted or not).
	keep := map[string]bool{}
	for _, r := range last.routes {
		if r.ID != "" {
			keep[r.ID] = true
		}
	}
	for _, r := range m.routes {
		if r.ID != "" && !keep[r.ID] {
			m.retractGig(r)
		}
	}
	m.routes = append([]Route(nil), last.routes...)
	m.sel = min(m.sel, max(len(m.routes)-1, 0))
	if len(m.ranked()) > 0 {
		m.sel = min(m.sel, len(m.ranked())-1)
	}
	m.status = fmt.Sprintf("Undid: %s", last.label)
	if m.canAutosave() {
		if err := m.saveTo(m.setName); err != nil {
			m.err = fmt.Errorf("undone, but %q was not saved: %w", m.setName, err)
			return
		}
		m.status = fmt.Sprintf("Undid: %s. Saved %q in %s", last.label, m.setName, m.savedDir(m.setName))
		if n := len(m.undoStack); n > 0 {
			m.status += fmt.Sprintf(" (%d more to undo)", n)
		}
	}
	m.appendGigNote()
}

// actionLabel is a route's name for an undo message.
func (m model) actionLabel(verb string, i int) string {
	if i < 0 || i >= len(m.routes) {
		return verb
	}
	return verb + " " + strings.TrimSpace(routeName(m.routes[i], i+1, m.routeMode, m.settings.HomeState))
}
