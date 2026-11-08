// TUI: the Bubble Tea model. One screen shows the open session (totals, rates, entries); overlays
// start a session, log an entry, end the session, or confirm deleting an entry.

package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type mode int

const (
	modeView   mode = iota // the session (or the start prompt when none is open)
	modeStart              // odometer prompt before starting
	modeEntry              // the new-entry form
	modeEnd                // odometer prompt before ending
	modeDelete             // y/n before tombstoning the selected entry
)

// Entry form fields, in tab order.
type field int

const (
	fTime field = iota
	fAction
	fCarrier
	fVendor
	fOdometer
	fPay
	fExpense
	fNote
)

var (
	titleStyle  = lipgloss.NewStyle().Bold(true)
	dimStyle    = lipgloss.NewStyle().Faint(true)
	activeStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
)

type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(30*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

type model struct {
	store Store
	now   func() time.Time

	mode     mode
	session  *Session // the open session shown, nil when none
	extra    int      // further open sessions beyond the one shown
	entries  []Entry
	cursor   int
	status   string
	statusIn bool // status is an error

	// Entry form.
	entryID string
	opened  time.Time // when the form opened: the default time, and the reference for a bare time
	action  string
	carrier string
	focus   field
	when    textinput.Model
	vendor  textinput.Model // suggests the store names used before
	odo     textinput.Model // also the odometer prompt for start and end
	pay     textinput.Model
	expense textinput.Model
	note    textinput.Model

	width, height int
}

func newModel(store Store, now func() time.Time) model {
	input := func(placeholder string) textinput.Model {
		t := textinput.New()
		t.Placeholder = placeholder
		t.Prompt = ""
		return t
	}
	m := model{
		store:   store,
		now:     now,
		when:    input("3:45 PM"),
		vendor:  input("store or place"),
		odo:     input("odometer"),
		pay:     input("0.00"),
		expense: input("0.00"),
		note:    input("optional"),
	}
	m.vendor.ShowSuggestions = true
	m.reload()
	return m
}

func (m model) Init() tea.Cmd { return tick() }

// reload reads the newest open session and its entries from the store.
func (m *model) reload() {
	open, err := m.store.OpenSessions()
	if err != nil {
		m.fail(err)
		return
	}
	m.session, m.entries, m.extra = nil, nil, 0
	if len(open) == 0 {
		return
	}
	m.session = &open[0]
	m.extra = len(open) - 1
	if m.entries, err = m.store.Entries(open[0].ID); err != nil {
		m.fail(err)
		return
	}
	m.cursor = len(m.entries) - 1
}

func (m *model) fail(err error) { m.status, m.statusIn = err.Error(), true }
func (m *model) say(s string)   { m.status, m.statusIn = s, false }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		return m, tick() // the View reads the clock, so redrawing is enough
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.mode {
		case modeView:
			return m.updateView(msg)
		case modeStart, modeEnd:
			return m.updatePrompt(msg)
		case modeEntry:
			return m.updateEntry(msg)
		case modeDelete:
			return m.updateDelete(msg)
		}
	}
	return m, nil
}

func (m model) updateView(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.status = ""
	key := msg.String()
	if key == "q" {
		return m, tea.Quit
	}
	if m.session == nil {
		if key == "s" || key == "enter" {
			m.openPrompt(modeStart)
		}
		return m, nil
	}
	switch key {
	case "up", "k":
		m.cursor = max(m.cursor-1, 0)
	case "down", "j":
		m.cursor = min(m.cursor+1, len(m.entries)-1)
	case "n":
		m.openEntry(nextAction(m.entries))
	case "p":
		m.openEntry(ActionPickup)
	case "d":
		m.openEntry(ActionDeliver)
	case "b":
		m.openEntry(ActionBreak)
	case "g":
		m.openEntry(ActionGas)
	case "h":
		m.openEntry(ActionHome)
	case "e":
		m.openPrompt(modeEnd)
	case "x":
		if len(m.entries) > 0 {
			m.mode = modeDelete
		}
	}
	return m, nil
}

// lastOdometer is the reading to prefill: the session's latest, else the last one on record.
func (m model) lastOdometer() *float64 {
	for i := len(m.entries) - 1; i >= 0; i-- {
		if m.entries[i].Odometer != nil {
			return m.entries[i].Odometer
		}
	}
	if m.session != nil && m.session.StartOdometer != nil {
		return m.session.StartOdometer
	}
	v, err := m.store.LastReading()
	if err != nil {
		return nil
	}
	return v
}

func (m model) lastCarrier() string {
	for i := len(m.entries) - 1; i >= 0; i-- {
		if m.entries[i].Carrier != nil {
			return *m.entries[i].Carrier
		}
	}
	if v, err := m.store.LastCarrier(); err == nil && v != nil {
		return *v
	}
	return ""
}

func (m *model) openPrompt(md mode) {
	m.mode = md
	m.odo.SetValue(fmtOdometer(m.lastOdometer()))
	m.odo.CursorEnd()
	m.odo.Focus()
}

func (m model) updatePrompt(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeView
		m.odo.Blur()
		return m, nil
	case "enter":
		odo, err := parseOdometer(m.odo.Value())
		if err != nil {
			m.fail(err)
			return m, nil
		}
		if m.mode == modeStart {
			err = m.store.PutSession(Session{ID: NewID(), StartedAt: m.now(), StartOdometer: odo})
		} else {
			end := m.now()
			s := *m.session
			s.EndedAt, s.EndOdometer = &end, odo
			err = m.store.PutSession(s)
		}
		if err != nil {
			m.fail(err)
			return m, nil
		}
		m.mode = modeView
		m.odo.Blur()
		m.reload()
		return m, nil
	}
	var cmd tea.Cmd
	m.odo, cmd = m.odo.Update(msg)
	return m, cmd
}

func (m *model) openEntry(action string) {
	m.mode = modeEntry
	m.entryID = NewID()
	m.opened = m.now().In(time.Local)
	m.when.SetValue(fmtWhen(m.opened))
	m.when.CursorEnd()
	m.action = action
	m.carrier = m.lastCarrier()
	m.vendor.SetValue("")
	if names, err := m.store.Vendors(); err == nil {
		m.vendor.SetSuggestions(rankByUse(names))
	}
	m.odo.SetValue(fmtOdometer(m.lastOdometer()))
	m.odo.CursorEnd()
	m.pay.SetValue("")
	m.expense.SetValue("")
	m.note.SetValue("")
	m.setFocus(fAction)
}

// visible lists the form fields in tab order; pay shows on a pickup or deliver, expense on gas.
func (m model) visible() []field {
	fs := []field{fTime, fAction, fCarrier, fVendor, fOdometer}
	if m.action == ActionPickup || m.action == ActionDeliver {
		fs = append(fs, fPay)
	}
	if m.action == ActionGas {
		fs = append(fs, fExpense)
	}
	return append(fs, fNote)
}

func (m *model) setFocus(f field) {
	m.focus = f
	m.when.Blur()
	m.vendor.Blur()
	m.odo.Blur()
	m.pay.Blur()
	m.expense.Blur()
	m.note.Blur()
	switch f {
	case fTime:
		m.when.Focus()
	case fVendor:
		m.vendor.Focus()
	case fOdometer:
		m.odo.Focus()
	case fPay:
		m.pay.Focus()
	case fExpense:
		m.expense.Focus()
	case fNote:
		m.note.Focus()
	}
}

// moveFocus steps through the visible fields; a hidden field the focus was on counts as the first.
func (m *model) moveFocus(delta int) {
	fs := m.visible()
	i := 0
	for j, f := range fs {
		if f == m.focus {
			i = j
		}
	}
	m.setFocus(fs[(i+delta+len(fs))%len(fs)])
}

// cycle moves value through options (with "" meaning none when blank is true) by delta.
func cycle(options []string, value string, delta int, blank bool) string {
	all := options
	if blank {
		all = append([]string{""}, options...)
	}
	i := 0
	for j, o := range all {
		if o == value {
			i = j
		}
	}
	return all[(i+delta+len(all))%len(all)]
}

func (m model) updateEntry(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch key {
	case "esc":
		m.mode = modeView
		return m, nil
	case "tab", "down":
		if key == "tab" && m.focus == fVendor && m.acceptVendorSuggestion() {
			return m, nil
		}
		m.moveFocus(1)
		return m, nil
	case "shift+tab", "up":
		m.moveFocus(-1)
		return m, nil
	case "enter":
		return m.saveEntry()
	}
	switch m.focus {
	case fAction:
		switch key {
		case "left":
			m.action = cycle(actions, m.action, -1, false)
		case "right", " ":
			m.action = cycle(actions, m.action, 1, false)
		default:
			for _, a := range actions {
				if key == a[:1] {
					m.action = a
				}
			}
		}
		return m, nil
	case fCarrier:
		switch key {
		case "left":
			m.carrier = cycle(carriers, m.carrier, -1, true)
		case "right", " ":
			m.carrier = cycle(carriers, m.carrier, 1, true)
		}
		return m, nil
	}
	var cmd tea.Cmd
	switch m.focus {
	case fTime:
		m.when, cmd = m.when.Update(msg)
	case fVendor:
		m.vendor, cmd = m.vendor.Update(msg)
	case fOdometer:
		m.odo, cmd = m.odo.Update(msg)
	case fPay:
		m.pay, cmd = m.pay.Update(msg)
	case fExpense:
		m.expense, cmd = m.expense.Update(msg)
	case fNote:
		m.note, cmd = m.note.Update(msg)
	}
	return m, cmd
}

// acceptVendorSuggestion fills the vendor field with the suggestion showing, if there is one.
func (m *model) acceptVendorSuggestion() bool {
	s := m.vendor.CurrentSuggestion()
	if s == "" || s == m.vendor.Value() {
		return false
	}
	m.vendor.SetValue(s)
	m.vendor.CursorEnd()
	return true
}

// entryTime is the time field's instant: the form's opening time if left alone, else what was typed.
// It must fall within the session and not be in the future.
func (m model) entryTime() (time.Time, error) {
	text := strings.TrimSpace(m.when.Value())
	if text == fmtWhen(m.opened) {
		return m.opened, nil
	}
	t, err := parseWhen(text, m.opened)
	switch {
	case err != nil:
		return time.Time{}, err
	case t.Before(m.session.StartedAt):
		return time.Time{}, errors.New("that is before the session started")
	case t.After(m.now().Add(time.Minute)):
		return time.Time{}, errors.New("that time is in the future")
	}
	return t, nil
}

func (m model) saveEntry() (tea.Model, tea.Cmd) {
	at, err := m.entryTime()
	var e Entry
	if err == nil {
		e, err = buildEntry(m.entryID, m.session.ID, at, formValues{
			Action: m.action, Carrier: m.carrier, Vendor: m.vendor.Value(), Odometer: m.odo.Value(),
			Pay: m.pay.Value(), Expense: m.expense.Value(), Note: m.note.Value(),
		})
	}
	if err == nil {
		err = m.store.PutEntry(e)
	}
	if err != nil {
		m.fail(err)
		return m, nil
	}
	m.mode = modeView
	m.reload()
	if e.Action == ActionHome {
		m.openPrompt(modeEnd)
		m.say("Home logged. Enter to end the session, esc to keep it open.")
	}
	return m, nil
}

func (m model) updateDelete(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.mode = modeView
	if msg.String() == "y" {
		if err := m.store.DeleteEntry(m.entries[m.cursor].ID); err != nil {
			m.fail(err)
			return m, nil
		}
		m.reload()
		m.say("Entry deleted.")
	}
	return m, nil
}

// --- view ---

func (m model) View() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("triplog") + "\n\n")
	switch {
	case m.mode == modeStart:
		b.WriteString("Start a session.\nStarting odometer: " + m.odo.View() + "\n")
	case m.session == nil:
		b.WriteString("No session open.\n")
	default:
		b.WriteString(m.sessionView())
	}
	if m.status != "" {
		st := dimStyle
		if m.statusIn {
			st = errStyle
		}
		b.WriteString("\n" + st.Render(m.status) + "\n")
	}
	b.WriteString("\n" + dimStyle.Render(m.help()) + "\n")
	return b.String()
}

func (m model) help() string {
	switch m.mode {
	case modeStart, modeEnd:
		return "enter confirm · esc cancel (blank odometer is fine)"
	case modeEntry:
		return "tab/↑↓ field · ←/→ change choice · enter save · esc cancel"
	case modeDelete:
		return "y delete · any other key keeps it"
	}
	if m.session == nil {
		return "s start session · q quit"
	}
	return "n next · p pickup · d deliver · b break · g gas · h home · e end · x delete · ↑↓ select · q quit"
}

func (m model) sessionView() string {
	now := m.now()
	s := summarize(*m.session, m.entries, now)
	var b strings.Builder
	local := m.session.StartedAt.In(time.Local)
	fmt.Fprintf(&b, "Session since %s (%s)\n", local.Format("Mon 3:04 PM"), fmtDuration(s.DurationSec))
	if m.extra > 0 {
		b.WriteString(errStyle.Render(fmt.Sprintf("%d more open session(s) on this device; end this one to see the next.", m.extra)) + "\n")
	}
	fmt.Fprintf(&b, "\n  Gross %-10s Expenses %-10s Net %s\n", fmtMoney(s.GrossCents), fmtMoney(s.ExpenseCents), fmtMoney(s.NetCents))
	fmt.Fprintf(&b, "  Gross/h %-9s Net/h %-12s Miles %s\n", fmtRate(s.GrossPerHour, "h"), fmtRate(s.NetPerHour, "h"), fmtMiles(s.Miles))
	fmt.Fprintf(&b, "  Gross/mi %-8s Net/mi %-11s Break %s, active %s\n\n",
		fmtRate(s.GrossPerMile, "mi"), fmtRate(s.NetPerMile, "mi"), fmtDuration(s.BreakSec), fmtDuration(s.ActiveSec))

	switch m.mode {
	case modeEntry:
		b.WriteString(m.entryForm())
	case modeEnd:
		b.WriteString("End the session.\nEnding odometer: " + m.odo.View() + "\n")
	default:
		b.WriteString(m.entryList())
		if m.mode == modeDelete {
			b.WriteString("\n" + errStyle.Render("Delete the selected entry?"))
		}
	}
	return b.String()
}

func (m model) entryList() string {
	if len(m.entries) == 0 {
		return dimStyle.Render("No entries yet.") + "\n"
	}
	rows := len(m.entries)
	if m.height > 0 {
		rows = max(m.height-16, 3) // header, totals, status and help take the rest
	}
	start := max(min(m.cursor-rows+1, len(m.entries)-rows), 0)
	var b strings.Builder
	for i := start; i < len(m.entries) && i < start+rows; i++ {
		e := m.entries[i]
		mark := "  "
		if i == m.cursor {
			mark = activeStyle.Render("> ")
		}
		b.WriteString(mark + entryLine(e) + "\n")
	}
	return b.String()
}

func entryLine(e Entry) string {
	carrier, vendor, odo, money, note := "", "", "", "", ""
	if e.Carrier != nil {
		carrier = *e.Carrier
	}
	if e.Vendor != nil {
		vendor = *e.Vendor
	}
	if e.Odometer != nil {
		odo = fmtOdometer(e.Odometer)
	}
	switch {
	case e.PayCents > 0:
		money = "+" + fmtMoney(int64(e.PayCents))
	case e.ExpenseCents > 0:
		money = "-" + fmtMoney(int64(e.ExpenseCents))
	}
	if e.Note != nil {
		note = *e.Note
	}
	if r := []rune(vendor); len(r) > 16 {
		vendor = string(r[:15]) + "…"
	}
	return fmt.Sprintf("%-8s %-8s %-9s %-16s %9s %9s  %s",
		e.OccurredAt.In(time.Local).Format("3:04 PM"), e.Action, carrier, vendor, odo, money, note)
}

func (m model) entryForm() string {
	var b strings.Builder
	b.WriteString("New entry\n")
	row := func(f field, label, value string) {
		mark, l := "  ", label
		if f == m.focus {
			mark, l = activeStyle.Render("> "), activeStyle.Render(label)
		}
		fmt.Fprintf(&b, "%s%-10s %s\n", mark, l, value)
	}
	choice := func(options []string, value string, blank bool) string {
		all := options
		if blank {
			all = append([]string{"none"}, options...)
		}
		if value == "" {
			value = "none"
		}
		parts := make([]string, len(all))
		for i, o := range all {
			if o == value {
				parts[i] = activeStyle.Render("[" + o + "]")
			} else {
				parts[i] = dimStyle.Render(o)
			}
		}
		return strings.Join(parts, " ")
	}
	row(fTime, "Time", m.when.View())
	row(fAction, "Action", choice(actions, m.action, false))
	row(fCarrier, "Carrier", choice(carriers, m.carrier, true))
	row(fVendor, "Vendor", m.vendor.View())
	row(fOdometer, "Odometer", m.odo.View())
	if m.action == ActionPickup || m.action == ActionDeliver {
		row(fPay, "Pay $", m.pay.View())
	}
	if m.action == ActionGas {
		row(fExpense, "Expense $", m.expense.View())
	}
	row(fNote, "Note", m.note.View())
	return b.String()
}
