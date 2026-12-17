// The input area: where picr asks you for something (a bid or closing time, a set name, a filter, a yes or
// no). It sits above the routes table, under the form, marked by a gold bar and a pencil that blinks for
// a couple of seconds when it opens, so it is hard to miss; the footer keeps only the keys that answer it.

package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

// AskPencil is the icon beside the input area; it blinks when the area opens.
const AskPencil = "✏️"

// askStyle colours the input area's bar and title: gold, like the other things that want a look.
var askStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("178")).Bold(true)

// asking is true while one of the modes that wait for your answer has the keys.
func (m model) asking() bool {
	switch m.mode {
	case modeConfirm, modeSave, modeClose, modeBid, modeFilter, modeSearch:
		return true
	}
	return false
}

// wantsInput is true while picr is waiting on you for something: a question over the table, or one of the
// screens made to be typed or chosen in (the command palette, the costs and the Open dialog).
func (m model) wantsInput() bool {
	return m.asking() || m.mode == modePalette || m.mode == modeCosts || m.mode == modeOpen
}

// askBar starts each line of the input area, and askHeading is its title line, with the blinking pencil.
var askBar = askStyle.Render("▌") + " "

func (m model) askHeading(title string) string {
	return askStyle.Render("▌ ") + m.drawAskPencil() + " " + askStyle.Render(title)
}

// startAskFlash makes the pencil blink; the next Update starts the clock that steps it.
func (m *model) startAskFlash() { m.askFlash, m.flashAsk = flashFrames, true }

// askTitle names what is being asked, for the line over the input.
func (m model) askTitle() string {
	switch m.mode {
	case modeConfirm:
		return "answer needed"
	case modeSave:
		return "name the set"
	case modeClose:
		return "closing time"
	case modeBid:
		if m.bidClear {
			return "answer needed"
		}
		return "bid time"
	case modeFilter:
		return "filter"
	case modeSearch:
		return "search"
	}
	return ""
}

// timeForSuffix ends the heading while a time is asked for, saying which route it will be applied to as a last
// look before Enter: its name as the Route column shows it, and its pay. It is on the heading, not a line of its
// own, so the area stays as short as it was.
func (m model) timeForSuffix() string {
	i := -1
	switch {
	case m.mode == modeClose:
		i = m.closeRoute
	case m.mode == modeBid && !m.bidClear:
		i = m.bidRoute
	}
	if i < 0 || i >= len(m.routes) {
		return ""
	}
	r := m.routes[i]
	return dimStyle.Render("  ·  ") + routeName(r, i+1, m.routeMode, m.settings.HomeState) + dimStyle.Render(fmt.Sprintf("  ·  $%.2f", r.Pay))
}

// hintLines is the footer while the area is open: one line, the keys that answer it.
func hintLines(keys string) string { return dimStyle.Render(keys) }

// drawAskPencil is the pencil, blanked out on every other frame while it is blinking.
func (m model) drawAskPencil() string {
	if m.askFlash > 0 && m.askFlash%2 == 1 {
		return strings.Repeat(" ", runewidth.StringWidth(AskPencil))
	}
	return AskPencil
}

// askArea is the input area, ending in a newline, or "" when nothing is being asked.
func (m model) askArea() string {
	if !m.asking() {
		return ""
	}
	bar := askBar
	var b strings.Builder
	b.WriteString(m.askHeading(m.askTitle()) + m.timeForSuffix() + "\n")
	switch m.mode {
	case modeConfirm:
		for _, l := range m.confirmContextLines() {
			b.WriteString(bar + styled(okStyle, l) + "\n")
		}
		b.WriteString(bar + warnStyle.Render(m.confirmPrompt) + "\n")
	case modeSave:
		b.WriteString(bar + m.nameInput.View() + "\n")
	case modeClose:
		b.WriteString(bar + m.closeInput.View() + "\n")
	case modeBid:
		if m.bidClear {
			b.WriteString(bar + warnStyle.Render(m.bidClearQuestion()) + "\n")
		} else {
			b.WriteString(bar + m.closeInput.View() + "\n")
		}
	case modeFilter:
		b.WriteString(bar + m.filterInput.View() + "\n")
	case modeSearch:
		b.WriteString(bar + m.searchInput.View() + "\n")
	}
	return b.String()
}
