// The From Here column of the routes table: the drive from Here to each route's pickup, as its time and distance
// ("12m 5.3mi"), shown while Here is set. Rows that are going to be measured but have not been show a subtle bar to
// the left of the column (HereWaitMark) until their drive lands; rows that will not be measured (a Skip, or a route
// that is closed) are blank, and one that could not be measured says n/a. The column is not a sort: it is how
// the drives counted in net, the verdict and the alerts can be read off the table.

package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

// HereColumnHead is the column's heading; HereWaitMark stands left of it on a row awaiting its measurement.
const (
	HereColumnHead = "From Here"
	HereWaitMark   = "▏" // U+258F: a thin bar, so quiet it is only noticed when it comes and goes
)

// hereCompact is a measured drive as its time then its distance: "12m 5.3mi", "1h:05m 40mi".
func hereCompact(h HereLegs) string {
	if h.FromErr != "" {
		return "n/a"
	}
	miles := strconv.FormatFloat(float64(int(h.FromMiles*10+0.5))/10, 'f', -1, 64) + "mi"
	return strings.TrimSpace(FormatDuration(h.FromDuration) + " " + miles)
}

// fromHereCol is the From Here column for a table showing the routes in order: its width (0 when Here is not set,
// and then there is no column), the text of each measured row, and the rows awaiting their measurement.
type fromHereCol struct {
	w       int
	texts   map[int]string // route index to its text
	stale   map[int]bool   // measured from another Here or long ago
	waiting map[int]bool   // worth measuring, not measured yet
}

func (m model) fromHereColumn(order []int) fromHereCol {
	if strings.TrimSpace(m.herePlace) == "" {
		return fromHereCol{}
	}
	hc := fromHereCol{texts: map[int]string{}, stale: map[int]bool{}, waiting: map[int]bool{}}
	hc.w = runewidth.StringWidth(HereColumnHead)
	for _, i := range m.hereWanted() {
		if !m.routes[i].Here.Calculated() {
			hc.waiting[i] = true
		}
	}
	for _, i := range order {
		r := m.routes[i]
		if !r.Here.Calculated() {
			continue
		}
		hc.texts[i] = hereCompact(r.Here)
		hc.stale[i] = m.hereState(r) == HereStale
		hc.w = max(hc.w, runewidth.StringWidth(hc.texts[i]))
	}
	return hc
}

// head is the column's heading, with the cell the wait mark uses, or "" with no column.
func (hc fromHereCol) head() string {
	if hc.w == 0 {
		return ""
	}
	return "  " + padLeft(HereColumnHead, hc.w)
}

// blank is the column's width in spaces, for the row of typical values.
func (hc fromHereCol) blank() string {
	if hc.w == 0 {
		return ""
	}
	return spaces(2 + hc.w)
}

// cell is route i's cell: the wait mark (or a space), then its drive right-aligned.
func (hc fromHereCol) cell(i int, renderAs func(lipgloss.Style, string) string) string {
	if hc.w == 0 {
		return ""
	}
	mark := renderAs(lipgloss.NewStyle(), " ")
	if hc.waiting[i] {
		mark = renderAs(dimStyle, HereWaitMark)
	}
	text := hc.texts[i]
	pad := renderAs(lipgloss.NewStyle(), spaces(hc.w-runewidth.StringWidth(text)))
	style := lipgloss.NewStyle()
	switch {
	case text == "n/a":
		style = warnStyle
	case hc.stale[i]:
		style = dimStyle
	}
	return renderAs(lipgloss.NewStyle(), " ") + mark + pad + renderAs(style, text)
}

// hereProgress says how far the measurements from Here have got, for the line under the table title: "measuring
// 2 of 5…", or "" when none is waiting (or no Here).
func (m model) hereProgress() string {
	if strings.TrimSpace(m.herePlace) == "" {
		return ""
	}
	done, total := 0, 0
	for _, i := range m.hereWanted() {
		total++
		if m.routes[i].Here.Calculated() {
			done++
		}
	}
	if total == done {
		return ""
	}
	return fmt.Sprintf("measuring %d of %d…", done, total)
}

// hereWords names a Here for a line of working: "Here (Odenton, MD)", or for a phone's fix "Here (39.0671, -76.5822)".
func hereWords(place string) string {
	if lat, lon, ok := parseCoordinates(place); ok {
		return fmt.Sprintf("Here (%.4f, %.4f)", lat, lon)
	}
	return "Here (" + place + ")"
}

// hereToCompact is the drive back to Here from the destination, as hereCompact writes the one from Here.
func hereToCompact(h HereLegs) string {
	if h.ToErr != "" {
		return "n/a"
	}
	return hereCompact(HereLegs{FromMiles: h.ToMiles, FromDuration: h.ToDuration})
}

// hereBreakdownRows are the two lines of the net-pay working about the drives measured from Here, in place of the
// ones about home: "Travel to 🛍️ CVS, 5407 Harford Road from Here (Odenton, MD): 40m 40mi" and "To Here Baltimore, MD: 34m 23mi (not
// counted)". A route not measured from Here has neither.
func hereBreakdownRows(r Route, row func(label, working, amount string) string) []string {
	if !r.Here.Calculated() {
		return nil
	}
	where, icon := r.Origin+" (the city)", CityMark
	switch {
	case r.Here.Kind == TravelToVendor:
		icon, where = VendorMark, r.Vendor
		if r.Here.Address != "" {
			where += ", " + r.Here.Address
		}
	case zipIn(r.Origin) != "":
		icon, where = ZipMark, r.Origin+" (the ZIP)"
	}
	return []string{
		row("Travel to", icon+" "+where+" from "+hereWords(r.Here.Place)+": "+hereCompact(r.Here), ""),
		row("To Here", r.Destination+": "+hereToCompact(r.Here)+" (not counted)", ""),
	}
}
