package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The number of items a session is for. Starting the program and a new session (N) ask for it, n changes it, and the screen
// shows it just above the item form with the count entered so far beside it: green when they match, red when
// there are more than were expected. It is only for the session: it is not saved with a load, and
// opening a load forgets it.

// ItemCount is how many items are in the sets (their quantities added up; the dolly is not an item).
func (l Load) ItemCount() int {
	n := 0
	for _, s := range l.Sets {
		n += s.Qty
	}
	return n
}

// startModel is the model the program starts with. Starting is a new session, so it opens on the question
// of how many items there are (newModel itself starts on the item form, which is what the tests build on).
func startModel(o options) model {
	m := newModel(o)
	m.beginCount()
	return m
}

// matchStyle and overStyle draw the entered count as a block with its own text colour for contrast: black
// on bright green when it matches, white on red when there are too many.
var (
	matchStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("10")).Padding(0, 1)
	overStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15")).Background(lipgloss.Color("1")).Padding(0, 1)
)

func newCountInput() textinput.Model {
	t := textinput.New()
	t.Prompt = "Items: "
	t.Placeholder = "how many"
	t.CharLimit = 4
	t.Width = 20 // the input's width counts its prompt, and the placeholder only gets what is left
	return t
}

// beginCount asks how many items the session is for, starting from the current number if there is one.
func (m *model) beginCount() {
	m.mode = modeCount
	m.err = nil
	blurAll(m.itemInputs)
	blurAll(m.spcInputs)
	blurAll(m.occInputs)
	m.nameInput.Blur()
	m.countInput.SetValue("")
	if m.target > 0 {
		m.countInput.SetValue(strconv.Itoa(m.target))
	}
	m.countInput.CursorEnd()
	m.countInput.Focus()
}

func (m model) updateCount(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc": // leave it as it was
		m.countInput.Blur()
		m.enterCommandMode()
		return m, nil
	case "enter":
		v := strings.TrimSpace(m.countInput.Value())
		switch n, err := strconv.Atoi(v); {
		case v == "":
			m.target = 0 // no count
		case err != nil || n < 1 || n > 9999:
			m.err = fmt.Errorf("the number of items must be a whole number, 1 or more")
			return m, nil
		default:
			m.target = n
		}
		m.countInput.Blur()
		m.enterItemMode() // on to adding them
		return m, textinput.Blink
	}
	var cmd tea.Cmd
	m.countInput, cmd = m.countInput.Update(key)
	return m, cmd
}

func (m model) countView() string {
	var b strings.Builder
	b.WriteString("How many items are you loading?\n")
	b.WriteString(m.countInput.View() + "\n")
	b.WriteString(dimStyle.Render("Enter to start adding them (blank for no count), Esc to leave it as it is.") + "\n")
	return b.String()
}

// itemsLine is the session's item count, just above the form: the number to load in bold, and the number
// entered so far beside it, a green block when they match and a red one when there are too many. "" if no number was given.
func (m model) itemsLine() string {
	if m.target <= 0 {
		return ""
	}
	have := m.load.ItemCount()
	count := fmt.Sprint(have)
	switch {
	case have == m.target:
		count = matchStyle.Render(count) // a block of colour: text alone was too easy to miss
	case have > m.target:
		count = overStyle.Render(count)
	}
	return titleStyle.Render(fmt.Sprintf("Items to load: %d", m.target)) + "    entered so far: " + count
}
