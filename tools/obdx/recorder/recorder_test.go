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
	clk       *fakeClock
	latency   time.Duration
	awake     func(time.Time) bool
	down      func(time.Time) bool // adapter link gone
	bus       func(time.Time) bool // CAN traffic without the engine ECU answering (a wake burst); awake implies traffic
	idleVolts string               // adapter volts during a burst when the ECU is not awake
	header    string
	sent      []string
	headers   int
}

func (f *fakeCar) Send(cmd string, _ time.Duration) (string, error) {
	f.clk.now = f.clk.now.Add(f.latency)
	if f.down != nil && f.down(f.clk.now) {
		return "", errors.New("link lost")
	}
	f.sent = append(f.sent, cmd)
	switch {
	case cmd == "ATRV":
		if f.busUp(f.clk.now) && f.awake(f.clk.now) {
			return "12.0V", nil
		}
		if f.busUp(f.clk.now) {
			return f.idleVolts + "V", nil
		}
		return "12.7V", nil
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

func (f *fakeCar) busUp(t time.Time) bool {
	return f.awake(t) || (f.bus != nil && f.bus(t))
}

func (f *fakeCar) Listen(d time.Duration) (string, error) {
	f.clk.now = f.clk.now.Add(d)
	if f.down != nil && f.down(f.clk.now) {
		return "", errors.New("link lost")
	}
	if !f.busUp(f.clk.now) {
		return "", nil // a silent bus
	}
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
	car := &fakeCar{clk: clk, latency: testLatency, awake: awake, idleVolts: "12.5"}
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
	r.rec.state = Listening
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
	if coolant < 3560 { // nearly every one of 3,597 one-second slots (the session starts a couple of seconds late)
		t.Errorf("coolant rows = %d, want nearly all of about 3,595", coolant)
	}
	if one(t, db, `SELECT COUNT(*) FROM sessions WHERE end_ts IS NULL`) != 1 || one(t, db, `SELECT COUNT(*) FROM sessions`) != 1 {
		t.Error("want exactly one open session")
	}
	// the cold start is caught within a few seconds of the ECU waking
	first := one(t, db, `SELECT MIN(ts) FROM raw WHERE ch=?`, id("coolant"))
	if lag := first - t0.Add(10*time.Second).UnixMilli(); lag < 0 || lag > 3500 {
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
	if r.rec.State() != Listening {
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
	if one(t, db, `SELECT COUNT(*) FROM summaries WHERE start_ts=(SELECT start_ts FROM sessions)`) != 1 {
		t.Error("no session summary stored at the session end")
	}
	var js string
	if err := db.QueryRow(`SELECT json FROM summaries`).Scan(&js); err != nil || !strings.Contains(js, `"coolant_max_c"`) || !strings.Contains(js, `"duration_s":`) || !strings.Contains(js, `"dtc_stored":["P0133"]`) || !strings.Contains(js, `"coolant_hybrid_max_c"`) {
		t.Errorf("summary = %q (%v)", js, err)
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
	// The first session ends at its last answer, not when the loss was noticed.
	id, _ := store.ChannelID("coolant")
	var end, lastBefore int64
	db.QueryRow(`SELECT end_ts FROM sessions ORDER BY start_ts LIMIT 1`).Scan(&end)
	db.QueryRow(`SELECT MAX(ts) FROM raw WHERE ch=? AND ts<=?`, id, end+1).Scan(&lastBefore)
	if end-lastBefore > 1500 {
		t.Errorf("session 1 ends %d ms after its last coolant reading", end-lastBefore)
	}
}

func TestDoPausesAndResumes(t *testing.T) {
	r := newRig(t, sampling.Default(), always)
	r.rec.state = Listening
	r.rec.initAdapter()
	for i := 0; i < 3; i++ {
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

func TestListeningIsPassiveWhileTheBusIsSilent(t *testing.T) {
	r := newRig(t, sampling.Default(), func(time.Time) bool { return false })
	r.runFor(10 * time.Minute)
	for _, c := range r.car.sent {
		if c != "ATZ" && c != "ATE0" && c != "ATL0" && c != "ATH1" && c != "ATSP6" {
			t.Fatalf("sent %q while the bus was silent; only the init commands are allowed", c)
		}
	}
	if r.rec.State() != Listening {
		t.Errorf("state = %s", r.rec.State())
	}
}

// A short burst of traffic with the ECU asleep and a normal voltage must not provoke any request.
func TestShortBurstIsNotProbed(t *testing.T) {
	r := newRig(t, sampling.Default(), func(time.Time) bool { return false })
	r.car.bus = func(n time.Time) bool {
		return n.After(t0.Add(time.Minute)) && n.Before(t0.Add(time.Minute+12*time.Second))
	}
	r.runFor(5 * time.Minute)
	for _, c := range r.car.sent {
		if strings.HasPrefix(c, "01") || strings.HasPrefix(c, "21") {
			t.Fatalf("probed during a 12 s burst: %q", c)
		}
	}
	db := r.db(t)
	if one(t, db, `SELECT COUNT(*) FROM markers WHERE kind='bus-active'`) != 1 {
		t.Error("the burst should leave one bus-active marker")
	}
	if one(t, db, `SELECT COUNT(*) FROM sessions`) != 0 {
		t.Error("a burst is not a session")
	}
}

// Low voltage on an active bus (ignition on) is probed, but without an answer there is still no session.
func TestIgnitionVoltageProbesButNeedsAnAnswer(t *testing.T) {
	r := newRig(t, sampling.Default(), func(time.Time) bool { return false })
	r.car.idleVolts = "12.0"
	r.car.bus = func(n time.Time) bool {
		return n.After(t0.Add(time.Minute)) && n.Before(t0.Add(time.Minute+30*time.Second))
	}
	r.runFor(3 * time.Minute)
	probed := 0
	for _, c := range r.car.sent {
		if c == "0105" {
			probed++
		}
	}
	if probed == 0 || probed > 7 {
		t.Errorf("probes = %d; want a few, at most one per 5 s over the 30 s burst", probed)
	}
	if one(t, r.db(t), `SELECT COUNT(*) FROM sessions`) != 0 {
		t.Error("no session without an engine ECU answer")
	}
}

func TestSearchBacksOffAndWakeResets(t *testing.T) {
	clk := &fakeClock{now: t0}
	car := &fakeCar{clk: clk, latency: 60 * time.Millisecond, awake: func(time.Time) bool { return false }}
	st, _ := store.Open(t.TempDir(), "test")
	var tries []time.Time
	rec, _ := New(nil, st, sampling.Default(), clk, Config{}, func() (Adapter, error) {
		tries = append(tries, clk.now)
		return nil, errors.New("not in range")
	})
	_ = car
	rec.marker(clk.now, "recorder-start", "")
	rec.state = Searching
	for clk.now.Before(t0.Add(4 * time.Hour)) {
		clk.Sleep(context.Background(), rec.Tick())
	}
	want := []time.Duration{0, 30 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 2 * time.Hour}
	if len(tries) < len(want) {
		t.Fatalf("tries = %d (%v)", len(tries), tries)
	}
	for i := 1; i < len(want); i++ {
		if gap := tries[i].Sub(tries[i-1]); gap < want[i]-2*time.Second || gap > want[i]+2*time.Second {
			t.Errorf("gap before try %d = %s, want about %s", i, gap, want[i])
		}
	}
	n := len(tries)
	rec.Wake()
	clk.Sleep(context.Background(), rec.Tick())
	if len(tries) != n+1 {
		t.Errorf("Wake did not trigger an immediate search")
	}
	if len(tries) > 12 {
		t.Errorf("%d attempts in 4 hours is too many", len(tries))
	}
}

func TestSuspendIsTreatedAsAWake(t *testing.T) {
	r := newRig(t, sampling.Default(), always)
	reconnects := 0
	r.rec.reconnect = func() (Adapter, error) { reconnects++; return r.car, nil }
	r.runFor(2 * time.Minute)
	if r.rec.State() != Recording {
		t.Fatalf("state = %s", r.rec.State())
	}
	r.clk.now = r.clk.now.Add(40 * time.Minute) // the lid was closed
	r.clk.Sleep(context.Background(), r.rec.Tick())
	for i := 0; i < 5; i++ {
		r.clk.Sleep(context.Background(), r.rec.Tick())
	}
	if reconnects == 0 {
		t.Error("after a suspend the recorder should reconnect at once")
	}
	if one(t, r.db(t), `SELECT COUNT(*) FROM markers WHERE kind='resume'`) != 1 {
		t.Error("want one resume marker")
	}
}

func TestTroubleCodesAreReadAgainDuringASession(t *testing.T) {
	plan := sampling.Default()
	plan.Session.IntervalS = 600
	r := newRig(t, plan, always)
	r.rec.cfg.DTCEvery = 10 * time.Minute
	r.runFor(35 * time.Minute)
	id, _ := store.ChannelID("dtc_stored")
	n := one(t, r.db(t), `SELECT COUNT(*) FROM raw WHERE ch=?`, id)
	if n < 4 || n > 5 {
		t.Errorf("dtc_stored rows = %d, want the start read plus one every 10 minutes (4)", n)
	}
}

// The odometer capture blocks requests for about 5 s; it must not land in the first seconds of a session.
func TestOdometerWaitsSoTheStartOfASessionHasNoGap(t *testing.T) {
	r := newRig(t, sampling.Default(), func(n time.Time) bool { return n.After(t0.Add(10 * time.Second)) })
	r.runFor(2 * time.Minute)
	db := r.db(t)
	id, _ := store.ChannelID("coolant")
	rows, _ := db.Query(`SELECT ts FROM raw WHERE ch=? ORDER BY ts`, id)
	defer rows.Close()
	var prev, start int64
	var firstGapAt int64
	for rows.Next() {
		var ts int64
		rows.Scan(&ts)
		if start == 0 {
			start = ts
		}
		if prev != 0 && ts-prev > 1500 && firstGapAt == 0 {
			firstGapAt = ts - start
		}
		prev = ts
	}
	if firstGapAt == 0 || firstGapAt < 25000 {
		t.Errorf("first gap in the fast series at %d ms into the session; want one around 30 s (the odometer capture), none before 25 s", firstGapAt)
	}
	if oid, _ := store.ChannelID("odometer"); one(t, db, `SELECT COUNT(*) FROM raw WHERE ch=?`, oid) != 1 {
		t.Error("the odometer should still be read once")
	}
}

func TestBusSilentMarkerRecordsTheBurstLength(t *testing.T) {
	r := newRig(t, sampling.Default(), func(time.Time) bool { return false })
	r.car.bus = func(n time.Time) bool {
		return n.After(t0.Add(time.Minute)) && n.Before(t0.Add(time.Minute+12*time.Second))
	}
	r.runFor(3 * time.Minute)
	var detail string
	r.db(t).QueryRow(`SELECT detail FROM markers WHERE kind='bus-silent'`).Scan(&detail)
	if !strings.HasPrefix(detail, "active for 1") { // 10 to 13 s
		t.Errorf("bus-silent detail = %q", detail)
	}
}

func TestMarksAreStoredWithTheirOwnTimeAndStatusShowsValues(t *testing.T) {
	r := newRig(t, sampling.Default(), func(n time.Time) bool { return n.After(t0.Add(10 * time.Second)) })
	r.runFor(20 * time.Second)
	pressed := r.clk.now
	r.rec.Mark("ig-on")
	r.clk.Sleep(context.Background(), 5*time.Second) // the loop writes it a moment later
	r.runFor(5 * time.Second)
	st := r.rec.Status()
	if st.State != Recording || st.SessionStart.IsZero() {
		t.Errorf("status = %+v", st)
	}
	if v, ok := st.Latest["coolant"]; !ok || v.Value != 83 {
		t.Errorf("latest coolant = %+v", st.Latest["coolant"])
	}
	if len(st.Marks) != 1 || st.Marks[0].Label != "ig-on" || !st.Marks[0].At.Equal(pressed) {
		t.Errorf("marks = %+v, pressed at %v", st.Marks, pressed)
	}
	var at int64
	var detail string
	r.db(t).QueryRow(`SELECT ts, detail FROM markers WHERE kind='mark'`).Scan(&at, &detail)
	if detail != "ig-on" || at != pressed.UnixMilli() {
		t.Errorf("stored mark %q at %d, want ig-on at %d", detail, at, pressed.UnixMilli())
	}
}

// While searching, the status says when the next try is due, how many have failed, the wait chosen and the one after it,
// and why; the waits grow with each failure and start over after a wake.
func TestSearchStatusSaysWhenItLooksAgain(t *testing.T) {
	clk := &fakeClock{now: t0}
	st, _ := store.Open(t.TempDir(), "test")
	var tries []time.Time
	rec, _ := New(nil, st, sampling.Default(), clk, Config{}, func() (Adapter, error) {
		tries = append(tries, clk.now)
		return nil, errors.New("not in range")
	})
	rec.state = Searching
	// tickUntil ticks (small steps, so the recorder does not take the gap for a suspend) until n tries have been made.
	tickUntil := func(n int) {
		for i := 0; len(tries) < n && i < 1000; i++ {
			clk.Sleep(context.Background(), rec.Tick())
		}
	}
	check := func(label string, try int, wait, next time.Duration) {
		t.Helper()
		s := rec.Status()
		if s.State != Searching || s.SearchTry != try || s.SearchWait != wait || s.SearchNextWait != next || s.SearchWhy != "not in range" {
			t.Errorf("%s: %+v", label, s)
		}
		if want := tries[len(tries)-1].Add(wait); s.NextSearch.Sub(want) < -time.Second || s.NextSearch.Sub(want) > time.Second {
			t.Errorf("%s: next try at %s, want about %s (last try %s + %s)", label, s.NextSearch, want, tries[len(tries)-1], wait)
		}
	}
	tickUntil(1)
	check("first failure", 1, 30*time.Second, time.Minute)
	tickUntil(2)
	check("second failure", 2, time.Minute, 5*time.Minute)
	rec.Wake()
	clk.Sleep(context.Background(), rec.Tick()) // look now: the waits start over
	if len(tries) != 3 {
		t.Fatalf("Wake made no try: %d", len(tries))
	}
	check("after a wake", 1, 30*time.Second, time.Minute)
}

// A car parked and silent for hours is listened to less and less often, and the first traffic puts the recorder back to
// listening continuously, so the drive's start is missed by no more than the gap in force.
func TestSilentBusBacksOffAndTrafficRestoresIt(t *testing.T) {
	clk := &fakeClock{now: t0}
	wakeAt := t0.Add(45 * time.Minute)
	car := &fakeCar{clk: clk, latency: testLatency, awake: func(n time.Time) bool { return !n.Before(wakeAt) }, idleVolts: "12.5"}
	st, _ := store.Open(t.TempDir(), "test")
	cfg := Config{QuietAfter: 10 * time.Minute, QuietGap: 5 * time.Second, QuietLongAfter: 30 * time.Minute, QuietLongGap: 10 * time.Second}
	rec, _ := New(car, st, sampling.Default(), clk, cfg, nil)
	rec.marker(clk.now, "recorder-start", "")
	rec.state = Listening
	rec.initAdapter()
	var listens []time.Time // when the recorder actually listened: the gaps between them are what matter
	car2 := &listenLog{fakeCar: car, at: &listens}
	rec.ad = car2
	atCheck := map[time.Duration]Status{}
	for clk.now.Before(wakeAt.Add(40 * time.Second)) {
		clk.Sleep(context.Background(), rec.Tick())
		for _, m := range []time.Duration{5 * time.Minute, 20 * time.Minute, 40 * time.Minute} {
			if _, seen := atCheck[m]; !seen && clk.now.Sub(t0) >= m {
				atCheck[m] = rec.Status()
			}
		}
	}
	gapsIn := func(from, to time.Duration) (min, max time.Duration) {
		min = time.Hour
		for i := 1; i < len(listens); i++ {
			if at := listens[i].Sub(t0); at >= from && at < to {
				g := listens[i].Sub(listens[i-1])
				if g < min {
					min = g
				}
				if g > max {
					max = g
				}
			}
		}
		return
	}
	if lo, hi := gapsIn(time.Minute, 9*time.Minute); hi > 2*time.Second {
		t.Errorf("first 10 min: listens %s..%s apart, want back to back", lo, hi)
	}
	if lo, hi := gapsIn(11*time.Minute, 29*time.Minute); lo < 6*time.Second || hi > 9*time.Second { // 1.5 s listen + 5 s gap
		t.Errorf("10 to 30 min: listens %s..%s apart, want about 6.5 s", lo, hi)
	}
	if lo, hi := gapsIn(31*time.Minute, 44*time.Minute); lo < 11*time.Second || hi > 14*time.Second { // 1.5 s listen + 10 s gap
		t.Errorf("after 30 min: listens %s..%s apart, want about 11.5 s", lo, hi)
	}
	if s := atCheck[5*time.Minute]; s.ListenGap != 0 || s.SilentFor < 4*time.Minute {
		t.Errorf("status at 5 min: %+v", s)
	}
	if s := atCheck[20*time.Minute]; s.ListenGap != 5*time.Second || s.NextListen.IsZero() {
		t.Errorf("status at 20 min: gap %s next %v", s.ListenGap, s.NextListen)
	}
	if s := atCheck[40*time.Minute]; s.ListenGap != 10*time.Second {
		t.Errorf("status at 40 min: gap %s", s.ListenGap)
	}
	// The car wakes at 45 min: recording starts within the gap in force (10 s) plus the probe's own time.
	if rec.state != Recording {
		t.Fatalf("state %s after the car woke", rec.state)
	}
	rec.st.Close()
	db, err := sql.Open("sqlite", "file:"+rec.st.Path(t0)+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var start int64
	db.QueryRow(`SELECT start_ts FROM sessions`).Scan(&start)
	if late := time.UnixMilli(start).Sub(wakeAt); late < 0 || late > 15*time.Second {
		t.Errorf("session started %s after the car woke, want within 15 s", late)
	}
}

// listenLog wraps the fake car and notes when each listen happened.
type listenLog struct {
	*fakeCar
	at *[]time.Time
}

func (l *listenLog) Listen(d time.Duration) (string, error) {
	*l.at = append(*l.at, l.fakeCar.clk.now)
	return l.fakeCar.Listen(d)
}

// A session's note says which OBD_dialect (and state of it) recorded it.
func TestSessionNoteCarriesTheDialect(t *testing.T) {
	clk := &fakeClock{now: t0}
	car := &fakeCar{clk: clk, latency: testLatency, awake: always, idleVolts: "12.5"}
	dir := t.TempDir()
	st, err := store.Open(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	rec, err := New(car, st, sampling.Default(), clk, Config{Dialect: "prius-v 0a1b2c3d"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{rec, car, clk, dir}
	r.runFor(5 * time.Minute)
	var note string
	if err := r.db(t).QueryRow(`SELECT note FROM sessions ORDER BY id LIMIT 1`).Scan(&note); err != nil || !strings.Contains(note, "dialect prius-v 0a1b2c3d") {
		t.Fatalf("note %q (%v)", note, err)
	}
}
