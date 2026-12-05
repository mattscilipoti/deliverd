// Here: where you are right now, for working out the drive to a route's origin and back from its destination.
// It is separate from home, temporary and kept in memory only: the place you type in the form's Here field, or
// the phone gives (phone.go), lives until you quit or change it, and is never saved. While Here is set, every
// route that could still be a pick (an available Take, or a Take or Fair in the top rows; see hereWanted) is measured
// from it in the background, best first, and the miles scope is "route + from here", so net, verdict and alerts count the drive to the
// pickup. With no Here nothing is measured, the miles are the route's own and there is no travel alert. The legs
// live on the route in memory only (Route.Here, not saved) and go stale when Here changes. h measures a row again.
// The home lookups wait until the measurements from Here are done: where you are matters more than home.

package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

// HereStaleAfter is how long the legs measured from Here are trusted: after it they are flagged stale.
var HereStaleAfter = time.Hour

// HereOldAfter is how old Here itself may be before the basis line warns: you may have moved since you set it.
var HereOldAfter = 15 * time.Minute

// hereAge is how long ago Here was set (0 when it is not set).
func (m model) hereAge() time.Duration {
	if strings.TrimSpace(m.herePlace) == "" || m.hereSetAt.IsZero() {
		return 0
	}
	return m.now().Sub(m.hereSetAt)
}

// ageShort is an age for a tight line: "23m", "2h".
func ageShort(d time.Duration) string {
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh", int(d.Hours()))
}

// HereLegs are the drives measured from the Here a route was calculated with. Not saved with the set.
type HereLegs struct {
	Place        string        // the Here text they were measured from
	At           time.Time     // when
	FromMiles    float64       // Here to the route's origin
	FromDuration time.Duration //
	ToMiles      float64       // the route's destination to Here
	ToDuration   time.Duration //
	FromErr      string        // why a leg could not be measured, "" when it could
	ToErr        string
	Kind         string // what the drive to the origin was measured to: TravelToVendor (the shop) or TravelToCity
	Address      string // the street address of the shop, when Kind is TravelToVendor
}

// AddressMark is the icon for a Here that is a street address, the most exact of the three.
const AddressMark = "📍"

// hereKindMark is the icon for what a place is resolved to: a street address, a ZIP's centre or a city's centre.
func hereKindMark(p Place) string {
	switch {
	case p.Coord, strings.TrimSpace(p.Street) != "":
		return AddressMark
	case strings.TrimSpace(p.Zip) != "":
		return ZipMark
	}
	return CityMark
}

// Calculated reports that a measurement was made for the route.
func (h HereLegs) Calculated() bool { return !h.At.IsZero() }

// HereState is how far the legs on a route can be trusted.
type HereState int

const (
	HereUnset         HereState = iota // no Here has been set: nothing can be calculated
	HereNotCalculated                  // no measurement for this route yet (h)
	HereFailed                         // a measurement was tried and a leg could not be had
	HereStale                          // measured from another Here, or longer ago than HereStaleAfter
	HereFresh
)

// hereState is the state of route r's legs against the Here now.
func (m model) hereState(r Route) HereState {
	switch {
	case strings.TrimSpace(m.herePlace) == "":
		return HereUnset
	case !r.Here.Calculated():
		return HereNotCalculated
	case r.Here.FromErr != "" || r.Here.ToErr != "":
		return HereFailed
	case r.Here.Place != m.herePlace || m.now().Sub(r.Here.At) > HereStaleAfter:
		return HereStale
	}
	return HereFresh
}

// hereNote says, in a few words, what is wrong with the legs, or "" when they are fresh.
func (m model) hereNote(r Route) string {
	switch m.hereState(r) {
	case HereUnset:
		return "no Here set"
	case HereNotCalculated:
		return "not calculated for this route (h)"
	case HereFailed:
		return "could not be measured: " + strings.TrimSpace(r.Here.FromErr+" "+r.Here.ToErr)
	case HereStale:
		if r.Here.Place != m.herePlace {
			return "stale: measured from " + r.Here.Place
		}
		return "stale: measured " + r.Here.At.Format(clockLayout())
	}
	return ""
}

// hereLegText is a leg as the From here and To here fields show it, like From home and To home: "12.3mi, 25m"
// ("" when the route has no measurement).
func hereLegText(r Route, from bool) string {
	if !r.Here.Calculated() {
		return ""
	}
	if from {
		return FormatLeg(r.Here.FromMiles, r.Here.FromDuration)
	}
	return FormatLeg(r.Here.ToMiles, r.Here.ToDuration)
}

// HereHome is the text of a Here that is Home: typed, or set when the phone is essentially at home. Measuring from it
// uses the home's own place, so the drives are the ones From home and To home already looked up (the same cache keys:
// nothing is asked of the map twice), and Here and Home agree to the digit.
const HereHome = "Home"

// HereAtHomeMiles is how close the phone's fix must be to Home to count as being at Home.
var HereAtHomeMiles = 0.25

// herePlaceOf is the place Here's text means: the home for "Home", else hereToPlace's reading.
func (m model) herePlaceOf(text string) Place {
	if strings.EqualFold(strings.TrimSpace(text), HereHome) {
		return m.settings.Home()
	}
	return hereToPlace(text)
}

// milesBetween is the distance over the ground between two points, in miles (haversine).
func milesBetween(lat1, lon1, lat2, lon2 float64) float64 {
	const earthMiles = 3958.8
	rad := func(d float64) float64 { return d * math.Pi / 180 }
	dLat, dLon := rad(lat2-lat1), rad(lon2-lon1)
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(rad(lat1))*math.Cos(rad(lat2))*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthMiles * math.Asin(math.Sqrt(a))
}

// hereToPlace reads what was typed in Here as a place: five digits are a ZIP, a start with a number is a street
// address (the street, then the city after its first comma), anything else a city or any text the map takes.
func hereToPlace(text string) Place {
	t := strings.TrimSpace(text)
	if lat, lon, ok := parseCoordinates(t); ok {
		return Place{Coord: true, Lat: lat, Lon: lon}
	}
	if len(t) == 5 && strings.Trim(t, "0123456789") == "" {
		return Place{Zip: t}
	}
	if t != "" && unicode.IsDigit(rune(t[0])) {
		if street, city, ok := strings.Cut(t, ","); ok {
			return Place{Street: strings.TrimSpace(street), City: strings.TrimSpace(city)}
		}
	}
	return Place{City: t}
}

// hereMsg is a finished measurement of the legs between Here and one route.
type hereMsg struct {
	idx         int    // the route's place in the routes when it was started
	origin, end string // checked against the route, in case the routes changed while it was out
	place       string // the Here it was measured from
	from, to    Leg
	kind        string // what the leg from Here was measured to (TravelToCity or TravelToVendor) and the shop's address
	address     string
	pick        int  // the vendor location (V) it was measured to
	wrapped     bool // asked for a location past the last the map has: back to the first
	fromErr     error
	toErr       error
	at          time.Time
}

// routeAvailable is true for a route that can still be taken: not closed and not denied. Only these are measured.
func routeAvailable(r Route) bool { return !r.Closed() && !r.Denied() }

// hereKey names one measurement, so it is made once: from this Here, for this origin, vendor and destination.
func hereKey(place string, r Route) string {
	return fmt.Sprintf("%s | %s | %s #%d | %s", place, r.Origin, r.Vendor, r.VendorPick, r.Destination) // the shop picked (V) is part of what is measured
}

// measureHere is the h key: measure the highlighted row again (measureHereRow).
func (m model) measureHere(order []int) (tea.Model, tea.Cmd) {
	if len(order) == 0 {
		return m, nil
	}
	return m.measureHereRow(order[m.sel])
}

// measureHereRow measures route idx from Here now, even when it was measured before or is not available. It is
// the h key in the table and Ctrl+G in the form.
func (m model) measureHereRow(idx int) (tea.Model, tea.Cmd) {
	if idx < 0 || idx >= len(m.routes) {
		return m, nil
	}
	r := m.routes[idx]
	switch {
	case strings.TrimSpace(m.herePlace) == "":
		m.status = info("Here is not set: Tab to Here in the form, or H asks the phone")
		return m, nil
	case m.travel == nil:
		m.status = info("Travel lookups are off, so nothing can be measured from Here")
		return m, nil
	case r.Origin == "" || r.Destination == "":
		m.status = info("This route needs an origin and a destination to measure from Here")
		return m, nil
	}
	m.routes[idx].Here = HereLegs{}
	m.status = info("Measuring from Here (" + m.herePlace + ") for this row…")
	return m, m.startHere(idx)
}

// startHere starts route idx's measurement and counts it as out.
func (m *model) startHere(idx int) tea.Cmd {
	c := m.hereCmd(idx)
	if c == nil {
		return nil
	}
	if m.hereAsked == nil {
		m.hereAsked = map[string]bool{}
	}
	m.hereAsked[hereKey(m.herePlace, m.routes[idx])] = true
	m.hereBusy++
	return c
}

// HereTopRows is how many rows from the top of the current sort are measured from Here (when they are Take or Fair).
var HereTopRows = 3

// routeIdentity names a route across a Here change (its place in routes can move), well enough to find it again.
func routeIdentity(r Route) string {
	return fmt.Sprintf("%s|%s|%s|%d|%.2f|%d", r.Origin, r.Vendor, r.Destination, r.PostedAt.Unix(), r.Pay, r.Entry)
}

// hereWanted is the routes worth measuring from Here, best first. Measuring can only lower a route (the drive to the
// pickup is a cost), so a route is measured only when it could still be a pick: every available Take, and the top
// HereTopRows rows of the current sort that are Take or Fair. A Skip is never measured on its own (h does it when
// asked). The measurements can lower the ones that were measured, which lifts others into the top rows, which are then
// measured too; each route is measured once, so this ends, and what is left on top is always measured. A route that had
// a measurement when Here changed (a Skip that h was pressed on, say) is measured again too, as long as it is
// available, since the new Here may make it a pick after all.
func (m model) hereWanted() []int {
	order := m.ranked()
	verdicts := m.verdictState().verdicts
	wanted := map[int]bool{}
	for pos, i := range order {
		v, ok := verdicts[i]
		if !ok || !routeAvailable(m.routes[i]) {
			continue
		}
		if v.v == verdictTake || pos < HereTopRows && v.v == verdictFair || m.hereRecalc[routeIdentity(m.routes[i])] {
			wanted[i] = true
		}
	}
	var out []int
	for _, i := range order { // in the order shown, the best first
		if wanted[i] {
			out = append(out, i)
		}
	}
	return out
}

// startHereMeasurements measures the routes worth measuring (hereWanted) that have not been measured from this Here.
// It runs after every message, so it is cheap and never repeats a measurement, even one that failed.
func (m *model) startHereMeasurements() tea.Cmd {
	if strings.TrimSpace(m.herePlace) == "" || m.travel == nil || m.now().Before(m.hereHoldUntil) {
		return nil
	}
	var cmds []tea.Cmd
	for _, i := range m.hereWanted() {
		r := m.routes[i]
		if r.Origin == "" || r.Destination == "" || r.Here.Calculated() || m.hereAsked[hereKey(m.herePlace, r)] {
			continue
		}
		if c := m.startHere(i); c != nil {
			cmds = append(cmds, c)
		}
	}
	return tea.Batch(cmds...)
}

// hereCmd is the measurement of route idx from Here, run in the background: nil when there is nothing to measure.
func (m model) hereCmd(idx int) tea.Cmd {
	if idx < 0 || idx >= len(m.routes) || m.travel == nil || strings.TrimSpace(m.herePlace) == "" {
		return nil
	}
	r := m.routes[idx]
	if r.Origin == "" || r.Destination == "" {
		return nil
	}
	place, origin, end, vendor, travel, now, pick := m.herePlace, r.Origin, r.Destination, r.Vendor, m.travel, m.now(), r.VendorPick
	fromPlace := m.herePlaceOf(place) // for Home, the home's own place: the same cache keys as From home and To home
	if fromPlace.Empty() {
		return nil // "Home" with no home set
	}
	return func() tea.Msg {
		from := fromPlace
		msg := hereMsg{idx: idx, origin: origin, end: end, place: place, at: now, pick: pick}
		lm := lookupTravel(travel, from, place, origin, vendor, pick) // to the shop the route's vendor location (V) picked
		msg.from, msg.fromErr, msg.kind, msg.address, msg.wrapped = lm.leg, lm.err, lm.kind, lm.address, lm.wrapped
		msg.to, msg.toErr = travel.Drive(context.Background(), Place{City: end}, from)
		return msg
	}
}

// applyHere files a finished measurement on the route it was made for, if that route is still where it was.
// The highlight stays on the route it was on: the legs change the nets, so the ranking.
//
// A leg the map service refused for going too fast (a rate limit) is not a failure: the measurement is dropped, the
// time to wait is said on the status line (and so goes in the activity log, which is how to see how often it
// happens), and it is started again when the wait is over.
func (m *model) applyHere(msg hereMsg) tea.Cmd {
	m.hereBusy = max(m.hereBusy-1, 0)
	i := msg.idx
	if msg.place != m.herePlace || i < 0 || i >= len(m.routes) || m.routes[i].Origin != msg.origin || m.routes[i].Destination != msg.end || m.routes[i].VendorPick != msg.pick {
		return nil
	}
	if msg.wrapped { // V asked for a location past the last one the map has: back to the first, measured again
		r := &m.routes[i]
		note := fmt.Sprintf("no other %s found near %s: back to the first", r.Vendor, r.Origin)
		r.VendorPick, r.Here = 0, HereLegs{}
		r.TravelMiles, r.TravelDuration, r.TravelFrom, r.TravelTo, r.TravelAddress = 0, 0, "", "", ""
		m.status = info(note)
		return nil
	}
	for _, err := range []error{msg.fromErr, msg.toErr} {
		var rl *RateLimitedError
		if errors.As(err, &rl) {
			delete(m.hereAsked, hereKey(msg.place, m.routes[i]))
			m.hereLimited++
			m.hereHoldUntil = rl.Until // nothing new is started before the wait is over, not even by other results landing
			m.status = info(fmt.Sprintf("Here: %s asked picr to slow down (rate limit, %d so far this session); measuring again at %s", rl.Host, m.hereLimited, rl.Until.Format(clockLayout())))
			return tea.Tick(time.Until(rl.Until)+time.Second, func(time.Time) tea.Msg { return hereRetryMsg{} })
		}
	}
	cur := -1
	if order := m.ranked(); m.mode == modeCommand && m.sel >= 0 && m.sel < len(order) {
		cur = order[m.sel]
	}
	before := m.verdictState().verdicts[i] // the route's verdict as it stood, to say if the drive changed it
	h := HereLegs{Place: msg.place, At: msg.at, FromMiles: msg.from.Miles, FromDuration: msg.from.Time, ToMiles: msg.to.Miles, ToDuration: msg.to.Time, Kind: msg.kind, Address: msg.address}
	if msg.fromErr != nil {
		h.FromErr = "from here: " + travelErr(msg.fromErr)
	}
	if msg.toErr != nil {
		h.ToErr = "to here: " + travelErr(msg.toErr)
	}
	m.routes[i].Here = h
	if h.FromErr != "" || h.ToErr != "" {
		m.hereFailed++
	} else {
		m.hereOK++
	}
	m.sayVerdictChange(i, before)
	if cur >= 0 && m.settings.Miles == MilesHere {
		m.follow(cur)
	}
	if m.hereBusy == 0 { // all that were out are in: one line for them
		m.status = info(m.hereSummary(msg.place))
		m.hereOK, m.hereFailed, m.hereLowered, m.hereRaised = 0, 0, 0, 0
	}
	return nil
}

// hereRetryMsg wakes the model when a rate-limited measurement may be tried again; Update starts it with the rest.
type hereRetryMsg struct{}

// sayVerdictChange puts in the activity log (and counts for the summary) a verdict that the drive from Here has
// changed: "O→DB: verdict lowered from Take to Fair due to the drive from Here (40m 40mi): net $97.70/hr, was $174.02/hr".
// Measuring only adds a cost, so it is nearly always lowered; raised happens when a shorter drive replaces a longer one.
func (m *model) sayVerdictChange(i int, before rowVerdict) {
	after := m.verdictState().verdicts[i]
	if !before.ok || !after.ok || before.v == after.v {
		return
	}
	r := m.routes[i]
	word := "lowered"
	if after.v > before.v {
		word = "raised"
		m.hereRaised++
	} else {
		m.hereLowered++
	}
	without := r
	without.Here = HereLegs{}
	m.logActivity(fmt.Sprintf("%s: verdict %s from %s to %s due to the drive from Here (%s): net $%.2f/hr, was $%.2f/hr",
		routeName(r, i+1, m.routeMode, m.settings.HomeState), word, before.v, after.v, hereCompact(r.Here), m.settings.NetPerHour(r), m.settings.NetPerHour(without)), false)
}

// hereSummary says what the measurements from Here found, for the status line.
func (m model) hereSummary(place string) string {
	return m.hereSummaryCounts(place) + m.verdictChangeNote()
}

// verdictChangeNote is the end of the summary when drives changed verdicts: "; 2 verdicts lowered (Activity says which)".
func (m model) verdictChangeNote() string {
	var parts []string
	if m.hereLowered > 0 {
		parts = append(parts, fmt.Sprintf("%d %s lowered", m.hereLowered, plural(m.hereLowered, "verdict", "verdicts")))
	}
	if m.hereRaised > 0 {
		parts = append(parts, fmt.Sprintf("%d %s raised", m.hereRaised, plural(m.hereRaised, "verdict", "verdicts")))
	}
	if len(parts) == 0 {
		return ""
	}
	return "; " + strings.Join(parts, ", ") + " (Activity says which)"
}

func (m model) hereSummaryCounts(place string) string {
	if m.now().Before(m.hereHoldUntil) { // some are waiting out a rate limit, and will be measured after it
		return fmt.Sprintf("Measured %d %s from Here (%s); the rest wait for the map service until %s", m.hereOK, plural(m.hereOK, "route", "routes"), place, m.hereHoldUntil.Format(clockLayout()))
	}
	switch {
	case m.hereFailed == 0:
		return fmt.Sprintf("Measured %d %s from Here (%s)", m.hereOK, plural(m.hereOK, "route", "routes"), place)
	case m.hereOK == 0:
		return fmt.Sprintf("Here (%s): %d %s could not be measured", place, m.hereFailed, plural(m.hereFailed, "route", "routes"))
	}
	return fmt.Sprintf("Measured %d from Here (%s); %d could not be measured", m.hereOK, place, m.hereFailed)
}

// setHerePlace is what leaving the Here field (or the phone) does: a changed place is kept in memory (with the
// time), every measurement made from the old one is cleared (it answers another question, not an old one), and,
// since Here counts for the verdict while it is set, the miles are "route + from here"; Update then measures every
// available route. A blank clears Here and the miles go back to the route's own.
func (m *model) setHerePlace(text string) {
	text = strings.TrimSpace(text)
	if text == m.herePlace {
		return
	}
	m.herePlace, m.hereSetAt, m.hereSource = text, m.now(), ""
	if text == "" {
		m.hereSetAt = time.Time{}
	}
	m.hereRecalc = map[string]bool{} // the routes that had a measurement are measured again, whatever their verdict now
	for i, r := range m.routes {
		if r.Here.Calculated() && routeAvailable(r) {
			m.hereRecalc[routeIdentity(r)] = true
		}
		m.routes[i].Here = HereLegs{}
	}
	m.hereAsked, m.hereOK, m.hereFailed = map[string]bool{}, 0, 0
	switch {
	case text != "":
		m.settings.Miles = MilesHere
	case m.settings.Miles == MilesHere:
		m.settings.Miles = DefaultMiles
	}
	m.hereMark, m.hereMarkFor = "", ""
	m.markHere = text != ""
	if strings.EqualFold(text, HereHome) && m.settings.Home().Empty() {
		m.status = info("Here is Home, but no Home is set: set one on the costs screen (g); nothing can be measured until then")
	}
}

// resolutionMark is the icon for how exactly a place was located, from what the map lookup used: an exact street
// address (📍), a ZIP's centre (📮) or a city's centre (🚕). Every candidate failing is a ⚠; none tried is "".
func resolutionMark(res Resolution) string {
	if res.Used >= 0 && res.Used < len(res.Candidates) {
		switch res.Candidates[res.Used].Kind {
		case "Address", "GPS":
			return AddressMark
		case "ZIP":
			return ZipMark
		}
		return CityMark
	}
	if len(res.Candidates) > 0 {
		return "⚠"
	}
	return ""
}

// homeAccuracy is the icon after Home: the one the lookup gave once it has landed, until then what the configured
// home is (an address, a ZIP or a city), which is as exact as it can be.
func (m model) homeAccuracy() string {
	if m.homeMark != "" {
		return m.homeMark
	}
	if h := m.settings.Home(); !h.Empty() {
		return hereKindMark(h)
	}
	return ""
}

// hereAccuracy is the icon after Here: the lookup's once it has landed for this place, until then what was typed.
func (m model) hereAccuracy() string {
	if m.hereMark != "" && m.hereMarkFor == m.herePlace {
		return m.hereMark
	}
	if strings.TrimSpace(m.herePlace) != "" {
		return hereKindMark(m.herePlaceOf(m.herePlace))
	}
	return ""
}

// markMsg is a finished lookup of one place, for its accuracy icon.
type markMsg struct {
	home bool   // Home, else Here
	key  string // the place it was for, to be sure it is still the one
	res  Resolution
}

// markCmds start the lookups for the accuracy icons of Home and Here. They are cheap: the geo cache answers a place
// already looked up, and the rest is at most a geocode or two.
func (m model) markCmds() tea.Cmd {
	ex, ok := m.travel.(Explainer)
	if !ok {
		return nil
	}
	var cmds []tea.Cmd
	if home := m.settings.Home(); !home.Empty() {
		cmds = append(cmds, func() tea.Msg {
			return markMsg{home: true, key: homeLookupKey(home), res: ex.Explain(context.Background(), home)}
		})
	}
	if place := strings.TrimSpace(m.herePlace); place != "" {
		pl := m.herePlaceOf(place)
		cmds = append(cmds, func() tea.Msg {
			return markMsg{key: place, res: ex.Explain(context.Background(), pl)}
		})
	}
	return tea.Batch(cmds...)
}

// applyMark files a finished lookup if it is still for the place now set.
func (m *model) applyMark(msg markMsg) {
	switch {
	case msg.home && msg.key == homeLookupKey(m.settings.Home()):
		m.homeMark = resolutionMark(msg.res)
	case !msg.home && msg.key == m.herePlace:
		m.hereMark, m.hereMarkFor = resolutionMark(msg.res), msg.key
	}
}

// parseCoordinates reads "39.0671,-76.5822" (latitude, then longitude, in degrees) as a place on the map.
func parseCoordinates(s string) (lat, lon float64, ok bool) {
	a, b, found := strings.Cut(s, ",")
	if !found {
		return 0, 0, false
	}
	la, err1 := strconv.ParseFloat(strings.TrimSpace(a), 64)
	lo, err2 := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if err1 != nil || err2 != nil || la < -90 || la > 90 || lo < -180 || lo > 180 {
		return 0, 0, false
	}
	return la, lo, true
}
