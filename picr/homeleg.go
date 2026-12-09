// The drive home from a route's destination: looked up in the background like the travel to the origin
// (same geo cache and rate limits), saved with the route as homeMiles/homeDuration/homeFrom, and shown in
// the Notes column, the breakdown and the form. It is information only: net pay does not count it.

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// HomeMark leads the drive home wherever it is shown.
const HomeMark = "🏠"

// homeLegMsg is one finished lookup of the drive from a destination to home.
type homeLegMsg struct {
	dest, home string
	leg        Leg
	err        error
}

// homeRetryMsg wakes the model when a rate-limited home lookup may be sent again.
type homeRetryMsg struct{}

// HomeLeg is the saved drive home as text ("~12.3mi 25m"), or "" when there is none.
func (r Route) HomeLeg() string {
	var t []string
	if r.HomeMiles > 0 {
		t = append(t, fmt.Sprintf("~%.1fmi", r.HomeMiles))
	}
	if r.HomeDuration > 0 {
		t = append(t, FormatDuration(r.HomeDuration))
	}
	return strings.Join(t, " ")
}

// wantsHomeLeg is true for a route with a destination whose drive home is not known for that destination.
func wantsHomeLeg(r Route) bool {
	if r.HomeFrom == "" && (r.HomeMiles > 0 || r.HomeDuration > 0) {
		return false // typed in: left alone, like typed travel to the origin
	}
	return r.Destination != "" && r.HomeFrom != r.Destination
}

// estimateHomeLegs starts a lookup for each destination that needs one. It runs after every key, so it is
// cheap and never repeats a lookup in flight or already tried.
func (m *model) estimateHomeLegs() tea.Cmd {
	home := m.settings.Home()
	if m.travel == nil || m.hereBusy > 0 { // the drives from Here come first; these wait until they are in
		return nil
	}
	if home.Empty() {
		m.sayNoHome()
		return nil
	}
	var cmds []tea.Cmd
	for _, r := range m.routes {
		if !wantsHomeLeg(r) || m.askedHome[r.Destination] {
			continue
		}
		if m.askedHome == nil {
			m.askedHome = map[string]bool{}
		}
		m.askedHome[r.Destination] = true
		dest, travel := r.Destination, m.travel
		cmds = append(cmds, func() tea.Msg {
			leg, err := travel.Drive(context.Background(), Place{City: dest}, home)
			return homeLegMsg{dest: dest, home: home.String(), leg: leg, err: err}
		})
	}
	return tea.Batch(cmds...)
}

// applyHomeLeg files a finished lookup into the routes with that destination.
func (m *model) applyHomeLeg(msg homeLegMsg) tea.Cmd {
	if msg.err != nil {
		var rl *RateLimitedError
		if errors.As(msg.err, &rl) {
			delete(m.askedHome, msg.dest) // ask again when the wait is over
			return tea.Tick(time.Until(rl.Until)+time.Second, func(time.Time) tea.Msg { return homeRetryMsg{} })
		}
		m.say(fmt.Sprintf("Drive home from %s: %s", msg.dest, travelErr(msg.err)))
		return nil
	}
	if m.settings.Home().String() != msg.home {
		return nil // home changed while it was out
	}
	wasDirty := m.dirty()
	for i, r := range m.routes {
		if r.Destination == msg.dest && wantsHomeLeg(r) {
			m.routes[i].HomeMiles, m.routes[i].HomeDuration, m.routes[i].HomeFrom = msg.leg.Miles, msg.leg.Time, msg.dest
		}
	}
	if m.viewAll || !wasDirty {
		m.savedKey = routesKey(m.routes) // a lookup is not something you did: quitting shouldn't ask about it (it is looked up again, from the cache, when needed)
	}
	m.say(fmt.Sprintf("Drive home from %s %s: %.1f mi", HomeMark, msg.dest, msg.leg.Miles))
	return nil
}

// sayNoHome tells you, once, why nothing is looked up: without a home there is nowhere to measure from or to.
func (m *model) sayNoHome() {
	if m.saidNoHome {
		return
	}
	for _, r := range m.routes {
		if wantsHomeLeg(r) || (r.Origin != "" && r.TravelMiles == 0 && r.TravelDuration == 0) {
			m.saidNoHome = true
			m.status = info("Travel and the drive home are not looked up: set your home on the costs screen (g)")
			return
		}
	}
}
