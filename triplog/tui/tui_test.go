// Tests for the TUI model, driven with key presses against a real SQLite store in a temp dir.

package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"triplog/core"
)

// session drives a model with a fake clock.
type session struct {
	t   *testing.T
	m   model
	cur time.Time
	s   *SQLiteStore
}

func newSession(t *testing.T) *session {
	s, _ := testStore(t)
	ss := &session{t: t, cur: t0, s: s}
	ss.m = newModel(s, func() time.Time { return ss.cur })
	return ss
}

func (ss *session) press(keys ...string) {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "up":
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case "backspace":
			msg = tea.KeyMsg{Type: tea.KeyBackspace}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		next, _ := ss.m.Update(msg)
		ss.m = next.(model)
	}
}

func (ss *session) typ(s string) {
	for _, r := range s {
		ss.press(string(r))
	}
}

func (ss *session) at(min int) { ss.cur = at(min) }

func TestStartLogAndEnd(t *testing.T) {
	ss := newSession(t)
	if ss.m.session != nil || !strings.Contains(ss.m.View(), "No session open") {
		t.Fatal("expected idle screen")
	}

	ss.press("s", "tab") // start prompt: carrier row first, tab to the odometer
	ss.typ("1000")
	ss.press("enter")
	if ss.m.session == nil || *ss.m.session.StartOdometer != 1000 {
		t.Fatalf("session not started: %+v", ss.m.session)
	}

	ss.at(30)
	ss.press("n")                 // pickup first, no carrier yet
	ss.press("tab", "tab", "tab") // carrier, vendor, odometer
	ss.press("backspace", "backspace", "backspace", "backspace")
	ss.typ("1010")
	ss.press("enter")
	if len(ss.m.entries) != 1 || ss.m.entries[0].Action != ActionPickup || *ss.m.entries[0].Odometer != 1010 {
		t.Fatalf("pickup not logged: %+v", ss.m.entries)
	}

	ss.at(60)
	ss.press("n") // follows a pickup, so deliver
	if ss.m.action != ActionDeliver {
		t.Fatalf("action = %s, want deliver", ss.m.action)
	}
	if ss.m.odo.Value() != "1010" {
		t.Errorf("odometer prefill = %q", ss.m.odo.Value())
	}
	ss.press("tab", "tab", "tab", "tab") // carrier, vendor, odometer, pay
	ss.typ("15.50")
	ss.press("enter")
	if got := ss.m.entries; len(got) != 2 || got[1].PayCents != 1550 {
		t.Fatalf("deliver not logged: %+v", got)
	}

	ss.at(120)
	ss.press("h", "enter") // home, then confirm the end prompt
	if ss.m.mode != modeEnd {
		t.Fatalf("home should offer to end, mode = %v", ss.m.mode)
	}
	ss.press("enter")
	if ss.m.session != nil {
		t.Error("session should have ended")
	}
	if open, _ := ss.s.OpenSessions(); len(open) != 0 {
		t.Errorf("still open: %+v", open)
	}
}

func TestHomeEntryCanKeepSessionOpen(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.press("h", "enter")
	ss.press("esc")
	if ss.m.session == nil {
		t.Error("esc should keep the session open")
	}
}

func TestBadInputShowsErrorAndKeepsForm(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.press("d")
	ss.press("tab", "tab", "tab", "tab")
	ss.typ("abc")
	ss.press("enter")
	if ss.m.mode != modeEntry || !ss.m.statusIn || len(ss.m.entries) != 0 {
		t.Errorf("mode %v, status %q, entries %d", ss.m.mode, ss.m.status, len(ss.m.entries))
	}
}

func TestEscCancelsEntry(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "p", "esc")
	if ss.m.mode != modeView || len(ss.m.entries) != 0 {
		t.Errorf("mode %v entries %d", ss.m.mode, len(ss.m.entries))
	}
}

func TestDeleteNeedsConfirmation(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "p", "enter")
	ss.press("x", "n")
	if len(ss.m.entries) != 1 {
		t.Fatal("entry deleted without y")
	}
	ss.press("x", "y")
	if len(ss.m.entries) != 0 {
		t.Errorf("entries = %+v", ss.m.entries)
	}
}

func TestCarrierPrefillsFromLastEntry(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "p")
	ss.press("tab", "right") // carrier: none -> roadie
	ss.press("enter")
	ss.press("n")
	if ss.m.carrier != "roadie" {
		t.Errorf("carrier = %q", ss.m.carrier)
	}
}

func TestActionLetterPicksAction(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "p")
	ss.press("g")
	if ss.m.action != ActionGas {
		t.Errorf("action = %s", ss.m.action)
	}
	if v := ss.m.visible(); v[len(v)-4] != fExpenseKind || v[len(v)-3] != fExpense || v[len(v)-2] != fReimbursable {
		t.Errorf("visible = %v, want kind, expense, reimburse before note", v)
	}
}

func TestSecondOpenSessionIsSurfaced(t *testing.T) {
	ss := newSession(t)
	ss.s.PutSession(Session{ID: NewID(), StartedAt: t0})
	ss.s.PutSession(Session{ID: NewID(), StartedAt: at(10)})
	ss.cur = at(60)
	ss.m.reload()
	if ss.m.extra != 1 || !strings.Contains(ss.m.View(), "1 more open session") {
		t.Errorf("extra = %d\n%s", ss.m.extra, ss.m.View())
	}
	if !ss.m.session.StartedAt.Equal(at(10)) {
		t.Error("should show the newest session")
	}
}

func TestViewShowsRates(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "d")
	ss.press("tab", "tab", "tab", "tab")
	ss.typ("20")
	ss.press("enter")
	ss.at(120)
	ss.press("S") // just to be in a stable mode
	ss.press("esc")
	if v := ss.m.View(); !strings.Contains(v, "$20.00") {
		t.Errorf("view lacks gross:\n%s", v)
	}
}

func TestFormStartsOnActionAndUpReachesTime(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "n")
	if ss.m.focus != fAction {
		t.Fatalf("focus = %v, want action", ss.m.focus)
	}
	ss.press("up")
	if ss.m.focus != fTime {
		t.Errorf("focus = %v, want time", ss.m.focus)
	}
}

func TestEditedTimeIsSaved(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.at(90) // 10:30
	ss.press("p", "up")
	for range ss.m.when.Value() {
		ss.press("backspace")
	}
	ss.typ("9:45 AM") // t0 is 9:00 UTC; the test zone is UTC
	ss.press("enter")
	if len(ss.m.entries) != 1 || !ss.m.entries[0].OccurredAt.Equal(at(45)) {
		t.Errorf("entries = %+v", ss.m.entries)
	}
}

func TestUntouchedTimeUsesOpeningInstant(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.cur = at(30).Add(17 * time.Second)
	ss.press("p")
	ss.cur = at(32) // typing took a while
	ss.press("enter")
	if got := ss.m.entries[0].OccurredAt; !got.Equal(at(30).Add(17 * time.Second)) {
		t.Errorf("occurred_at = %v", got)
	}
}

func TestTimeMustBeInsideSession(t *testing.T) {
	for _, tc := range []struct{ name, typed string }{
		{"before start", "8:00 AM"},
		{"future", "2026-11-30 10:00"},
		{"junk", "later"},
	} {
		ss := newSession(t)
		ss.cur = at(30)
		ss.press("s", "enter")
		ss.cur = at(60)
		ss.press("p", "up")
		for range ss.m.when.Value() {
			ss.press("backspace")
		}
		ss.typ(tc.typed)
		ss.press("enter")
		if ss.m.mode != modeEntry || !ss.m.statusIn || len(ss.m.entries) != 0 {
			t.Errorf("%s: mode %v status %q entries %d", tc.name, ss.m.mode, ss.m.status, len(ss.m.entries))
		}
	}
}

func TestVendorSuggestionTakenWithTab(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	for _, name := range []string{"Chipotle", "Wendys", "Chipotle"} {
		ss.press("p", "tab", "tab") // vendor
		ss.typ(name)
		ss.press("enter")
	}
	ss.press("p", "tab", "tab") // vendor
	ss.typ("c")
	if got := ss.m.vendor.CurrentSuggestion(); got != "Chipotle" {
		t.Fatalf("suggestion = %q", got)
	}
	ss.press("tab") // takes it and stays on the field
	if ss.m.vendor.Value() != "Chipotle" || ss.m.focus != fVendor {
		t.Errorf("value %q focus %v", ss.m.vendor.Value(), ss.m.focus)
	}
	ss.press("tab") // nothing more to suggest: moves on
	if ss.m.focus != fOdometer {
		t.Errorf("focus = %v", ss.m.focus)
	}
}

func TestPickupCanCarryPay(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "p")
	if v := ss.m.visible(); !contains2(v, fPay) {
		t.Fatalf("pay not shown on a pickup: %v", v)
	}
	ss.press("tab", "tab", "tab", "tab") // carrier, vendor, odometer, pay
	ss.typ("11.25")
	ss.press("enter")
	if len(ss.m.entries) != 1 || ss.m.entries[0].PayCents != 1125 {
		t.Errorf("entries = %+v", ss.m.entries)
	}
}

func contains2(fs []field, f field) bool {
	for _, x := range fs {
		if x == f {
			return true
		}
	}
	return false
}

// withOBD gives the model a fake odometer reader and returns a function that runs the command a
// key press produced, as the Bubble Tea runtime would, feeding the result back.
func (ss *session) withOBD(miles float64, err error) {
	ss.m.obd = func(ctx context.Context) (float64, error) { return miles, err }
}

func (ss *session) pressCmd(k string) tea.Cmd {
	var msg tea.KeyMsg
	switch k {
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
	next, cmd := ss.m.Update(msg)
	ss.m = next.(model)
	return cmd
}

func (ss *session) deliver(cmd tea.Cmd) {
	if cmd == nil {
		ss.t.Fatal("expected a command")
	}
	next, _ := ss.m.Update(cmd())
	ss.m = next.(model)
}

func TestOBDReadingBecomesOdometerDefault(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.withOBD(1234, nil)
	cmd := ss.pressCmd("p")
	if !ss.m.reading || !strings.Contains(ss.m.View(), "reading OBD") {
		t.Fatalf("not reading:\n%s", ss.m.View())
	}
	if cmd2 := ss.pressCmd("esc"); cmd2 != nil {
		t.Error("esc started a command")
	}
	ss.press("p") // form reopens while the read is still running: no second read
	if ss.m.reading != true {
		t.Fatal("read should still be running")
	}
	ss.deliver(cmd)
	if ss.m.odo.Value() != "1234" || !strings.Contains(ss.m.View(), "(OBD)") {
		t.Errorf("odo = %q\n%s", ss.m.odo.Value(), ss.m.View())
	}
	// The next form starts from the reading it already has.
	ss.press("esc")
	ss.press("p")
	if ss.m.odo.Value() != "1234" {
		t.Errorf("next form odo = %q", ss.m.odo.Value())
	}
}

func TestOBDReadingDoesNotOverwriteTypedOdometer(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.withOBD(1234, nil)
	cmd := ss.pressCmd("p")
	ss.press("tab", "tab", "tab")
	ss.typ("77")
	ss.deliver(cmd)
	if ss.m.odo.Value() != "77" {
		t.Errorf("odo = %q, want the typed 77", ss.m.odo.Value())
	}
	if ss.m.obdMiles == nil || *ss.m.obdMiles != 1234 {
		t.Error("reading should still be remembered")
	}
}

func TestOBDIgnoredWhenLowerThanLastRecord(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "tab")
	ss.typ("5000")
	ss.press("enter")
	ss.withOBD(4000, nil) // a bad reading, below the start odometer
	ss.deliver(ss.pressCmd("p"))
	if ss.m.odo.Value() != "5000" {
		t.Errorf("odo = %q", ss.m.odo.Value())
	}
}

func TestOBDFailureIsShownAndKeepsDefault(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "tab")
	ss.typ("5000")
	ss.press("enter")
	ss.withOBD(0, errors.New("no 611 frames seen"))
	ss.deliver(ss.pressCmd("p"))
	if ss.m.odo.Value() != "5000" || !strings.Contains(ss.m.View(), "no 611 frames seen") || ss.m.reading {
		t.Errorf("odo %q reading %v\n%s", ss.m.odo.Value(), ss.m.reading, ss.m.View())
	}
}

func TestOBDFillsStartAndEndPrompts(t *testing.T) {
	ss := newSession(t)
	ss.withOBD(900, nil)
	ss.deliver(ss.pressCmd("s"))
	if ss.m.odo.Value() != "900" {
		t.Fatalf("start odo = %q", ss.m.odo.Value())
	}
	ss.press("enter")
	if *ss.m.session.StartOdometer != 900 {
		t.Errorf("start odometer = %v", ss.m.session.StartOdometer)
	}
}

func TestEndSessionIsCapitalS(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.press("e") // edit now; with no entries it does nothing
	if ss.m.mode != modeView {
		t.Fatalf("e with no entries: mode %v", ss.m.mode)
	}
	ss.press("S")
	if ss.m.mode != modeEnd {
		t.Fatalf("S: mode %v", ss.m.mode)
	}
	ss.press("enter")
	if ss.m.session != nil {
		t.Error("session should have ended")
	}
}

func TestEditEntry(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.at(30)
	ss.press("d")
	ss.press("tab", "right", "tab")
	ss.typ("Wendys")
	ss.press("tab")
	ss.typ("1010")
	ss.press("tab")
	ss.typ("9.5")
	ss.press("enter")
	orig := ss.m.entries[0]
	ss.s.PutEntry(Entry{ID: orig.ID, SessionID: orig.SessionID, OccurredAt: orig.OccurredAt, Action: orig.Action,
		PayCents: orig.PayCents, Latitude: f(10), Longitude: f(20), Address: sp("1 Main St")}) // data the form can't show
	ss.m.reload()

	ss.at(60)
	ss.press("e")
	if ss.m.editing == nil || ss.m.action != ActionDeliver || ss.m.vendor.Value() != "" || ss.m.pay.Value() != "9.50" {
		t.Fatalf("form not filled from the entry: %+v pay %q", ss.m.editing, ss.m.pay.Value())
	}
	if !strings.Contains(ss.m.View(), "Edit entry") {
		t.Error("title should say Edit")
	}
	// Change pay and the vendor, leave the time alone.
	ss.press("tab", "tab", "tab") // carrier, vendor, odometer... focus odometer
	ss.press("tab")               // pay
	for range ss.m.pay.Value() {
		ss.press("backspace")
	}
	ss.typ("12")
	ss.press("enter")

	if len(ss.m.entries) != 1 {
		t.Fatalf("edit made a new entry: %+v", ss.m.entries)
	}
	got := ss.m.entries[0]
	if got.ID != orig.ID || got.PayCents != 1200 || !got.OccurredAt.Equal(orig.OccurredAt) {
		t.Errorf("edited = %+v", got)
	}
	if got.Latitude == nil || *got.Address != "1 Main St" {
		t.Errorf("position and address lost: %+v", got)
	}
	if ss.m.status != "Entry updated." || ss.m.editing != nil {
		t.Errorf("status %q editing %v", ss.m.status, ss.m.editing)
	}
}

func TestEditShowsDateForOtherDayAndKeepsOBDOut(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.at(30)
	ss.press("p")
	ss.typ("")
	ss.press("enter")
	ss.cur = t0.Add(26 * time.Hour) // next day
	ss.withOBD(9999, nil)
	ss.m.reload()
	ss.press("e")
	if !strings.HasPrefix(ss.m.when.Value(), "2026-10-30 ") {
		t.Errorf("time field = %q", ss.m.when.Value())
	}
	ss.press("esc")
	cmd := ss.pressCmd("e")
	if cmd != nil {
		t.Error("editing should not start an OBD read")
	}
	ss.press("esc")
}

func TestEditCursorStaysOnEditedEntry(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	for _, m := range []int{10, 20, 30} {
		ss.at(m)
		ss.press("p", "enter")
	}
	ss.press("up", "up") // first entry
	ss.at(40)
	ss.press("e", "enter")
	if ss.m.cursor != 0 {
		t.Errorf("cursor = %d, want 0", ss.m.cursor)
	}
}

func TestCancelWithReason(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "p", "enter")
	ss.at(30)
	ss.press("c")
	if ss.m.action != ActionCancel || ss.m.focus != fReason {
		t.Fatalf("action %s focus %v, want cancel on reason", ss.m.action, ss.m.focus)
	}
	if v := ss.m.View(); !strings.Contains(v, "Reason") || !strings.Contains(v, "optional, but worth giving") {
		t.Errorf("no reason row:\n%s", v)
	}
	ss.press("right", "right") // none -> customer -> no-show
	ss.press("enter")
	var got Entry
	for _, e := range ss.m.entries {
		if e.Action == ActionCancel {
			got = e
		}
	}
	if got.Reason == nil || *got.Reason != "no-show" {
		t.Fatalf("entries = %+v", ss.m.entries)
	}
	if v := ss.m.View(); !strings.Contains(v, "(no-show)") {
		t.Errorf("list should show the reason:\n%s", v)
	}
}

func TestCancelWithoutReasonAndOtherHint(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "c", "enter")
	if len(ss.m.entries) != 1 || ss.m.entries[0].Reason != nil {
		t.Fatalf("a reason must be optional: %+v", ss.m.entries)
	}
	ss.press("c")
	for range 6 {
		ss.press("right") // customer, no-show, unavailable, closed, address, other
	}
	if ss.m.reason != "other" || !strings.Contains(ss.m.View(), "say why in Note") {
		t.Errorf("reason %q\n%s", ss.m.reason, ss.m.View())
	}
}

func TestReasonOnlyShownForCancelAndDroppedOnSwitch(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "p")
	if contains2(ss.m.visible(), fReason) {
		t.Error("reason shown on a pickup")
	}
	ss.press("c")
	if !contains2(ss.m.visible(), fReason) {
		t.Error("reason missing on a cancel")
	}
}

func TestEditCanTurnADeliveryIntoACancel(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "d", "enter")
	ss.press("e", "c") // focus is on Action: pick cancel
	ss.press("tab", "right")
	ss.press("enter")
	got := ss.m.entries[0]
	if got.Action != ActionCancel || got.Reason == nil || *got.Reason != "customer" {
		t.Errorf("%+v", got)
	}
}

func TestSessionViewSaysWhatWasLeftOutAsGaps(t *testing.T) {
	ss := newSession(t)
	off := core.GapOff
	ss.m.session = &Session{ID: NewID(), StartedAt: t0, StartOdometer: f(1000)}
	ss.cur = at(240)
	ss.m.entries = []Entry{
		{OccurredAt: at(30), Action: ActionDeliver, Odometer: f(1010), PayCents: 1000},
		{OccurredAt: at(150), Action: ActionPickup, Odometer: f(1040), GapKind: &off},
	}
	if view := ss.m.sessionView(); !strings.Contains(view, "Left out as gaps: 2h 00m, 30.0 mi") {
		t.Errorf("a session with a gap should say what was left out:\n%s", view)
	}
	ss.m.entries[1].GapKind = nil
	if view := ss.m.sessionView(); strings.Contains(view, "Left out") {
		t.Errorf("a session with no gap should not mention one:\n%s", view)
	}
}

func TestSessionViewTotalsWaitingRelocatingAndDelay(t *testing.T) {
	ss := newSession(t)
	waiting, delay := "waiting", "delay"
	ss.m.session = &Session{ID: NewID(), StartedAt: t0}
	ss.cur = at(240)
	ss.m.entries = []Entry{
		{OccurredAt: at(30), Action: ActionPickup, GapKind: &waiting},
		{OccurredAt: at(150), Action: ActionDeliver, GapKind: &delay},
	}
	if view := ss.m.sessionView(); !strings.Contains(view, "Waiting 30m · relocating 0m · delay 2h 00m") || strings.Contains(view, "Left out") {
		t.Errorf("view should total the kinds and leave nothing out:\n%s", view)
	}
}
