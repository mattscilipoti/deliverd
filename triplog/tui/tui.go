// TUI: the Bubble Tea model. One screen shows the open session (totals, rates, entries); overlays
// start a session, log an entry, end the session, or confirm deleting an entry.

package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"triplog/core"
)

type mode int

const (
	modeView          mode = iota // the session (or the start prompt when none is open)
	modeStart                     // odometer prompt before starting
	modeEntry                     // the new-entry form
	modeEnd                       // odometer prompt before ending
	modeDelete                    // y/n before tombstoning the selected entry
	modeHistory                   // the review of finished sessions
	modeExpenses                  // expenses to reimburse
	modeReimburse                 // the time (and amount) prompt for a reimbursement
	modeAnalysis                  // gaps, checks and the time and money split of one session
	modeSync                      // the sync page: state, last sync, repository, what is waiting
	modeAbout                     // where the data is, sync and totals
	modeDeleteSession             // y/n before deleting an empty session
	modeSession                   // the form for a session's own times, odometer, carrier, vehicle and pay
)

// Entry form fields, in tab order.
type field int

const (
	fTime field = iota
	fAction
	fReason
	fCarrier
	fVendor
	fOdometer
	fPay
	fExpenseKind
	fExpense
	fNote
)

var (
	titleStyle  = lipgloss.NewStyle().Bold(true)
	dimStyle    = lipgloss.NewStyle().Faint(true)
	activeStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	cursorStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("6")) // the > of the selected row or field
	noticeStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("3"))
	devStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15")).Background(lipgloss.Color("1"))
)

type tickMsg time.Time

// gigTickMsg is the short beat on which the exchange file is checked for a newly accepted gig.
type gigTickMsg time.Time

func gigTick() tea.Cmd {
	return tea.Tick(3*time.Second, func(t time.Time) tea.Msg { return gigTickMsg(t) })
}

// odoMsg is the result of a background OBD odometer read.
type odoMsg struct {
	miles float64
	err   error
}

func tick() tea.Cmd {
	return tea.Tick(30*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

type model struct {
	writers map[string]string // shift/entry id -> the kind of program ("phone", "tui") that wrote it last; read only when syncing
	sync    *syncUI           // nil unless this database syncs through GitHub (sync_ui.go)
	dev     bool              // running on development data: the title carries a red bar saying so
	store   Store
	now     func() time.Time

	mode     mode
	session  *Session // the open session shown, nil when none
	extra    int      // further open sessions beyond the one shown
	entries  []Entry
	cursor   int
	status   string
	statusIn bool // status is an error

	// OBD odometer reading, read in the background by obd (nil: disabled).
	obd      OdoReader
	obdMiles *float64
	reading  bool
	boost    OdoBoost  // asks the recorder for faster odometer reads while a session is open (nil: off)
	boosted  bool      // the recorder has been asked and the session is still open
	boostAt  time.Time // when it was last asked

	// Entry form.
	editing    *Entry    // the entry being edited, nil for a new one
	whenAt     time.Time // the instant the time field started with
	whenText   string    // what the time field showed then; left unchanged, whenAt is kept exactly
	odoAuto    bool      // the odometer field holds a default that an OBD reading may replace
	odoDefault string
	odoSource  string // where the default came from, shown beside the field
	odoNote    string
	entryID    string
	opened     time.Time // when the form opened: the default time, and the reference for a bare time
	action     string
	carrier    string
	reason     string
	expKind    string // the kind of the expense the form is about: toll, parking or other ("" none, on an entry's form)
	forEntryID string // on a stand-alone expense form: the pickup, delivery or cancel it belongs to
	entryExp   *Entry // on an entry's edit form: its first expense, which the Expense rows show
	entryMore  int    // how many more expenses the entry has than that one
	focus      field
	when       textinput.Model
	vendor     textinput.Model // suggests the store names used before
	odo        textinput.Model // also the odometer prompt for start and end
	pay        textinput.Model
	expense    textinput.Model
	note       textinput.Model

	// Start prompt: the new session's default carrier, and whether the carrier row (0) or the odometer (1) is being edited.
	startCarrier string
	startFocus   int

	// Gigs accepted in picr, read from the exchange file (gigsPath "" means off). gigsStamp is the file's
	// size and time when it was last read, so an unchanged file is not read again.
	gigsPath  string
	gigsStamp string
	gigs      []core.Gig // the live gigs of the session shown
	notice    string     // a banner that stays until dismissed: what a gig just did
	undo      *core.GigResult

	// A finished session opened from History (past_session.go): its id, "" when none, and whether a session is open meanwhile.
	reviewID   string
	openBehind bool
	sform      sessionForm
	doomed     Session // the empty session modeDeleteSession asks about
	doomedFrom mode    // where it was asked: modeView or modeHistory

	// Where things are kept, for the About page (about.go); "" when not known or off.
	dbPath, dataDir, obdxDir string
	about                    aboutData

	// History tab.
	hist       core.History
	histCursor int
	histTop    int // first list row shown

	// Analysis tab.
	ana         core.Analysis
	anaSessions []Session // open sessions, then finished, newest first
	anaIdx      int       // the session shown
	anaCursor   int       // the selected gap
	anaBlank    int       // the selected blank entry (what the scan left empty), in ana.Suggestions

	// Expenses screen.
	exp        core.ExpenseReport
	expCursor  int
	expTop     int
	expAll     bool   // list every expense, not just those to process
	reimb      string // "requested" or "received" while the prompt is open
	reimbEntry Entry
	reimbFocus int    // 0 the time, 1 the amount
	homeState  string // two letters: left off the places shown in History ("Bowie, MD" shows as "Bowie")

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
		when:    input("15:45"),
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

func (m model) Init() tea.Cmd { return tea.Batch(tick(), gigTick(), syncTick(), m.sync.round()) }

// reload reads the newest open session and its entries from the store.
func (m *model) reload() {
	m.refreshWriters()
	open, err := m.store.OpenSessions()
	if err != nil {
		m.fail(err)
		return
	}
	m.session, m.entries, m.extra, m.gigs = nil, nil, 0, nil
	if m.reviewing() {
		m.openBehind = len(open) > 0
		if m.loadPast() {
			return
		}
		m.reviewID = ""
		m.say("The session being reviewed was deleted on another device.")
	}
	if len(open) == 0 {
		return
	}
	m.session = &open[0]
	m.extra = len(open) - 1
	if m.entries, err = m.store.Entries(open[0].ID); err != nil {
		m.fail(err)
		return
	}
	if m.gigs, err = m.store.SessionGigs(open[0].ID); err != nil {
		m.fail(err)
		return
	}
	m.cursor = len(m.entries) - 1
}

// reloadKeepingSelection is reload for changes the user did not make (a background sync): the selection stays on the
// same entry, or at the same place when that entry is gone.
func (m *model) reloadKeepingSelection() {
	at, id := m.cursor, ""
	if at >= 0 && at < len(m.entries) {
		id = m.entries[at].ID
	}
	m.reload()
	if id == "" || len(m.entries) == 0 {
		return
	}
	m.cursor = min(at, len(m.entries)-1)
	for i, e := range m.entries {
		if e.ID == id {
			m.cursor = i
		}
	}
}

func (m *model) fail(err error) { m.status, m.statusIn = err.Error(), true }
func (m *model) say(s string)   { m.status, m.statusIn = s, false }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	if nm, ok := next.(model); ok {
		if c := nm.syncBoost(); c != nil {
			cmd = tea.Batch(cmd, c)
		}
		return nm, cmd
	}
	return next, cmd
}

func (m model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		return m, tick() // the View reads the clock, so redrawing is enough
	case gigTickMsg:
		if m.mode == modeView { // not while a form is open: a new session would change the screen under it
			m.importGigs()
		}
		if m.sync != nil && m.sync.gigsWaiting {
			return m, tea.Batch(gigTick(), m.sync.round())
		}
		return m, gigTick()
	case odoMsg:
		m.gotReading(msg)
		return m, nil
	case syncTickMsg:
		if m.sync != nil && m.mode == modeView && m.sync.stale && !m.sync.busy {
			m.sync.stale = false
			m.reloadKeepingSelection()
		}
		return m, tea.Batch(syncTick(), m.sync.poll())
	case syncRedrawMsg:
		if m.mode == modeSync {
			return m, syncRedraw()
		}
		return m, nil
	case syncDoneMsg:
		if m.sync != nil && m.mode == modeSync {
			m.sync.readSize()
		}
		if m.sync != nil && m.sync.done(msg.st, m.mode) {
			m.reloadKeepingSelection()
		}
		if m.sync != nil && m.sync.gigsWaiting {
			m.sync.gigsWaiting, m.sync.gigsSynced = false, true
			if m.mode == modeView {
				m.importGigs()
			}
		}
		return m, nil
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
		case modeHistory:
			return m.updateHistory(msg)
		case modeExpenses:
			return m.updateExpenses(msg)
		case modeReimburse:
			return m.updateReimburse(msg)
		case modeAnalysis:
			return m.updateAnalysis(msg)
		case modeSync:
			return m.updateSync(msg)
		case modeAbout:
			return m.updateAbout(msg)
		case modeSession:
			return m.updateSessionForm(msg)
		case modeDeleteSession:
			return m.updateDeleteSession(msg)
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
	switch {
	case key == "u" && m.undo != nil:
		m.undoGigs()
		return m, nil
	case key == "esc" && m.notice != "":
		m.notice, m.undo = "", nil // dismissed: the session stays, and so does the gig
		return m, nil
	}
	if m.reviewing() && (key == "esc" || key == "tab") {
		m.leavePast()
		return m, nil
	}
	if key == "tab" {
		m.openHistory()
		return m, nil
	}
	if key == "y" && m.sync != nil { // sync now
		if m.sync.busy {
			m.say("a sync is already running")
			return m, nil
		}
		m.say("syncing...")
		return m, m.sync.round()
	}
	if m.session == nil {
		if key == "s" || key == "enter" {
			cmd := m.openPrompt(modeStart)
			return m, cmd
		}
		return m, nil
	}
	switch key {
	case "up", "k":
		m.cursor = max(m.cursor-1, 0)
	case "down", "j":
		m.cursor = min(m.cursor+1, len(m.entries)-1)
	case "n":
		return m, m.openEntry(nextAction(m.entries))
	case "p":
		return m, m.openEntry(ActionPickup)
	case "d":
		return m, m.openEntry(ActionDelivery)
	case "b":
		return m, m.openEntry(ActionBreak)
	case "g":
		return m, m.openEntry(ActionGas)
	case "h":
		return m, m.openEntry(ActionHome)
	case "c":
		return m, m.openEntry(ActionCancel)
	case "r":
		return m, m.openEntry(ActionReturn)
	case "o":
		return m, m.openEntry(ActionAccepted)
	case "E":
		m.openExpenseFor()
	case "s":
		m.openSessionForm()
	case "S":
		if m.reviewing() { // already ended: S, like s, edits it
			m.openSessionForm()
			return m, nil
		}
		return m, m.openPrompt(modeEnd)
	case "e":
		if len(m.entries) > 0 {
			m.openEdit(m.entries[m.cursor])
		}
	case "x":
		if len(m.entries) > 0 {
			m.mode = modeDelete
		} else {
			m.askDeleteSession(*m.session)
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

func (m *model) openPrompt(md mode) tea.Cmd {
	m.mode = md
	m.setOdoDefault()
	m.odo.Focus()
	if md == modeStart {
		m.startCarrier, m.startFocus = m.lastCarrier(), 0 // the carrier row first: Enter takes the default
		m.odo.Blur()
	}
	return m.startRead()
}

// setOdoDefault fills the odometer field with the OBD reading when there is one at least as high as
// the last record (the odometer only goes up), else with the last record.
func (m *model) setOdoDefault() {
	last := m.lastOdometer()
	v, src := last, "last entry"
	if m.reviewing() { // neither the car's reading now nor a later record belongs to a past entry
		v, src = nil, ""
	} else if m.obdMiles != nil && (last == nil || *m.obdMiles >= *last) {
		v, src = m.obdMiles, "OBD"
	}
	m.odo.SetValue(fmtOdometer(v))
	m.odo.CursorEnd()
	m.odoDefault, m.odoAuto, m.odoSource = m.odo.Value(), true, src
	m.odoNote = src
	if m.reading {
		m.odoNote += ", reading OBD…"
	}
}

// startRead starts a background OBD read unless one is running or OBD is off. Only one at a time:
// the adapter takes a single connection.
func (m *model) startRead() tea.Cmd {
	if m.obd == nil || m.reading || m.reviewing() {
		return nil
	}
	m.reading = true
	if m.odoAuto {
		m.odoNote = m.odoSource + ", reading OBD…"
	}
	read := m.obd
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		v, err := read(ctx)
		return odoMsg{v, err}
	}
}

// gotReading takes a finished OBD read: remember it, and use it as the odometer default if a form
// is open and the field has not been touched.
func (m *model) gotReading(r odoMsg) {
	m.reading = false
	inForm := m.mode == modeEntry || m.mode == modeStart || m.mode == modeEnd
	if r.err != nil {
		if inForm && m.odoAuto {
			m.odoNote = m.odoSource + ", OBD: " + r.err.Error()
		}
		return
	}
	v := r.miles
	m.obdMiles = &v
	if inForm && m.odoAuto && m.odo.Value() == m.odoDefault {
		m.setOdoDefault()
	}
}

func (m model) updatePrompt(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.mode == modeStart && msg.String() == "tab" {
		m.startFocus = 1 - m.startFocus
		if m.startFocus == 1 {
			m.odo.Focus()
		} else {
			m.odo.Blur()
		}
		return m, nil
	}
	if m.mode == modeStart && m.startFocus == 0 { // the carrier row: left and right change it
		switch msg.String() {
		case "left":
			m.startCarrier = cycle(carriers, m.startCarrier, -1, true)
			return m, nil
		case "right", " ":
			m.startCarrier = cycle(carriers, m.startCarrier, 1, true)
			return m, nil
		case "esc", "enter":
		default:
			return m, nil
		}
	}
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
			var carrier *string
			if m.startCarrier != "" {
				carrier = &m.startCarrier
			}
			err = m.store.PutSession(Session{ID: NewID(), StartedAt: m.now(), StartOdometer: odo, Carrier: carrier})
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

// beginForm resets the entry form: a new entry at the current time with a blank vendor, and the
// odometer defaulted.
func (m *model) beginForm() {
	m.mode = modeEntry
	m.editing = nil
	m.entryID = NewID()
	m.opened = m.now().In(time.Local)
	if m.reviewing() { // the default time, and what a bare time is read against, is the session's end
		m.opened = m.session.EndedAt.In(time.Local)
	}
	m.whenAt, m.whenText = m.opened, fmtWhen(m.opened, m.opened)
	m.when.SetValue(m.whenText)
	m.when.CursorEnd()
	m.vendor.SetValue("")
	m.reason = ""
	m.expKind, m.forEntryID, m.entryExp, m.entryMore = "", "", nil, 0
	if names, err := m.store.Vendors(); err == nil {
		m.vendor.SetSuggestions(rankByUse(names))
	}
	m.pay.SetValue("")
	m.expense.SetValue("")
	m.note.SetValue("")
}

func (m *model) openEntry(action string) tea.Cmd {
	m.beginForm()
	m.action = action
	m.carrier = m.sessionCarrier()
	m.setOdoDefault()
	m.setFocus(fAction)
	if action == ActionCancel {
		m.setFocus(fReason) // a reason is optional but encouraged
	}
	return m.startRead()
}

// openEdit opens the form filled from an existing entry. Saving replaces that entry (same id), and
// keeps its position and address, which the form does not show.
func (m *model) openEdit(e Entry) {
	m.beginForm()
	m.editing = &e
	m.entryID = e.ID
	m.whenAt, m.whenText = e.OccurredAt, fmtWhen(e.OccurredAt.In(time.Local), m.opened)
	if !e.TimeKnown() {
		m.whenText = "" // blank on the scan: leave it empty, or type the time
	}
	m.when.SetValue(m.whenText)
	m.when.CursorEnd()
	m.action = e.Action
	m.carrier = deref(e.Carrier)
	m.reason = deref(e.Reason)
	m.vendor.SetValue(deref(e.Vendor))
	m.odo.SetValue(fmtOdometer(e.Odometer))
	m.odo.CursorEnd()
	m.odoAuto = false // an OBD reading must not replace a recorded odometer
	if e.PayCents > 0 {
		m.pay.SetValue(fmt.Sprintf("%d.%02d", e.PayCents/100, e.PayCents%100))
	}
	if e.ExpenseCents > 0 {
		m.expense.SetValue(fmt.Sprintf("%d.%02d", e.ExpenseCents/100, e.ExpenseCents%100))
	}
	switch {
	case e.Action == ActionExpense: // a stand-alone expense: its kind and amount
		m.expKind, m.forEntryID = expenseKind(e), deref(e.EntryID)
	case takesExpenses(e.Action):
		if linked := linkedExpenses(m.entries, e.ID); len(linked) > 0 { // the first one shows in the Expense rows
			m.entryExp, m.entryMore = &linked[0], len(linked)-1
			m.expKind = expenseKind(linked[0])
			m.expense.SetValue(fmt.Sprintf("%d.%02d", linked[0].ExpenseCents/100, linked[0].ExpenseCents%100))
		}
	}
	m.note.SetValue(deref(e.Note))
	if e.Action == ActionExpense {
		m.setFocus(fExpense)
		return
	}
	m.setFocus(fAction)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// visible lists the form fields in tab order; pay shows on a pickup or deliver, expense on gas.
func (m model) visible() []field {
	if m.action == ActionExpense { // a stand-alone expense: no action, carrier, store or odometer
		return []field{fTime, fExpenseKind, fExpense, fNote}
	}
	fs := []field{fTime, fAction}
	if m.action == ActionCancel {
		fs = append(fs, fReason)
	}
	fs = append(fs, fCarrier, fVendor, fOdometer)
	if takesExpenses(m.action) {
		fs = append(fs, fPay, fExpenseKind, fExpense) // an entry's pay, and its first expense (if any)
	}
	if m.action == ActionGas {
		fs = append(fs, fExpense)
	}
	return append(fs, fNote)
}

// takesExpenses says whether the action is one an entry's pay and expenses attach to.
func takesExpenses(action string) bool {
	return action == ActionPickup || action == ActionDelivery || action == ActionCancel
}

// linkedExpenses are the expense entries that belong to the entry with this id, in order.
func linkedExpenses(entries []Entry, entryID string) []Entry {
	var out []Entry
	for _, e := range entries {
		if e.Action == ActionExpense && e.EntryID != nil && *e.EntryID == entryID {
			out = append(out, e)
		}
	}
	// A steady order, so the one the form shows does not change when another is edited: usual kind first, then
	// the smaller amount, then by id.
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ka, kb := kindRank(a), kindRank(b); ka != kb {
			return ka < kb
		}
		if a.ExpenseCents != b.ExpenseCents {
			return a.ExpenseCents < b.ExpenseCents
		}
		return a.ID < b.ID
	})
	return out
}

func kindRank(e Entry) int {
	for i, k := range entryExpenseKinds {
		if k == expenseKind(e) {
			return i
		}
	}
	return len(entryExpenseKinds)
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
	case fReason:
		switch key {
		case "left":
			m.reason = cycle(reasons, m.reason, -1, true)
		case "right", " ":
			m.reason = cycle(reasons, m.reason, 1, true)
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
	case fExpenseKind:
		blank := m.action != ActionExpense // on an entry, "none" is a choice; a stand-alone expense always has a kind
		switch key {
		case "left":
			m.expKind = cycle(entryExpenseKinds, m.expKind, -1, blank)
		case "right", " ":
			m.expKind = cycle(entryExpenseKinds, m.expKind, 1, blank)
		default:
			for _, k := range entryExpenseKinds {
				if key == k[:1] {
					m.expKind = k
				}
			}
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

// entryTime is the time field's instant: what it started with if left alone, else what was typed.
// It must fall within the session and not be in the future.
func (m model) entryTime() (time.Time, error) {
	text := strings.TrimSpace(m.when.Value())
	if m.editing != nil && !m.editing.TimeKnown() && text == "" {
		return time.Time{}, nil // the scan was blank and it stays blank
	}
	if text == m.whenText {
		return m.whenAt, nil
	}
	t, err := parseWhen(text, m.opened)
	switch {
	case err != nil:
		return time.Time{}, err
	case m.reviewing() && (t.Before(m.session.StartedAt) || t.After(*m.session.EndedAt)):
		// one message for both: a bare time past the end reads as the day before
		return time.Time{}, errors.New("that is outside the session (s changes the session's times)")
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
	var exp *Entry   // the expense to save with the entry
	var drop []Entry // expenses to delete with it
	switch {
	case err != nil:
	case m.action == ActionExpense: // a stand-alone expense on an entry
		e, err = buildExpense(m.editing, m.session.ID, m.forEntryID, at, m.expKind, m.expense.Value(), m.note.Value())
	default:
		e, err = buildEntry(m.entryID, m.session.ID, at, formValues{
			Action: m.action, Reason: m.reason, Carrier: m.carrier, Vendor: m.vendor.Value(), Odometer: m.odo.Value(),
			Pay: m.pay.Value(), Expense: m.expense.Value(), Note: m.note.Value(),
		})
		if err == nil && takesExpenses(m.action) {
			// The Expense rows: one expense with the entry (the first, when editing). Blank removes it.
			if exp, err = buildEntryExpense(e, m.entryExp, m.expKind, m.expense.Value()); err == nil && exp == nil && m.entryExp != nil {
				drop = append(drop, *m.entryExp)
			}
		} else if err == nil && m.editing != nil {
			drop = linkedExpenses(m.entries, m.entryID) // it is no longer an entry, so nothing belongs to it
		}
	}
	if err == nil && m.editing != nil && m.action != ActionExpense {
		e.Latitude, e.Longitude, e.Address = m.editing.Latitude, m.editing.Longitude, m.editing.Address
		if m.action == ActionGas && (m.editing.RequestedAt != nil || m.editing.ReimbursedAt != nil) {
			// A gas entry that already went through reimbursement (older data) keeps it: the form must not undo it.
			e.NotReimbursable, e.RequestedAt, e.ReimbursedAt, e.ReimbursedCents = false, m.editing.RequestedAt, m.editing.ReimbursedAt, m.editing.ReimbursedCents
		}
	}
	if err == nil && m.editing != nil && m.action != ActionExpense {
		// What the form does not show stays: where the entry came from, its place in the scanned log, and what
		// the scan left blank (kept as the record that it was not written).
		e.Source, e.SourceRef, e.ReadConfidence, e.Seq, e.Blank = m.editing.Source, m.editing.SourceRef, m.editing.ReadConfidence, m.editing.Seq, m.editing.Blank
	}
	if err == nil {
		err = m.store.PutEntry(e)
		if err == nil && m.editing != nil && m.action != ActionExpense {
			err = core.RecordFilled(m.store, m.entries, *m.editing, e) // a blank filled by hand: log it next to the suggestion
		}
	}
	if err == nil && exp != nil {
		err = m.store.PutEntry(*exp)
	}
	for i := 0; err == nil && i < len(drop); i++ {
		err = m.store.DeleteEntry(drop[i].ID)
	}
	if err != nil {
		m.fail(err)
		return m, nil
	}
	editing := m.editing != nil
	m.mode = modeView
	m.editing = nil
	if !editing {
		m.notice, m.undo = "", nil // the session has begun: no longer a gig's to undo
	}
	m.reload()
	for i, x := range m.entries {
		if x.ID == e.ID {
			m.cursor = i
		}
	}
	switch {
	case editing:
		m.say("Entry updated.")
	case e.Action == ActionHome && !m.reviewing():
		cmd := m.openPrompt(modeEnd)
		m.say("Home logged. Enter to end the session, esc to keep it open.")
		return m, cmd
	}
	return m, nil
}

func (m model) updateDelete(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.mode = modeView
	if msg.String() == "y" {
		doomed := m.entries[m.cursor]
		ids := []string{doomed.ID}
		for _, x := range linkedExpenses(m.entries, doomed.ID) { // its expenses go with it
			ids = append(ids, x.ID)
		}
		for _, id := range ids {
			if err := m.store.DeleteEntry(id); err != nil {
				m.fail(err)
				return m, nil
			}
		}
		m.reload()
		m.say("Entry deleted.")
	}
	return m, nil
}

// --- view ---

// devBar is the red bar after the title that says the program is on development data ("" on real data).
func devBar(dev bool) string {
	if !dev {
		return ""
	}
	return "  " + devStyle.Render(" DEV DATA")
}

func (m model) View() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("triplog") + devBar(m.dev) + m.sync.bar() + "\n\n")
	switch {
	case m.mode == modeHistory || m.mode == modeDeleteSession && m.doomedFrom == modeHistory:
		b.WriteString(m.historyView())
		if m.mode == modeDeleteSession {
			b.WriteString("\n" + m.deletePrompt() + "\n")
		}
	case m.mode == modeExpenses || m.mode == modeReimburse:
		b.WriteString(m.expensesView())
	case m.mode == modeAnalysis:
		b.WriteString(m.analysisView())
	case m.mode == modeSync:
		b.WriteString(m.syncView())
	case m.mode == modeAbout:
		b.WriteString(m.aboutView())
	case m.mode == modeStart:
		b.WriteString("Start a session.\n" + m.startView())
	case m.session == nil:
		b.WriteString("No session open.\n")
	default:
		b.WriteString(m.sessionView())
	}
	if m.notice != "" {
		b.WriteString("\n" + noticeStyle.Render(m.notice) + "\n")
	}
	if m.status == "" && m.sync != nil && m.mode == modeView && m.sync.last.Code != "ok" && m.sync.last.Code != "syncing" {
		b.WriteString("\n" + dimStyle.Render(m.sync.syncLine()) + "\n") // why the bar is not "ok"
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
	case modeStart:
		return "←/→ carrier · tab carrier/odometer · enter start · esc cancel (blank odometer is fine)"
	case modeEnd:
		return "enter confirm · esc cancel (blank odometer is fine)"
	case modeEntry:
		return "tab/↑↓ field · ←/→ change choice · enter save · esc cancel"
	case modeDeleteSession:
		return "y delete · any other key keeps it"
	case modeSession:
		return "tab/↑↓ field · ←/→ carrier · enter save · esc cancel"
	case modeHistory:
		return "↑↓ select · enter open the session · x delete an empty one · pgup/pgdn/home/end jump · tab expenses · esc back to the session · q quit"
	case modeExpenses:
		return "↑↓ select · r requested · R received · n not reimbursable (again to undo) · u clear · a all/reimbursable · tab analysis · esc back · q quit"
	case modeAnalysis:
		return "←/→ session · ↑↓ gap · enter take the guess · 1-6 worked/waiting/relocating/delay/off/unknown · u undecided · tab sync · esc back · q quit"
	case modeReimburse:
		return "enter save · tab time/amount · esc cancel"
	case modeAbout:
		return "tab/esc back to the session · q quit"
	case modeSync:
		if m.sync == nil {
			return "tab about · esc back to the session · q quit"
		}
		return "y sync now · tab about · esc back to the session · q quit"
	case modeDelete:
		return "y delete · any other key keeps it"
	}
	undo := ""
	if m.undo != nil {
		undo = "u undo the gig's session · esc dismiss · "
	}
	if m.sync != nil {
		undo += "y sync now · "
	}
	if m.reviewing() {
		return undo + "n next · p pickup · d deliver · b break · g gas · h home · c cancel · r return · o accepted · E expense · e edit · x delete · s edit session · ↑↓ select · esc back to history · q quit"
	}
	if m.session == nil {
		return undo + "s start session · tab history, expenses, analysis, sync, about · q quit"
	}
	return undo + "n next · p pickup · d deliver · b break · g gas · h home · c cancel · r return · o accepted · E expense · e edit · s edit session · S end session · x delete · ↑↓ select · tab history, expenses, analysis, sync, about · q quit"
}

func (m model) sessionView() string {
	now := m.now()
	s := summarize(*m.session, m.entries, now)
	var b strings.Builder
	b.WriteString(m.sessionTitle(s))
	b.WriteString(m.gigsView())
	if m.extra > 0 {
		b.WriteString(errStyle.Render(fmt.Sprintf("%d more open session(s) on this device; end this one to see the next.", m.extra)) + "\n")
	}
	b.WriteString("\n  " + labeled("Gross", fmtMoney(s.GrossCents), 10) + " " + labeled("Expenses", fmtMoney(s.ExpenseCents), 10) + " " + labeled("Net", fmtMoney(s.NetCents), 0) + reimbursedNote(s) + "\n")
	b.WriteString("  " + labeled("Gross/h", fmtRate(s.GrossPerHour, "h"), 9) + " " + labeled("Net/h", fmtRate(s.NetPerHour, "h"), 12) + " " + labeled("Miles", fmtMiles(s.Miles), 0) + "\n")
	b.WriteString("  " + labeled("Gross/mi", fmtRate(s.GrossPerMile, "mi"), 8) + " " + labeled("Net/mi", fmtRate(s.NetPerMile, "mi"), 11) + " " +
		labeled("Break", fmtDuration(s.BreakSec)+",", 0) + " " + labeled("active", fmtDuration(s.ActiveSec), 0) + "\n")
	if s.GapSec > 0 || s.GapMiles > 0 { // marked off (not worked): out of the hours and miles above
		fmt.Fprintf(&b, "  %s\n", dimStyle.Render(fmt.Sprintf("Left out as gaps: %s, %s", fmtDuration(s.GapSec), fmtMiles(s.GapMiles))))
	}
	if s.WaitingSec+s.RelocatingSec+s.DelaySec > 0 { // worked time between jobs, counted in the rates
		fmt.Fprintf(&b, "  %s\n", dimStyle.Render(fmt.Sprintf("Waiting %s · relocating %s · delay %s",
			fmtDuration(s.WaitingSec), fmtDuration(s.RelocatingSec), fmtDuration(s.DelaySec))))
	}
	b.WriteString("\n")

	switch m.mode {
	case modeEntry:
		b.WriteString(m.entryForm())
	case modeSession:
		b.WriteString(m.sessionFormView())
	case modeDeleteSession:
		b.WriteString(m.deletePrompt() + "\n")
	case modeEnd:
		b.WriteString("End the session.\nEnding odometer: " + m.odoView() + "\n")
	default:
		b.WriteString(m.entryList())
		if m.mode == modeDelete {
			prompt := "Delete the selected entry?"
			if n := len(linkedExpenses(m.entries, m.entries[m.cursor].ID)); n > 0 {
				prompt = fmt.Sprintf("Delete the selected entry and its %d expense(s)?", n)
			}
			b.WriteString("\n" + errStyle.Render(prompt))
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
			mark = cursorStyle.Render("> ")
		}
		b.WriteString(mark + entryLine(e) + m.writerIcon(e.ID) + "\n")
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
	if e.Reason != nil {
		note = strings.TrimSpace("(" + *e.Reason + ") " + note)
	}
	if e.Action == ActionExpense { // an entry's expense hangs under it: its kind stands where the store would
		vendor, carrier = "↳ "+expenseKind(e), ""
	}
	if e.ExpenseCents > 0 && e.Action != ActionGas { // where the expense stands, ahead of any note (gas is never reimbursed)
		switch e.ReimbursementStatus() {
		case core.Received:
			note = strings.TrimSpace("(reimbursed) " + note)
		case core.NotReimbursable:
			note = strings.TrimSpace("(not reimbursable) " + note)
		}
	}
	if r := []rune(vendor); len(r) > 16 {
		vendor = string(r[:15]) + "…"
	}
	return fmt.Sprintf("%-8s %-8s %-9s %-16s %9s %9s  %s",
		e.ClockText(), e.ActionText(), carrier, vendor, odo, money, note)
}

// odoView is the odometer input, with where its default came from while that default is untouched.
func (m model) odoView() string {
	v := m.odo.View()
	if m.odoAuto && m.odo.Value() == m.odoDefault && m.odoNote != "" {
		v += dimStyle.Render("  (" + m.odoNote + ")")
	}
	return v
}

// choiceRow draws a choice: every option, the current one in brackets ("none" stands for blank).
func choiceRow(options []string, value string, blank bool) string {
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

// startView is the start prompt: the session's carrier and the starting odometer.
func (m model) startView() string {
	mark := func(on bool) string {
		if on {
			return cursorStyle.Render("> ")
		}
		return "  "
	}
	return mark(m.startFocus == 0) + "Carrier   " + choiceRow(carriers, m.startCarrier, true) + "\n" +
		mark(m.startFocus == 1) + "Odometer  " + m.odoView() + "\n"
}

// sessionCarrier is the session's default carrier for a new entry: its own, else the last one used.
func (m model) sessionCarrier() string {
	if m.session != nil && m.session.Carrier != nil {
		return *m.session.Carrier
	}
	return m.lastCarrier()
}

// gigsView lists the gigs accepted for this session. Their pay and miles are what the gig quoted: shown
// for comparison, not added into the totals below.
func (m model) gigsView() string {
	if len(m.gigs) == 0 {
		return ""
	}
	var b strings.Builder
	for _, g := range m.gigs {
		route := g.Origin
		if g.Destination != "" {
			route += " → " + g.Destination
		}
		fmt.Fprintf(&b, "  %s\n", dimStyle.Render(fmt.Sprintf("Gig %s %s: %s, quoted %s, %.1f mi  %s",
			g.AcceptedAt.In(time.Local).Format("15:04"), g.Carrier, g.Vendor, fmtMoney(int64(g.PayCents)), g.Miles, route)))
	}
	return b.String()
}

func (m model) entryForm() string {
	var b strings.Builder
	switch {
	case m.action == ActionExpense && m.editing != nil:
		b.WriteString("Edit expense for " + m.entryName(m.forEntryID) + "\n")
	case m.action == ActionExpense:
		b.WriteString("New expense for " + m.entryName(m.forEntryID) + "\n")
	case m.editing != nil:
		b.WriteString("Edit entry\n")
	default:
		b.WriteString("New entry\n")
	}
	row := func(f field, label, value string) {
		mark, l := "  ", label
		if f == m.focus {
			mark, l = cursorStyle.Render("> "), activeStyle.Render(label)
		}
		fmt.Fprintf(&b, "%s%-10s %s\n", mark, l, value)
	}
	choice := choiceRow
	row(fTime, "Time", m.when.View())
	if m.action == ActionExpense { // a stand-alone expense: just what it was and how much
		row(fExpenseKind, "Kind", choice(entryExpenseKinds, m.expKind, false))
		row(fExpense, "Expense $", m.expense.View())
		row(fNote, "Note", m.note.View())
		return b.String()
	}
	row(fAction, "Action", choice(actions, m.action, false))
	if m.action == ActionCancel {
		hint := ""
		if m.reason == "other" {
			hint = dimStyle.Render("  say why in Note")
		} else if m.reason == "" {
			hint = dimStyle.Render("  optional, but worth giving")
		}
		row(fReason, "Reason", choice(reasons, m.reason, true)+hint)
	}
	row(fCarrier, "Carrier", choice(carriers, m.carrier, true))
	row(fVendor, "Vendor", m.vendor.View())
	row(fOdometer, "Odometer", m.odoView())
	if takesExpenses(m.action) {
		row(fPay, "Pay $", m.pay.View())
		more := ""
		if m.entryMore > 0 {
			more = dimStyle.Render(fmt.Sprintf("  (+%d more on this entry: select one and press e)", m.entryMore))
		}
		row(fExpenseKind, "Expense", choice(entryExpenseKinds, m.expKind, true)+more)
		row(fExpense, "Expense $", m.expense.View())
	}
	if m.action == ActionGas {
		row(fExpense, "Expense $", m.expense.View())
	}
	row(fNote, "Note", m.note.View())
	return b.String()
}

// labeled is a dim label and its value, the value padded to width w (0: no padding).
func labeled(k, v string, w int) string { return label(k) + " " + fmt.Sprintf("%-*s", w, v) }

// reimbursedNote says how much of the expenses was paid back, so a net that is higher than gross less
// expenses is explained. Empty when nothing was.
func reimbursedNote(s Summary) string {
	if s.ReimbursedCents == 0 {
		return ""
	}
	return "  " + dimStyle.Render("(reimbursed "+fmtMoney(s.ReimbursedCents)+")")
}

// entryName is how an entry is called in the expense form's title: "delivery CVS at 10:35".
func (m model) entryName(id string) string {
	for _, e := range m.entries {
		if e.ID == id {
			name := e.ActionText()
			if e.Vendor != nil {
				name += " " + *e.Vendor
			}
			return name + " at " + e.ClockText()
		}
	}
	return "this entry"
}

// openExpenseFor adds another expense to the selected entry (or to the entry the selected expense belongs to).
// The form opens on the amount with the kind set to toll, so the usual one is a number and enter.
func (m *model) openExpenseFor() {
	if len(m.entries) == 0 {
		return
	}
	entry := m.entries[m.cursor]
	if entry.Action == ActionExpense && entry.EntryID != nil {
		parent := *entry.EntryID
		for _, e := range m.entries {
			if e.ID == parent {
				entry = e
			}
		}
	}
	if !takesExpenses(entry.Action) {
		m.fail(errors.New("an expense belongs to a pickup, delivery or cancel: select one, then E"))
		return
	}
	m.beginForm()
	m.action, m.forEntryID, m.expKind = ActionExpense, entry.ID, "toll"
	m.whenAt, m.whenText = entry.OccurredAt, fmtWhen(entry.OccurredAt.In(time.Local), m.opened)
	m.when.SetValue(m.whenText)
	m.when.CursorEnd()
	m.setFocus(fExpense)
}
