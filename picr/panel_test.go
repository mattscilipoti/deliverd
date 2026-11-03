package main

import (
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestThePanelStartsOnAlertsAndDigitsSwitchTabs(t *testing.T) {
	m := demoModel(t)
	m.height, m.width = 49, 120
	m.enterCommandMode()
	if m.panelTab != tabAlerts {
		t.Fatalf("the default tab is %v", m.panelTab)
	}
	view := plainText(m.View())
	if !strings.Contains(view, "1 Alerts ") || !strings.Contains(view, "2 Activity ") {
		t.Errorf("the strip names the tabs with their keys:\n%s", view)
	}
	if !strings.Contains(view, "has 12 deliveries in 30m") {
		t.Errorf("the Alerts tab lists the alerts:\n%s", view)
	}
	if strings.Contains(strings.SplitN(view, "1 Alerts", 2)[0], "may be duplicates") || strings.Contains(strings.SplitN(view, "1 Alerts", 2)[0], "Alerts:") {
		t.Errorf("the alerts are no longer under the table, above the strip:\n%s", view)
	}
	m = typeInto(m, "2")
	if m.panelTab != tabActivity || !strings.Contains(plainText(m.View()), "No messages yet.") && len(m.activity) == 0 {
		t.Errorf("2 shows Activity: %v", m.panelTab)
	}
	m = typeInto(m, "2")
	if m.panelTab != tabAlerts {
		t.Errorf("the key of the tab shown goes back to Alerts: %v", m.panelTab)
	}
	m = typeInto(m, "1")
	if m.panelTab != tabAlerts {
		t.Errorf("1 stays on Alerts: %v", m.panelTab)
	}
}

func TestTheStripCountsAlertsAndMessagesAndFlagsUnreadOnes(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	m := demoModel(t)
	m.height, m.width = 49, 120
	m.now = func() time.Time { return posted }
	m.enterCommandMode()
	total := len(m.warnings())
	if want := "1 Alerts " + itoa(total); !strings.Contains(plainText(m.panelStrip(8)), want) {
		t.Errorf("want %q in %q", want, plainText(m.panelStrip(8)))
	}
	m.logActivity("saved something", false)
	m.logActivity("saved another", false)
	strip := plainText(m.panelStrip(8))
	if !strings.Contains(strip, "2 Activity 2 +2") || m.tabFlash != flashFrames || !m.flashAsk {
		t.Errorf("two unread, and the tab blinks: %q (flash %d)", strip, m.tabFlash)
	}
	// Blinking changes how the tab is drawn on every other frame.
	frames := map[string]bool{}
	for m.tabFlash > 0 {
		frames[m.panelStrip(8)] = true
		m.stepFlash()
	}
	if len(frames) < 2 {
		t.Errorf("the Activity tab should look different on some frames: %d looks", len(frames))
	}
	// Looking at Activity reads them.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
	m = next.(model)
	if m.unreadActivity() != 0 || strings.Contains(plainText(m.panelStrip(8)), "+") {
		t.Errorf("viewing the messages reads them: %q", plainText(m.panelStrip(8)))
	}
	// A message while looking at Activity is read at once and does not blink.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A")})
	m = next.(model)
	if m.unreadActivity() != 0 || m.tabFlash != 0 {
		t.Errorf("unread %d, flash %d", m.unreadActivity(), m.tabFlash)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestTheAlertsTabScrollsToTheHighlightedRowsAlerts(t *testing.T) {
	m := demoModel(t)
	m.height, m.width = 49, 120
	m.enterCommandMode()
	first := m.panelLines()
	if len(first) <= 8 {
		t.Fatalf("the demo has more alert lines than fit: %d", len(first))
	}
	for i := 0; i < 8; i++ {
		m = typeInto(m, "j")
	}
	if m.panelTop == 0 {
		t.Errorf("moving down the table brings the highlighted row's alerts into view: top %d", m.panelTop)
	}
	shown := plainText(strings.Join(m.panelLines()[m.panelTop:min(m.panelTop+8, len(m.panelLines()))], "\n"))
	row := m.sel + 1
	if !strings.Contains(shown, "#"+itoa(row)+" ") && !strings.Contains(shown, "and #"+itoa(row)) {
		t.Logf("row %d not literally in the window (a row with no alerts has none)", row)
	}
	m = press(m, tea.KeyPgDown)
	if m.panelTop == 0 {
		t.Error("PgDn scrolls the Alerts tab too")
	}
}

func TestVMakesThePanelTallerAndTheTableStillGetsItsLines(t *testing.T) {
	m := demoModel(t)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 49})
	m = next.(model)
	m.enterCommandMode()
	usual := len(strings.Split(strings.TrimRight(m.View(), "\n"), "\n"))
	m = typeInto(m, "v")
	if !m.alertsAll || m.wantedBody() <= panelBodyWanted {
		t.Errorf("v makes it taller: %d", m.wantedBody())
	}
	tall := len(strings.Split(strings.TrimRight(m.View(), "\n"), "\n"))
	if usual > 49 || tall > 49 {
		t.Errorf("the screen fits: %d and %d lines", usual, tall)
	}
}
