package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// deadlineTravel records whether its context had a deadline, and fails or succeeds as told.
type deadlineTravel struct {
	mu          sync.Mutex
	hadDeadline bool
	err         error
	miles       float64
	calls       int
}

func (d *deadlineTravel) Drive(ctx context.Context, from, to Place) (Leg, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, has := ctx.Deadline()
	d.hadDeadline = d.hadDeadline || has
	d.calls++
	if d.err != nil {
		return Leg{}, d.err
	}
	return Leg{Miles: d.miles, Time: time.Duration(d.miles) * time.Minute}, nil
}

func TestALookupWaitingInTheQueueHasNoClockRunning(t *testing.T) {
	d := &deadlineTravel{miles: 5}
	m := newModel(Store{})
	m.travel = d
	m.settings.HomeCity = "Glen Burnie, MD"
	m.routes = []Route{{Pay: 40, Miles: 20, Duration: time.Hour, Deliveries: 2, Origin: "Baltimore, MD"}}
	_ = m.estimateTravel()().(travelMsg)
	if d.hadDeadline {
		t.Error("the lookup is sent with no deadline: the Travel starts its own clock when it has its turn")
	}

	// And Geo starts that clock only once it has the lock, so time spent waiting for it doesn't count.
	old := travelTimeout
	travelTimeout = 60 * time.Millisecond
	defer func() { travelTimeout = old }()
	g := NewGeo("")
	g.load()
	from, to := Place{City: "A, MD"}, Place{City: "B, MD"}
	g.Legs[strings.ToLower(from.String()+" > "+to.String())] = Leg{Miles: 3}
	g.mu.Lock()
	done := make(chan error, 1)
	go func() { _, err := g.Drive(context.Background(), from, to); done <- err }()
	time.Sleep(150 * time.Millisecond) // longer than the timeout, all spent waiting
	g.mu.Unlock()
	if err := <-done; err != nil {
		t.Errorf("a lookup that waited longer than the timeout for its turn failed: %v", err)
	}
}

func TestATimedOutLookupIsTriedAgainAFewTimesThenGivenUp(t *testing.T) {
	d := &deadlineTravel{err: fmt.Errorf("lookup: %w", context.DeadlineExceeded)}
	m := newModel(Store{})
	m.travel = d
	m.settings.HomeCity = "Glen Burnie, MD"
	m.routes = []Route{{Pay: 40, Miles: 20, Duration: time.Hour, Deliveries: 2, Origin: "Towson, MD"}}
	for try := 1; try <= travelRetries; try++ {
		msg := m.estimateTravel()().(travelMsg)
		if retry := m.applyTravel(msg); retry == nil || m.travelWaiting != 1 {
			t.Fatalf("try %d: a timeout should schedule another (waiting %d)", try, m.travelWaiting)
		}
		if !strings.Contains(m.status, "timed out; trying again") || strings.Contains(m.status, "deadline") {
			t.Errorf("try %d: status = %q", try, m.status)
		}
		m.finishTravel()
		if !m.batch.empty() {
			t.Fatalf("try %d: nothing is final yet: %+v", try, m.batch)
		}
		m.travelWaiting-- // the retryMsg arrives
	}
	msg := m.estimateTravel()().(travelMsg)
	if retry := m.applyTravel(msg); retry != nil {
		t.Error("after the last try it should give up")
	}
	m.finishTravel()
	if !strings.Contains(m.status, "couldn't find 1: Towson, MD (timed out)") || strings.Contains(m.status, "deadline") {
		t.Errorf("status = %q", m.status)
	}
	if d.calls != travelRetries+1 {
		t.Errorf("calls = %d, want the first and %d retries", d.calls, travelRetries)
	}
}

func TestTheTravelFoundForAllSetsIsSavedToTheirFilesAtOnceAndSaidSo(t *testing.T) {
	m := viewAllModel(t) // monday: Bowie, Largo; tuesday: Laurel; and something unsaved
	d := &deadlineTravel{miles: 8}
	m.settings.HomeCity = "Glen Burnie, MD"
	m = typeInto(m, "O")
	m.travel = d                                                              // after the question, so the unsaved Reston route isn't looked up too
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}) // the lookups start once it is open
	m = next.(model)
	m = run(m, cmd)
	if d.calls != 3 || m.travelBusy != 0 {
		t.Fatalf("calls %d, busy %d", d.calls, m.travelBusy)
	}
	for _, want := range []string{"looked up the travel to 3 places", "filled in 3 routes", "2 sets (monday, tuesday)", "Saved the travel into 2 sets in"} {
		if !strings.Contains(m.status, want) {
			t.Errorf("the status should say %q: %q", want, m.status)
		}
	}
	if m.mode == modeConfirm {
		t.Errorf("nothing is asked: mode %v, prompt %q", m.mode, m.confirmPrompt)
	}
	if m.dirty() {
		t.Error("lookups are not unsaved edits")
	}
	// Each set's file got its own routes' travel, and not the name of the set.
	monday, err := m.store.Load("monday")
	if err != nil || len(monday) != 2 || monday[0].TravelMiles != 8 || monday[1].TravelMiles != 8 || monday[0].Set != "" {
		t.Errorf("monday = %+v, %v", monday, err)
	}
	if tuesday, _ := m.store.Load("tuesday"); len(tuesday) != 1 || tuesday[0].TravelMiles != 8 {
		t.Errorf("tuesday = %+v", tuesday)
	}
	if !m.viewAll {
		t.Error("still viewing all the sets")
	}
	// It is in the log, so it is not lost when the line is replaced.
	found := false
	for _, e := range m.activity {
		found = found || strings.Contains(e.Text, "Saved the travel into 2 sets")
	}
	if !found {
		t.Errorf("the save is not in the activity log: %+v", m.activity)
	}
}

// travelFormModel is a saved set called monday with one route whose origin has no travel yet, being typed over.
func travelFormModel(t *testing.T) model {
	t.Helper()
	m := newModel(Store{Dir: t.TempDir()})
	m.travel = &deadlineTravel{miles: 8}
	m.settings.HomeCity = "Glen Burnie, MD"
	m.routes = []Route{{Pay: 40, Miles: 20, Duration: time.Hour, Deliveries: 2, Origin: "Towson, MD"}}
	if err := m.saveTo("monday"); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTheTravelFoundForTheOpenSetIsSavedAtOnceEvenWhileTheFormIsOpen(t *testing.T) {
	m := travelFormModel(t)
	m.mode = modeForm // typing a route
	m = run(m, m.estimateTravel())
	if m.mode != modeForm {
		t.Fatalf("mode %v: nothing is asked, so the form is not interrupted", m.mode)
	}
	if got, _ := m.store.Load("monday"); got[0].TravelMiles != 8 || m.dirty() {
		t.Errorf("saved %+v, dirty %v", got[0], m.dirty())
	}
	if !strings.Contains(m.status, `Saved the travel into "monday" in`) || !strings.Contains(plainText(m.lastMessage()), "Saved the travel") {
		t.Errorf("status %q", m.status)
	}
}

func TestTheTravelIsLeftForYouToSaveWhenAutosaveIsOffOrTheSetHasNoNameOrTheSaveFails(t *testing.T) {
	// Autosave turned off: saving is yours.
	m := travelFormModel(t)
	m.autosaveOff = true
	m = run(m, m.estimateTravel())
	if got, _ := m.store.Load("monday"); got[0].TravelMiles != 0 || !strings.Contains(m.status, "w saves it") {
		t.Errorf("autosave off: saved %+v, status %q", got[0], m.status)
	}
	// A set with no name yet has nowhere to save.
	m = travelFormModel(t)
	m.setName = ""
	m = run(m, m.estimateTravel())
	if !strings.Contains(m.status, "w saves it") || strings.Contains(m.status, "Saved the travel") {
		t.Errorf("no name: status %q", m.status)
	}
	// A save that fails says so, and the lookup summary is still there.
	m = travelFormModel(t)
	m.store.Dir = "/proc/picr-cannot-write-here"
	m = run(m, m.estimateTravel())
	if m.err == nil || !strings.Contains(m.err.Error(), "was not saved") || !strings.Contains(m.status, "Travel lookups done") {
		t.Errorf("a failed save: err %v, status %q", m.err, m.status)
	}
}

type nothing struct{}

func TestTheLookupsCanBeWatchedAsTheyFinish(t *testing.T) {
	m := viewAllModel(t)
	m.settings.HomeCity = "Glen Burnie, MD"
	m = typeInto(m, "O")
	m.travel = &deadlineTravel{miles: 8}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = next.(model)
	var msgs []tea.Msg
	for _, msg := range commandMessages(cmd) {
		if tm, ok := msg.(travelMsg); ok {
			msgs = append(msgs, tm)
		}
	}
	if len(msgs) < 3 {
		t.Fatalf("want a lookup command for each of the 3 origins, got %d", len(msgs))
	}
	if len(msgs) != 3 {
		t.Fatalf("%d lookups", len(msgs))
	}
	// Before any has finished the screen says they are under way.
	m.status = ""
	if v := plainText(m.View()); !strings.Contains(v, "Looking up travel: 0 of 3 places done") || !strings.Contains(v, "read-only") {
		t.Errorf("progress should show before the first answer:\n%s", v)
	}
	// Each answer fills its routes in at once and says how far along it is.
	next, _ = m.Update(msgs[0])
	m = next.(model)
	filled := 0
	for _, r := range m.routes {
		if r.TravelMiles > 0 {
			filled++
		}
	}
	if filled == 0 || !strings.Contains(m.status, "(1 of 3 places done)") {
		t.Errorf("filled %d, status %q", filled, m.status)
	}
	// A key press clears the status line but not the progress.
	m = typeInto(m, "j")
	if v := plainText(m.View()); !strings.Contains(v, "Looking up travel: 1 of 3 places done") {
		t.Errorf("the progress line should survive a key press:\n%s", v)
	}
	for _, msg := range msgs[1:] {
		next, _ = m.Update(msg)
		m = next.(model)
	}
	if strings.Contains(plainText(m.View()), "Looking up travel") || !strings.Contains(m.status, "Travel lookups done") {
		t.Errorf("when all are done the summary replaces the progress: %q", m.status)
	}
}

func TestTheFormCannotBeEnteredWhileAllTheSetsAreShown(t *testing.T) {
	m := viewAllModel(t)
	m = typeInto(m, "O")
	m = typeInto(m, "y")
	if cmd := m.enterFormMode(); cmd != nil || m.mode != modeCommand {
		t.Errorf("enterFormMode must leave the command mode: mode %v", m.mode)
	}
	m = typeInto(m, ":")
	m = typeInto(m, "add a route")
	m = press(m, tea.KeyEnter)
	if m.mode != modeCommand || !m.viewAll {
		t.Errorf("the palette's Add a route must not open the form: mode %v", m.mode)
	}
	// Opening a single set brings the form back.
	m = typeInto(m, "o")
	m = press(m, tea.KeyDown)
	m = press(m, tea.KeyEnter)
	if m = typeInto(m, "a"); m.mode != modeForm {
		t.Errorf("after opening one set the form works again: mode %v", m.mode)
	}
}

func TestAQuestionShowsWhatWasJustSaidAboveIt(t *testing.T) {
	m := newModel(Store{})
	m.width = 60
	m.enterCommandMode()
	m.status = info("Travel lookups done: looked up the travel to 3 places and filled in 5 routes in 1 set (testdata/a).")
	m.askConfirm("Save the travel into 1 set? (y/n)", nil)
	view := plainText(m.View())
	if strings.Count(view, "Travel lookups done") != 1 || !strings.Contains(view, "Save the travel into 1 set? (y/n)") {
		t.Fatalf("the summary and the question are both shown, the summary once:\n%s", view)
	}
	lines := strings.Split(strings.TrimRight(view, "\n"), "\n")
	q := -1
	for i, l := range lines {
		if strings.Contains(l, "Save the travel") {
			q = i
		}
	}
	if q < 4 || !strings.Contains(strings.Join(lines[q-3:q], " "), "filled in 5 routes") {
		t.Errorf("the summary sits right above the question, wrapped to the width:\n%s", view)
	}
	if !strings.Contains(strings.Join(lines[:q], "\n"), "answer needed") || strings.Contains(strings.Join(lines[q:], "\n"), "Route") && q > len(lines)-3 {
		t.Errorf("the question is in the input area, above the table:\n%s", view)
	}
	m = typeInto(m, "n")
	if m.footerHeight() != footerLines || strings.Contains(plainText(m.View()), "Travel lookups done") && m.status == "" {
		t.Errorf("after the answer the footer is back to %d lines", footerLines)
	}
}
