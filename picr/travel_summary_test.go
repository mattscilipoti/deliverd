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

func TestTheSummaryAfterAllSetsAreLookedUpOffersToSaveThemToTheirFiles(t *testing.T) {
	m := viewAllModel(t) // monday: Bowie, Largo; tuesday: Laurel; and something unsaved
	d := &deadlineTravel{miles: 8}
	m.travel = d
	m.settings.HomeCity = "Glen Burnie, MD"
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("O")}) // the lookups start with the key
	m = next.(model)
	m = run(m, cmd)
	if d.calls != 3 || m.travelBusy != 0 {
		t.Fatalf("calls %d, busy %d", d.calls, m.travelBusy)
	}
	for _, want := range []string{"looked up the travel to 3 places", "filled in 3 routes", "2 sets (monday, tuesday)"} {
		if !strings.Contains(m.status, want) {
			t.Errorf("the summary should say %q: %q", want, m.status)
		}
	}
	if m.mode != modeConfirm || !strings.Contains(m.confirmPrompt, "Save the travel into 2 sets") {
		t.Fatalf("mode %v, prompt %q", m.mode, m.confirmPrompt)
	}
	if m.dirty() {
		t.Error("lookups are not unsaved edits")
	}
	// No: nothing is written.
	n := m
	n = typeInto(n, "n")
	if got, _ := n.store.Load("monday"); got[0].TravelMiles != 0 {
		t.Errorf("a no must not write: %+v", got[0])
	}
	// Yes: each set's file gets its own routes' travel, and not the name of the set.
	m = typeInto(m, "y")
	monday, err := m.store.Load("monday")
	if err != nil || len(monday) != 2 || monday[0].TravelMiles != 8 || monday[1].TravelMiles != 8 || monday[0].Set != "" {
		t.Errorf("monday = %+v, %v", monday, err)
	}
	if tuesday, _ := m.store.Load("tuesday"); len(tuesday) != 1 || tuesday[0].TravelMiles != 8 {
		t.Errorf("tuesday = %+v", tuesday)
	}
	if !strings.Contains(m.status, "Saved the travel into 2 sets") || !m.viewAll {
		t.Errorf("status %q, still viewing all: %v", m.status, m.viewAll)
	}
}

func TestTheSummaryDoesNotInterruptTheForm(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.travel = &deadlineTravel{miles: 8}
	m.settings.HomeCity = "Glen Burnie, MD"
	m.routes = []Route{{Pay: 40, Miles: 20, Duration: time.Hour, Deliveries: 2, Origin: "Towson, MD"}}
	if err := m.saveTo("monday"); err != nil {
		t.Fatal(err)
	}
	m.mode = modeForm // typing a route
	cmd := m.estimateTravel()
	m = run(m, cmd)
	if m.mode != modeForm || m.offer == nil {
		t.Fatalf("mode %v, offer %v: the question waits for the command mode", m.mode, m.offer)
	}
	m.enterCommandMode()
	next, _ := m.Update(nothing{})
	m = next.(model)
	if m.mode != modeConfirm || !strings.Contains(m.confirmPrompt, `Save the travel into "monday"`) {
		t.Errorf("mode %v, prompt %q", m.mode, m.confirmPrompt)
	}
	m = typeInto(m, "y")
	if got, _ := m.store.Load("monday"); got[0].TravelMiles != 8 || m.dirty() {
		t.Errorf("saved %+v, dirty %v", got[0], m.dirty())
	}
}

type nothing struct{}
