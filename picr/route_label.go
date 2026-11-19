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
	text   string
	dim    bool
	vendor bool // the piece is the vendor's name (after its dot, or standing where the destination would)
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
	return routeSegmentsN(r, n, rm, home, 0)
}

// routeSegmentsN is routeSegments for a route that shares its text with others: dup is its number
// among them (1, 2, ...), shown as " #1" after the name, or 0 for none. A route with no origin,
// destination or vendor is named "Route n" and needs no number. A vendor stands where a missing
// destination would, as the place the goods are from or for.
func routeSegmentsN(r Route, n int, rm routeMode, home string, dup int) []segment {
	w := rm.Width()
	start, end, vendor := strings.TrimSpace(r.Origin), strings.TrimSpace(r.Destination), strings.TrimSpace(r.Vendor)
	if start == "" && end == "" && vendor == "" {
		return []segment{{text: fmt.Sprintf("Route %d", n)}}
	}
	suffix := ""
	if dup > 0 {
		suffix = fmt.Sprintf(" #%d", dup)
		w -= runewidth.StringWidth(suffix)
	}
	var segs []segment
	switch {
	case start == "" && end == "":
		segs = []segment{{text: "→" + clip(vendor, w-1), vendor: true}}
	case start == "":
		segs = withVendor([]segment{{text: "→" + compactClipped(end, home, w-1)}}, vendor, w)
	default:
		label := OriginLabel(start, home)
		if rm == routeSpaceless {
			label = compact(start, home) + "→"
		}
		switch {
		case end != "":
			segs = withVendor([]segment{{text: label, dim: true}, {text: compactClipped(end, home, w-runewidth.StringWidth(label))}}, vendor, w)
		case vendor != "":
			segs = []segment{{text: label, dim: true}, {text: clip(vendor, w-runewidth.StringWidth(label)), vendor: true}}
		default:
			segs = []segment{{text: clip(label, w), dim: true}}
		}
	}
	if suffix != "" { // its own piece, so a mark on the vendor stops before the number
		segs = append(segs, segment{text: suffix, dim: segs[len(segs)-1].dim})
	}
	return segs
}

// MaxVendorCells caps the vendor after a destination ("·Omaha Steaks"), and minVendorCells is the
// least worth showing; the destination keeps the room it needs first.
var (
	MaxVendorCells = 12
	minVendorCells = 4
)

// withVendor adds the vendor after the destination, set off by a dot and dim, cut to the room
// left in w cells (and to MaxVendorCells). With too little room, or no vendor, segs stay as they are.
func withVendor(segs []segment, vendor string, w int) []segment {
	room := min(w-segmentsWidth(segs), MaxVendorCells+1) - 1 // 1 for the dot
	if vendor == "" || room < minVendorCells {
		return segs
	}
	return append(segs, segment{text: "·" + clip(vendor, room), dim: true, vendor: true})
}

// duplicateNumbers numbers the routes whose route text is the same as another's: 1, 2, ... in the
// order they are in the set (so a number stays with its route as the ranking changes), 0 for a
// route whose text is its own.
func duplicateNumbers(routes []Route, rm routeMode, home string) []int {
	text := make([]string, len(routes))
	count := map[string]int{}
	for i, r := range routes {
		for _, s := range routeSegmentsN(r, i+1, rm, home, 0) {
			text[i] += s.text
		}
		count[text[i]]++
	}
	nums, seen := make([]int, len(routes)), map[string]int{}
	for i := range routes {
		if count[text[i]] > 1 {
			seen[text[i]]++
			nums[i] = seen[text[i]]
		}
	}
	return nums
}

func segmentsWidth(segs []segment) int {
	n := 0
	for _, s := range segs {
		n += runewidth.StringWidth(s.text)
	}
	return n
}
