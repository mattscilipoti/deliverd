package ctl

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"obdx/recorder"
)

type fakeAd struct {
	mu   sync.Mutex
	sent []string
}

func (f *fakeAd) Send(cmd string, _ time.Duration) (string, error) {
	f.mu.Lock()
	f.sent = append(f.sent, cmd)
	f.mu.Unlock()
	if cmd == "BOOM" {
		return "", errors.New("write failed: Not connected")
	}
	return "REPLY " + cmd, nil
}
func (f *fakeAd) Listen(d time.Duration) (string, error) { return "FRAMES", nil }

// fakeHost runs jobs one at a time like the recorder does, and records what happened around them.
type fakeHost struct {
	ad      recorder.Adapter
	mu      sync.Mutex // one turn at a time
	events  []string
	marks   []string
	wakes   int
	boosts  [][2]time.Duration
	cleared int
}

func (h *fakeHost) Do(ctx context.Context, reason string, fn func(recorder.Adapter) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, "paused "+reason)
	err := fn(h.ad)
	h.events = append(h.events, "resumed "+reason)
	return err
}
func (h *fakeHost) BoostOdometer(every, ttl time.Duration) {
	h.boosts = append(h.boosts, [2]time.Duration{every, ttl})
}
func (h *fakeHost) ClearBoost()             { h.cleared++ }
func (h *fakeHost) Wake()                   { h.wakes++ }
func (h *fakeHost) Mark(l string)           { h.marks = append(h.marks, l) }
func (h *fakeHost) Status() recorder.Status { return recorder.Status{Volts: 12.5} }

func start(t *testing.T, h Host) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ctl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { Serve(ctx, SocketPath(dir), h, nil); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(SocketPath(dir)); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return dir
}

func TestTurnForwardsCommandsAndPauses(t *testing.T) {
	ad := &fakeAd{}
	h := &fakeHost{ad: ad}
	dir := start(t, h)
	cl, err := Dial(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := cl.Begin("sweep", 2*time.Second); err != nil {
		t.Fatal(err)
	}
	if txt, err := cl.Send("atsh7e2", time.Second); err != nil || txt != "REPLY ATSH7E2" {
		t.Errorf("send: %q %v", txt, err)
	}
	if txt, err := cl.Send("2161", time.Second); err != nil || txt != "REPLY 2161" {
		t.Errorf("send: %q %v", txt, err)
	}
	if txt, err := cl.Listen(time.Second); err != nil || txt != "FRAMES" {
		t.Errorf("listen: %q %v", txt, err)
	}
	cl.End()
	time.Sleep(50 * time.Millisecond)
	h.mu.Lock()
	defer h.mu.Unlock()
	if strings.Join(h.events, ",") != "paused sweep,resumed sweep" {
		t.Errorf("events %v", h.events)
	}
}

func TestRefusesWhatCouldChangeTheCar(t *testing.T) {
	for _, bad := range []string{"04", "14", "1003", "11 01", "2701", "2E1234", "ATZ", "ATWS", "ATD", "ATSP6", "ATPP FF SV 00", "", "hello", "01 0C ZZ"} {
		if Allowed(bad) == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
	for _, ok := range []string{"0100", "0105", "03", "07", "0A", "2161", "22F190", "1A87", "09 02", "ATSH7E2", "ATCRA611", "ATRV", "ATDP", "ATAR", "ATMA", "ATH1", "atst64"} {
		if err := Allowed(ok); err != nil {
			t.Errorf("%q should pass: %v", ok, err)
		}
	}
	ad := &fakeAd{}
	dir := start(t, &fakeHost{ad: ad})
	cl, _ := Dial(dir)
	if err := cl.Begin("t", time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Send("04", time.Second); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("clear-codes request: %v", err)
	}
	cl.End()
	if len(ad.sent) != 0 {
		t.Errorf("a refused request reached the adapter: %v", ad.sent)
	}
}

func TestHangUpEndsTheTurn(t *testing.T) {
	h := &fakeHost{ad: &fakeAd{}}
	dir := start(t, h)
	cl, _ := Dial(dir)
	if err := cl.Begin("probe", time.Second); err != nil {
		t.Fatal(err)
	}
	cl.c.Close() // the tool died
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		h.mu.Lock()
		n := len(h.events)
		h.mu.Unlock()
		if n == 2 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("the recorder was not released after the client hung up")
}

func TestNoAdapterLinkIsReportedNotHung(t *testing.T) {
	dir := start(t, &fakeHost{ad: nil})
	cl, _ := Dial(dir)
	err := cl.Begin("probe", 2*time.Second)
	if err == nil || !strings.Contains(err.Error(), "no adapter link") {
		t.Errorf("got %v", err)
	}
}

func TestSecondToolWaitsItsTurn(t *testing.T) {
	h := &fakeHost{ad: &fakeAd{}}
	dir := start(t, h)
	a, _ := Dial(dir)
	b, _ := Dial(dir)
	if err := a.Begin("first", time.Second); err != nil {
		t.Fatal(err)
	}
	got := make(chan error, 1)
	go func() { got <- b.Begin("second", 5*time.Second) }()
	select {
	case <-got:
		t.Fatal("the second tool got the adapter while the first still had it")
	case <-time.After(200 * time.Millisecond):
	}
	a.End()
	if err := <-got; err != nil {
		t.Errorf("second: %v", err)
	}
	b.End()
}

func TestWakeMarkStatusNeedNoTurn(t *testing.T) {
	h := &fakeHost{ad: &fakeAd{}}
	dir := start(t, h)
	for _, op := range [][2]string{{"wake", ""}, {"mark", "hello"}} {
		cl, _ := Dial(dir)
		if _, err := cl.Simple(op[0], op[1]); err != nil {
			t.Errorf("%s: %v", op[0], err)
		}
	}
	cl, _ := Dial(dir)
	if txt, err := cl.Simple("status", ""); err != nil || !strings.Contains(txt, "12.5") {
		t.Errorf("status %q %v", txt, err)
	}
	cl, _ = Dial(dir)
	if _, err := cl.Simple("mark", " "); err == nil {
		t.Error("an empty mark label must be refused")
	}
	if h.wakes != 1 || len(h.marks) != 1 || h.marks[0] != "hello" {
		t.Errorf("wakes %d marks %v", h.wakes, h.marks)
	}
}

func TestSocketIsPrivateAndNoRecorderIsReported(t *testing.T) {
	dir := start(t, &fakeHost{ad: &fakeAd{}})
	fi, err := os.Stat(SocketPath(dir))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("socket mode %v %v", fi, err)
	}
	if _, err := Dial(filepath.Join(dir, "nowhere")); !errors.Is(err, ErrNoRecorder) {
		t.Errorf("got %v", err)
	}
}

func TestIsInitIsExactlyWhatTheServerRefuses(t *testing.T) {
	for _, c := range []string{"ATZ", "atz", "ATSP6", "ATSP 0"} {
		if !IsInit(c) || Allowed(c) == nil {
			t.Errorf("%q: should be skipped by the client and refused by the server", c)
		}
	}
	for _, c := range []string{"ATE0", "ATL0", "ATH1", "ATSH7E2", "ATRV", "0105"} {
		if IsInit(c) {
			t.Errorf("%q must be forwarded", c)
		}
	}
}

func TestOdoFastAndNormal(t *testing.T) {
	h := &fakeHost{ad: &fakeAd{}}
	dir := start(t, h)
	cl, _ := Dial(dir)
	if err := cl.OdoFast(90*time.Second, 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	cl, _ = Dial(dir)
	if err := cl.OdoFast(45*time.Second, 2*time.Hour); err != nil { // the largest ttl and a changed interval
		t.Fatal(err)
	}
	cl, _ = Dial(dir)
	if err := cl.OdoNormal(); err != nil {
		t.Fatal(err)
	}
	if len(h.boosts) != 2 || h.boosts[0] != [2]time.Duration{90 * time.Second, 30 * time.Minute} || h.boosts[1] != [2]time.Duration{45 * time.Second, 2 * time.Hour} {
		t.Errorf("boosts %v", h.boosts)
	}
	if h.cleared != 1 {
		t.Errorf("cleared %d times", h.cleared)
	}
}

// The wire format is fixed by the client (triplog): raw JSON lines, so test those exactly.
func TestOdoFastWireFormatAndRejects(t *testing.T) {
	h := &fakeHost{ad: &fakeAd{}}
	dir := start(t, h)
	send := func(line string) string {
		c, err := net.Dial("unix", SocketPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		fmt.Fprintln(c, line)
		out, _ := bufio.NewReader(c).ReadString('\n')
		return strings.TrimSpace(out)
	}
	if got := send(`{"op":"odo-fast","ms":90000,"ttl_s":1800}`); got != `{"ok":true}` {
		t.Errorf("odo-fast reply %s", got)
	}
	if got := send(`{"op":"odo-normal"}`); got != `{"ok":true}` {
		t.Errorf("odo-normal reply %s", got)
	}
	before := len(h.boosts)
	for name, line := range map[string]string{
		"ms too small":  `{"op":"odo-fast","ms":29999,"ttl_s":1800}`,
		"ms missing":    `{"op":"odo-fast","ttl_s":1800}`,
		"ttl zero":      `{"op":"odo-fast","ms":90000,"ttl_s":0}`,
		"ttl missing":   `{"op":"odo-fast","ms":90000}`,
		"ttl negative":  `{"op":"odo-fast","ms":90000,"ttl_s":-5}`,
		"ttl over 7200": `{"op":"odo-fast","ms":90000,"ttl_s":7201}`,
	} {
		if got := send(line); !strings.Contains(got, `"err":"odo-fast:`) || strings.Contains(got, `"ok":true`) {
			t.Errorf("%s: reply %s", name, got)
		}
	}
	if got := send(`{"op":"odo-fast","ms":30000,"ttl_s":7200}`); got != `{"ok":true}` {
		t.Errorf("the limits themselves are allowed: %s", got)
	}
	if len(h.boosts) != before+1 {
		t.Errorf("a rejected request must not reach the recorder: %v", h.boosts)
	}
}
