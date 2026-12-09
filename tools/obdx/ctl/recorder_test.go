package ctl

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"obdx/recorder"
	"obdx/sampling"
	"obdx/store"
)

type quietAd struct{ sent []string }

func (q *quietAd) Send(cmd string, _ time.Duration) (string, error) {
	q.sent = append(q.sent, cmd)
	if cmd == "ATRV" {
		return "12.5V", nil
	}
	return "OK", nil
}
func (q *quietAd) Listen(d time.Duration) (string, error) {
	time.Sleep(20 * time.Millisecond)
	return "", nil
}

// With the real recorder behind the socket, a borrowed turn pauses it, writes the paused and
// resumed markers, and the recorder carries on afterwards.
func TestRealRecorderPausesForATurn(t *testing.T) {
	dir, _ := os.MkdirTemp("", "ctlrec")
	defer os.RemoveAll(dir)
	st, err := store.Open(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	ad := &quietAd{}
	rec, err := recorder.New(ad, st, sampling.Default(), recorder.RealClock{}, recorder.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- rec.Run(ctx) }()
	srvDone := make(chan struct{})
	go func() { Serve(ctx, SocketPath(dir), rec, nil); close(srvDone) }()
	for i := 0; i < 200; i++ {
		if _, err := os.Stat(SocketPath(dir)); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cl, err := Dial(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := cl.Begin("test turn", 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if txt, err := cl.Send("ATRV", time.Second); err != nil || txt != "12.5V" {
		t.Errorf("send through the real recorder: %q %v", txt, err)
	}
	cl.End()
	time.Sleep(100 * time.Millisecond)
	cancel()
	<-runDone
	<-srvDone
	st2, err := store.Report(dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(st2, "paused") || !strings.Contains(st2, "resumed") || !strings.Contains(st2, "test turn") {
		t.Errorf("paused/resumed markers missing:\n%s", st2)
	}
	if _, err := os.Stat(SocketPath(dir)); err == nil {
		t.Error("the socket file should be removed when the recorder stops")
	}
}
