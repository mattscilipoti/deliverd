package recorder

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"obdx/sampling"
	"obdx/store"

	_ "modernc.org/sqlite"
)

// testLatency is the fake adapter's time per request: 60 ms, measured with obdx -capabilities on
// 2026-11-12 (hybrid ECU 60 ms, engine ECU 95 ms mean / 75 ms median, 46 ms inside a fast cycle).
var testLatency = 60 * time.Millisecond

var t0 = time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)

// fakeClock is virtual time: Sleep and the fake car's latency just advance it.
type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time                           { return c.now }
func (c *fakeClock) Sleep(_ context.Context, d time.Duration) { c.now = c.now.Add(d) }

// fakeCar answers like the Prius. Each request costs latency of virtual time.
type fakeCar struct {
	clk     *fakeClock
	latency time.Duration
	awake   func(time.Time) bool
	down    func(time.Time) bool // adapter link gone
	header  string
	sent    []string
	headers int
}

func (f *fakeCar) Send(cmd string, _ time.Duration) (string, error) {
	f.clk.now = f.clk.now.Add(f.latency)
	if f.down != nil && f.down(f.clk.now) {
		return "", errors.New("link lost")
	}
	f.sent = append(f.sent, cmd)
	switch {
	case strings.HasPrefix(cmd, "ATSH"):
		f.header = cmd[4:]
		f.headers++
		return "OK", nil
	case strings.HasPrefix(cmd, "AT"):
		return "OK", nil
	}
	if !f.awake(f.clk.now) {
		return "NO DATA", nil
	}
	from := "7E8"
	if f.header == "7E2" {
		from = "7EA"
	}
	switch {
	case cmd == "03" || cmd == "07" || cmd == "0A":
		return from + " 04 " + fmt.Sprintf("%02X", 0x40+mustHex(cmd)) + " 01 01 33", nil
	case strings.HasPrefix(cmd, "01"):
		return from + " 03 41 " + cmd[2:] + " 7B", nil
	case strings.HasPrefix(cmd, "21"):
		return from + " 07 61 " + cmd[2:] + " 01 02 03 04 05", nil
	}
	return "?", nil
}

func mustHex(s string) int { var n int; fmt.Sscanf(s, "%x", &n); return n }

func (f *fakeCar) Listen(d time.Duration) (string, error) {
	f.clk.now = f.clk.now.Add(d)
	return "611 00 00 00 00 00 04 0A 4C\n611 00 00 00 00 00 04 0A 4C", nil
}

type rig struct {
	rec *Recorder
	car *fakeCar
	clk *fakeClock
	dir string
}

func newRig(t *testing.T, plan sampling.Plan, awake func(time.Time) bool) *rig {
	t.Helper()
	clk := &fakeClock{now: t0}
	car := &fakeCar{clk: clk, latency: testLatency, awake: awake}
	dir := t.TempDir()
	st, err := store.Open(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	rec, err := New(car, st, plan, clk, Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &rig{rec, car, clk, dir}
}

// runFor runs the recorder's loop for d of virtual time.
func (r *rig) runFor(d time.Duration) {
	r.rec.marker(r.clk.now, "recorder-start", "")
	r.rec.state = Watching
	r.rec.initAdapter()
	end := r.clk.now.Add(d)
	for r.clk.now.Before(end) {
		r.clk.Sleep(context.Background(), r.rec.Tick())
	}
}

func (r *rig) db(t *testing.T) *sql.DB {
	t.Helper()
	r.rec.st.Close()
	db, err := sql.Open("sqlite", "file:"+r.rec.st.Path(t0)+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func one(t *testing.T, db *sql.DB, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func always(time.Time) bool { return true }

// The car is awake for an hour on the default plan at the measured request latency.
func TestRecordsTheDefaultPlan(t *testing.T) {
	r := newRig(t, sampling.Default(), func(n time.Time) bool { return n.After(t0.Add(10 * time.Second)) })
	r.runFor(time.Hour)
	db := r.db(t)
	id := func(n string) int { i, _ := store.ChannelID(n); return i }
	coolant := one(t, db, `SELECT COUNT(*) FROM raw WHERE ch=?`, id("coolant"))
	t.Logf("coolant rows in an hour: %d; skipped %v; misses %v; header switches %d", coolant, r.rec.stats.Skipped, r.rec.stats.Misses, r.car.headers)
	if coolant < 3580 { // nearly every one of 3,597 one-second slots
		t.Errorf("coolant rows = %d, want nearly all of 3,597", coolant)
	}
	if one(t, db, `SELECT COUNT(*) FROM sessions WHERE end_ts IS NULL`) != 1 || one(t, db, `SELECT COUNT(*) FROM sessions`) != 1 {
		t.Error("want exactly one open session")
	}
	// the cold start is caught within a few seconds of the ECU waking
	first := one(t, db, `SELECT MIN(ts) FROM raw WHERE ch=?`, id("coolant"))
	if lag := first - t0.Add(10*time.Second).UnixMilli(); lag < 0 || lag > 4000 {
		t.Errorf("first reading %d ms after wake", lag)
	}
	for _, n := range []string{"odometer", "dtc_stored", "dtc_pending", "dtc_permanent", "hv_2101", "ambient"} {
		if one(t, db, `SELECT COUNT(*) FROM raw WHERE ch=?`, id(n)) == 0 {
			t.Errorf("no raw rows for %s", n)
		}
	}
	if v := one(t, db, `SELECT value FROM decoded WHERE ch=?`, id("odometer")); v != 264780 {
		t.Errorf("odometer = %d", v)
	}
	if one(t, db, `SELECT COUNT(*) FROM decoded WHERE ch=?`, id("hv_2101")) != 0 {
		t.Error("hv blocks must stay raw only")
	}
}

func TestSessionEndsWhenEngineSilent(t *testing.T) {
	off := t0.Add(10 * time.Minute)
	r := newRig(t, sampling.Default(), func(n time.Time) bool { return n.Before(off) })
	r.runFor(20 * time.Minute)
	if r.rec.State() != Watching {
		t.Errorf("state = %s", r.rec.State())
	}
	db := r.db(t)
	end := one(t, db, `SELECT end_ts FROM sessions`)
	if d := off.UnixMilli() - end; d < 0 || d > 2000 {
		t.Errorf("session ended %d ms before the car went quiet; want within 2 s", d)
	}
	if one(t, db, `SELECT COUNT(*) FROM markers WHERE kind='session-end'`) != 1 {
		t.Error("session-end marker missing")
	}
}

func TestLinkLossAndRecovery(t *testing.T) {
	r := newRig(t, sampling.Default(), always)
	gap0, gap1 := t0.Add(5*time.Minute), t0.Add(7*time.Minute)
	r.car.down = func(n time.Time) bool { return n.After(gap0) && n.Before(gap1) }
	r.rec.reconnect = func() (Adapter, error) { return r.car, nil }
	r.runFor(15 * time.Minute)
	db := r.db(t)
	for _, k := range []string{"adapter-lost", "adapter-regained"} {
		if one(t, db, `SELECT COUNT(*) FROM markers WHERE kind=?`, k) != 1 {
			t.Errorf("want one %s marker", k)
		}
	}
	if one(t, db, `SELECT COUNT(*) FROM sessions`) != 2 || one(t, db, `SELECT COUNT(*) FROM sessions WHERE end_ts IS NULL`) != 1 {
		t.Error("want a closed session before the loss and an open one after")
	}
}

func TestDoPausesAndResumes(t *testing.T) {
	r := newRig(t, sampling.Default(), always)
	r.rec.state = Watching
	r.rec.initAdapter()
	for i := 0; i < 5; i++ {
		r.clk.Sleep(context.Background(), r.rec.Tick())
	}
	done := make(chan error, 1)
	var during State
	var sentBefore int
	go func() {
		done <- r.rec.Do(context.Background(), "sweep", func(a Adapter) error {
			during = r.rec.state
			sentBefore = len(r.car.sent)
			a.Send("ATSH7C0", time.Second)
			return nil
		})
	}()
	for len(r.rec.jobs) == 0 {
		time.Sleep(time.Millisecond)
	}
	r.clk.Sleep(context.Background(), r.rec.Tick())
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if during != Paused {
		t.Errorf("state during the job = %s", during)
	}
	if r.rec.State() != Recording || r.rec.header != "" {
		t.Errorf("after: state %s header %q", r.rec.State(), r.rec.header)
	}
	if got := r.car.sent[sentBefore:]; got[0] != "ATSH7C0" || got[1] != "ATAR" {
		t.Errorf("after the job the adapter must be reset with ATAR: %v", got)
	}
	db := r.db(t)
	if one(t, db, `SELECT COUNT(*) FROM markers WHERE kind IN ('paused','resumed')`) != 2 {
		t.Error("want paused and resumed markers")
	}
}

func TestRefusesUnsafeRequests(t *testing.T) {
	for _, req := range []string{"04", "14", "2701", "2E", "2F", "10"} {
		if checkRequest(sampling.Channel{Name: "x", Kind: sampling.KindPID, Request: req}) == nil {
			t.Errorf("request %s should be refused", req)
		}
	}
	for _, req := range []string{"0105", "03", "07", "0A", "2101"} {
		if err := checkRequest(sampling.Channel{Name: "x", Kind: sampling.KindPID, Request: req}); err != nil {
			t.Errorf("request %s refused: %v", req, err)
		}
	}
}

func TestResponder(t *testing.T) {
	for h, want := range map[string]string{"7DF": "7E8", "7E0": "7E8", "7E2": "7EA"} {
		if got := responder(h); got != want {
			t.Errorf("responder(%s) = %s", h, got)
		}
	}
}
