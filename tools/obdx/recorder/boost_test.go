package recorder

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"obdx/sampling"
	"obdx/store"
)

// begin starts the loop's state like runFor does, but lets the test act between stretches of time.
func (r *rig) begin() {
	r.rec.marker(r.clk.now, "recorder-start", "")
	r.rec.state = Listening
	r.rec.initAdapter()
}

func (r *rig) advance(d time.Duration) {
	end := r.clk.now.Add(d)
	for r.clk.now.Before(end) {
		r.clk.Sleep(nil, r.rec.Tick())
	}
}

// logs collects the recorder's log lines.
func (r *rig) logs() *[]string {
	var l []string
	r.rec.cfg.Log = func(s string) { l = append(l, s) }
	return &l
}

func (r *rig) odoTimes(t *testing.T) []time.Time {
	t.Helper()
	r.rec.st.Flush()
	id, _ := store.ChannelID("odometer")
	rows, err := r.db(t).Query(`SELECT ts FROM raw WHERE ch=? ORDER BY ts`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []time.Time
	for rows.Next() {
		var ms int64
		rows.Scan(&ms)
		out = append(out, time.UnixMilli(ms))
	}
	return out
}

func carAwakeFrom(s time.Duration) func(time.Time) bool {
	return func(n time.Time) bool { return n.After(t0.Add(s)) }
}

func count(l []string, sub string) int {
	n := 0
	for _, s := range l {
		if strings.Contains(s, sub) {
			n++
		}
	}
	return n
}

func TestBoostReadsTheOdometerAtTheInterval(t *testing.T) {
	r := newRig(t, sampling.Default(), carAwakeFrom(10*time.Second))
	r.begin()
	r.advance(80 * time.Second) // the session's own read at 30 s is done
	if n := len(r.odoTimes(t)); n != 1 {
		t.Fatalf("before the boost the odometer was read %d times, want 1", n)
	}
	start := r.clk.now
	r.rec.BoostOdometer(60*time.Second, 30*time.Minute)
	r.advance(6 * time.Minute)
	ts := r.odoTimes(t)[1:] // the boosted reads
	if len(ts) < 5 || len(ts) > 6 {
		t.Fatalf("%d boosted reads in 6 minutes at 60 s intervals, want 5 or 6: %v", len(ts), ts)
	}
	if first := ts[0].Sub(start); first > 30*time.Second {
		t.Errorf("the first boosted read came %s after the boost; the last read was older than the interval, so it should be at the next passes", first)
	}
	for i := 1; i < len(ts); i++ {
		if d := ts[i].Sub(ts[i-1]); d < 60*time.Second || d > 70*time.Second {
			t.Errorf("reads %d and %d are %s apart, want about 60 s", i-1, i, d)
		}
	}
}

func TestBoostFirstReadIsFreshWhenTheLastIsOld(t *testing.T) {
	r := newRig(t, sampling.Default(), carAwakeFrom(10*time.Second))
	r.begin()
	r.advance(5 * time.Minute) // the last read was at about 40 s: 4 minutes old
	n0 := len(r.odoTimes(t))
	r.rec.BoostOdometer(90*time.Second, 30*time.Minute)
	r.advance(3 * time.Second)
	if n := len(r.odoTimes(t)); n != n0+1 {
		t.Errorf("odometer reads %d, want %d: one read at the next pass", n, n0+1)
	}
}

func TestBoostEndsWhenItsTimeRunsOut(t *testing.T) {
	r := newRig(t, sampling.Default(), carAwakeFrom(10*time.Second))
	logs := r.logs()
	r.begin()
	r.advance(80 * time.Second)
	start := r.clk.now
	r.rec.BoostOdometer(30*time.Second, 3*time.Minute)
	r.advance(10 * time.Minute)
	for _, at := range r.odoTimes(t) {
		if at.After(start.Add(3*time.Minute + 10*time.Second)) {
			t.Errorf("odometer read at %s, %s after the boost ended", at.Format("15:04:05"), at.Sub(start.Add(3*time.Minute)))
		}
	}
	if n := len(r.odoTimes(t)); n < 5 {
		t.Errorf("only %d odometer reads: the boost did not read during its 3 minutes", n)
	}
	r.rec.publish()
	if r.rec.Status().Boosted {
		t.Error("Status still says boosted after the time ran out")
	}
	if count(*logs, "odometer boost started") != 1 || count(*logs, "odometer boost ended: time ran out") != 1 {
		t.Errorf("log: %v", *logs)
	}
}

func TestBoostClearsOnRequest(t *testing.T) {
	r := newRig(t, sampling.Default(), carAwakeFrom(10*time.Second))
	logs := r.logs()
	r.begin()
	r.advance(80 * time.Second)
	r.rec.BoostOdometer(30*time.Second, time.Hour)
	r.advance(2 * time.Minute)
	r.rec.ClearBoost()
	n := len(r.odoTimes(t))
	r.advance(5 * time.Minute)
	if got := len(r.odoTimes(t)); got != n {
		t.Errorf("%d odometer reads after odo-normal, was %d at the time", got, n)
	}
	r.rec.ClearBoost() // clearing twice is harmless and silent
	if count(*logs, "odometer boost ended") != 1 {
		t.Errorf("log: %v", *logs)
	}
}

func TestSessionEndClearsTheBoost(t *testing.T) {
	r := newRig(t, sampling.Default(), func(n time.Time) bool {
		return n.After(t0.Add(10*time.Second)) && n.Before(t0.Add(3*time.Minute)) || n.After(t0.Add(10*time.Minute))
	})
	logs := r.logs()
	r.begin()
	r.advance(80 * time.Second)
	r.rec.BoostOdometer(30*time.Second, 2*time.Hour)
	r.advance(4 * time.Minute) // the car goes quiet at 3 minutes, the session ends about 30 s later
	r.rec.publish()
	if r.rec.Status().Boosted {
		t.Error("the boost survived the end of the session")
	}
	if count(*logs, "odometer boost ended: session ended") != 1 {
		t.Errorf("log: %v", *logs)
	}
	n := len(r.odoTimes(t))
	r.advance(4 * time.Minute) // the car wakes at 10 minutes: a new session, which must not be boosted
	r.advance(80 * time.Second)
	if got := len(r.odoTimes(t)); got > n+1 {
		t.Errorf("%d odometer reads in the next session, want at most its own one (had %d)", got-n, n)
	}
}

func TestNoBoostedReadsWhileListening(t *testing.T) {
	r := newRig(t, sampling.Default(), func(time.Time) bool { return false }) // the car never wakes
	r.begin()
	r.rec.BoostOdometer(30*time.Second, time.Hour)
	r.advance(5 * time.Minute)
	if n := len(r.odoTimes(t)); n != 0 {
		t.Errorf("%d odometer reads while only listening", n)
	}
	for _, c := range r.car.sent {
		if c == "ATCRA611" {
			t.Fatal("the adapter was asked to capture the odometer while nothing was recording")
		}
	}
	if _, on := r.rec.boost(r.clk.now); !on {
		t.Error("listening must not clear a boost that has not run out or been cleared")
	}
}

func TestBoostNeverPutsTheCaptureInTheFirstSecondsOfASession(t *testing.T) {
	r := newRig(t, sampling.Default(), carAwakeFrom(10*time.Second))
	r.begin()
	r.advance(12 * time.Second) // the session has just started
	r.rec.BoostOdometer(30*time.Second, time.Hour)
	r.advance(25 * time.Second)
	if n := len(r.odoTimes(t)); n != 0 {
		t.Errorf("%d odometer reads in the first 37 s of the session; the capture waits for the session's own read at 30 s", n)
	}
	r.advance(30 * time.Second)
	if n := len(r.odoTimes(t)); n < 1 {
		t.Error("the session's own read never happened")
	}
}

func TestBoostRenewalAndStatusAndLogVolume(t *testing.T) {
	r := newRig(t, sampling.Default(), carAwakeFrom(10*time.Second))
	logs := r.logs()
	r.begin()
	r.advance(80 * time.Second)
	now := r.clk.now
	r.rec.BoostOdometer(90*time.Second, 30*time.Minute)
	for i := 0; i < 4; i++ { // a heartbeat every few seconds
		r.advance(5 * time.Second)
		r.rec.BoostOdometer(90*time.Second, 30*time.Minute)
	}
	if count(*logs, "boost started") != 1 || count(*logs, "boost interval changed") != 0 || len(*logs) > 3 {
		t.Errorf("renewals at the same interval must be quiet: %v", *logs)
	}
	r.rec.BoostOdometer(60*time.Second, 10*time.Minute)
	r.advance(time.Second)
	if count(*logs, "boost interval changed") != 1 {
		t.Errorf("a changed interval is logged once: %v", *logs)
	}
	st := r.rec.Status()
	if !st.Boosted || st.BoostEvery != 60*time.Second {
		t.Errorf("status %+v", st)
	}
	if want := now.Add(5*time.Second*4 + 0); st.BoostUntil.Before(want) || st.BoostUntil.After(r.clk.now.Add(10*time.Minute)) {
		t.Errorf("until %s: the renewal replaced the deadline with now + 10 min", st.BoostUntil)
	}
	r.rec.BoostOdometer(0, time.Minute) // invalid values are ignored
	r.rec.BoostOdometer(time.Minute, 0)
	if every, _ := r.rec.boost(r.clk.now); every != 60*time.Second {
		t.Errorf("an invalid request changed the boost to %s", every)
	}
}

// The database says when a boost began, changed and ended, so the 5 s gaps it causes are explained.
func TestBoostIsWrittenToTheDatabaseAsMarkers(t *testing.T) {
	r := newRig(t, sampling.Default(), carAwakeFrom(10*time.Second))
	r.begin()
	r.advance(80 * time.Second)
	r.rec.BoostOdometer(90*time.Second, 5*time.Minute)
	r.advance(5 * time.Second)
	r.rec.BoostOdometer(90*time.Second, 5*time.Minute) // a renewal: no marker
	r.advance(5 * time.Second)
	r.rec.BoostOdometer(60*time.Second, 5*time.Minute)
	r.advance(time.Minute)
	r.rec.ClearBoost()
	r.advance(5 * time.Second)
	r.rec.BoostOdometer(30*time.Second, time.Minute) // runs out
	r.advance(3 * time.Minute)
	r.rec.st.Flush()
	rows, err := r.db(t).Query(`SELECT detail FROM markers WHERE kind='odometer-boost' ORDER BY ts, rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var d string
		rows.Scan(&d)
		got = append(got, d)
	}
	want := []string{"started: every 1m30s for up to 5m0s", "interval changed: every 1m0s (was 1m30s)", "ended: asked to stop", "started: every 30s for up to 1m0s", "ended: time ran out"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("markers:\n got %q\nwant %q", got, want)
	}
}

// A client can tell which database is live: the status carries the recorder's folder.
func TestStatusReportsTheDatabaseFolder(t *testing.T) {
	r := newRig(t, sampling.Default(), carAwakeFrom(10*time.Second))
	r.begin()
	r.advance(3 * time.Second)
	r.rec.publish()
	if got := r.rec.Status().DBDir; got != r.dir || got == "" {
		t.Errorf("DBDir = %q, want %q", got, r.dir)
	}
}

// With no boost the odometer is still read every OdometerEvery, so a session that ends abruptly
// has a recent value, and one more read is tried when the session ends.
func TestOdometerIsReadPeriodicallyAndAtTheEnd(t *testing.T) {
	off := t0.Add(25 * time.Minute)
	r := newRig(t, sampling.Default(), func(n time.Time) bool { return n.Before(off) })
	r.runFor(30 * time.Minute)
	times := r.odoTimes(t)
	// the session's own read (30 s in), then every 10 minutes: 10:30, 20:30 (the car is awake)
	if len(times) < 3 {
		t.Fatalf("odometer rows at %v; want the start read and one every 10 minutes", times)
	}
	for i := 1; i < len(times); i++ {
		if d := times[i].Sub(times[i-1]); d < 9*time.Minute {
			t.Errorf("reads %s apart; want about 10 minutes", d)
		}
	}
}

func TestSummaryReachesTheLastOdometerRead(t *testing.T) {
	off := t0.Add(25 * time.Minute)
	r := newRig(t, sampling.Default(), func(n time.Time) bool { return n.Before(off) })
	r.runFor(30 * time.Minute)
	var js string
	if err := r.db(t).QueryRow(`SELECT json FROM summaries`).Scan(&js); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(js, `"miles":`) {
		t.Errorf("no miles in the summary although the odometer was read several times: %s", js)
	}
}

// The sleep lock is held from the session start to its end, and a refusal is a marker, not a stop.
func TestSleepLockLastsOneSession(t *testing.T) {
	off := t0.Add(10 * time.Minute)
	r := newRig(t, sampling.Default(), func(n time.Time) bool { return n.Before(off) })
	held := 0
	r.rec.cfg.SleepLock = func(string) (func(), error) {
		held++
		return func() { held-- }, nil
	}
	r.begin()
	r.advance(5 * time.Minute)
	if held != 1 {
		t.Errorf("during the session held = %d, want 1", held)
	}
	r.advance(10 * time.Minute)
	if held != 0 {
		t.Errorf("after the session held = %d, want 0 (taken and released once)", held)
	}
}

func TestSleepLockReleasedWhenTheLinkDrops(t *testing.T) {
	r := newRig(t, sampling.Default(), always)
	held := 0
	r.rec.cfg.SleepLock = func(string) (func(), error) { held++; return func() { held-- }, nil }
	r.begin()
	r.advance(3 * time.Minute)
	r.rec.lost(r.clk.now, context.DeadlineExceeded)
	if held != 0 {
		t.Errorf("held = %d after the adapter was lost", held)
	}
}

func TestSleepLockFailureIsAMarker(t *testing.T) {
	r := newRig(t, sampling.Default(), always)
	r.rec.cfg.SleepLock = func(string) (func(), error) { return nil, errors.New("access denied") }
	r.begin()
	r.advance(2 * time.Minute)
	r.rec.st.Flush()
	var n int
	r.db(t).QueryRow(`SELECT COUNT(*) FROM markers WHERE kind='sleep-lock-failed'`).Scan(&n)
	if n != 1 || r.rec.State() != Recording {
		t.Errorf("markers = %d, state = %s; want one marker and still recording", n, r.rec.State())
	}
}

func TestReadOdometerNowReadsOnceAtTheNextPass(t *testing.T) {
	r := newRig(t, sampling.Default(), carAwakeFrom(10*time.Second))
	r.begin()
	r.advance(5 * time.Minute) // the session's read is done; the last read is minutes old
	n0 := len(r.odoTimes(t))
	r.rec.ReadOdometerNow()
	r.advance(3 * time.Second)
	if n := len(r.odoTimes(t)); n != n0+1 {
		t.Fatalf("odometer reads %d, want %d: one read at the next pass", n, n0+1)
	}
	r.advance(time.Minute) // asked once, read once: no boost, no repeat
	if n := len(r.odoTimes(t)); n != n0+1 {
		t.Errorf("odometer reads %d after a minute, want still %d", n, n0+1)
	}
}

func TestReadOdometerNowSkipsWhenTheLastReadIsRecent(t *testing.T) {
	r := newRig(t, sampling.Default(), carAwakeFrom(10*time.Second))
	r.begin()
	r.advance(5 * time.Minute)
	r.rec.ReadOdometerNow()
	r.advance(3 * time.Second)
	n0 := len(r.odoTimes(t))
	r.rec.ReadOdometerNow() // under 10 s after the last read
	r.advance(3 * time.Second)
	if n := len(r.odoTimes(t)); n != n0 {
		t.Errorf("odometer reads %d, want %d: a recent read is as good", n, n0)
	}
}
