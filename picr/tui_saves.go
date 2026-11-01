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
		return errors.New("saving is unavailable: no config directory (use -dir)")
	}
	return nil
}

// saveTo writes the routes under name and makes it the current set.
func (m *model) saveTo(name string) error {
	if err := m.storeAvailable(); err != nil {
		return err
	}
	if m.viewAll {
		return errors.New("read-only while all the sets are shown: O goes back to your routes")
	}
	if len(m.routes) == 0 {
		return errors.New("nothing to save: add a route first")
	}
	name, err := ValidateName(name)
	if err != nil {
		return err
	}
	for i := range m.routes {
		m.routes[i].Origin = WithHomeState(m.routes[i].Origin, m.settings.HomeState)
		m.routes[i].Destination = WithHomeState(m.routes[i].Destination, m.settings.HomeState)
	}
	if err := m.store.Save(name, m.routes); err != nil {
		return fmt.Errorf("couldn't save %q: %w", name, err)
	}
	m.setName = name
	m.savedKey = routesKey(m.routes)
	m.status = fmt.Sprintf("Saved %q", name)
	return nil
}

// openSet replaces the routes with the saved set called name.
func (m *model) openSet(name string) error {
	routes, err := m.store.Load(name)
	if err != nil {
		return err
	}
	m.routes = routes
	m.setName = name
	m.savedKey = routesKey(m.routes)
	m.sel, m.editing = 0, -1
	m.status = fmt.Sprintf("Opened %q", name)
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
	m.nameInput.Focus()
}

func (m *model) beginOpen() {
	if err := m.storeAvailable(); err != nil {
		m.err = err
		return
	}
	names, err := m.store.List()
	if err != nil {
		m.err = err
		return
	}
	if len(names) == 0 {
		m.status = "No saved sets yet. Press w to save the current routes."
		return
	}
	m.openNames, m.openSel = names, 0
	for i, n := range names {
		if n == m.setName {
			m.openSel = i
		}
	}
	m.mode = modeOpen
	m.err = nil
}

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
	var cmd tea.Cmd
	m.nameInput, cmd = m.nameInput.Update(key)
	return m, cmd
}

func (m model) updateOpen(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc", "q":
		m.enterCommandMode()
	case "up", "k":
		if m.openSel > 0 {
			m.openSel--
		}
	case "down", "j":
		if m.openSel < len(m.openNames)-1 {
			m.openSel++
		}
	case "enter":
		name := m.openNames[m.openSel]
		open := func(m *model) tea.Cmd {
			m.err = m.openSet(name)
			m.enterCommandMode()
			return nil
		}
		if m.dirty() && len(m.routes) > 0 {
			m.askConfirm(fmt.Sprintf("Discard unsaved routes and open %q? (y/n)", name), open)
			return m, nil
		}
		open(&m)
	}
	return m, nil
}

func (m model) openView() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Open a saved set") + "\n\n")
	for i, n := range m.openNames {
		line := "  " + n
		if i == m.openSel {
			line = selStyle.Render("> " + n)
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n" + dimStyle.Render("↑↓ select  Enter open  Esc cancel") + "\n")
	return b.String()
}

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
