package main

import (
	"fmt"
	"path"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// An openEntry is a line of the Open dialog: a way up, a folder, or a saved set.
type openEntry struct {
	kind openKind
	name string // as shown
	path string // from the sets directory, no extension for a set
}

type openKind int

const (
	openUp openKind = iota
	openFolder
	openSet
)

// beginOpen starts the Open dialog in the folder of the open set (or the sets directory).
func (m *model) beginOpen() {
	if err := m.storeAvailable(); err != nil {
		m.err = err
		return
	}
	dir := ""
	if i := strings.LastIndex(m.setName, "/"); i >= 0 {
		dir = m.setName[:i]
	}
	if !m.loadOpenDir(dir) {
		return
	}
	if dirs, sets, _ := m.store.ListDir(""); dir == "" && len(dirs)+len(sets) == 0 {
		m.status = "No saved sets yet. Press w to save the current routes."
		return
	}
	m.openMarked = map[string]bool{}
	for i, e := range m.openEntries {
		if e.kind == openSet && e.path == m.setName {
			m.openSel = i
		}
	}
	m.mode = modeOpen
	m.err = nil
}

// loadOpenDir fills the dialog with a folder's contents, folders first.
func (m *model) loadOpenDir(dir string) bool {
	dirs, sets, err := m.store.ListDir(dir)
	if err != nil {
		m.err = err
		return false
	}
	m.openDir, m.openSel, m.openEntries = dir, 0, nil
	if dir != "" {
		m.openEntries = append(m.openEntries, openEntry{kind: openUp, name: "..", path: path.Dir(dir)})
		if m.openEntries[0].path == "." {
			m.openEntries[0].path = ""
		}
	}
	for _, d := range dirs {
		m.openEntries = append(m.openEntries, openEntry{kind: openFolder, name: d, path: path.Join(dir, d)})
	}
	for _, s := range sets {
		m.openEntries = append(m.openEntries, openEntry{kind: openSet, name: s, path: path.Join(dir, s)})
	}
	return true
}

// markedSets are the marked sets, sorted.
func (m model) markedSets() []string {
	var names []string
	for n := range m.openMarked {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func (m model) updateOpen(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cur openEntry
	if m.openSel < len(m.openEntries) {
		cur = m.openEntries[m.openSel]
	}
	into := func(m model, e openEntry) model {
		m.loadOpenDir(e.path)
		return m
	}
	switch key.String() {
	case "esc", "q":
		m.enterCommandMode()
	case "up", "k":
		m.openSel = max(m.openSel-1, 0)
	case "down", "j":
		m.openSel = min(m.openSel+1, max(len(m.openEntries)-1, 0))
	case "right", "l":
		if cur.kind == openFolder || cur.kind == openUp {
			m = into(m, cur)
		}
	case "left", "h", "backspace":
		if m.openDir != "" {
			up := path.Dir(m.openDir)
			if up == "." {
				up = ""
			}
			m = into(m, openEntry{path: up})
		}
	case " ", "x":
		if cur.kind == openSet {
			if m.openMarked[cur.path] {
				delete(m.openMarked, cur.path)
			} else {
				m.openMarked[cur.path] = true
			}
			m.openSel = min(m.openSel+1, len(m.openEntries)-1) // on to the next, to mark a run
		}
	case "a":
		all := true
		for _, e := range m.openEntries {
			if e.kind == openSet && !m.openMarked[e.path] {
				all = false
			}
		}
		for _, e := range m.openEntries {
			if e.kind == openSet {
				if all {
					delete(m.openMarked, e.path)
				} else {
					m.openMarked[e.path] = true
				}
			}
		}
	case "enter":
		switch {
		case len(m.openMarked) > 1:
			return m.showSets(m.markedSetsAndLeave())
		case len(m.openMarked) == 1:
			return m.openOne(m.markedSets()[0])
		case cur.kind == openSet:
			return m.openOne(cur.path)
		case cur.kind == openFolder || cur.kind == openUp:
			m = into(m, cur)
		}
	}
	return m, nil
}

// markedSetsAndLeave closes the dialog and gives the marked sets with a label for them.
func (m *model) markedSetsAndLeave() ([]string, string) {
	names := m.markedSets()
	m.enterCommandMode()
	return names, fmt.Sprintf("%d selected sets", len(names))
}

// openOne opens one set to edit, asking first if that would drop unsaved routes.
func (m model) openOne(name string) (tea.Model, tea.Cmd) {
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
	return m, nil
}

func (m model) openView() string {
	var b strings.Builder
	where := "the saved sets"
	if m.openDir != "" {
		where += " / " + strings.ReplaceAll(m.openDir, "/", " / ")
	}
	b.WriteString(titleStyle.Render("Open: "+where) + "\n\n")
	room := 15
	if m.height > 0 {
		room = max(m.height-9, 3)
	}
	start := min(max(m.openSel-room/2, 0), max(len(m.openEntries)-room, 0))
	for i := start; i < min(start+room, len(m.openEntries)); i++ {
		e := m.openEntries[i]
		var label string
		switch e.kind {
		case openUp:
			label = "  ↑ .. (up a folder)"
		case openFolder:
			label = "  ▸ " + e.name + "/"
		default:
			box := "[ ]"
			if m.openMarked[e.path] {
				box = "[x]"
			}
			label = "  " + box + " " + e.name
		}
		if i == m.openSel {
			label = selStyle.Render(">" + label[1:])
		}
		b.WriteString(label + "\n")
	}
	if len(m.openEntries) == 0 {
		b.WriteString(dimStyle.Render("  nothing here") + "\n")
	}
	enter := "Enter open"
	switch n := len(m.openMarked); {
	case n > 1:
		enter = fmt.Sprintf("Enter open the %d marked together (read-only)", n)
	case n == 1:
		enter = "Enter open the marked one"
	}
	b.WriteString("\n" + dimStyle.Render("↑↓ move  "+enter+"  → into a folder  ← up  Space mark  a mark all  Esc cancel") + "\n")
	return b.String()
}
