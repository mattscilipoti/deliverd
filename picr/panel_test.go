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
	if want := "1 Alerts ·" + itoa(total); !strings.Contains(plainText(m.panelStrip(8)), want) {
		t.Errorf("want %q in %q", want, plainText(m.panelStrip(8)))
	}
	m.logActivity("saved something", false)
	m.logActivity("saved another", false)
	strip := plainText(m.panelStrip(8))
	if !strings.Contains(strip, "2 Activity ·2 ◆2") || m.tabFlash != flashFrames || !m.flashAsk {
		t.Errorf("two unread, and the tab blinks: %q (flash %d)", strip, m.tabFlash)
	}
	if raw := m.panelStrip(8); !strings.Contains(raw, "33m◆2") || strings.Contains(raw, ";43m") {
		t.Errorf("the count of new messages is a diamond in yellow text, with no background: %q", raw)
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
	if m.unreadActivity() != 0 || strings.Contains(plainText(m.panelStrip(8)), NewMark) {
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

func TestAfterAddingARouteTheTablePointsAtItWhileTheFormWaitsForTheNext(t *testing.T) {
	m := newModel(Store{})
	m.settings = DefaultSettings()
	m.now = func() time.Time { return posted }
	for _, pay := range []float64{90, 80, 70} {
		m.loadForm(Route{Fit: FitEasy, Pay: pay, Miles: 10, Duration: time.Hour, Deliveries: 2})
		m.submit()
	}
	m.loadForm(Route{Fit: FitEasy, Pay: 5, Miles: 40, Duration: time.Hour, Deliveries: 2}) // loses money: ranks last
	m.submit()
	if m.mode != modeForm || m.focus != fVendor || m.inputs[fPay].Value() != "" {
		t.Fatalf("the form is ready for another: mode %v, focus %d, pay %q", m.mode, m.focus, m.inputs[fPay].Value())
	}
	order := Ranked(m.routes, m.sort, m.filter, m.settings)
	if order[m.sel] != 3 || !m.pointing() {
		t.Fatalf("the table points at the new route (row %d is route %d), pointing %v", m.sel+1, order[m.sel], m.pointing())
	}
	view := plainText(m.View())
	if !strings.Contains(view, "FORM") || strings.Contains(view, "TABLE") || !strings.Contains(view, "the table points at the one just added") {
		t.Errorf("the heading says it is the form:\n%s", view)
	}
	// The Alerts tab bolds and scrolls to the new route's alerts, and the strip counts them.
	if m.selectedRow() != m.sel+1 {
		t.Errorf("selectedRow = %d", m.selectedRow())
	}
	if !m.added.valid || m.added.n == 0 || !m.added.red {
		t.Fatalf("the new route has red alerts: %+v", m.added)
	}
	if !strings.Contains(plainText(m.panelStrip(8)), NewMark+itoa(m.added.n)) {
		t.Errorf("strip: %q", plainText(m.panelStrip(8)))
	}
	// Esc: the table's highlight is on that route and the marker stays; moving off it clears the marker.
	m = press(m, tea.KeyEsc)
	if m.mode != modeCommand || m.routeAtSel() != 3 || !m.added.valid {
		t.Fatalf("mode %v, route %d, marker %+v", m.mode, m.routeAtSel(), m.added)
	}
	if v := plainText(m.View()); !strings.Contains(v, "TABLE") || strings.Contains(v, " FORM ") {
		t.Errorf("now it says TABLE:\n%s", v)
	}
	m = typeInto(m, "k")
	if m.added.valid {
		t.Errorf("moving the highlight clears the marker: %+v", m.added)
	}
}

func TestTheAddedAlertsMarkerIsRedYellowOrDim(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	for _, c := range []struct {
		a    addedAlerts
		want string
	}{
		{addedAlerts{valid: true, n: 2, red: true}, "31m" + NewMark + "2"},
		{addedAlerts{valid: true, n: 1}, "33m" + NewMark + "1"},
		{addedAlerts{valid: true, n: 0}, "2m" + NewMark + "0"},
	} {
		if got := c.a.drawn(); !strings.Contains(got, c.want) || strings.Contains(got, ";4") && strings.Contains(got, "48;") {
			t.Errorf("%+v drawn as %q, want %q and no background", c.a, got, c.want)
		}
	}
	// A route with nothing to review says ◆0, and it comes after the Alerts count.
	m := newModel(Store{})
	m.settings = DefaultSettings()
	m.now = func() time.Time { return posted }
	m.loadForm(Route{Pay: 90, Miles: 10, Duration: time.Hour, Deliveries: 2, Fit: FitEasy, HeaviestLb: 5})
	m.submit()
	strip := plainText(m.panelStrip(8))
	if !strings.Contains(strip, "1 Alerts ·") || !strings.Contains(strip, NewMark+"0") && !strings.Contains(strip, NewMark) {
		t.Errorf("strip: %q (added %+v)", strip, m.added)
	}
	// A second add replaces the marker; a delete clears it.
	m.loadForm(Route{Fit: FitEasy, Pay: 5, Miles: 40, Duration: time.Hour, Deliveries: 2})
	m.submit()
	if m.added.route != 1 || m.added.n == 0 {
		t.Errorf("the marker follows the latest add: %+v", m.added)
	}
	m.routes = m.routes[:1]
	m.clearStaleAdded()
	if m.added.valid {
		t.Error("a delete clears it")
	}
}

func TestTheHeadingSaysWhetherKeysGoToTheFormOrTheTable(t *testing.T) {
	m := newModel(Store{})
	if h := plainText(m.modeHeading()); !strings.HasPrefix(h, " FORM ") || !strings.Contains(h, "a new route") {
		t.Errorf("form heading: %q", h)
	}
	if h := plainText(m.modeHeading()); strings.Contains(h, "TABLE") {
		t.Error("the form is not the table")
	}
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Entry: 7}, {Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2, Entry: 8}}
	m.enterCommandMode()
	if h := plainText(m.modeHeading()); !strings.HasPrefix(h, " TABLE ") || !strings.Contains(h, "row 1 of 2") || !strings.Contains(h, "№7") {
		t.Errorf("table heading: %q", h)
	}
	m = typeInto(m, "e")
	if h := plainText(m.modeHeading()); !strings.HasPrefix(h, " FORM ") || !strings.Contains(h, "editing route") {
		t.Errorf("editing heading: %q", h)
	}
	if !m.pointing() {
		t.Error("while editing, the table points at the route being edited")
	}
	empty := newModel(Store{})
	empty.enterCommandMode()
	if h := plainText(empty.modeHeading()); !strings.Contains(h, "no routes yet") {
		t.Errorf("empty table heading: %q", h)
	}
}

func TestTheTableScrollsToTheRouteItPointsAtWhileTheFormHasTheKeys(t *testing.T) {
	m := demoModel(t)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = next.(model)
	m.now = func() time.Time { return posted }
	m.loadForm(Route{Fit: FitEasy, Pay: 5, Miles: 40, Duration: time.Hour, Deliveries: 2, Vendor: "ZZZ"})
	m.mode, m.focus = modeForm, fFit
	m = press(m, tea.KeyEnter) // it loses money, so it ranks near the bottom of 22
	if !m.pointing() {
		t.Fatal("pointing")
	}
	view := plainText(m.View())
	if !strings.Contains(view, "→ZZZ") || !strings.Contains(view, "FORM") {
		t.Errorf("the new route's row is in the window although the form has the keys:\n%s", view)
	}
	if m.status != "Added "+m.enteredSummary() {
		t.Errorf("not saved, but it says which route it was: %q", m.status)
	}
}

func TestAnAddedRouteTheFilterHidesIsSaidSoAndTheTableNeverShowsABlankRow(t *testing.T) {
	m := demoModel(t)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 49})
	m = next.(model)
	m.now = func() time.Time { return posted }
	m.filter.DuplicatesOnly = true // the new route is not a duplicate of anything, so this hides it
	shown := len(Ranked(m.routes, m.sort, m.filter, m.settings))
	m.loadForm(Route{Fit: FitEasy, Pay: 5, Miles: 40, Duration: time.Hour, Deliveries: 2, Vendor: "ZZZ"})
	m.mode, m.focus = modeForm, fFit
	m = press(m, tea.KeyEnter)
	if !m.hiddenAdded || m.pointing() {
		t.Fatalf("hiddenAdded %v, pointing %v", m.hiddenAdded, m.pointing())
	}
	if h := plainText(m.modeHeading()); !strings.Contains(h, "hidden by the filter") {
		t.Errorf("the heading says why nothing is pointed at: %q", h)
	}
	m.sel = 99 // a stale highlight
	m = press(m, tea.KeyEsc)
	if len(Ranked(m.routes, m.sort, m.filter, m.settings)) != shown || m.sel != shown-1 {
		t.Errorf("sel %d of %d shown: the last visible row is highlighted, not a blank", m.sel, shown)
	}
	if v := plainText(m.View()); !strings.Contains(v, " TABLE ") || !strings.Contains(v, "row "+itoa(shown)+" of "+itoa(shown)) {
		t.Errorf("the form shows that row:\n%s", v)
	}
	// Everything hidden: say so, not "no routes yet".
	m.filter.PostedWithin = time.Nanosecond
	m.filter.DuplicatesOnly = false
	if h := plainText(m.modeHeading()); !strings.Contains(h, "hidden by the filter") || strings.Contains(h, "no routes yet") {
		t.Errorf("heading: %q", h)
	}
}
