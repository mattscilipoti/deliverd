// Here: where you are right now, for working out the drive to a route's origin and back from its destination.
// It is separate from home, temporary and local: the place you type in the form's Here field is kept in
// .here.json beside the saved sets (with when you set it) until you change it, and it is never saved in a set.
// The legs measured from it live on the route in memory only (Route.Here, not saved) and only for the route you
// pressed h on, since a drive measured from where you stood is stale as soon as you move. h also switches the
// miles scope to "route + from here" for that row; leaving the row puts the scope back to the default.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

// HereStaleAfter is how long the legs measured from Here are trusted: after it they are flagged stale.
var HereStaleAfter = time.Hour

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
}

// AddressMark is the icon for a Here that is a street address, the most exact of the three.
const AddressMark = "📍"

// hereKindMark is the icon for what a place is resolved to: a street address, a ZIP's centre or a city's centre.
func hereKindMark(p Place) string {
	switch {
	case strings.TrimSpace(p.Street) != "":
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

// hereToPlace reads what was typed in Here as a place: five digits are a ZIP, a start with a number is a street
// address (the street, then the city after its first comma), anything else a city or any text the map takes.
func hereToPlace(text string) Place {
	t := strings.TrimSpace(text)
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
	fromErr     error
	toErr       error
	at          time.Time
}

// measureHere is the h key: measure the highlighted row (measureHereRow).
func (m model) measureHere(order []int) (tea.Model, tea.Cmd) {
	if len(order) == 0 {
		return m, nil
	}
	return m.measureHereRow(order[m.sel])
}

// measureHereRow switches the miles scope to "route + from here" for route idx and, if Here is set, measures the
// drive from Here to its origin and from its destination back to Here. It is the h key in the table and Ctrl+G in
// the form.
func (m model) measureHereRow(idx int) (tea.Model, tea.Cmd) {
	if idx < 0 || idx >= len(m.routes) {
		return m, nil
	}
	r := m.routes[idx]
	m.settings.Miles, m.hereIdx = MilesHere, idx
	m.follow(idx) // the scope changes the ranking: the highlight stays on this route
	switch {
	case strings.TrimSpace(m.herePlace) == "":
		m.status = info("Basis is route + from here for this row, but Here is not set: Tab to Here in the form")
		return m, nil
	case m.travel == nil:
		m.status = info("Travel lookups are off, so nothing can be measured from Here")
		return m, nil
	case r.Origin == "" || r.Destination == "":
		m.status = info("This route needs an origin and a destination to measure from Here")
		return m, nil
	}
	m.status = info("Measuring from Here (" + m.herePlace + ") for this row…")
	return m, m.hereCmd(idx)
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
	place, origin, end, vendor, travel, now := m.herePlace, r.Origin, r.Destination, r.Vendor, m.travel, m.now()
	return func() tea.Msg {
		from := hereToPlace(place)
		msg := hereMsg{idx: idx, origin: origin, end: end, place: place, at: now}
		lm := lookupTravel(travel, from, place, origin, vendor, 0)
		msg.from, msg.fromErr = lm.leg, lm.err
		msg.to, msg.toErr = travel.Drive(context.Background(), Place{City: end}, from)
		return msg
	}
}

// applyHere files a finished measurement on the route it was made for, if that route is still where it was.
func (m *model) applyHere(msg hereMsg) {
	i := msg.idx
	if i < 0 || i >= len(m.routes) || m.routes[i].Origin != msg.origin || m.routes[i].Destination != msg.end {
		return
	}
	h := HereLegs{Place: msg.place, At: msg.at, FromMiles: msg.from.Miles, FromDuration: msg.from.Time, ToMiles: msg.to.Miles, ToDuration: msg.to.Time}
	if msg.fromErr != nil {
		h.FromErr = "from here: " + travelErr(msg.fromErr)
	}
	if msg.toErr != nil {
		h.ToErr = "to here: " + travelErr(msg.toErr)
	}
	m.routes[i].Here = h
	if m.settings.Miles == MilesHere && m.hereIdx == i {
		m.follow(i) // the legs change its net, so its rank: the highlight stays on it
	}
	switch {
	case h.FromErr != "" || h.ToErr != "":
		m.status = info("Here: " + strings.TrimSpace(h.FromErr+" "+h.ToErr))
	default:
		m.status = info(fmt.Sprintf("From here %s, to here %s (Here: %s)", FormatLeg(h.FromMiles, h.FromDuration), FormatLeg(h.ToMiles, h.ToDuration), msg.place))
	}
}

// setHerePlace is what leaving the Here field does: a changed place is kept (with the time), every measurement made
// from the old one is cleared (it answers another question, not an old one), and, when the miles scope is "route +
// from here", the row it is on is measured again (recalcHere; Update starts it). A blank clears Here.
func (m *model) setHerePlace(text string) {
	text = strings.TrimSpace(text)
	if text == m.herePlace {
		return
	}
	m.herePlace, m.hereSetAt = text, m.now()
	if text == "" {
		m.hereSetAt = time.Time{}
	}
	for i := range m.routes {
		m.routes[i].Here = HereLegs{}
	}
	m.recalcHere = text != "" && m.settings.Miles == MilesHere
	m.hereMark, m.hereMarkFor = "", ""
	m.markHere = text != ""
	if err := m.store.SaveHere(Here{Place: m.herePlace, SetAt: m.hereSetAt}); err != nil && m.store.Dir != "" {
		m.err = err
	}
}

// leaveHereRow puts the miles scope back to the default once the highlighted row is no longer the one h was
// pressed on. It runs after every key.
func (m *model) leaveHereRow() {
	if m.settings.Miles != MilesHere || m.mode != modeCommand {
		return
	}
	order := Ranked(m.routes, m.sort, m.filter, m.settings)
	if m.sel >= 0 && m.sel < len(order) && order[m.sel] == m.hereIdx {
		return
	}
	m.settings.Miles = DefaultMiles
	m.status = info("Left that row: miles are back to " + DefaultMiles.String())
}

// Here is what is kept of it between runs.
type Here struct {
	Place string    `json:"place"`
	SetAt time.Time `json:"setAt,omitzero"`
}

const hereFile = ".here.json"

func (s Store) herePath() string { return filepath.Join(s.Dir, hereFile) }

// LoadHere reads the kept Here; none kept is empty.
func (s Store) LoadHere() (Here, error) {
	var h Here
	if s.Dir == "" {
		return h, nil
	}
	data, err := os.ReadFile(s.herePath())
	if errors.Is(err, os.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return h, err
	}
	if err := json.Unmarshal(data, &h); err != nil {
		return Here{}, fmt.Errorf("%s is not valid: %w", hereFile, err)
	}
	return h, nil
}

// SaveHere writes it, through a temporary file like the settings. A blank Here removes the file.
func (s Store) SaveHere(h Here) error {
	if s.Dir == "" {
		return errors.New("saving is unavailable: no config directory (use -dir)")
	}
	if strings.TrimSpace(h.Place) == "" {
		if err := os.Remove(s.herePath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.herePath())
}

// resolutionMark is the icon for how exactly a place was located, from what the map lookup used: an exact street
// address (📍), a ZIP's centre (📮) or a city's centre (🚕). Every candidate failing is a ⚠; none tried is "".
func resolutionMark(res Resolution) string {
	if res.Used >= 0 && res.Used < len(res.Candidates) {
		switch res.Candidates[res.Used].Kind {
		case "Address":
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
		return hereKindMark(hereToPlace(m.herePlace))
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
		cmds = append(cmds, func() tea.Msg {
			return markMsg{key: place, res: ex.Explain(context.Background(), hereToPlace(place))}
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
