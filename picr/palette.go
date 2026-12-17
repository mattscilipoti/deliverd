// The command palette: the list of commands with their keys, fuzzy matching, and its input and
// view.

package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/mattn/go-runewidth"
)

// A paletteCommand is something the command palette can run. Running one is
// pressing its key in command mode, so the palette and the keys can't drift apart.
type paletteCommand struct {
	name       string
	key        string
	needsRoute bool // only offered when there is a route to act on
}

var paletteCommands = []paletteCommand{
	{"Add a route", "a", false},
	{"Undo the last action that was saved", "U", false},
	{"Mark the highlighted route closed (or reopen it)", "u", true},
	{"Edit the highlighted route", "e", true},
	{"Delete the highlighted route", "d", true},
	{"Wrong vendor location: look for another one", "V", true},
	{"Copy the highlighted route to the clipboard", "y", true},
	{"Cut the highlighted route to the clipboard", "X", true},
	{"Paste the clipboard's route into the open set", "P", false},
	{"Sort by the next column", "s", false},
	{"Sort by the previous column", "S", false},
	{"Search the routes: a vendor, a number, from: or to: a place", "/", false},
	{"Filter by when posted (the last x hours or minutes)", "f", false},
	{"Show only possible duplicates (toggle)", "D", false},
	{"Show every alert description (toggle)", "v", false},
	{"Mark a bid offered on the highlighted route (again to clear)", "b", true},
	{"Mark the bid accepted (again to clear)", "B", true},
	{"Mark the bid denied (again to clear)", "z", true},
	{"Compare two routes (mark one, then press again on another)", "c", true},
	{"Confirm the highlighted route's fit (again to clear)", "F", true},
	{"Show the Activity tab: every message, newest first", "3", false},
	{"Show how the net pay is worked out: the Working tab (again to go back)", "4", false},
	{"Show the Analysis tab: the verdict for this route, its alerts, and how it compares with its vendor's and carrier's other offers", "1", false},
	{"Typical values row: next view", "n", false},
	{"Route column: next layout", "r", false},
	{"Net pay basis: next (vehicle + tax, vehicle, IRS rate, gas only)", "x", false},
	{"Here: measure the drive from where you are to this row, and use it for this row only", "h", true},
	{"Miles scope: next of route only, + longer leg, + from home, + to home, + from here (apart from the basis)", "m", false},
	{"Edit the costs (mpg, gas, IRS rate, wear, home, tax rates)", "g", false},
	{"Fetch this week's gas price from the EIA", "p", false},
	{"I'm at the highlighted route's destination: set Here to it", "l", true},
	{"Clear Here: no travel is calculated", "L", false},
	{"Save the set", "w", false},
	{"Save the set as…", "W", false},
	{"Open a saved set", "o", false},
	{"Show all the saved sets together, read-only (again to go back)", "O", false},
	{"New session (clear the routes, no set open)", "N", false},
	{"Notes: show the highlighted route's notes on the status line", "M", true},
	{"Vehicles: the cars you deliver in, which is active, its cargo box and payload", "C", false},
	{"Analysis of every saved offer: take, watch for, best time, route length, taxes", "A", false},
	{"Help", "?", false},
	{"Quit", "q", false},
}

// paletteRank scores how well a query matches a name: lower is better, ok false
// for no match. A run of the query inside the name beats the letters appearing
// in order, and earlier beats later.
func paletteRank(query, name string) (rank int, ok bool) {
	q, n := strings.ToLower(strings.TrimSpace(query)), strings.ToLower(name)
	if q == "" {
		return 0, true
	}
	if i := strings.Index(n, q); i >= 0 {
		return i, true
	}
	pos := 0
	for _, r := range q {
		if r == ' ' {
			continue
		}
		i := strings.IndexRune(n[pos:], r)
		if i < 0 {
			return 0, false
		}
		pos += i + len(string(r))
	}
	return 1000 + len(n), true
}

func newPaletteInput() textinput.Model {
	t := textinput.New()
	t.Prompt = "Command: "
	t.Placeholder = "type to filter"
	t.CharLimit = 40
	t.Width = 40
	return t
}

// paletteMatches are the commands that match what is typed, best first.
func (m model) paletteMatches() []paletteCommand {
	haveRoute := len(m.ranked()) > 0
	type scored struct {
		c    paletteCommand
		rank int
	}
	var found []scored
	for _, c := range paletteCommands {
		if c.needsRoute && !haveRoute {
			continue
		}
		if rank, ok := paletteRank(m.paletteInput.Value(), c.name+" "+c.key); ok {
			found = append(found, scored{c, rank})
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].rank < found[j].rank })
	out := make([]paletteCommand, len(found))
	for i, f := range found {
		out[i] = f.c
	}
	return out
}

func (m *model) beginPalette() tea.Cmd {
	m.paletteReturn = m.mode
	m.mode = modePalette
	m.inputs[m.focus].Blur()
	m.paletteInput.SetValue("")
	m.paletteSel = 0
	return m.paletteInput.Focus()
}

func (m model) updatePalette(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	matches := m.paletteMatches()
	switch key.String() {
	case "esc", "ctrl+p":
		m.paletteInput.Blur()
		m.mode = m.paletteReturn
		if m.mode == modeForm {
			return m, m.inputs[m.focus].Focus()
		}
		return m, nil
	case "up", "ctrl+k":
		m.paletteSel = max(m.paletteSel-1, 0)
		return m, nil
	case "down", "ctrl+j":
		m.paletteSel = min(m.paletteSel+1, max(len(matches)-1, 0))
		return m, nil
	case "enter":
		if len(matches) == 0 {
			return m, nil
		}
		c := matches[min(m.paletteSel, len(matches)-1)]
		m.paletteInput.Blur()
		m.enterCommandMode()
		return m.updateCommand(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(c.key)})
	}
	before := m.paletteInput.Value()
	var cmd tea.Cmd
	m.paletteInput, cmd = m.paletteInput.Update(key)
	if m.paletteInput.Value() != before {
		m.paletteSel = 0
	}
	return m, cmd
}

func (m model) paletteView() string {
	matches := m.paletteMatches()
	var b strings.Builder
	b.WriteString(m.askHeading("Commands") + "\n")
	b.WriteString(askBar + m.paletteInput.View() + "\n\n")
	room := 12
	if m.height > 0 {
		room = max(m.height-9, 3)
	}
	sel := min(m.paletteSel, max(len(matches)-1, 0))
	start := min(max(sel-room/2, 0), max(len(matches)-room, 0))
	for i := start; i < min(start+room, len(matches)); i++ {
		c := matches[i]
		pad := strings.Repeat(" ", max(58-runewidth.StringWidth(c.name), 1))
		line := "  " + c.name + pad + dimStyle.Render(c.key)
		if i == sel {
			line = selStyle.Render("> " + c.name + pad + c.key)
		}
		b.WriteString(line + "\n")
	}
	if len(matches) == 0 {
		b.WriteString(dimStyle.Render("  no command matches") + "\n")
	} else if len(matches) > room {
		b.WriteString(dimStyle.Render(fmt.Sprintf("  (%d-%d of %d)", start+1, min(start+room, len(matches)), len(matches))) + "\n")
	}
	b.WriteString("\n" + dimStyle.Render("↑↓ choose  Enter run  Esc cancel") + "\n")
	return b.String()
}
