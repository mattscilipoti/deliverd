// The active vehicle on the route form: a read-only line under Max dim that names it and its limits, and an icon after the
// Max dim and Total labels saying whether what is typed fits it. The limits are the vehicle's (vehicle.go); the same two
// conditions raise the "does not fit" alert (warnings.go).

package main

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

// FitsMark and TooMuchMark follow the Max dim and Total labels: the typed value is within the vehicle's limit, or over it
// (the same ⊘ as the "does not fit" alert). Both are one cell wide.
const (
	FitsMark    = "✓"
	TooMuchMark = "⊘"
)

// fitIcon is the icon for field f (fMaxDim or fTotalLb) as typed: "" when it is empty, cannot be read or the vehicle has
// no limit for it.
func (m model) fitIcon(f int, text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	v := m.settings.Vehicle
	var over, limited bool
	switch f {
	case fMaxDim:
		in, err := ParseLength(text, "", m.settings.Units)
		if err != nil {
			return ""
		}
		limited, over = v.LongestIn() > 0, in > v.LongestIn()
	case fTotalLb:
		lb, err := ParseWeight(text, "", m.settings.Units)
		if err != nil {
			return ""
		}
		limited, over = v.PayloadLb > 0, lb > v.CargoLb()
	}
	switch {
	case !limited:
		return ""
	case over:
		return lipgloss.NewStyle().Bold(true).Foreground(skipColour).Render(TooMuchMark)
	}
	return lipgloss.NewStyle().Bold(true).Foreground(takeColour).Render(FitsMark)
}

// vehicleCell is the form's Vehicle line: its prompt, the active vehicle's name, and what it takes: the longest item and the
// cargo weight, in the Units setting's unit first.
func (m model) vehicleCell() string {
	v := m.settings.Vehicle
	label := "Vehicle"
	pad := " " + dimStyle.Render(strings.Repeat("·", 13-runewidth.StringWidth(label)-1))
	line := dimStyle.Render(label) + pad + dimStyle.Render(v.DisplayName())
	if long, cargo := v.LongestIn(), v.CargoLb(); long > 0 || cargo > 0 {
		var takes []string
		if long > 0 {
			takes = append(takes, LengthText(long, m.settings.Units, true))
		}
		if v.PayloadLb > 0 {
			takes = append(takes, WeightText(cargo, m.settings.Units, true))
		}
		line += dimStyle.Render(" · " + strings.Join(takes, " · "))
	}
	return line
}

// showNotes puts the highlighted route's notes in full on the status line (M), for when the form has no room for them.
func (m *model) showNotes(order []int) {
	if m.sel < 0 || m.sel >= len(order) {
		return
	}
	notes := strings.TrimSpace(m.routes[order[m.sel]].Notes)
	if notes == "" {
		m.status = info("this route has no notes")
		return
	}
	m.status = info(NoteMark + " " + notes)
}
