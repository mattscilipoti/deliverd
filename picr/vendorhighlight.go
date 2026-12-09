// Marking the routes of the same vendor in the list: while the cursor is off the Vendor field of the form, or on a
// row in command mode, every route whose vendor matches (vendormatch.go) has its row tinted and its vendor's name in
// blue, and the table's title says which vendor and how many routes in the list have it, hidden ones included.

package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

var (
	vendorTint = lipgloss.AdaptiveColor{Light: "254", Dark: "237"} // a faint wash, close to the terminal's own background
	vendorInk  = lipgloss.AdaptiveColor{Light: "25", Dark: "75"}   // blue, readable on white and on black
)

// vendorRef is the vendor whose routes are marked: the one in the form once the cursor has left the Vendor field, and
// in command mode the highlighted row's. Empty when there is none.
func (m model) vendorRef(order []int) string {
	switch {
	case m.mode == modeForm && m.focus != fVendor:
		return strings.TrimSpace(m.inputs[fVendor].Value())
	case m.mode == modeCommand && m.sel >= 0 && m.sel < len(order):
		return strings.TrimSpace(m.routes[order[m.sel]].Vendor)
	}
	return ""
}

// vendorTitle is the note in the table's title: the vendor being marked and how many routes in the list match it,
// those hidden by the filter included.
func (m model) vendorTitle(vendor string) string {
	n := 0
	for _, r := range m.routes {
		if sameBrand(r.Vendor, vendor) {
			n++
		}
	}
	return fmt.Sprintf(" · %q (%d)", clip(vendor, 20), n)
}
