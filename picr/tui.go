package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var (
	titleStyle = lipgloss.NewStyle().Bold(true)
	dimStyle   = lipgloss.NewStyle().Faint(true)
	okStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Bold(true)
	badStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
	warnStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	selStyle   = lipgloss.NewStyle().Reverse(true)
)

// Form field positions. The first fieldRequired fields must be filled in.
const (
	fPay = iota
	fMiles
	fDuration
	fDeliveries
	fFit
	fPickups
	fStart
	fEnd
	fHeaviest
	numFields
)

const fieldRequired = fDeliveries + 1

var fieldLabels = [numFields]string{
	"Pay $", "Miles", "Time", "Deliveries", "Fit", "Multi-pickup", "Start", "End", "Heaviest lb",
}

var fieldHints = [numFields]string{
	"", "", "1h:30m, 45m or 1:30", "", "easy or tight (optional)", "y or n (optional)",
	"optional", "optional", "optional",
}

type model struct {
	routes  []Route
	sort    SortKey
	inputs  []textinput.Model
	focus   int
	command bool // inputs blurred; single-key commands active
	sel     int  // selected row in ranked order
	editing int  // index into routes of the route being edited, or -1
	confirm bool // waiting for y/n before clearing
	help    bool
	err     error
	status  string
	store   Store
}

func newModel(store Store) (model, error) {
	routes, err := store.Load()
	if err != nil {
		return model{}, err
	}
	m := model{routes: routes, store: store, editing: -1, inputs: make([]textinput.Model, numFields)}
	for i := range m.inputs {
		t := textinput.New()
		t.Prompt = fmt.Sprintf("%-13s", fieldLabels[i])
		t.Placeholder = fieldHints[i]
		t.CharLimit = 40
		t.Width = 28
		m.inputs[i] = t
	}
	m.inputs[fPay].Focus()
	return m, nil
}

func (m model) Init() tea.Cmd { return textinput.Blink }

func (m *model) setFocus(i int) tea.Cmd {
	m.inputs[m.focus].Blur()
	m.focus = (i + numFields) % numFields
	return m.inputs[m.focus].Focus()
}

func (m *model) clearForm() {
	for i := range m.inputs {
		m.inputs[i].Reset()
	}
	m.editing = -1
	m.setFocus(fPay)
}

// parseForm builds a Route from the inputs, reporting the first bad field.
func (m model) parseForm() (Route, error) {
	v := func(i int) string { return strings.TrimSpace(m.inputs[i].Value()) }
	var r Route
	var err error
	if r.Pay, err = ParseMoney(v(fPay)); err != nil {
		return r, err
	}
	if r.Miles, err = ParseNumber(v(fMiles), "miles"); err != nil {
		return r, err
	}
	if r.Miles <= 0 {
		return r, errors.New("miles must be more than zero")
	}
	if r.Duration, err = ParseDuration(v(fDuration)); err != nil {
		return r, err
	}
	n, err := strconv.Atoi(v(fDeliveries))
	if err != nil || n < 1 {
		return r, errors.New("deliveries must be a whole number, 1 or more")
	}
	r.Deliveries = n
	if r.Fit, err = ParseFit(v(fFit)); err != nil {
		return r, err
	}
	if r.MultiPickup, err = ParseBool(v(fPickups), "multi-pickup"); err != nil {
		return r, err
	}
	r.Start, r.End = v(fStart), v(fEnd)
	if v(fHeaviest) != "" {
		if r.HeaviestLb, err = ParseNumber(v(fHeaviest), "heaviest"); err != nil {
			return r, err
		}
	}
	return r, nil
}

func (m *model) loadForm(r Route) {
	set := func(i int, s string) { m.inputs[i].SetValue(s) }
	trim := func(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
	set(fPay, trim(r.Pay))
	set(fMiles, trim(r.Miles))
	set(fDuration, FormatDuration(r.Duration))
	set(fDeliveries, strconv.Itoa(r.Deliveries))
	set(fFit, r.Fit.String())
	set(fPickups, map[bool]string{true: "y", false: ""}[r.MultiPickup])
	set(fStart, r.Start)
	set(fEnd, r.End)
	set(fHeaviest, "")
	if r.HeaviestLb > 0 {
		set(fHeaviest, trim(r.HeaviestLb))
	}
}

func (m *model) persist() {
	if err := m.store.Save(m.routes); err != nil {
		m.status = "not saved: " + err.Error()
	}
}

func (m *model) submit() {
	r, err := m.parseForm()
	if err != nil {
		m.err = err
		return
	}
	m.err = nil
	if m.editing >= 0 {
		m.routes[m.editing] = r
		m.status = "updated"
	} else {
		m.routes = append(m.routes, r)
		m.status = "added"
	}
	m.persist()
	m.clearForm()
	m.sel = 0
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m.updateInput(msg)
	}
	m.status = ""
	if key.String() == "ctrl+c" {
		return m, tea.Quit
	}
	switch {
	case m.help:
		m.help = false
		return m, nil
	case m.confirm:
		if key.String() == "y" {
			m.routes, m.sel = nil, 0
			m.persist()
			m.status = "cleared"
		}
		m.confirm = false
		return m, nil
	case m.command:
		return m.updateCommand(key)
	}
	return m.updateForm(key)
}

func (m model) updateInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.command {
		return m, nil
	}
	var cmd tea.Cmd
	m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
	return m, cmd
}

func (m model) updateForm(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc":
		if m.editing >= 0 {
			m.clearForm()
			m.err = nil
			return m, nil
		}
		m.command = true
		m.inputs[m.focus].Blur()
		return m, nil
	case "tab", "down":
		return m, m.setFocus(m.focus + 1)
	case "shift+tab", "up":
		return m, m.setFocus(m.focus - 1)
	case "enter":
		// The required fields come first; past them Enter adds the route.
		if m.focus < fieldRequired-1 {
			return m, m.setFocus(m.focus + 1)
		}
		m.submit()
		return m, nil
	}
	return m.updateInput(key)
}

func (m model) updateCommand(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	order := Ranked(m.routes, m.sort)
	switch key.String() {
	case "up", "k":
		if m.sel > 0 {
			m.sel--
		}
	case "down", "j":
		if m.sel < len(order)-1 {
			m.sel++
		}
	case "s":
		m.sort = (m.sort + 1) % numSortKeys
		m.sel = 0
	case "e":
		if len(order) > 0 {
			m.editing = order[m.sel]
			m.loadForm(m.routes[m.editing])
			m.command = false
			return m, m.setFocus(fPay)
		}
	case "d":
		if len(order) > 0 {
			i := order[m.sel]
			m.routes = append(m.routes[:i], m.routes[i+1:]...)
			if m.sel >= len(m.routes) && m.sel > 0 {
				m.sel--
			}
			m.persist()
			m.status = "deleted"
		}
	case "c":
		if len(m.routes) > 0 {
			m.confirm = true
		}
	case "a", "i", "enter":
		m.command = false
		return m, m.setFocus(m.focus)
	case "?":
		m.help = true
	case "q":
		return m, tea.Quit
	}
	return m, nil
}

func money(f float64) string { return fmt.Sprintf("$%.2f", f) }

// flags summarizes the things that make a route harder than its pay suggests.
func flags(r Route) string {
	var f []string
	if r.Fit == FitTight {
		f = append(f, "tight")
	}
	if r.MultiPickup {
		f = append(f, "multi-pickup")
	}
	if r.Heavy() {
		f = append(f, fmt.Sprintf("heavy %glb", r.HeaviestLb))
	} else if r.HeaviestLb > 0 {
		f = append(f, fmt.Sprintf("%glb max", r.HeaviestLb))
	}
	return strings.Join(f, ", ")
}

func (m model) View() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("picr") + dimStyle.Render("  pick the best route") + "\n\n")
	if m.help {
		b.WriteString(helpText)
		return b.String()
	}
	for i, in := range m.inputs {
		b.WriteString(in.View() + "\n")
		if i == fDeliveries {
			b.WriteString(dimStyle.Render("  optional:") + "\n")
		}
	}
	switch {
	case m.err != nil:
		b.WriteString("\n" + badStyle.Render(m.err.Error()) + "\n")
	case m.status != "":
		b.WriteString("\n" + okStyle.Render(m.status) + "\n")
	case m.editing >= 0:
		b.WriteString("\n" + warnStyle.Render("editing a route — Enter saves, Esc cancels") + "\n")
	default:
		b.WriteString("\n")
	}
	b.WriteString("\n" + m.table())
	b.WriteString("\n")
	switch {
	case m.confirm:
		b.WriteString(warnStyle.Render("Clear all routes? y/n"))
	case m.command:
		b.WriteString(dimStyle.Render("↑↓ select  e edit  d delete  s sort  c clear  a add  ? help  q quit"))
	default:
		b.WriteString(dimStyle.Render("Tab next field  Enter add (after Deliveries)  Esc commands"))
	}
	return b.String() + "\n"
}

func (m model) table() string {
	if len(m.routes) == 0 {
		return dimStyle.Render("No routes yet. Enter one above to compare.") + "\n"
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render(fmt.Sprintf("Ranked by %s", m.sort)) + "\n")
	b.WriteString(dimStyle.Render(fmt.Sprintf("%-3s %-26s %9s %6s %8s %4s %8s %7s %7s  %s",
		"#", "Route", "Pay", "Miles", "Time", "Del", "$/hr", "$/mi", "$/del", "Notes")) + "\n")
	for rank, i := range Ranked(m.routes, m.sort) {
		r := m.routes[i]
		label := r.Label(i + 1)
		if rs := []rune(label); len(rs) > 26 {
			label = string(rs[:25]) + "…"
		}
		line := fmt.Sprintf("%-3d %-26s %9s %6.1f %8s %4d %8s %7s %7s  %s",
			rank+1, label, money(r.Pay), r.Miles, FormatDuration(r.Duration), r.Deliveries,
			money(r.PerHour()), money(r.PerMile()), money(r.PerDelivery()), flags(r))
		switch {
		case m.command && rank == m.sel:
			line = selStyle.Render(line)
		case rank == 0:
			line = okStyle.Render(line)
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

const helpText = `Enter a route: pay, miles, time and deliveries are required.
The rest is optional and shows up as notes when you compare.

  Time           1h:30m, 1h30m, 1:30, 90m or just 45m
  Fit            easy or tight (e / t)
  Multi-pickup   y or n
  Heaviest lb    flagged heavy from 50 lb

Routes are ranked best first. Press s in command mode to switch between
$/hr, $/mile, $/delivery and total pay. The top route is green. Routes are
saved as you go.

Esc switches to command mode; a or Enter goes back to the form.
Ctrl+C quits from anywhere.

Press any key to go back.
`
