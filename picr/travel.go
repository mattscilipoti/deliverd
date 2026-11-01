// Wires the geo lookup into the TUI: picks the origin (home or where you are), fills blank travel
// miles and time in the background, and shows the home lookup on the costs screen and, once the
// costs are saved, on the status line.

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// travelTimeout bounds one lookup: two geocodes and a route, spaced a second apart.
const travelTimeout = 30 * time.Second

// retryMsg wakes the model once a service's wait is over, so it asks again.
type retryMsg struct{}

// travelMsg is one finished lookup of the drive from origin to a start.
type travelMsg struct {
	origin, start string
	leg           Leg
	err           error
}

// origin is where the next trip starts from: the end of the route taken last
// (here), or else home. ok is false when neither is known.
func (m model) origin() (pl Place, ok bool) {
	if m.here != "" {
		return Place{City: m.here}, true
	}
	home := m.settings.Home()
	return home, !home.Empty()
}

// travelKey names a lookup so one is never sent twice at once.
func travelKey(origin, start string) string { return origin + " > " + start }

// wantsTravel is true for a route whose travel is blank, or was looked up from
// somewhere other than origin; a route with travel typed in is left alone.
func wantsTravel(r Route, origin string) bool {
	if r.Start == "" {
		return false
	}
	if r.TravelFrom != "" {
		return r.TravelFrom != origin
	}
	return r.TravelMiles == 0 && r.TravelTime == 0
}

// estimateTravel starts a lookup for each start that needs one. It is called
// after every key, so it must be cheap and must not repeat a lookup in flight
// or one that already failed.
func (m *model) estimateTravel() tea.Cmd {
	if m.travel == nil {
		return nil
	}
	from, ok := m.origin()
	if !ok {
		return nil
	}
	origin := from.String()
	var cmds []tea.Cmd
	for _, r := range m.routes {
		key := travelKey(origin, r.Start)
		if !wantsTravel(r, origin) || m.asked[key] {
			continue
		}
		m.asked[key] = true
		start, travel := r.Start, m.travel
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), travelTimeout)
			defer cancel()
			leg, err := travel.Drive(ctx, from, Place{City: start})
			return travelMsg{origin: origin, start: start, leg: leg, err: err}
		})
	}
	return tea.Batch(cmds...)
}

// applyTravel files a finished lookup into the routes that wanted it, unless
// the origin has moved on since it was sent.
func (m *model) applyTravel(msg travelMsg) tea.Cmd {
	if cur, ok := m.origin(); !ok || cur.String() != msg.origin {
		return nil
	}
	if msg.err != nil {
		m.status = info(fmt.Sprintf("Travel to %s: %v", msg.start, msg.err))
		var rl *RateLimitedError
		if errors.As(msg.err, &rl) {
			delete(m.asked, travelKey(msg.origin, msg.start)) // ask again when the wait is over
			return tea.Tick(time.Until(rl.Until)+time.Second, func(time.Time) tea.Msg { return retryMsg{} })
		}
		return nil
	}
	for i, r := range m.routes {
		if r.Start == msg.start && wantsTravel(r, msg.origin) {
			m.routes[i].TravelMiles, m.routes[i].TravelTime, m.routes[i].TravelFrom = msg.leg.Miles, msg.leg.Time, msg.origin
		}
	}
	m.status = info(fmt.Sprintf("Travel to %s: %.1f mi from %s", msg.start, msg.leg.Miles, msg.origin))
	return nil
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
	return Place{City: city, Zip: strings.TrimSpace(m.costInputs[6].Value())}
}

// lookupHome shows what the costs screen's home looks up as. It waits until the
// cursor is out of the city and ZIP fields, so it doesn't search on every key.
func (m *model) lookupHome() tea.Cmd {
	if m.mode != modeCosts || m.costFocus == 5 || m.costFocus == 6 {
		return nil
	}
	return m.startHomeLookup(m.homeInputs())
}

// startHomeLookup looks up pl in the background unless that is already done or under way.
func (m *model) startHomeLookup(pl Place) tea.Cmd {
	ex, ok := m.travel.(Explainer)
	key := pl.City + "|" + pl.Zip
	if !ok || key == m.homeKey {
		return nil
	}
	m.homeKey, m.homeRes, m.homeBusy = key, Resolution{Used: -1}, !pl.Empty()
	if pl.Empty() {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), travelTimeout)
		defer cancel()
		return homeMsg{key: key, res: ex.Explain(ctx, pl)}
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
