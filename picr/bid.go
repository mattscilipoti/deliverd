// The bid flags: a bid offered on a route, and then that bid accepted or denied, each the time it was marked
// (a non-zero time is a set flag). In the table b, B and z ask for the time; in the form the flags are small
// fields holding their time, which can be edited.
//
// The rules: a bid is marked after the route was posted; an acceptance or a denial is at or after the offer;
// a bid is accepted or denied, never both; a closed route takes no bid.

package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"

	tea "github.com/charmbracelet/bubbletea"
)

// atClock is " at 15:45" for a bid time with a clock to show, else "".
func atClock(t time.Time) string {
	if c := BidClock(t); c != "" {
		return " at " + c
	}
	return ""
}

// bidBase is the moment a bid time typed without a date is placed on: the day the route was posted, else today.
func bidBase(posted, now time.Time) time.Time {
	if posted.IsZero() {
		return now
	}
	return posted
}

// bidTime reads a flag field of the form: blank is not set, else the time it was set, a clock time being
// on the day of base.
func bidTime(field string, base time.Time) (time.Time, error) {
	field = strings.TrimSpace(field)
	if field == "" {
		return time.Time{}, nil
	}
	return ParseWhen(field, base)
}

// flagText is a bid time as a flag field holds it: the clock alone on the day the route was posted, with the
// date when it is another day; blank for no time.
func flagText(t, posted time.Time) string {
	if t.IsZero() {
		return ""
	}
	return FormatWhen(t.Local(), posted)
}

// known is whether a bid time has a moment to compare: not unset, and not one marked before times were kept.
func known(t time.Time) bool { return !t.IsZero() && t.Year() > 1970 }

// bidProblem says what is wrong with a route's bid times: an offer before the route was posted, or an
// acceptance before the offer. nil when they are fine.
func bidProblem(r Route) error {
	if r.Offered() && known(r.BidOfferedAt) && !r.PostedAt.IsZero() && r.BidOfferedAt.Before(r.PostedAt.Truncate(time.Minute)) {
		return fmt.Errorf("the offer at %s is before the route was posted (%s)", FormatWhen(r.BidOfferedAt, r.PostedAt), FormatWhen(r.PostedAt, r.BidOfferedAt))
	}
	if r.Accepted() && r.Offered() && known(r.BidAcceptedAt) && known(r.BidOfferedAt) && r.BidAcceptedAt.Before(r.BidOfferedAt.Truncate(time.Minute)) {
		return fmt.Errorf("the acceptance at %s is before the offer (%s)", FormatWhen(r.BidAcceptedAt, r.PostedAt), FormatWhen(r.BidOfferedAt, r.PostedAt))
	}
	if r.Denied() && r.Offered() && known(r.BidDeniedAt) && known(r.BidOfferedAt) && r.BidDeniedAt.Before(r.BidOfferedAt.Truncate(time.Minute)) {
		return fmt.Errorf("the denial at %s is before the offer (%s)", FormatWhen(r.BidDeniedAt, r.PostedAt), FormatWhen(r.BidOfferedAt, r.PostedAt))
	}
	if r.Accepted() && r.Denied() {
		return errors.New("a bid is accepted or denied, not both: clear one")
	}
	return nil
}

// bidKind is which bid flag a key or a prompt is about.
type bidKind int

const (
	bidOffer  bidKind = iota // b: the bid was offered
	bidAccept                // B: and accepted
	bidDeny                  // z: or denied
)

// isSet says whether the route has that flag.
func (k bidKind) isSet(r Route) bool {
	return map[bidKind]bool{bidOffer: r.Offered(), bidAccept: r.Accepted(), bidDeny: r.Denied()}[k]
}

// at is the time that flag was marked.
func (k bidKind) at(r Route) time.Time {
	return map[bidKind]time.Time{bidOffer: r.BidOfferedAt, bidAccept: r.BidAcceptedAt, bidDeny: r.BidDeniedAt}[k]
}

// word is the flag as the prompts say it: "Offered", "Accepted", "Denied".
func (k bidKind) word() string { return [...]string{"Offered", "Accepted", "Denied"}[k] }

var errClosedBid = errors.New("a closed route takes no bid (u reopens it)")

// bidKey is b (offered), B (accepted) or z (denied) on route i in the table. A route with the flag not yet set
// asks for the time; a closed route takes none. (A flag that is set is cleared by pressing its key again, for now.)
func (m model) bidKey(i int, kind bidKind) (tea.Model, tea.Cmd) {
	r := m.routes[i]
	switch {
	case r.Closed():
		m.status = errClosedBid.Error()
		return m, nil
	case kind.isSet(r):
		// A flag that is set is not cleared by a stray key: ask first, and Esc keeps it.
		m.bidRoute, m.bidWhich, m.bidClear = i, kind, true
		m.err = nil
		m.mode = modeBid
		return m, nil
	}
	label := kind.word() + " at: "
	if kind != bidOffer && !r.Offered() {
		label = kind.word() + " (and offered) at: "
	}
	m.bidRoute, m.bidWhich = i, kind
	m.closeInput.Prompt = label
	m.closeInput.SetValue(flagText(m.now(), r.PostedAt))
	m.closeInput.CursorEnd()
	m.err = nil
	m.mode = modeBid
	return m, m.closeInput.Focus()
}

// bidClearQuestion is what the footer asks before a set flag is cleared.
func (m model) bidClearQuestion() string {
	r := m.routes[m.bidRoute]
	switch {
	case m.bidWhich == bidAccept:
		return fmt.Sprintf("Clear the acceptance (%s)? The bid stays marked offered.", flagText(r.BidAcceptedAt, r.PostedAt))
	case m.bidWhich == bidDeny:
		return fmt.Sprintf("Clear the denial (%s)? The bid stays marked offered.", flagText(r.BidDeniedAt, r.PostedAt))
	case r.Accepted():
		return fmt.Sprintf("Clear the offer (%s) and the acceptance (%s)?", flagText(r.BidOfferedAt, r.PostedAt), flagText(r.BidAcceptedAt, r.PostedAt))
	case r.Denied():
		return fmt.Sprintf("Clear the offer (%s) and the denial (%s)?", flagText(r.BidOfferedAt, r.PostedAt), flagText(r.BidDeniedAt, r.PostedAt))
	}
	return fmt.Sprintf("Clear the offer (%s)?", flagText(r.BidOfferedAt, r.PostedAt))
}

func (m model) updateBid(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.bidClear { // Enter or y clears it; Esc or n keeps it; any other key is ignored
		switch key.String() {
		case "enter", "y":
			snap, label := m.snapshotRoutes(), m.actionLabel("cleared bid on", m.bidRoute)
			m.clearBid(m.bidRoute, m.bidWhich)
			m.syncGig(m.bidRoute)
			m.appendGigNote()
			m.saveAction(snap, label)
		case "esc", "n":
			m.status = "Kept: nothing was cleared"
		default:
			return m, nil
		}
		m.bidClear = false
		m.enterCommandMode()
		return m, nil
	}
	switch key.String() {
	case "esc":
		m.err = nil
		m.closeInput.Prompt = "Closed at: "
		m.enterCommandMode()
		return m, nil
	case "enter":
		r := m.routes[m.bidRoute]
		at, err := bidTime(m.closeInput.Value(), bidBase(r.PostedAt, m.now()))
		if err == nil && at.IsZero() {
			at = m.now() // blank takes now
		}
		if err != nil {
			m.err = err
			return m, nil
		}
		next := r
		switch m.bidWhich {
		case bidAccept:
			next.BidAcceptedAt, next.BidDeniedAt = at, time.Time{} // accepted or denied, never both
		case bidDeny:
			next.BidDeniedAt, next.BidAcceptedAt = at, time.Time{}
		default:
			next.BidOfferedAt = at
		}
		if m.bidWhich != bidOffer && !next.Offered() {
			next.BidOfferedAt = at
		}
		if err := bidProblem(next); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		snap := m.snapshotRoutes()
		m.routes[m.bidRoute] = next
		name := routeName(next, m.bidRoute+1, m.routeMode, m.settings.HomeState)
		switch m.bidWhich {
		case bidAccept:
			m.status = fmt.Sprintf("%s %s: bid accepted at %s (B again clears it)", BidAcceptedMark, name, BidClock(at))
		case bidDeny:
			m.status = fmt.Sprintf("%s %s: bid denied at %s (z again clears it)", BidDeniedMark, name, BidClock(at))
		default:
			m.status = fmt.Sprintf("%s %s: bid offered at %s (B when it is accepted, z when it is denied, b again clears it)", BidOfferedMark, name, BidClock(at))
		}
		m.syncGig(m.bidRoute)
		m.appendGigNote()
		m.saveAction(snap, map[bidKind]string{bidOffer: "bid offered on", bidAccept: "bid accepted on", bidDeny: "bid denied on"}[m.bidWhich]+" "+name)
		m.closeInput.Prompt = "Closed at: "
		m.enterCommandMode()
		return m, nil
	}
	var cmd tea.Cmd
	m.closeInput, cmd = m.closeInput.Update(key)
	return m, cmd
}

// clearBid clears a flag on route i: the acceptance or the denial alone, or the offer, which clears the answer
// too since a bid never offered cannot have been answered.
func (m *model) clearBid(i int, kind bidKind) {
	r := &m.routes[i]
	name := routeName(*r, i+1, m.routeMode, m.settings.HomeState)
	switch kind {
	case bidAccept:
		r.BidAcceptedAt = time.Time{}
		m.status = fmt.Sprintf("%s: bid acceptance cleared; the bid is still marked offered", name)
		return
	case bidDeny:
		r.BidDeniedAt = time.Time{}
		m.status = fmt.Sprintf("%s: bid denial cleared; the bid is still marked offered", name)
		return
	}
	r.BidOfferedAt, r.BidAcceptedAt, r.BidDeniedAt = time.Time{}, time.Time{}, time.Time{}
	m.status = fmt.Sprintf("%s: bid cleared", name)
}

// isBidFlag is true for the form's three bid flags: small fields holding the time they were set.
func isBidFlag(field int) bool {
	return field == fBidOffered || field == fBidAccepted || field == fBidDenied
}

// isFlag is true for every flag field of the form: the bid flags and the tight fit's confirmation, which is drawn
// after the Fit value. They hold the time they were set.
func isFlag(field int) bool { return isBidFlag(field) || field == fFitConfirmed }

// flagOn says whether a flag field of the form is set: it holds the time it was set.
func flagOn(in string) bool { return strings.TrimSpace(in) != "" }

// formClosed is whether the form's route is closed: its Closed field has a time.
func (m model) formClosed() bool { return flagOn(m.inputs[fClosed].Value()) }

// postedOfForm is the Posted time as the form has it, or zero when it is blank or does not read.
func (m model) postedOfForm() time.Time {
	t, err := bidTime(m.inputs[fPosted].Value(), m.now())
	if err != nil {
		return time.Time{}
	}
	return t
}

// setFormFlag puts a time (at now) in a flag field of the form that is empty, the Space key: accepting
// also offers, at the same time, and takes the other answer away (a bid is accepted or denied, never both).
func (m *model) setFormFlag(field int) {
	text := flagText(m.now(), m.postedOfForm())
	m.inputs[field].SetValue(text)
	m.inputs[field].CursorEnd()
	m.answerFlag(field, text)
}

// answerFlag is the rule for an acceptance or a denial just set to text: the other answer is cleared, and a
// bid not yet offered is offered at that time. Other fields are left alone.
func (m *model) answerFlag(field int, text string) {
	switch field {
	case fBidAccepted:
		m.inputs[fBidDenied].SetValue("")
	case fBidDenied:
		m.inputs[fBidAccepted].SetValue("")
	default:
		return
	}
	if !flagOn(m.inputs[fBidOffered].Value()) {
		m.inputs[fBidOffered].SetValue(text)
	}
}

// linkFlags applies the rule between the form's flags after one was left: no offer, no answer (leaving the
// offer blank clears the acceptance and the denial); an acceptance or denial with no offer offers at that
// time; and one answer taken replaces the other.
func (m *model) linkFlags(left int) {
	offered := flagOn(m.inputs[fBidOffered].Value())
	switch {
	case left == fBidOffered && !offered:
		m.inputs[fBidAccepted].SetValue("")
		m.inputs[fBidDenied].SetValue("")
	case (left == fBidAccepted || left == fBidDenied) && flagOn(m.inputs[left].Value()):
		m.answerFlag(left, m.inputs[left].Value())
	}
}

// flagClock is the clock of a flag field's time, "15:45", blank when it has none to show.
func flagClock(in string) string {
	t, err := ParseWhen(strings.TrimSpace(in), time.Now())
	if err != nil {
		return ""
	}
	return BidClock(t)
}

// flagsView draws the bid flags to go after the Carrier value. It shows one time at a time. Resting, that is
// the latest: "offer 15:45" for an offered bid, "accept 16:10" or "deny 16:10" for an answered one (the offer
// time is hidden). While a flag has the keys it shows its own time, editable: Tab to the offer flag and the
// offer time is shown, Tab on to the acceptance and that is shown instead, then the denial. The second flag
// is the acceptance (green) or, once denied or when it has the keys, the denial (red); never both. With
// nothing set the flags are dim.
func (m model) flagsView(ins []textinput.Model) string {
	offered, accepted, denied := flagOn(ins[fBidOffered].Value()), flagOn(ins[fBidAccepted].Value()), flagOn(ins[fBidDenied].Value())
	focused := func(field int) bool { return m.mode == modeForm && m.focus == field }
	flag := func(field int, on bool, colour lipgloss.Style) string {
		style := dimStyle
		if on {
			style = colour
		}
		if focused(field) {
			style = style.Reverse(true)
		}
		return style.Render(BidFlag)
	}
	out := flag(fBidOffered, offered, offeredStyle)
	switch {
	case denied || focused(fBidDenied):
		out += flag(fBidDenied, denied, deniedStyle) // the second flag is the denial once denied, or when it has the keys
	case accepted || focused(fBidAccepted) || !offered:
		out += flag(fBidAccepted, accepted, acceptedStyle) // else the acceptance: there once accepted, when it has the keys, or with nothing set
	}
	edit := func(field int, word string, colour lipgloss.Style) string {
		shown := ins[field]
		shown.Prompt = ""
		shown.Placeholder = "Space: now"
		shown.Width = 11
		return " " + colour.Render(word) + " " + shown.View()
	}
	oc, ac, dc := ins[fBidOffered].Value(), ins[fBidAccepted].Value(), ins[fBidDenied].Value()
	switch {
	case focused(fBidOffered):
		out += edit(fBidOffered, "offer", offeredStyle)
	case focused(fBidAccepted):
		out += edit(fBidAccepted, "accept", acceptedStyle)
	case focused(fBidDenied):
		out += edit(fBidDenied, "deny", deniedStyle)
	case denied && flagClock(oc) == "" && flagClock(dc) == "":
		out += " " + deniedStyle.Render("denied")
	case denied:
		out += " " + deniedStyle.Render(strings.TrimSpace("deny "+strings.TrimSpace(dc)))
	case accepted && flagClock(oc) == "" && flagClock(ac) == "": // marked before the times were kept
		out += " " + acceptedStyle.Render("accepted")
	case accepted:
		out += " " + acceptedStyle.Render(strings.TrimSpace("accept "+strings.TrimSpace(ac)))
	case offered:
		out += " " + offeredStyle.Render(strings.TrimSpace("offer "+strings.TrimSpace(oc)))
	}
	return strings.TrimRight(out, " ")
}

// confirmFit is F on route i in the table: a tight, ? or blank fit that was checked and does fit is marked, at now;
// F again clears it. An easy fit, or one that is no, is not confirmed.
func (m model) confirmFit(i int) (tea.Model, tea.Cmd) {
	snap := m.snapshotRoutes()
	r := &m.routes[i]
	name := routeName(*r, i+1, m.routeMode, m.settings.HomeState)
	switch {
	case r.FitConfirmed() && !r.FitStale(m.settings.Vehicle): // a confirmation for another vehicle is confirmed again, not cleared
		r.FitConfirmedAt = time.Time{}
		m.status = name + ": fit confirmation cleared"
	default:
		r.FitConfirmedAt, r.FitVehicle = m.now(), m.settings.Vehicle.FitKey()
		m.status = fmt.Sprintf("%s %s: fit confirmed at %s (F again clears it)", FitConfirmedMark, name, BidClock(r.FitConfirmedAt))
	}
	m.saveAction(snap, "fit confirm on "+name)
	return m, nil
}
