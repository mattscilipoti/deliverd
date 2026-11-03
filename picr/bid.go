// The two bid flags: a bid offered on a route, and that bid accepted. B and G toggle them in the table.

package main

import (
	"fmt"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
)

// toggleBid flips a flag on route i. accepted says which: G (true) marks the bid accepted, which also
// marks it offered, and clears itself on a second press; B (false) marks a bid offered, and clearing it
// clears an acceptance too, since a bid that was never offered cannot have been accepted.
func (m *model) toggleBid(i int, accepted bool) {
	r := &m.routes[i]
	name := routeName(*r, i+1, m.routeMode, m.settings.HomeState)
	switch {
	case accepted && !r.BidAccepted:
		r.BidOffered, r.BidAccepted = true, true
		m.status = fmt.Sprintf("%s %s: bid accepted (G again clears it)", BidAcceptedMark, name)
	case accepted:
		r.BidAccepted = false
		m.status = fmt.Sprintf("%s: bid acceptance cleared; the bid is still marked offered", name)
	case !r.BidOffered:
		r.BidOffered = true
		m.status = fmt.Sprintf("%s %s: bid offered (G when it is accepted, B again clears it)", BidOfferedMark, name)
	default:
		r.BidOffered, r.BidAccepted = false, false
		m.status = fmt.Sprintf("%s: bid cleared", name)
	}
}

// isFlag is true for the form's two bid flags, which are toggled with Space rather than typed into.
func isFlag(field int) bool { return field == fBidOffered || field == fBidAccepted }

// flagOn says whether a flag field of the form is set.
func flagOn(in string) bool { return in == "y" }

// toggleFormFlag is Space on a flag in the form, with the same rule as B and G in the table: accepting
// also offers, and clearing the offer clears the acceptance.
func (m *model) toggleFormFlag(field int) {
	set := func(f int, on bool) { m.inputs[f].SetValue(map[bool]string{true: "y"}[on]) }
	offered, accepted := flagOn(m.inputs[fBidOffered].Value()), flagOn(m.inputs[fBidAccepted].Value())
	switch field {
	case fBidOffered:
		offered = !offered
		if !offered {
			accepted = false
		}
	case fBidAccepted:
		accepted = !accepted
		if accepted {
			offered = true
		}
	}
	set(fBidOffered, offered)
	set(fBidAccepted, accepted)
}

// flagsView draws the bid flags to go after the Vendor value. An offered bid is a blue flag and the word
// "offered"; an accepted bid adds a green flag and says "accepted" instead (it was offered, which is
// understood). With nothing set the flags are dim, and the one that has the keys is reversed, shown even if
// it is not set so there is something to toggle.
func (m model) flagsView(ins []textinput.Model) string {
	offered, accepted := flagOn(ins[fBidOffered].Value()), flagOn(ins[fBidAccepted].Value())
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
	if accepted || focused(fBidAccepted) || !offered {
		out += flag(fBidAccepted, accepted, acceptedStyle) // the second flag: there once accepted, when it has the keys, or with nothing set
	}
	switch {
	case accepted:
		out += acceptedStyle.Render(" accepted")
	case offered:
		out += offeredStyle.Render(" offered")
	}
	return out
}
