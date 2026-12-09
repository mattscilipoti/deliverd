// The autosave indicator: a small, dim mark after the set name saying whether adding or editing a
// route saves the set (a floppy disk) or not (a pencil), and blinking when a save happens.

package main

import (
	"strings"
	"time"

	"github.com/mattn/go-runewidth"

	tea "github.com/charmbracelet/bubbletea"
)

// autoState is what the indicator reports.
type autoState int

const (
	autoNone    autoState = iota // several sets are shown, read-only: nothing to say
	autoWaiting                  // no name yet: autosave starts after the first save
	autoOn                       // adding or editing saves the set
	autoOff                      // turned off with A: saving is up to you
)

func (s autoState) String() string { return [...]string{"none", "waiting", "on", "off"}[s] }

// autoState is the state for this model.
func (m model) autoState() autoState {
	switch {
	case m.viewAll:
		return autoNone
	case m.autosaveOff:
		return autoOff
	case m.setName == "":
		return autoWaiting
	}
	return autoOn
}

// markStart and markEnd bracket the indicator inside the set line, so the view can draw it apart.
const (
	markStart = "\x01"
	markEnd   = "\x02"
)

// autoText is what is shown after the set name for each state: a floppy disk when saves are
// automatic, a colour pencil when they are up to you, and nothing before the first save.
var autoText = map[autoState]string{autoOn: " 💾", autoOff: " ✏\uFE0F"}

// How long a flash lasts: flashFrames steps of flashEvery, about two seconds.
const flashStep = 150 * time.Millisecond

var (
	flashFrames = 13
	flashEvery  = flashStep
)

// flashMsg steps a flash on by one frame.
type flashMsg struct{}

func flashTick() tea.Cmd {
	return tea.Tick(flashEvery, func(time.Time) tea.Msg { return flashMsg{} })
}

// startFlash makes the indicator flash; the next Update starts the clock that steps it.
func (m *model) startFlash() { m.flash, m.flashAsk = flashFrames, true }

// flashCmd starts the flash clock if a flash was asked for and the clock is not already running. One clock steps every
// flash: a clock per flash would step them faster and redraw the screen once per clock per frame, which, with a message
// for every travel lookup, kept the screen redrawing and the keys waiting.
func (m *model) flashCmd() tea.Cmd {
	if !m.flashAsk {
		return nil
	}
	m.flashAsk = false
	if m.flashTicking && time.Since(m.flashTickAt) < 4*flashEvery { // running (a clock silent this long was lost)
		return nil
	}
	m.flashTicking, m.flashTickAt = true, time.Now()
	return flashTick()
}

// stepFlash is one frame of the flash; the clock goes on until it is over.
func (m *model) stepFlash() tea.Cmd {
	m.flashTickAt = time.Now()
	if m.flash > 0 {
		m.flash--
	}
	if m.tabFlash > 0 {
		m.tabFlash--
	}
	if m.changeFlash > 0 {
		m.changeFlash--
	}
	if m.askFlash > 0 {
		m.askFlash--
	}
	if m.flash > 0 || m.tabFlash > 0 || m.askFlash > 0 || m.changeFlash > 0 {
		return flashTick()
	}
	m.flashTicking = false
	return nil
}

// autoMark is the indicator's text for this model, "" for none.
func (m model) autoMark() string { return autoText[m.autoState()] }

// drawMark draws the indicator: dim, and blinked out on every other frame while a save is flashing.
func (m model) drawMark(mark string) string {
	if m.flash > 0 && m.flash%2 == 1 { // hidden on the odd frames, so it starts by going out and ends shown
		return strings.Repeat(" ", runewidth.StringWidth(mark))
	}
	return dimStyle.Render(mark)
}
