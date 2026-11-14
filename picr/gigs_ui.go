// How the gig exchange file shows in the TUI: the hooks that call it when a bid is accepted or cleared, a
// route is added, edited, deleted, cut or saved, and the sentence the status line gets (what was recorded
// for triplog and where, or that it could not be written; the acceptance itself is never lost).

package main

// syncGig brings the exchange file up to date with route i.
func (m *model) syncGig(i int) {
	if m.gigs == nil || i < 0 || i >= len(m.routes) {
		return
	}
	m.noteGig(m.gigs.Sync(&m.routes[i], m.now()))
}

// syncGigOnSave is syncGig for a save, which says nothing about routes that cannot be recorded (the
// message was given when they were accepted, and would repeat on every save).
func (m *model) syncGigOnSave(i int) {
	if m.gigs == nil || i < 0 || i >= len(m.routes) {
		return
	}
	if res := m.gigs.Sync(&m.routes[i], m.now()); res.Action != GigSkipped {
		m.noteGig(res)
	}
}

// retractGig withdraws a route that is going away.
func (m *model) retractGig(r Route) {
	if m.gigs == nil {
		return
	}
	m.noteGig(m.gigs.Retract(r, m.now()))
}

// noteGig keeps what a result says until appendGigNote puts it on the status line.
func (m *model) noteGig(res GigResult) {
	if s := m.gigs.Say(res); s != "" {
		m.gigNote = s
	}
}

// appendGigNote adds the pending gig sentence to the status line.
func (m *model) appendGigNote() {
	if m.gigNote == "" {
		return
	}
	if m.status == "" {
		m.status = m.gigNote
	} else {
		m.status += "  ·  " + m.gigNote
	}
	m.gigNote = ""
}
