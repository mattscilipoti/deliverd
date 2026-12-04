// Wires the geo lookup into the TUI: picks where you travel from (home or where you are), fills blank travel
// miles and time in the background (starting on the route being typed, before it is added), and shows
// the home lookup on the costs screen and, once the costs are saved, on the status line.

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// travelTimeout bounds one lookup once it has its turn: two geocodes and a route, spaced a
// second apart. Lookups queue behind each other, so the clock must not run while one waits.
var travelTimeout = 30 * time.Second

// retryMsg wakes the model once a service's wait is over, so it asks again.
type retryMsg struct{}

// travelMsg is one finished lookup of the drive from where you are to a route's origin: the city,
// or the vendor's shop in it (vendor and pick say which, and address is where the shop was found).
// wrapped means a pick past the last match: the routes go back to the first.
type travelMsg struct {
	from, to string
	vendor   string
	pick     int
	kind     string // TravelToCity or TravelToVendor
	address  string
	wrapped  bool
	leg      Leg
	err      error
}

// travelFrom is where the next trip starts from: the destination of the route taken last
// (here), or else home. ok is false when neither is known.
func (m model) travelFrom() (pl Place, ok bool) {
	if m.here != "" {
		return Place{City: m.here}, true
	}
	home := m.settings.Home()
	return home, !home.Empty()
}

// travelKey names a lookup so one is never sent twice at once.
func travelKey(from, to string) string { return from + " > " + to }

// vendorKey is the lookup's target for a route: its origin, and its vendor and pick when it has one.
func vendorKey(r Route) string {
	if r.Vendor == "" {
		return r.Origin
	}
	return fmt.Sprintf("%s | %s #%d", r.Origin, r.Vendor, r.VendorPick)
}

// matches is true when a finished lookup is the one this route is waiting for.
func (msg travelMsg) matches(r Route) bool {
	return r.Origin == msg.to && r.Vendor == msg.vendor && (msg.vendor == "" || r.VendorPick == msg.pick)
}

// wantsTravel is true for a route whose travel is blank, or was looked up from
// somewhere other than where you are now; a route with travel typed in is left alone.
func wantsTravel(r Route, from string, vendors bool) bool {
	if r.Origin == "" {
		return false
	}
	if r.TravelFrom != "" {
		// A route measured to its city is measured again to its vendor, now that the vendor can be found.
		return r.TravelFrom != from || (vendors && r.Vendor != "" && r.TravelTo != TravelToVendor)
	}
	return r.TravelMiles == 0 && r.TravelDuration == 0
}

// estimateTravel starts a lookup for each origin that needs one. It is called
// after every key, so it must be cheap and must not repeat a lookup in flight
// or one that already failed.
func (m *model) estimateTravel() tea.Cmd {
	if m.travel == nil || m.hereBusy > 0 { // the drives from Here come first; these wait until they are in
		return nil
	}
	from, ok := m.travelFrom()
	if !ok {
		return nil
	}
	here := from.String()
	_, vendors := m.travel.(VendorTravel)
	var cmds []tea.Cmd
	for _, r := range m.routes {
		key := travelKey(here, vendorKey(r))
		if !wantsTravel(r, here, vendors) || m.asked[key] {
			continue
		}
		m.asked[key] = true
		m.travelBusy++
		m.batch.total++
		to, vendor, pick, travel := r.Origin, r.Vendor, r.VendorPick, m.travel
		cmds = append(cmds, func() tea.Msg { return lookupTravel(travel, from, here, to, vendor, pick) })
	}
	return tea.Batch(cmds...)
}

// lookupTravel measures the drive from from to a route's origin: to the vendor's shop when it has one
// and the map has it, else to the city. It is what estimateTravel sends for a route and warmTravel
// sends for one still being typed.
func lookupTravel(travel Travel, from Place, here, to, vendor string, pick int) travelMsg {
	msg := travelMsg{from: here, to: to, vendor: vendor, pick: pick, kind: TravelToCity}
	if vt, ok := travel.(VendorTravel); ok && vendor != "" {
		leg, addr, err := vt.DriveToVendor(context.Background(), from, vendor, to, pick) // times itself, from its turn
		switch {
		case err == nil:
			msg.leg, msg.address, msg.kind = leg, addr, TravelToVendor
			return msg
		case errors.Is(err, ErrNoVenue) && pick > 0:
			msg.wrapped = true // asked for another location and there is none
			return msg
		case !errors.Is(err, ErrNoVenue):
			msg.err = err
			return msg
		} // no such shop: the city will do
	}
	msg.leg, msg.err = travel.Drive(context.Background(), from, Place{City: to})
	return msg
}

// warmTravel starts the lookup for the route being typed as soon as its origin and vendor are settled,
// so the answer is already in the geo cache by the time the route is added and the real lookup is
// instant. The form opens with both prefilled from the last route, so this can start the moment the form
// does. It waits while either field is being typed in (a half-typed city would spend a turn in the
// rate-limited queue on nothing). Nothing is applied to any route and errors are ignored: the real
// lookup, once the route is added, does its own retrying and reporting.
func (m *model) warmTravel() tea.Cmd {
	if m.travel == nil || m.mode != modeForm || m.focus == fOrigin || m.focus == fVendor {
		return nil
	}
	from, ok := m.travelFrom()
	if !ok {
		return nil
	}
	origin := WithHomeState(strings.TrimSpace(m.inputs[fOrigin].Value()), m.settings.HomeState)
	if origin == "" {
		return nil
	}
	vendor := strings.TrimSpace(m.inputs[fVendor].Value())
	here := from.String()
	key := travelKey(here, vendorKey(Route{Origin: origin, Vendor: vendor}))
	if m.asked[key] || m.warmed[key] {
		return nil
	}
	if m.warmed == nil {
		m.warmed = map[string]bool{}
	}
	m.warmed[key] = true
	travel := m.travel
	return func() tea.Msg {
		lookupTravel(travel, from, here, origin, vendor, 0)
		return nil
	}
}

// travelRetries is how many times a lookup that timed out is tried again before it is given up on.
var travelRetries = 3

// travelRetryAfter is the pause before a timed-out lookup is tried again.
var travelRetryAfter = 20 * time.Second

// travelErr says a lookup's error in words, "timed out" for a deadline.
func travelErr(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timed out"
	}
	return err.Error()
}

// applyTravel files a finished lookup into the routes that wanted it, unless
// where you are has moved on since it was sent. A lookup that timed out or was
// refused is tried again later; the rest are counted in the batch for finishTravel.
func (m *model) applyTravel(msg travelMsg) tea.Cmd {
	m.travelBusy = max(m.travelBusy-1, 0)
	if cur, ok := m.travelFrom(); !ok || cur.String() != msg.from {
		return nil
	}
	key := travelKey(msg.from, vendorKey(Route{Origin: msg.to, Vendor: msg.vendor, VendorPick: msg.pick}))
	if msg.wrapped {
		m.batch.total--
		for i, r := range m.routes {
			if msg.matches(r) {
				m.routes[i].VendorPick, m.routes[i].TravelMiles, m.routes[i].TravelDuration = 0, 0, 0
				m.routes[i].TravelFrom, m.routes[i].TravelTo, m.routes[i].TravelAddress = "", "", ""
			}
		}
		delete(m.asked, travelKey(msg.from, vendorKey(Route{Origin: msg.to, Vendor: msg.vendor})))
		note := fmt.Sprintf("no other %s found near %s: back to the first", msg.vendor, msg.to)
		m.batch.wraps = append(m.batch.wraps, note)
		m.say(note)
		return nil
	}
	if msg.err != nil {
		var rl *RateLimitedError
		switch {
		case errors.As(msg.err, &rl):
			delete(m.asked, key) // ask again when the wait is over
			m.travelWaiting++
			m.batch.total-- // sent again later
			m.say(fmt.Sprintf("Travel to %s: %v", msg.to, msg.err))
			return tea.Tick(time.Until(rl.Until)+time.Second, func(time.Time) tea.Msg { return retryMsg{} })
		case errors.Is(msg.err, context.DeadlineExceeded) && m.travelTries[key] < travelRetries:
			m.travelTries[key]++
			delete(m.asked, key)
			m.travelWaiting++
			m.batch.total--
			m.say(fmt.Sprintf("Travel to %s timed out; trying again (%d of %d)", msg.to, m.travelTries[key], travelRetries))
			return tea.Tick(travelRetryAfter, func(time.Time) tea.Msg { return retryMsg{} })
		}
		m.batch.failed = append(m.batch.failed, fmt.Sprintf("%s (%s)", msg.to, travelErr(msg.err)))
		m.say(fmt.Sprintf("Travel to %s: %s", msg.to, travelErr(msg.err)))
		return nil
	}
	m.batch.found++
	_, vendors := m.travel.(VendorTravel)
	for i, r := range m.routes {
		if msg.matches(r) && wantsTravel(r, msg.from, vendors) {
			m.routes[i].TravelMiles, m.routes[i].TravelDuration, m.routes[i].TravelFrom = msg.leg.Miles, msg.leg.Time, msg.from
			m.routes[i].TravelTo, m.routes[i].TravelAddress = msg.kind, msg.address
			m.batch.filled++
			if m.batch.sets == nil {
				m.batch.sets = map[string]bool{}
			}
			m.batch.sets[r.Set] = true // "" when not viewing all the sets
		}
	}
	if m.viewAll {
		m.savedKey = routesKey(m.routes) // a lookup is not something you did: quitting shouldn't ask about it
	}
	if msg.kind == TravelToVendor {
		where := msg.vendor
		if msg.address != "" {
			where += ", " + msg.address
		}
		m.batch.shops = append(m.batch.shops, where)
		m.say(fmt.Sprintf("Travel to %s %s: %.1f mi from %s (V if it is the wrong one)", VendorMark, where, msg.leg.Miles, msg.from))
		return nil
	}
	m.say(fmt.Sprintf("Travel to %s %s: %.1f mi from %s", CityMark, msg.to, msg.leg.Miles, msg.from))
	return nil
}

// say puts a lookup's result on the status line, with how far along the lookups are.
func (m *model) say(line string) {
	m.status = info(line)
	if c := m.progressCounts(); c != "" {
		m.status += "  (" + c + ")"
	}
}

// setHere says where you are now, and clears the lookups that failed from
// the old place. "" means home.
func (m *model) setHere(place string) {
	m.here = place
	m.asked = map[string]bool{}
}

// homeMsg is a finished lookup of the home typed on the costs screen.
type homeMsg struct {
	key string
	res Resolution
}

// homeInputs are the home city and ZIP as typed on the costs screen, the city with the home state
// added as saving does, so that the lookup made here is the one saving would make.
func (m model) homeInputs() Place {
	city := strings.TrimSpace(m.costInputs[5].Value())
	if code, ok := NormalizeState(strings.TrimSpace(m.costInputs[4].Value())); ok && city != "" {
		city = WithHomeState(city, code)
	}
	return Place{Street: strings.TrimSpace(m.costInputs[7].Value()), City: city, Zip: strings.TrimSpace(m.costInputs[6].Value())}
}

// lookupHome shows what the costs screen's home looks up as. It waits until the
// cursor is out of the city and ZIP fields, so it doesn't search on every key.
func (m *model) lookupHome() tea.Cmd {
	if m.mode != modeCosts || m.costFocus == 5 || m.costFocus == 6 || m.costFocus == 7 {
		return nil
	}
	return m.startHomeLookup(m.homeInputs())
}

// startHomeLookup looks up pl in the background unless that is already done or under way.
func (m *model) startHomeLookup(pl Place) tea.Cmd {
	ex, ok := m.travel.(Explainer)
	key := homeLookupKey(pl)
	if !ok || key == m.homeKey {
		return nil
	}
	m.homeKey, m.homeRes, m.homeBusy = key, Resolution{Used: -1}, !pl.Empty()
	if pl.Empty() {
		return nil
	}
	return func() tea.Msg {
		return homeMsg{key: key, res: ex.Explain(context.Background(), pl)} // Explain times itself, from its turn
	}
}

// reportHome adds the home lookup to the status line, once, after the costs are saved:
// the costs screen is gone by then, so this is the only place the result shows.
func (m *model) reportHome() {
	if !m.homeReport || m.homeBusy || m.homeKey == "" {
		return
	}
	m.homeReport = false
	if s := homeSummary(m.homeRes); s != "" {
		m.status = strings.TrimSuffix(m.status, ".") + "  " + info(s)
	}
}

// homeSummary is one line on the home lookup: the place used, its size and whether the
// network was needed, then what else was tried.
func homeSummary(r Resolution) string {
	if len(r.Candidates) == 0 {
		return ""
	}
	var parts []string
	for i, c := range r.Candidates {
		switch {
		case c.Err != nil:
			parts = append(parts, fmt.Sprintf("%s %s failed: %v", c.Kind, c.Text, c.Err))
		case i == r.Used:
			parts = append(parts, fmt.Sprintf("%s %s used, ~%.0f sq mi, %s", c.Kind, c.Text, c.Point.SqMiles(), c.Point.SourceLabel()))
		default:
			parts = append(parts, fmt.Sprintf("%s %s not used, ~%.0f sq mi, %s", c.Kind, c.Text, c.Point.SqMiles(), c.Point.SourceLabel()))
		}
	}
	return "Home: " + strings.Join(parts, "; ")
}

// homeView lists what the home city and ZIP looked up as, marking the one used.
func (m model) homeView() string {
	pl := m.homeInputs()
	if pl.Empty() || m.travel == nil {
		return ""
	}
	if m.homeBusy {
		return dimStyle.Render("Looking up home…") + "\n"
	}
	var b strings.Builder
	for i, c := range m.homeRes.Candidates {
		line := fmt.Sprintf("  %-4s %-24s ", c.Kind, c.Text)
		if c.Err != nil {
			b.WriteString(badStyle.Render(line+c.Err.Error()) + "\n")
			continue
		}
		line += fmt.Sprintf("%.3f, %.3f  covers ~%.0f sq mi", c.Point.Lat, c.Point.Lon, c.Point.SqMiles())
		if l := c.Point.SourceLabel(); l != "" {
			line += " (" + l + ")"
		}
		if i == m.homeRes.Used {
			b.WriteString(okStyle.Render(line+"  ◀ used") + "\n")
		} else {
			b.WriteString(dimStyle.Render(line) + "\n")
		}
	}
	return b.String()
}

// nextVendorLocation is V: the shop found for the highlighted route's vendor is the wrong one, so the
// travel is cleared and looked up again for the next match. Past the last match it goes back to the first.
func (m model) nextVendorLocation(i int) (tea.Model, tea.Cmd) {
	r := &m.routes[i]
	if _, ok := m.travel.(VendorTravel); !ok {
		m.status = info("Vendor locations are not being looked up")
		return m, nil
	}
	if r.Vendor == "" || r.Origin == "" {
		m.status = info("V needs a vendor and an origin: it looks for another shop of that vendor in the origin's city")
		return m, nil
	}
	r.VendorPick++
	r.TravelMiles, r.TravelDuration, r.TravelFrom, r.TravelTo, r.TravelAddress = 0, 0, "", "", ""
	m.status = info(fmt.Sprintf("Looking for another %s near %s (match %d)…", r.Vendor, r.Origin, r.VendorPick+1))
	return m, nil
}
