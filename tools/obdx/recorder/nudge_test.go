package recorder

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"obdx/sampling"
	"obdx/store"
)

type calmAd struct{}

func (calmAd) Send(cmd string, _ time.Duration) (string, error) { return "OK", nil }
func (calmAd) Listen(d time.Duration) (string, error) {
	time.Sleep(10 * time.Millisecond)
	return "", nil
}

// While searching with a long back-off, Wake (the screen's w key or SIGUSR1) must make the
// recorder look again at once, not when the back-off ends.
func TestWakeCutsALongBackOffShort(t *testing.T) {
	st, err := store.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	var tries atomic.Int32
	reconnect := func() (Adapter, error) {
		if tries.Add(1) == 1 {
			return nil, context.DeadlineExceeded // the first look fails (the app holds the adapter)
		}
		return calmAd{}, nil
	}
	rec, err := New(nil, st, sampling.Default(), RealClock{}, Config{Ladder: []time.Duration{time.Hour}}, reconnect)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- rec.Run(ctx) }()
	deadline := time.Now().Add(3 * time.Second)
	for tries.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if tries.Load() != 1 {
		t.Fatal("the first connection attempt never happened")
	}
	time.Sleep(100 * time.Millisecond) // now sleeping out an hour
	rec.Wake()
	deadline = time.Now().Add(3 * time.Second)
	for tries.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if tries.Load() < 2 {
		t.Error("Wake did not end the one-hour back-off")
	}
	cancel()
	<-done
}

// While a try to reach the adapter is under way (the phone's scan takes seconds), the published status must say so:
// searching, no next-try time. Before, a screen kept the old countdown until the try ended.
func TestStatusSaysATryIsUnderWayWhileItRuns(t *testing.T) {
	st, err := store.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	var rec *Recorder
	var tries atomic.Int32
	var during atomic.Pointer[Status]
	reconnect := func() (Adapter, error) {
		if tries.Add(1) == 2 { // the second try: the first failed, so a next-try time was published before it
			s := rec.Status()
			during.Store(&s)
		}
		return nil, context.DeadlineExceeded
	}
	rec, err = New(nil, st, sampling.Default(), RealClock{}, Config{Ladder: []time.Duration{time.Hour}}, reconnect)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- rec.Run(ctx) }()
	deadline := time.Now().Add(3 * time.Second)
	for tries.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if s := rec.Status(); s.NextSearch.IsZero() {
		t.Fatalf("after a failed try the status should carry the next-try time, got %+v", s.NextSearch)
	}
	rec.Wake() // the second try starts at once
	for tries.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	s := during.Load()
	if s == nil {
		t.Fatal("the second try never ran")
	}
	if s.State != Searching || !s.NextSearch.IsZero() {
		t.Errorf("during a try: state %s, next try %v; want searching with no next-try time", s.State, s.NextSearch)
	}
}
