package main

import (
	"errors"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestWhatTheAppSaysIsKeptInTheActivityLogAndSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	m := newModel(Store{Dir: dir})
	m.now = func() time.Time { return posted }
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2}}
	m.enterCommandMode()
	m = typeInto(m, "3") // the Working tab: nothing said
	if len(m.activity) != 0 {
		t.Fatalf("a key that says nothing logs nothing: %+v", m.activity)
	}
	m = typeInto(m, "r")
	m = typeInto(m, "r")
	m = typeInto(m, "n")
	m = press(m, tea.KeyCtrlA)
	m = press(m, tea.KeyCtrlA)
	if len(m.activity) == 0 || !strings.Contains(m.activity[len(m.activity)-1].Text, "Autosave on") {
		t.Fatalf("what was said is logged: %+v", m.activity)
	}
	logged := len(m.activity)
	again := newModel(Store{Dir: dir})
	if len(again.activity) != logged || again.activity[logged-1].Text != m.activity[logged-1].Text {
		t.Errorf("the log is read back: %d of %d", len(again.activity), logged)
	}
	if again.unreadActivity() != 0 {
		t.Errorf("what was said last time is not unread: %d", again.unreadActivity())
	}
	if !again.activity[0].At.Equal(posted) {
		t.Errorf("the time is kept: %v", again.activity[0].At)
	}
	// The same words said twice are two events.
	m.status = ""
	before := len(m.activity)
	m = press(m, tea.KeyCtrlA)
	m = press(m, tea.KeyCtrlA)
	if len(m.activity) != before+2 {
		t.Errorf("each time counts: %d, want %d", len(m.activity), before+2)
	}
}

func TestFormFeedbackIsShownUnderTheFormAndNotKeptButOtherErrorsAre(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.setFocus(fPay)
	m.inputs[fPay].SetValue("lots")
	m = press(m, tea.KeyEnter) // past Pay with a value that does not read
	if m.err == nil {
		t.Fatal("pay does not read")
	}
	view := plainText(m.View())
	feedback := strings.Index(view, "pay must be")
	if feedback < 0 || feedback > strings.Index(view, "Routes (") && strings.Contains(view, "Routes (") {
		t.Errorf("the feedback is under the form:\\n%s", view)
	}
	if len(m.activity) != 0 {
		t.Errorf("form feedback is not activity: %+v", m.activity)
	}
	// An error outside the form is activity, and shows as the last message.
	m.enterCommandMode()
	m.err = nil
	n, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}}) // save with no routes: nothing to save
	m = n.(model)
	if m.err == nil || len(m.activity) == 0 || !m.activity[len(m.activity)-1].Bad {
		t.Fatalf("err %v, activity %+v", m.err, m.activity)
	}
	if !strings.Contains(plainText(m.lastMessage()), m.err.Error()) {
		t.Errorf("the error is the last message: %q", plainText(m.lastMessage()))
	}
}

func TestTheLastMessageIsAlwaysShownEvenAfterTheStatusIsCleared(t *testing.T) {
	m := newModel(Store{})
	m.now = func() time.Time { return posted }
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2}}
	m.enterCommandMode()
	m = press(m, tea.KeyCtrlA)
	say := m.status
	if say == "" {
		t.Fatal("A says something")
	}
	m = typeInto(m, "j") // a key that says nothing clears the status
	if m.status != "" {
		t.Fatalf("status = %q", m.status)
	}
	if !strings.Contains(plainText(m.lastMessage()), strings.TrimSpace(say)) || !strings.Contains(plainText(m.View()), say) {
		t.Errorf("the line under the panel still says it: %q", plainText(m.lastMessage()))
	}
	m.err = errors.New("x")
	m.mode = modeCommand
	if !strings.Contains(plainText(m.lastMessage()), "x") {
		t.Error("a current error shows over the older message")
	}
	if one := strings.Count(m.lastMessage(), "\n"); one != 0 {
		t.Error("the last message is one line")
	}
}

func TestTheActivityLogIsLimitedSoItStaysQuickToLoad(t *testing.T) {
	oldN, oldB := maxActivity, maxActivityBytes
	maxActivity, maxActivityBytes = 5, 1<<20
	defer func() { maxActivity, maxActivityBytes = oldN, oldB }()
	dir := t.TempDir()
	m := newModel(Store{Dir: dir})
	m.now = func() time.Time { return posted }
	for i := 0; i < 9; i++ {
		m.logActivity("message "+string(rune('a'+i)), false)
	}
	if len(m.activity) != 5 || m.activity[0].Text != "message e" || m.activity[4].Text != "message i" {
		t.Fatalf("kept in memory: %+v", m.activity)
	}
	loaded := (Store{Dir: dir}).LoadActivity() // 9 lines on disk, trimmed to 5 on load
	if len(loaded) != 5 || loaded[0].Text != "message e" {
		t.Fatalf("loaded: %+v", loaded)
	}
	data, _ := os.ReadFile(dir + "/" + activityFile)
	if n := strings.Count(string(data), "\n"); n != 5 {
		t.Errorf("the file was cut back to %d lines, has %d", 5, n)
	}
	// Over the size, however few entries: cut back too.
	maxActivity, maxActivityBytes = 100, 40
	if got := (Store{Dir: dir}).LoadActivity(); len(got) == 0 {
		t.Error("still loads")
	}
	// A broken line is skipped.
	os.WriteFile(dir+"/"+activityFile, []byte("not json\n{\"at\":\"2026-11-02T14:10:00Z\",\"text\":\"ok\"}\n"), 0o644)
	maxActivityBytes = 1 << 20
	if got := (Store{Dir: dir}).LoadActivity(); len(got) != 1 || got[0].Text != "ok" {
		t.Errorf("loaded: %+v", got)
	}
}

func TestTheActivityTabListsMessagesNewestFirstWithCountsAndScrolls(t *testing.T) {
	m := newModel(Store{})
	m.now = func() time.Time { return posted }
	m.height = 49
	m.panelTab = tabActivity
	for _, w := range []string{"first", "second", "third"} {
		m.logActivity(w, false)
	}
	lines := m.panelLines()
	if len(lines) != 3 || !strings.Contains(plainText(lines[0]), "third") || !strings.Contains(plainText(lines[2]), "first") {
		t.Errorf("newest first: %q", lines)
	}
	if !strings.Contains(plainText(m.panelStrip(8)), "Activity ·3") {
		t.Errorf("the strip shows the count: %q", plainText(m.panelStrip(8)))
	}
	for i := 0; i < 20; i++ {
		m.logActivity("more", false)
	}
	m.enterCommandMode()
	m = press(m, tea.KeyPgDown)
	if m.panelTop != 8 || !strings.Contains(plainText(m.panelStrip(8)), "lines 9-16 of 23") {
		t.Errorf("PgDn scrolls a page: top %d, strip %q", m.panelTop, plainText(m.panelStrip(8)))
	}
	m = press(m, tea.KeyPgDown)
	m = press(m, tea.KeyPgDown)
	m = press(m, tea.KeyPgDown)
	if m.panelTop != 15 {
		t.Errorf("it stops at the end: %d", m.panelTop)
	}
	m = press(m, tea.KeyPgUp)
	if m.panelTop != 7 {
		t.Errorf("PgUp goes back a page: %d", m.panelTop)
	}
}

func TestTheLineUnderThePanelStartsWithTheInformationMarkAndNeedsNoTextLabel(t *testing.T) {
	m := newModel(Store{})
	if m.lastMessage() != "" {
		t.Errorf("with nothing said there is no line: %q", plainText(m.lastMessage()))
	}
	m.status = info("Saved \"20261118\"")
	if got := plainText(m.lastMessage()); !strings.HasPrefix(got, InfoMark) || !strings.Contains(got, "Saved \"20261118\"") || strings.Contains(got, "Last message") {
		t.Errorf("a fresh message: %q", got)
	}
	// A message with no mark of its own gets one: the mark is the label.
	m.status = "Cancelled"
	if got := plainText(m.lastMessage()); !strings.HasPrefix(got, InfoMark) || !strings.Contains(got, "Cancelled") {
		t.Errorf("a message without a mark: %q", got)
	}
	// Once the status is gone, the newest entry of the log stays, with the time it was said, after the mark.
	m.logActivity("Cancelled", false)
	m.status = ""
	if got := plainText(m.lastMessage()); !strings.HasPrefix(got, InfoMark) || !strings.Contains(got, "Cancelled") {
		t.Errorf("the newest log entry: %q", got)
	}
	// An error is not information: red, with no mark.
	m.err = errors.New("pay must be a dollar amount")
	m.mode = modeCommand
	if got := plainText(m.lastMessage()); strings.HasPrefix(got, InfoMark) || !strings.Contains(got, "pay must be") {
		t.Errorf("an error: %q", got)
	}
}

func TestInformationalLinesAreABlueMarkFollowedByTextThatIsNotDim(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(profile)
	blue := infoStyle.Render(InfoMark + " ")
	m := newModel(Store{})
	placeholder := m.tableIn(0)
	if !strings.Contains(placeholder, blue) || strings.Contains(placeholder, "\x1b[2m") || !strings.Contains(plainText(placeholder), "No routes yet. Enter one above to compare.") {
		t.Errorf("the empty-table hint: %q", placeholder)
	}
	// What the app just said: the mark (added when the message has none), then the message in its own colour (green
	// for what was done), never dim.
	for _, say := range []string{info("Gas price: $4.09"), "Saved \"20261118\""} {
		m.status = say
		line := m.lastMessage()
		after := strings.SplitN(line, blue, 2)
		if len(after) != 2 || strings.Contains(after[1], "\x1b[2m") || !strings.Contains(after[1], "\x1b[1;32m") {
			t.Errorf("%q: %q", say, line)
		}
	}
	// The newest log entry once the status is gone: the mark, the time dim, the text itself normal (it comes straight
	// after the end of the dim time, with no dim of its own).
	m.status = ""
	m.logActivity("Cancelled", false)
	line := m.lastMessage()
	if !strings.Contains(line, blue) || !strings.HasSuffix(line, "\x1b[0mCancelled") {
		t.Errorf("the log entry: %q", line)
	}
}
