// Reviewing and correcting a session: enter on a History row shows that finished session on the session screen, where
// its entries are added, edited and deleted with the same keys as the open one. s edits the session itself (times,
// odometer, carrier, vehicle, pay), for a finished session or the open one. What assumes "now" is off for a finished
// session: a new entry starts at the session's end with no odometer reading, and the car is not read.

package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"triplog/core"
)

// reviewing says whether the session on screen is a finished one opened from History.
func (m model) reviewing() bool { return m.reviewID != "" }

// openPast shows the selected History session on the session screen.
func (m *model) openPast() {
	if len(m.hist.Rows) == 0 {
		return
	}
	m.reviewID = m.hist.Rows[m.histCursor].Session.ID
	m.mode, m.status = modeView, ""
	m.reload()
}

// leavePast goes back to History, on the session that was being reviewed.
func (m *model) leavePast() {
	id := m.reviewID
	m.reviewID = ""
	m.reload()
	m.openHistory()
	for i, r := range m.hist.Rows {
		if r.Session.ID == id {
			m.histCursor = i
		}
	}
	if len(m.hist.Rows) > 0 {
		m.histTop = m.historyWindow(m.historyRoom())
	}
}

// loadPast puts the reviewed session on screen. It is false when the session is gone (deleted on another device).
func (m *model) loadPast() bool {
	ended, err := m.store.EndedSessions()
	if err != nil {
		m.fail(err)
		return true
	}
	for _, s := range ended {
		if s.ID != m.reviewID {
			continue
		}
		m.session = &s
		if m.entries, err = m.store.Entries(s.ID); err != nil {
			m.fail(err)
		} else if m.gigs, err = m.store.SessionGigs(s.ID); err != nil {
			m.fail(err)
		}
		m.cursor = max(len(m.entries)-1, 0)
		return true
	}
	return false
}

// ---- deleting an empty session

// askDeleteSession asks before deleting s, which only a session with no entries may be.
func (m *model) askDeleteSession(s Session) {
	entries, err := m.store.Entries(s.ID)
	if err != nil {
		m.fail(err)
		return
	}
	if n := len(entries); n > 0 {
		m.fail(fmt.Errorf("only an empty session can be deleted: this one has %d (delete the entries first)", n))
		return
	}
	m.doomed, m.doomedFrom, m.mode, m.status = s, m.mode, modeDeleteSession, ""
}

func (m model) updateDeleteSession(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.mode = m.doomedFrom
	if msg.String() != "y" {
		return m, nil
	}
	if err := m.deleteEmptySession(m.doomed.ID); err != nil {
		m.fail(err)
		return m, nil
	}
	m.notice, m.undo = "", nil // undoing a gig's change could bring the session back
	switch {
	case m.doomedFrom == modeHistory:
		at := m.histCursor
		m.openHistory()
		m.histCursor = max(min(at, len(m.hist.Rows)-1), 0)
		if len(m.hist.Rows) > 0 {
			m.histTop = m.historyWindow(m.historyRoom())
		}
	case m.reviewing():
		m.reviewID = ""
		m.reload()
		m.openHistory()
	default:
		m.reload()
	}
	m.say("Session deleted.")
	return m, nil
}

// deleteEmptySession deletes the session, unless an entry has arrived since the question (another program, a sync).
// Gigs linked to it are kept and unlinked.
func (m *model) deleteEmptySession(id string) error {
	entries, err := m.store.Entries(id)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return errors.New("not deleted: the session has entries now")
	}
	gigs, err := m.store.SessionGigs(id)
	if err != nil {
		return err
	}
	for _, g := range gigs {
		if err := m.store.LinkGig(g.ID, nil); err != nil {
			return err
		}
	}
	return m.store.DeleteSession(id)
}

// deletePrompt names the session and what it holds besides entries.
func (m model) deletePrompt() string {
	s := m.doomed
	when := s.StartedAt.In(time.Local).Format("Mon 01-02 15:04")
	if s.EndedAt != nil {
		when += " to " + s.EndedAt.In(time.Local).Format("15:04")
	}
	also := ""
	if s.PayCents > 0 {
		also = ", with its pay of " + fmtMoney(int64(s.PayCents))
	}
	return errStyle.Render(fmt.Sprintf("Delete the empty session %s%s? y deletes, any other key keeps it.", when, also))
}

// ---- the session's own details

type sessionField int

const (
	sfStart sessionField = iota
	sfEnd
	sfStartOdo
	sfEndOdo
	sfCarrier
	sfVehicle
	sfPay
	sessionFields
)

var sessionFieldNames = [sessionFields]string{"Start", "End", "Start odometer", "End odometer", "Carrier", "Vehicle", "Paid $"}

// sessionForm is the session-details form: what each field shows, and what it showed when opened (a field left alone
// keeps its stored value exactly).
type sessionForm struct {
	in      [sessionFields]textinput.Model
	was     [sessionFields]string
	carrier string
	focus   sessionField
}

const sessionTimeLayout = "2006-01-02 15:04"

// has says whether the field applies: a session still open has no end yet (S ends it).
func (m model) has(f sessionField) bool {
	return m.session.EndedAt != nil || (f != sfEnd && f != sfEndOdo)
}

func (m *model) openSessionForm() {
	s := m.session
	f := sessionForm{carrier: deref(s.Carrier)}
	for i := range f.in {
		f.in[i] = textinput.New()
		f.in[i].Prompt = ""
	}
	f.was[sfStart] = s.StartedAt.In(time.Local).Format(sessionTimeLayout)
	if s.EndedAt != nil {
		f.was[sfEnd] = s.EndedAt.In(time.Local).Format(sessionTimeLayout)
	}
	f.was[sfStartOdo], f.was[sfEndOdo] = fmtOdometer(s.StartOdometer), fmtOdometer(s.EndOdometer)
	f.was[sfVehicle] = deref(s.Vehicle)
	if s.PayCents > 0 {
		f.was[sfPay] = fmt.Sprintf("%d.%02d", s.PayCents/100, s.PayCents%100)
	}
	for i := range f.in {
		f.in[i].SetValue(f.was[i])
		f.in[i].CursorEnd()
	}
	f.in[sfStart].Focus()
	m.sform, m.mode, m.status = f, modeSession, ""
}

// editedSession is the session as the form has it, or why it cannot be saved.
func (m model) editedSession() (Session, error) {
	s, f := *m.session, m.sform
	text := func(i sessionField) (string, bool) {
		v := strings.TrimSpace(f.in[i].Value())
		return v, v != f.was[i]
	}
	now := m.now()
	when := func(i sessionField) (time.Time, bool, error) {
		v, changed := text(i)
		if !changed {
			return time.Time{}, false, nil
		}
		t, err := parseWhen(v, now.In(time.Local))
		if err == nil && t.After(now.Add(time.Minute)) {
			err = errors.New("that time is in the future")
		}
		return t, true, err
	}
	start, startChanged, err := when(sfStart)
	if err != nil {
		return s, err
	}
	if startChanged {
		s.StartedAt = start
	}
	endChanged := false
	if s.EndedAt != nil {
		end, changed, err := when(sfEnd)
		if err != nil {
			return s, err
		}
		if endChanged = changed; changed {
			s.EndedAt = &end
		}
		if (startChanged || endChanged) && !s.EndedAt.After(s.StartedAt) {
			return s, errors.New("the session must end after it starts")
		}
	}
	for _, e := range m.entries { // the form's times are whole minutes, so compare as such
		if !e.TimeKnown() {
			continue
		}
		at := e.OccurredAt.Truncate(time.Minute)
		if startChanged && at.Before(s.StartedAt.Truncate(time.Minute)) {
			return s, fmt.Errorf("an entry at %s would be before the start: change that entry first", e.ClockText())
		}
		if endChanged && at.After(*s.EndedAt) {
			return s, fmt.Errorf("an entry at %s would be after the end: change that entry first", e.ClockText())
		}
	}
	for _, o := range []struct {
		f  sessionField
		to **float64
	}{{sfStartOdo, &s.StartOdometer}, {sfEndOdo, &s.EndOdometer}} {
		if v, changed := text(o.f); changed {
			if *o.to, err = parseOdometer(v); err != nil {
				return s, err
			}
		}
	}
	if s.StartOdometer != nil && s.EndOdometer != nil && *s.EndOdometer < *s.StartOdometer {
		return s, errors.New("the end odometer is below the start odometer")
	}
	optional := func(v string) *string {
		if v == "" {
			return nil
		}
		return &v
	}
	if f.carrier != deref(s.Carrier) {
		s.Carrier = optional(f.carrier)
	}
	if v, changed := text(sfVehicle); changed {
		s.Vehicle = optional(v)
	}
	if v, changed := text(sfPay); changed {
		s.PayCents = 0
		if v != "" {
			if s.PayCents, err = parseMoney(v); err != nil {
				return s, err
			}
		}
	}
	return s, nil
}

func (m model) updateSessionForm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.status = ""
	step := func(d int) {
		m.sform.in[m.sform.focus].Blur()
		for {
			m.sform.focus = (m.sform.focus + sessionField(d) + sessionFields) % sessionFields
			if m.has(m.sform.focus) {
				break
			}
		}
		m.sform.in[m.sform.focus].Focus()
	}
	switch key := msg.String(); key {
	case "esc":
		m.mode = modeView
	case "tab", "down":
		step(1)
	case "shift+tab", "up":
		step(-1)
	case "enter":
		s, err := m.editedSession()
		if err == nil {
			err = m.store.PutSession(s)
		}
		if err != nil {
			m.fail(err)
			return m, nil
		}
		m.mode = modeView
		m.reload()
		m.say("Session updated.")
	default:
		if m.sform.focus == sfCarrier {
			switch key {
			case "left":
				m.sform.carrier = cycle(carriers, m.sform.carrier, -1, true)
			case "right", " ":
				m.sform.carrier = cycle(carriers, m.sform.carrier, 1, true)
			}
			return m, nil
		}
		var cmd tea.Cmd
		m.sform.in[m.sform.focus], cmd = m.sform.in[m.sform.focus].Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m model) sessionFormView() string {
	var b strings.Builder
	b.WriteString("Edit the session.\n")
	for i := sessionField(0); i < sessionFields; i++ {
		if !m.has(i) {
			continue
		}
		mark, value := "  ", m.sform.in[i].View()
		if i == m.sform.focus {
			mark = activeStyle.Render("> ")
		}
		if i == sfCarrier {
			value = "‹ " + orDash(m.sform.carrier) + " ›"
		}
		fmt.Fprintf(&b, "%s%-15s %s\n", mark, sessionFieldNames[i], value)
	}
	return b.String()
}

// sessionTitle heads the session screen.
func (m model) sessionTitle(s core.Summary) string {
	carrier := ""
	if m.session.Carrier != nil {
		carrier = " · " + *m.session.Carrier
	}
	start := m.session.StartedAt.In(time.Local)
	if !m.reviewing() {
		return fmt.Sprintf("Session since %s (%s)%s\n", start.Format("Mon 15:04"), fmtDuration(s.DurationSec), carrier)
	}
	to := m.session.EndedAt.In(time.Local).Format("15:04")
	if core.DayKey(start) != core.DayKey(*m.session.EndedAt) {
		to = m.session.EndedAt.In(time.Local).Format("Mon 01-02 15:04")
	}
	return fmt.Sprintf("Session %s to %s (%s)%s  %s\n", start.Format("Mon 01-02 15:04"), to, fmtDuration(s.DurationSec), carrier, noticeStyle.Render("from history"))
}
