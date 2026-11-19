// The icons of the advice, in the table's advice column (between the rank and Route) and in the Analysis tab's indicator:
// a triangle pointing up for Take, one pointing sideways for Fair and one pointing down for Skip, each bold in the colour of
// its advice (green, yellow, red). The shapes differ so the three can be told apart without the colours. Fair is not a diamond:
// the Activity tab's count of unread messages is a yellow diamond (NewMark).

package main

import "github.com/charmbracelet/lipgloss"

// adviceIcons are the icons in verdict order (Skip, Fair, Take); each is one cell wide.
var adviceIcons = [3]string{"▼", "►", "▲"}

// adviceIcon is the icon for a verdict.
func adviceIcon(v verdict) string { return adviceIcons[v] }

// adviceColWidth is the advice column and the space after it.
const adviceColWidth = 2

// adviceIconCell is a verdict's icon, bold in the advice's colour, with its space: blank when there is no verdict.
func adviceIconCell(v verdict, ok bool, style func(lipgloss.Style, string) string) string {
	if !ok {
		return spaces(adviceColWidth)
	}
	return style(adviceStyles[v.String()].Bold(true), adviceIcon(v)) + spaces(1)
}
