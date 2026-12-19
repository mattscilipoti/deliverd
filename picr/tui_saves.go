// The save, save-as and open flows of the TUI: writing and loading sets, the name prompt and the
// list of saved sets.

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

func (m model) storeAvailable() error {
	if m.store.Dir == "" {
		return errors.New("saving is unavailable: no config directory (use --dir)")
	}
	return nil
}

// saveTo writes the routes under name and makes it the current set.
func (m *model) saveTo(name string) error {
	if err := m.storeAvailable(); err != nil {
		return err
	}
	if m.viewAll {
		return errors.New("read-only while several sets are shown: o opens one to edit")
	}
	if len(m.routes) == 0 {
		return errors.New("nothing to save: add a route first")
	}
	name, err := ValidateSetPath(name)
	if err != nil {
		return err
	}
	for i := range m.routes {
		m.routes[i].Origin = WithHomeState(m.routes[i].Origin, m.settings.HomeState)
		m.routes[i].Destination = WithHomeState(m.routes[i].Destination, m.settings.HomeState)
	}
	for i := range m.routes {
		m.syncGigOnSave(i) // accepted routes get their ids before they are saved
	}
	if err := m.store.Save(name, m.routes); err != nil {
		return fmt.Errorf("couldn't save %q: %w", name, err)
	}
	m.setName = name
	m.savedKey = routesKey(m.routes)
	m.allOffers, _ = savedOffers(m.store) // what the Analysis tab compares with, and its indicator, reads every saved offer
	m.loadSuggestions()
	m.startFlash()
	m.status = fmt.Sprintf("Saved %q in %s", name, m.savedDir(name))
	m.appendGigNote()
	return nil
}

// openSet replaces the routes with the saved set called name.
func (m *model) openSet(name string) error {
	routes, err := m.store.Load(name)
	if err != nil {
		m.openFailed = "Could not open " + err.Error() + " (the saved file is untouched)"
		return err
	}
	m.openFailed = ""
	m.routes = routes
	m.setName = name
	m.clearUndo()                    // another list of routes
	numberEntries(m.routes)          // a set from before the numbers were kept; stored in order, so that is the order entered
	m.savedKey = routesKey(m.routes) // numbering is not an edit; it is kept by the next save
	m.sel, m.editing = 0, -1
	m.suggestFields()
	m.status = fmt.Sprintf("Opened %q", name)
	if n := m.autoClose(); n > 0 {
		m.status += fmt.Sprintf("; %d %s auto-closed (the day they were posted is over)", n, plural(n, "route", "routes"))
	}
	return nil
}

// saveCurrent is the w key: overwrite the opened set, or ask for a name.
func (m *model) saveCurrent() {
	if m.setName == "" {
		m.beginSaveAs()
		return
	}
	m.err = m.saveTo(m.setName)
}

func (m *model) beginSaveAs() {
	if err := m.storeAvailable(); err != nil {
		m.err = err
		return
	}
	if len(m.routes) == 0 {
		m.err = errors.New("nothing to save: add a route first")
		return
	}
	m.mode = modeSave
	m.err = nil
	m.nameInput.SetValue(m.setName)
	m.nameInput.CursorEnd()
	m.nameInput.Placeholder, m.nameInput.ShowSuggestions = "", false
	if m.setName == "" { // a first save: today's date is suggested in gray, and Tab takes it
		day := m.now().Format(SetNameDayLayout)
		m.nameInput.Placeholder = day
		m.nameInput.SetSuggestions([]string{day})
		m.nameInput.ShowSuggestions = true
	}
	m.nameInput.Focus()
}

// SetNameDayLayout is how today's date is written as the suggested name of a first save: 20261112.
const SetNameDayLayout = "20060102"

func (m model) updateSave(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc":
		m.err = nil
		m.enterCommandMode()
		return m, nil
	case "enter":
		name, err := ValidateName(m.nameInput.Value())
		if err != nil {
			m.err = err
			return m, nil
		}
		save := func(m *model) tea.Cmd {
			m.err = m.saveTo(name)
			m.enterCommandMode()
			return nil
		}
		// Saving over the opened set is what the user asked for; any other
		// existing name is a different file, so confirm first.
		if name != m.setName && m.store.Exists(name) {
			m.askConfirm(fmt.Sprintf("Overwrite the saved set %q? (y/n)", name), save)
			return m, nil
		}
		save(&m)
		return m, nil
	}
	if key.String() == "tab" && m.setName == "" && strings.TrimSpace(m.nameInput.Value()) == "" && m.nameInput.Placeholder != "" {
		m.nameInput.SetValue(m.nameInput.Placeholder) // the empty field's gray suggestion
		m.nameInput.CursorEnd()
		return m, nil
	}
	var cmd tea.Cmd
	m.nameInput, cmd = m.nameInput.Update(key)
	return m, cmd
}

// savedDir is the folder a set is saved in, as shown (~ for the home folder): the sets directory, and the
// set's own folder when its name has one.
func (m model) savedDir(name string) string { return displayDir(filepath.Dir(m.store.path(name))) }

// displayDir is the store directory with the home directory shortened to ~.
func displayDir(dir string) string {
	if dir == "" {
		return "saving unavailable"
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rel, err := filepath.Rel(home, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return filepath.Join("~", rel)
		}
	}
	return dir
}

// enteredSummary is the basic facts of the route just entered, for the autosave message: how the
// table names it, then its pay, miles and duration.
func (m model) enteredSummary() string {
	r := m.entered
	name := routeName(r, m.enteredAt, m.routeMode, m.settings.HomeState)
	return fmt.Sprintf("%s, %s%s, %g mi%s, %s%s", name, money(r.Pay), logDelta(r, fPay), r.Miles, logDelta(r, fMiles), FormatDuration(r.Duration), logDelta(r, fDuration))
}

// autosave writes the open set after a route is added or edited in the form. It only happens once
// the set has been saved by hand (it has a name), so the first save is still yours to make.
func (m *model) autosave(snap []Route) {
	note := m.gigNote // saveTo puts it on the status line, which this then rewrites: say it again at the end
	defer func() {
		if m.gigNote == "" {
			m.gigNote = note
		}
		m.appendGigNote()
	}()
	verb, listing := m.status, m.enteredSummary()
	if m.setName == "" || m.viewAll || m.autosaveOff || m.store.Dir == "" {
		if verb != "" {
			m.status = strings.ToUpper(verb[:1]) + verb[1:] + " " + listing // not saved: say which route it was anyway
		}
		return
	}
	if err := m.saveTo(m.setName); err != nil {
		m.err = fmt.Errorf("%s %s, but it was not saved: %w", verb, listing, err)
		return
	}
	m.pushUndo(snap, strings.TrimSpace(verb+" "+listing)) // U puts the routes back as they were before it
	m.status = fmt.Sprintf("Saved %q in %s: %s %s (U undoes it)", m.setName, m.savedDir(m.setName), verb, listing)
}
