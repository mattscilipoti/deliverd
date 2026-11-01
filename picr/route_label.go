// Short labels for a route's origin and destination (initials, home state left out) and how the Route
// column fits them into a width.

package main

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/mattn/go-runewidth"
)

// routeMode is how the Route column is laid out. The origin is the less
// important of the two, so it is dim and short; the destination gets the room first.
// The r key switches between the two.
type routeMode int

const (
	routeInitials  routeMode = iota // "S,VA→FortGeorgeG.Meade": the origin's initials, then the destination without spaces
	routeSpaceless                  // "Sterling,VA→FortGeorgeG.Meade": both places without spaces
	numRouteModes
)

func (rm routeMode) String() string {
	return [...]string{"initials", "no spaces"}[rm]
}

// Width is the Route column's width in terminal cells.
func (rm routeMode) Width() int {
	return [...]int{24, 32}[rm]
}

// DefaultHomeState is the state left out of an origin's initials label. A
// terminal can't tell where it is, so the home state is a setting (costs screen).
const DefaultHomeState = "MD"

// maxOriginCells caps the origin's label ("BMCG,VA→"), so the destination keeps the room.
const maxOriginCells = 8

// segment is a piece of the route text; dim pieces are drawn faint.
type segment struct {
	text string
	dim  bool
}

func clip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return runewidth.Truncate(s, w, "…")
}

// abbrev is the first w cells of s with no ellipsis, for a deliberate short form.
func abbrev(s string, w int) string { return runewidth.Truncate(s, w, "") }

// OriginLabel is an origin's first initials, then its state if that isn't home,
// then an arrow, with no spaces: "Glen Burnie, MD" is "GB→" at home in MD, and
// "Sterling, VA" is "S,VA→". States are always the two-letter code.
func OriginLabel(start, home string) string {
	place, state := splitState(start)
	var initials string
	for _, w := range strings.FieldsFunc(place, func(r rune) bool { return unicode.IsSpace(r) || r == '-' || r == ',' }) {
		for _, r := range w {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				initials += string(unicode.ToUpper(r))
				break
			}
		}
	}
	if initials == "" {
		initials = "?"
	}
	suffix := ""
	if state != "" && !strings.EqualFold(state, home) {
		suffix = "," + state
	}
	return abbrev(initials, maxOriginCells-runewidth.StringWidth(suffix)-1) + suffix + "→"
}

// compact is a place without spaces and with its state as ",ST" unless that is
// the home state: "Fort George G Meade, Maryland" is "FortGeorgeGMeade" at home
// in MD and "FortGeorgeGMeade,MD" anywhere else.
func compact(s, home string) string {
	place, state := splitState(s)
	out := strings.Join(strings.Fields(place), "")
	if state != "" && !strings.EqualFold(state, home) {
		out += "," + state
	}
	return out
}

// compactClipped is compact(s, home) fitted into w cells. When the place has to
// be cut and carries a state, the city is cut and the ellipsis stands where the
// comma was, so the state survives: "DullesInternationalAirport,VA" becomes
// "DullesInternatio…VA". With no state to keep, the ellipsis just ends the name.
func compactClipped(s, home string, w int) string {
	full := compact(s, home)
	if runewidth.StringWidth(full) <= w {
		return full
	}
	city, state, hasState := strings.Cut(full, ",")
	if !hasState {
		return clip(full, w)
	}
	tail := "…" + state
	room := w - runewidth.StringWidth(tail)
	if room < 1 {
		return clip(full, w)
	}
	return abbrev(city, room) + tail
}

// routeSegments lays out route r (number n, for the fallback name) in at most
// rm.Width() cells. home is the home state, or "" to show every state. Places
// lose their spaces and their home state; other states are two-letter codes.
func routeSegments(r Route, n int, rm routeMode, home string) []segment {
	w := rm.Width()
	start, end := strings.TrimSpace(r.Origin), strings.TrimSpace(r.Destination)
	if start == "" && end == "" {
		return []segment{{fmt.Sprintf("Route %d", n), false}}
	}
	if start == "" {
		return []segment{{"→" + compactClipped(end, home, w-1), false}}
	}
	label := OriginLabel(start, home)
	if rm == routeSpaceless {
		label = compact(start, home) + "→"
	}
	if end == "" {
		return []segment{{clip(label, w), true}}
	}
	return []segment{{label, true}, {compactClipped(end, home, w-runewidth.StringWidth(label)), false}}
}

func segmentsWidth(segs []segment) int {
	n := 0
	for _, s := range segs {
		n += runewidth.StringWidth(s.text)
	}
	return n
}
