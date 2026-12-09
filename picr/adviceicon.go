// The icons of the advice, in the table's advice column (between the rank and Route) and in the Analysis tab's indicator:
// a triangle pointing up for Take, one pointing sideways for Fair and one pointing down for Skip, each bold in the colour of
// its advice (green, yellow, red). The shapes differ so the three can be told apart without the colours. Fair is not a diamond:
// the Activity tab's count of unread messages is a yellow diamond (NewMark).

package main

import "github.com/charmbracelet/lipgloss"

// The colours of the advice are adaptive: darker on a white terminal background, where yellow has little contrast, and
// brighter on a black one (lipgloss asks the terminal which it is, and takes the dark pair if it cannot tell).
var (
	skipColour = lipgloss.AdaptiveColor{Light: "160", Dark: "203"} // red
	fairColour = lipgloss.AdaptiveColor{Light: "172", Dark: "220"} // amber on white, yellow on black
	takeColour = lipgloss.AdaptiveColor{Light: "28", Dark: "46"}   // green
)

// adviceStyle is the colour of the word Take, Fair or Skip.
func adviceStyle(word string) lipgloss.Style {
	switch word {
	case "Take":
		return lipgloss.NewStyle().Foreground(takeColour)
	case "Fair":
		return lipgloss.NewStyle().Foreground(fairColour)
	}
	return lipgloss.NewStyle().Foreground(skipColour)
}

// adviceIcons are the icons in verdict order (Skip, Fair, Take); each is one cell wide.
var adviceIcons = [3]string{"▼", "►", "▲"}

// adviceIcon is the icon for a verdict.
func adviceIcon(v verdict) string { return adviceIcons[v] }

// VerdictArrow marks the verdict as the sort. The A column has room for one cell of heading and one of space, so it
// gets the small triangle; the other columns are wide enough for the regular arrows of SortKey.Arrow.
const VerdictArrow = "▾"

// adviceColWidth is the advice column and the space after it.
const adviceColWidth = 2

// adviceIconCell is a verdict's icon, bold in the advice's colour, with its space: blank when there is no verdict.
func adviceIconCell(v verdict, ok bool, style func(lipgloss.Style, string) string) string {
	if !ok {
		return spaces(adviceColWidth)
	}
	return style(adviceStyle(v.String()).Bold(true), adviceIcon(v)) + spaces(1)
}

// closedAdviceIcons are the icons of a closed route, in verdict order: the same shapes, hollow, in the advice's colour, so the
// verdict still shows but the route looks no longer on offer.
var closedAdviceIcons = [3]string{"▽", "▷", "△"}

// closedAdviceIconCell is a closed route's hollow icon, with its space.
func closedAdviceIconCell(v verdict, style func(lipgloss.Style, string) string) string {
	return style(adviceStyle(v.String()), closedAdviceIcons[v]) + spaces(1)
}
