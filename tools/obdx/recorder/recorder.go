// Package recorder is the one process that talks to the OBD adapter. It reads the
// channels of a sampling plan on schedule and gives the raw replies to the store
// (see ../DATA-STORE.md). It knows nothing about Bluetooth: it works through the
// Adapter interface and an injectable clock, so the whole loop is tested with a
// fake car.
//
// States: searching (no adapter: reconnecting on a back-off ladder), listening (adapter
// connected, car asleep: the recorder only listens and reads the adapter voltage, sending
// nothing until the bus wakes), recording (the plan runs), and paused (a job from Do has
// the adapter). Only read services are ever sent. See ../DATA-STORE.md and the wake
// experiment in ../OBD-NOTES.md for why listening is passive.
package recorder

import (
	"context"
	"encoding/json"
	"fmt"
	"obdx/decode"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"obdx/elm"
	"obdx/sampling"
	"obdx/store"
	"obdx/summary"
)

// Adapter is the ELM327 link. Errors mean the link is gone (not "NO DATA", which is a reply).
type Adapter interface {
	Send(cmd string, timeout time.Duration) (string, error)
	// Listen runs monitor-all (ATMA) for d and returns the captured frames. No requests can be made meanwhile.
	Listen(d time.Duration) (string, error)
}

// Clock lets tests run a day in a moment.
type Clock interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration)
}

// RealClock is the wall clock.
type RealClock struct{}

// Now strips the monotonic reading so that time spent suspended (laptop lid closed) shows up as a gap.
func (RealClock) Now() time.Time { return time.Now().Round(0) }
func (RealClock) Sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// State of the recorder.
type State string

const (
	Searching State = "searching"
	Listening State = "listening"
	Recording State = "recording"
	Paused    State = "paused"
)

// Config holds the timings; zero values take the defaults.
type Config struct {
	Ladder       []time.Duration // searching: gaps between reconnect attempts, last one repeats (default 30 s, 1 m, 5 m, 15 m, 1 h, 2 h)
	ListenWindow time.Duration   // listening: one passive listen (default 1.5 s)
	ProbeEvery   time.Duration   // listening, bus active: at most one coolant request this often (default 5 s)
	BurstAfter   time.Duration   // listening: probe anyway once the bus has been active this long (default 20 s)
	// Silent-bus back-off (listening): a car asleep for hours is listened to continuously, which keeps the adapter and the phone busy
	// for nothing. After QuietAfter without any bus traffic the recorder listens once every QuietGap instead of back to back, and
	// after QuietLongAfter once every QuietLongGap; any traffic puts it back to continuous. The most a car's start can be missed is
	// the gap in force. Zero QuietAfter turns it off (the default: the laptop recorder listens continuously, as it always has).
	QuietAfter     time.Duration
	QuietGap       time.Duration
	QuietLongAfter time.Duration
	QuietLongGap   time.Duration
	VoltsLow       float64                                      // adapter volts at or below this on an active bus mean ignition on (default 12.25)
	VoltsHigh      float64                                      // at or above this the hybrid system is ready (default 13.5)
	EndAfter       time.Duration                                // recording: no engine reply for this long ends the session (default 30 s)
	FlushEvery     time.Duration                                // commit interval (default 2 s)
	ReplyTimeout   time.Duration                                // per request (default 4 s)
	ListenFor      time.Duration                                // odometer capture (default 4 s)
	DTCEvery       time.Duration                                // recording: re-read trouble codes this often (the plan's session interval_s)
	SleepLock      func(why string) (release func(), err error) // recording: hold the machine awake from session start to end (nil: none)
	OdometerEvery  time.Duration                                // recording: read the odometer again this often (default 10 min), so a session's distance is known even if it ends abruptly; a boost (BoostOdometer) can only make it faster
	OdometerAfter  time.Duration                                // recording: read the odometer this long after the session starts (default 30 s: the capture blocks requests for about 5 s, so not during the first seconds of a cold start)
	Init           []string                                     // adapter start-up commands (default: CAN 11-bit/500k, the Prius; a vehicle profile sets its own)
	Dialect        string                                       // optional: which OBD_dialect (and which state of it) is recording; written into every session's note
	Log            func(string)                                 // optional: one line per state change
}

func (c *Config) defaults() {
	set := func(p *time.Duration, d time.Duration) {
		if *p == 0 {
			*p = d
		}
	}
	if len(c.Ladder) == 0 {
		c.Ladder = []time.Duration{30 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 2 * time.Hour}
	}
	set(&c.ListenWindow, 1500*time.Millisecond)
	set(&c.ProbeEvery, 5*time.Second)
	set(&c.BurstAfter, 20*time.Second)
	set(&c.EndAfter, 30*time.Second)
	set(&c.OdometerAfter, 30*time.Second)
	set(&c.OdometerEvery, 10*time.Minute)
	set(&c.FlushEvery, 2*time.Second)
	set(&c.ReplyTimeout, 4*time.Second)
	set(&c.ListenFor, 4*time.Second)
	if c.VoltsLow == 0 {
		c.VoltsLow = 12.25
	}
	if c.VoltsHigh == 0 {
		c.VoltsHigh = 13.5
	}
	if len(c.Init) == 0 {
		c.Init = initCmds
	}
	if c.Log == nil {
		c.Log = func(string) {}
	}
}

// initCmds start the ELM: reset, echo off, linefeeds off, headers on, protocol 6 (CAN 11/500).
var initCmds = []string{"ATZ", "ATE0", "ATL0", "ATH1", "ATSP6"}

// Stats are counters for status displays and tests.
type Stats struct {
	Reads    map[string]int // readings stored, by channel
	Misses   map[string]int // requests that got no usable reply
	Skipped  map[string]int // scheduled readings dropped because the adapter was behind
	Sessions int
}

// Reading is the newest decoded value of a channel.
type Reading struct {
	Value float64
	Text  string // trouble codes
	At    time.Time
}

// Mark is a note the person made while the recorder ran (a key press on the screen).
type Mark struct {
	At    time.Time
	Label string
}

// Status is a snapshot for a screen: safe to read from another goroutine.
type Status struct {
	State        State
	SessionStart time.Time // zero when no session is open
	BusActive    bool
	Volts        float64 // newest adapter voltage while listening, else the ECU's own (channel "voltage")
	Latest       map[string]Reading
	Reads        int // fast readings stored (coolant)
	Missed       int // requests with no usable reply, plus readings skipped
	Marks        []Mark
	DBDir        string // the folder the recorder writes to (absolute), so a client can tell which database is live
	// Searching: when the recorder will look for the adapter again. The waits grow with each failed try (Config.Ladder: 30 s, 1 m,
	// 5 m, 15 m, 1 h, then 2 h) and start over when the adapter is found or a wake (Wake) asks for a look now.
	// Listening: with the silent-bus back-off, how long the bus has been silent, the gap between listens now (0: continuous) and when
	// the next listen is due.
	SilentFor      time.Duration
	ListenGap      time.Duration
	NextListen     time.Time
	NextSearch     time.Time     // when the next try is due; zero while a try is under way or none has failed yet
	SearchTry      int           // failed tries since the last success or wake
	SearchWait     time.Duration // the wait chosen after the last failed try
	SearchNextWait time.Duration // the wait that will follow if the next try fails too
	SearchMaxWait  time.Duration // the longest wait the ladder reaches (its last step)
	SearchWhy      string        // why the last try failed
	// Odometer boost (BoostOdometer): another program asked for more frequent odometer reads for a while.
	Boosted    bool
	BoostUntil time.Time     // zero when not boosted
	BoostEvery time.Duration // zero when not boosted
}

// markerEv is a database marker queued for the loop to write (the store belongs to the loop's goroutine).
type markerEv struct {
	at           time.Time
	kind, detail string
}

type chanState struct {
	ch       sampling.Channel
	interval time.Duration // 0 for session channels
	next     time.Time
}

type job struct {
	reason string
	fn     func(Adapter) error
	done   chan error
}

// Recorder reads the plan.
type Recorder struct {
	ad        Adapter
	st        *store.Store
	clk       Clock
	cfg       Config
	reconnect func() (Adapter, error) // optional; called while searching

	scheduled []*chanState // fast and slow channels
	session   []sampling.Channel

	state       State
	header      string // header the adapter is currently set to
	lastEngine  time.Time
	lastListen  time.Time
	lastFlush   time.Time
	sessID      int64
	sessStart   time.Time
	nextSearch  time.Time     // zero: try now
	rung        int           // position on the search ladder
	lastTraffic time.Time     // listening: when the bus last carried traffic (or listening began); zero until the first listen
	listenGap   time.Duration // listening: the gap after the last silent listen (0: continuous)
	nextListen  time.Time
	searchWhy   string        // why the last search failed (for the status)
	searchWait  time.Duration // the wait chosen after the last failed search
	busSince    time.Time
	lastProbe   time.Time
	lastDTC     time.Time
	lastTick    time.Time
	lastStatus  time.Time
	odoDue      time.Time   // zero: nothing pending
	lastOdo     time.Time   // when the odometer was last read (or tried): spaces the periodic and boosted reads
	unlock      func()      // releases the sleep lock; nil when none is held
	odoAt       time.Time   // when the newest odometer row was stored: the session summary reaches at least this far
	odoNow      atomic.Bool // set by ReadOdometerNow, cleared by the loop when it reads (or a session starts)
	boostMu     sync.Mutex
	boostEvr    time.Duration // odometer boost: read this often while boostTil is in the future (0: no boost)
	boostTil    time.Time
	latest      map[string]Reading
	recent      []Mark
	adapterV    float64
	markq       chan Mark
	evq         chan markerEv // markers asked for from other goroutines (the boost), written by the loop
	mu          sync.Mutex
	status      Status
	wake        chan struct{}
	kick        chan struct{} // cuts a long sleep short: a wake, a mark or a job is waiting
	jobs        chan job
	stats       Stats
}

// New builds a recorder. The plan must have passed Validate. reconnect may be nil.
func New(ad Adapter, st *store.Store, plan sampling.Plan, clk Clock, cfg Config, reconnect func() (Adapter, error)) (*Recorder, error) {
	if cfg.DTCEvery == 0 && plan.Session.IntervalS > 0 {
		cfg.DTCEvery = time.Duration(plan.Session.IntervalS * float64(time.Second))
	}
	cfg.defaults()
	r := &Recorder{ad: ad, st: st, clk: clk, cfg: cfg, reconnect: reconnect, jobs: make(chan job, 1), wake: make(chan struct{}, 1), kick: make(chan struct{}, 1), markq: make(chan Mark, 64), evq: make(chan markerEv, 64), latest: map[string]Reading{},
		stats: Stats{Reads: map[string]int{}, Misses: map[string]int{}, Skipped: map[string]int{}}}
	add := func(g sampling.Group) error {
		for _, n := range g.Channels {
			c, ok := sampling.Lookup(n)
			if !ok {
				return fmt.Errorf("unknown channel %q", n)
			}
			if err := checkRequest(c); err != nil {
				return err
			}
			r.scheduled = append(r.scheduled, &chanState{ch: c, interval: time.Duration(g.IntervalS * float64(time.Second))})
		}
		return nil
	}
	if err := add(plan.Fast); err != nil {
		return nil, err
	}
	if err := add(plan.Slow); err != nil {
		return nil, err
	}
	for _, n := range plan.Session.Channels {
		c, ok := sampling.Lookup(n)
		if !ok {
			return nil, fmt.Errorf("unknown channel %q", n)
		}
		if err := checkRequest(c); err != nil {
			return nil, err
		}
		r.session = append(r.session, c)
	}
	return r, nil
}

// checkRequest refuses anything but data and trouble-code reads (services 01, 03, 07, 0A, 21).
func checkRequest(c sampling.Channel) error {
	if c.Kind == sampling.KindPassive {
		return nil
	}
	if len(c.Request) < 2 {
		return fmt.Errorf("%s: no request", c.Name)
	}
	switch c.Request[:2] {
	case "01", "03", "07", "0A", "21":
		return nil
	}
	return fmt.Errorf("%s: request %s is not a read-only service", c.Name, c.Request)
}

// State reports the current state.
func (r *Recorder) State() State { return r.state }

// Stats returns the counters (the maps are live: read them from the loop's goroutine or after Run returns).
func (r *Recorder) Stats() Stats { return r.stats }

// Do runs fn with exclusive use of the adapter: normal sampling stops, a paused marker
// is written, fn runs, a resumed marker is written and sampling carries on without
// catching up. Probe, sweep, scan and "read now" go through it. It blocks until fn
// has finished or ctx ends.
func (r *Recorder) Do(ctx context.Context, reason string, fn func(Adapter) error) error {
	j := job{reason, fn, make(chan error, 1)}
	select {
	case r.jobs <- j:
		r.nudge()
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-j.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Wake tells the recorder the laptop just woke or something wants the car looked for now: the
// search back-off starts again from its shortest step. Safe to call from any goroutine
// (the program wires it to SIGUSR1).
func (r *Recorder) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
	r.nudge()
}

// nudge ends the loop's current sleep, so a wake, a mark or a job is not left waiting behind a
// long back-off (up to two hours while searching).
func (r *Recorder) nudge() {
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

// sleep waits d, but a nudge ends it early. Short waits go straight to the clock.
func (r *Recorder) sleep(ctx context.Context, d time.Duration) {
	if d <= time.Second {
		r.clk.Sleep(ctx, d)
		return
	}
	sctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		select {
		case <-r.kick:
			cancel()
		case <-sctx.Done():
		}
		close(done)
	}()
	r.clk.Sleep(sctx, d)
	cancel()
	<-done
}

// Run loops until ctx ends, then writes a stop marker and flushes.
func (r *Recorder) Run(ctx context.Context) error {
	now := r.clk.Now()
	r.marker(now, "recorder-start", "")
	r.lastTick = now
	if r.ad == nil {
		r.state = Searching // no link yet: connect on the first tick
	} else {
		r.state = Listening
		r.lastTraffic = time.Time{}
		if err := r.initAdapter(); err != nil {
			r.lost(r.clk.Now(), err)
		}
	}
	for ctx.Err() == nil {
		d := r.Tick()
		r.sleep(ctx, d)
	}
	r.endSession(r.clk.Now())
	r.drainMarks()
	r.marker(r.clk.Now(), "recorder-stop", "")
	if c, ok := r.ad.(interface{ Close() }); ok {
		c.Close()
	}
	return r.st.Close()
}

func (r *Recorder) marker(t time.Time, kind, detail string) {
	if err := r.st.Marker(t, kind, detail); err != nil {
		// A database error must not stop the recorder; the next Flush retries.
		_ = err
	}
}

func (r *Recorder) initAdapter() error {
	r.header = ""
	for _, c := range r.cfg.Init {
		if _, err := r.ad.Send(c, 8*time.Second); err != nil {
			return err
		}
	}
	return nil
}

// lost handles a link error: end the session, note it, go searching from the first step of the ladder.
func (r *Recorder) lost(now time.Time, err error) {
	r.endSession(now)
	r.release()
	r.marker(now, "adapter-lost", err.Error())
	r.cfg.Log("adapter lost: " + err.Error())
	r.state = Searching
	r.nextSearch = time.Time{} // try again at once, then back off
	r.rung = 0
}

// takeSleepLock keeps the machine from suspending while a session is open: a suspend drops the
// adapter link and ends the record mid-drive. A failure is a marker, never a reason to stop.
func (r *Recorder) takeSleepLock() {
	if r.cfg.SleepLock == nil || r.unlock != nil {
		return
	}
	rel, err := r.cfg.SleepLock("recording a drive")
	if err != nil {
		r.marker(r.clk.Now(), "sleep-lock-failed", err.Error())
		r.cfg.Log("sleep lock failed: " + err.Error())
		return
	}
	r.unlock = rel
	r.cfg.Log("sleep lock held")
}

func (r *Recorder) dropSleepLock() {
	if r.unlock != nil {
		r.unlock()
		r.unlock = nil
		r.cfg.Log("sleep lock released")
	}
}

func (r *Recorder) endSession(now time.Time) {
	r.dropSleepLock()
	r.clearBoost("session ended")
	if r.sessID != 0 {
		r.st.EndSession(r.sessID, r.sessStart, r.lastEngine)
		end := r.lastEngine
		if r.odoAt.After(end) {
			end = r.odoAt // an end-of-session odometer read lands just after the engine went quiet
		}
		r.summarize(r.sessStart, end)
		r.sessID = 0
	}
}

// summarize stores the session's totals (see package summary) so the preventive-info tools read
// one row instead of the readings. A failure is logged and never stops recording.
func (r *Recorder) summarize(start, end time.Time) {
	if !end.After(start) {
		return
	}
	rd, err := store.OpenReader(r.st.Dir(), start)
	if err != nil {
		r.cfg.Log("session summary skipped: " + err.Error())
		return
	}
	defer rd.Close()
	sum, err := summary.Compute(rd, start, end)
	if err == nil {
		if old, _ := rd.Summaries(2); len(old) > 0 { // the newest earlier session, for the change flag
			for _, js := range old {
				var prev summary.Summary
				if json.Unmarshal(js, &prev) == nil && prev.Start.Before(start) {
					summary.MarkChange(&sum, &prev)
					break
				}
			}
		}
		var js []byte
		if js, err = json.Marshal(sum); err == nil {
			err = r.st.PutSummary(start, js)
		}
	}
	if err != nil {
		r.cfg.Log("session summary failed: " + err.Error())
		return
	}
	r.cfg.Log(fmt.Sprintf("session summary stored: %d min, %d engine starts", sum.DurS/60, sum.EngineStarts))
}

// Tick does the work that is due now and returns how long to sleep.
func (r *Recorder) Tick() time.Duration {
	now := r.clk.Now()
	// A long gap between ticks means the machine was suspended: the link is probably dead and
	// the person is probably back, so look for the adapter again from the shortest back-off step.
	if gap := now.Sub(r.lastTick); !r.lastTick.IsZero() && gap > 30*time.Second {
		r.marker(now, "resume", fmt.Sprintf("no tick for %s; treating as a wake", gap.Round(time.Second)))
		r.cfg.Log(fmt.Sprintf("resumed after %s", gap.Round(time.Second)))
		r.resetSearch()
	}
	r.lastTick = now
	r.expireBoost(now)
	select {
	case <-r.wake:
		r.cfg.Log("wake requested")
		r.resetSearch()
	default:
	}
	r.drainMarks()
	select {
	case j := <-r.jobs:
		r.runJob(j)
		return 0
	default:
	}
	if r.state == Recording && now.Sub(r.lastStatus) >= 5*time.Minute {
		if !r.lastStatus.IsZero() {
			r.cfg.Log(fmt.Sprintf("recording: %d fast readings, %d slow, %d missed or skipped so far", r.stats.Reads["coolant"], r.stats.Reads["voltage"], r.sumSkipped()+r.sumMisses()))
		}
		r.lastStatus = now
	}
	var wait time.Duration
	switch r.state {
	case Searching:
		wait = r.tickSearching(now)
	case Listening:
		wait = r.tickListening(now)
	case Recording:
		wait = r.tickRecording(now)
	}
	if now = r.clk.Now(); now.Sub(r.lastFlush) >= r.cfg.FlushEvery {
		r.flush(now)
	}
	if wait > r.cfg.FlushEvery {
		wait = r.cfg.FlushEvery // stay responsive to jobs and shutdown
	}
	r.lastTick = r.clk.Now()
	r.publish()
	return wait
}

// release lets go of a dead link so a reconnect starts clean (only when there is a way to reconnect).
func (r *Recorder) release() {
	if c, ok := r.ad.(interface{ Close() }); ok && r.reconnect != nil {
		c.Close()
		r.ad = nil
	}
}

func (r *Recorder) sumSkipped() (n int) {
	for _, v := range r.stats.Skipped {
		n += v
	}
	return
}

func (r *Recorder) sumMisses() (n int) {
	for _, v := range r.stats.Misses {
		n += v
	}
	return
}

// resetSearch puts the back-off ladder back to its first step and, when searching, tries now.
// A link that was up before the suspend is treated as lost.
func (r *Recorder) resetSearch() {
	r.rung = 0
	r.nextSearch = time.Time{}
	r.searchWhy, r.searchWait = "", 0
	if (r.state == Listening || r.state == Recording) && r.reconnect != nil {
		r.endSession(r.clk.Now())
		r.release()
		r.state = Searching
	}
}

func (r *Recorder) flush(now time.Time) {
	r.lastFlush = now
	_ = r.st.Flush() // on error the readings stay buffered and the next flush retries
}

func (r *Recorder) runJob(j job) {
	prev := r.state
	now := r.clk.Now()
	r.state = Paused
	r.marker(now, "paused", j.reason)
	err := j.fn(r.ad)
	if err == nil {
		// Jobs may change the header or the receive filter; put the adapter back.
		_, err = r.ad.Send("ATAR", r.cfg.ReplyTimeout)
	}
	r.header = ""
	now = r.clk.Now()
	r.marker(now, "resumed", j.reason)
	r.state = prev
	for _, c := range r.scheduled {
		c.next = now // no catching up
	}
	j.done <- err
}

func (r *Recorder) tickSearching(now time.Time) time.Duration {
	if now.Before(r.nextSearch) {
		return r.nextSearch.Sub(now)
	}
	failed := func(why string) time.Duration {
		wait := r.cfg.Ladder[min(r.rung, len(r.cfg.Ladder)-1)]
		r.rung++
		r.nextSearch = now.Add(wait)
		r.searchWhy, r.searchWait = why, wait
		r.cfg.Log(fmt.Sprintf("no adapter (%s); next try in %s", why, wait))
		return wait
	}
	if r.reconnect != nil {
		// The try can take many seconds (the phone scans for 8 s). Publish "a try is under way" first (nextSearch zero),
		// so a screen shows "looking now" instead of the old countdown until the try ends.
		r.nextSearch = time.Time{}
		r.publish()
		ad, err := r.reconnect()
		if err != nil {
			now = r.clk.Now()
			return failed(err.Error())
		}
		r.ad = ad
	}
	if r.ad == nil {
		return failed("no link")
	}
	if err := r.initAdapter(); err != nil {
		return failed(err.Error())
	}
	r.marker(r.clk.Now(), "adapter-regained", "")
	r.cfg.Log("adapter connected; listening")
	r.rung = 0
	r.nextSearch = time.Time{}
	r.searchWhy, r.searchWait = "", 0
	r.state = Listening
	r.lastTraffic = time.Time{}
	r.busSince = time.Time{}
	return 0
}

// responder is the ECU whose reply we keep: the engine ECU for the broadcast ID,
// otherwise the request ID plus 8.
func responder(header string) string {
	if header == "7DF" {
		return "7E8"
	}
	n, err := strconv.ParseUint(header, 16, 16)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%03X", n+8)
}

// request sends one channel's request and returns the payload of a positive reply.
// err is only a link error; a missing or negative reply gives (nil, nil).
func (r *Recorder) request(c sampling.Channel) ([]byte, time.Time, error) {
	if r.header != c.Header {
		if _, err := r.ad.Send("ATSH"+c.Header, r.cfg.ReplyTimeout); err != nil {
			return nil, time.Time{}, err
		}
		r.header = c.Header
	}
	text, err := r.ad.Send(c.Request, r.cfg.ReplyTimeout)
	at := r.clk.Now()
	if err != nil {
		return nil, at, err
	}
	b := elm.Assemble(text)[responder(c.Header)]
	want, _ := strconv.ParseUint(c.Request[:2], 16, 8)
	if len(b) == 0 || b[0] != int(want)+0x40 {
		return nil, at, nil
	}
	p := make([]byte, len(b))
	for i, x := range b {
		p[i] = byte(x)
	}
	return p, at, nil
}

// tickListening waits for the car without sending anything: it listens for bus traffic (ATMA)
// and reads the adapter's own voltage (ATRV). A silent bus costs nothing. When traffic
// appears, one coolant request is sent to see whether the engine ECU is awake, at most once
// per ProbeEvery, and only when the voltage says ignition is on (low) or the hybrid system
// is ready (high), or the bus has stayed busy for BurstAfter: short bursts happen when
// someone merely walks up to or away from the car. The voltage thresholds come from two
// passes of the wake experiment and are a guess.
func (r *Recorder) tickListening(now time.Time) time.Duration {
	if !r.nextListen.IsZero() && now.Before(r.nextListen) {
		return r.nextListen.Sub(now) // silent-bus back-off: not time to listen yet (Tick never sleeps longer than FlushEvery, so it comes back here)
	}
	text, err := r.ad.Listen(r.cfg.ListenWindow)
	at := r.clk.Now()
	if err != nil {
		r.lost(at, err)
		return 0
	}
	if r.lastTraffic.IsZero() {
		r.lastTraffic = at
	}
	if !strings.ContainsAny(text, "0123456789ABCDEF") || len(parseBusIDs(text)) == 0 {
		if !r.busSince.IsZero() { // a burst just ended: record how long it lasted
			r.marker(at, "bus-silent", fmt.Sprintf("active for %s", at.Sub(r.busSince).Round(time.Second)))
			r.lastTraffic = at
		}
		r.busSince = time.Time{}
		gap := r.quietGap(at.Sub(r.lastTraffic))
		if gap > 0 && r.listenGap == 0 {
			r.cfg.Log(fmt.Sprintf("bus silent for %s: listening every %s now", at.Sub(r.lastTraffic).Round(time.Second), gap))
		}
		r.listenGap = gap
		r.nextListen = time.Time{}
		if gap > 0 {
			r.nextListen = at.Add(gap)
		}
		return gap
	}
	r.lastTraffic = at
	if r.listenGap > 0 {
		r.cfg.Log("bus active: listening continuously again")
	}
	r.listenGap, r.nextListen = 0, time.Time{}
	if r.busSince.IsZero() {
		r.busSince = at
		r.marker(at, "bus-active", "")
	}
	volts := r.readVolts()
	busy := at.Sub(r.busSince)
	hot := volts > 0 && (volts <= r.cfg.VoltsLow || volts >= r.cfg.VoltsHigh)
	if !(hot || busy >= r.cfg.BurstAfter) || at.Sub(r.lastProbe) < r.cfg.ProbeEvery {
		return 0
	}
	r.lastProbe = at
	probe, _ := sampling.Lookup("coolant")
	p, at, err := r.request(probe)
	if err != nil {
		r.lost(at, err)
		return 0
	}
	if p == nil {
		return 0 // bus active but the engine ECU is not answering
	}
	r.st.Add(at, probe.Name, p)
	r.stats.Reads[probe.Name]++
	r.startSession(at, volts)
	return 0
}

// quietGap is how long to wait between listens after the bus has been silent for the given time (0: listen back to back).
func (r *Recorder) quietGap(silent time.Duration) time.Duration {
	c := r.cfg
	switch {
	case c.QuietAfter <= 0:
		return 0
	case c.QuietLongAfter > 0 && silent >= c.QuietLongAfter:
		return c.QuietLongGap
	case silent >= c.QuietAfter:
		return c.QuietGap
	}
	return 0
}

// readVolts reads ATRV; 0 means no usable answer.
func (r *Recorder) readVolts() float64 {
	text, err := r.ad.Send("ATRV", r.cfg.ReplyTimeout)
	if err != nil {
		return 0
	}
	f := strings.Fields(strings.ToUpper(strings.ReplaceAll(text, "V", " ")))
	for _, t := range f {
		if v, e := strconv.ParseFloat(t, 64); e == nil {
			r.adapterV = v
			return v
		}
	}
	return 0
}

// parseBusIDs returns the CAN IDs seen in ATMA output.
func parseBusIDs(text string) map[string]bool {
	ids := map[string]bool{}
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(strings.ReplaceAll(l, ">", ""))
		if len(f) >= 2 && len(f[0]) == 3 && len(f[1]) == 2 {
			if _, err := strconv.ParseUint(f[0], 16, 12); err == nil {
				ids[f[0]] = true
			}
		}
	}
	return ids
}

func (r *Recorder) startSession(now time.Time, volts float64) {
	note := ""
	if volts > 0 {
		note = fmt.Sprintf("adapter %.1f V at the start", volts)
	}
	if r.cfg.Dialect != "" {
		if note != "" {
			note += "; "
		}
		note += "dialect " + r.cfg.Dialect
	}
	id, err := r.st.StartSession(now, "ecu-awake", note)
	if err == nil {
		r.sessID, r.sessStart = id, now
	}
	r.stats.Sessions++
	r.takeSleepLock()
	r.state = Recording
	r.lastEngine = now
	r.busSince = time.Time{}
	r.cfg.Log("session started")
	r.readSession(true) // trouble codes now; the odometer capture blocks requests for about 5 s, so it waits
	r.odoDue = r.clk.Now().Add(r.cfg.OdometerAfter)
	r.odoNow.Store(false)
	r.lastDTC = r.clk.Now()
	now = r.clk.Now()
	for _, c := range r.scheduled {
		c.next = now
	}
}

// readSession reads the once-per-session channels (odometer, trouble codes); with codesOnly
// it re-reads just the trouble codes (the hourly re-read during a session).
func (r *Recorder) readSession(codesOnly bool) {
	for _, c := range r.session {
		if c.Kind == sampling.KindPassive {
			if !codesOnly {
				r.readOdometer()
			}
			continue
		}
		if codesOnly && c.Kind != sampling.KindDTC {
			continue
		}
		p, at, err := r.request(c)
		if err != nil {
			r.lost(at, err)
			return
		}
		r.keep(c, p, at)
	}
}

func (r *Recorder) readOdometer() {
	r.lastOdo = r.clk.Now()
	for _, c := range []string{"ATCRA611"} {
		if _, err := r.ad.Send(c, r.cfg.ReplyTimeout); err != nil {
			r.lost(r.clk.Now(), err)
			return
		}
	}
	text, err := r.ad.Listen(r.cfg.ListenFor)
	at := r.clk.Now()
	for _, c := range []string{"ATCRA", "ATAR"} {
		r.ad.Send(c, r.cfg.ReplyTimeout)
	}
	if err != nil {
		r.lost(at, err)
		return
	}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) != 9 || f[0] != "611" {
			continue
		}
		p := make([]byte, 8)
		ok := true
		for i, t := range f[1:] {
			n, e := strconv.ParseUint(t, 16, 8)
			if e != nil || len(t) != 2 {
				ok = false
				break
			}
			p[i] = byte(n)
		}
		if ok {
			odo, _ := sampling.Lookup("odometer")
			r.keep(odo, p, at)
			r.odoAt = at
			return
		}
	}
	r.stats.Misses["odometer"]++
}

// keep stores a payload, or counts a miss when there was none.
func (r *Recorder) keep(c sampling.Channel, p []byte, at time.Time) {
	if p == nil {
		r.stats.Misses[c.Name]++
		return
	}
	if err := r.st.Add(at, c.Name, p); err == nil {
		r.stats.Reads[c.Name]++
	}
	if d, ok := decode.For(c.Name); ok {
		if res, err := d.Fn(p); err == nil {
			r.latest[c.Name] = Reading{Value: res.Value, Text: res.Text, At: at}
		}
	}
	for _, dn := range decode.DerivedOf(c.Name) { // verified bytes of a hybrid-ECU block
		if d, ok := decode.For(dn); ok {
			if res, err := d.Fn(p); err == nil {
				r.latest[dn] = Reading{Value: res.Value, At: at}
			}
		}
	}
}

// Mark records a note at the moment it is called (a key press on the screen). It returns at once;
// the loop writes it to the database as a "mark" marker. Safe to call from any goroutine.
func (r *Recorder) Mark(label string) {
	select {
	case r.markq <- Mark{At: r.clk.Now(), Label: label}:
	default: // the queue is full of unwritten marks; drop rather than block
	}
	r.nudge()
}

// BoostOdometer asks the recorder to read the odometer every `every` for the next `ttl`, instead of
// once per session. Sending it again replaces both values, so a client can renew it as a heartbeat;
// the boost ends by itself when ttl passes, with ClearBoost, or when the session ends. Only while
// Recording are the reads made; the first one comes at the next pass if the last read is older than
// every. Safe to call from any goroutine. Each read blocks requests for about 5 s.
func (r *Recorder) BoostOdometer(every, ttl time.Duration) {
	if every <= 0 || ttl <= 0 {
		return
	}
	now := r.clk.Now()
	r.boostMu.Lock()
	was, prev := r.boostEvr != 0 && now.Before(r.boostTil), r.boostEvr
	r.boostEvr, r.boostTil = every, now.Add(ttl)
	r.boostMu.Unlock()
	switch {
	case !was:
		r.cfg.Log(fmt.Sprintf("odometer boost started: every %s for up to %s", every, ttl))
		r.queueMarker(now, "odometer-boost", fmt.Sprintf("started: every %s for up to %s", every, ttl))
	case prev != every:
		r.cfg.Log(fmt.Sprintf("odometer boost interval changed: every %s (was %s)", every, prev))
		r.queueMarker(now, "odometer-boost", fmt.Sprintf("interval changed: every %s (was %s)", every, prev))
	}
	r.nudge()
}

// odoNowSpacing is the shortest gap between two reads when one is asked for: the capture blocks requests for
// about 5 s, so a client that asks on every tap cannot take the fast series away.
const odoNowSpacing = 10 * time.Second

// ReadOdometerNow asks for one odometer read at the next pass (for a client that wants the miles of a moment,
// such as a triplog entry): the new reading appears in Latest about 5 s later, with its own time. Only while
// Recording, and after the session's own first read; asked in any other state, or with a read under
// odoNowSpacing old, it does nothing. Safe to call from any goroutine; no marker is written (the read is an
// ordinary odometer row, and the gap it leaves is the same as the periodic read's).
func (r *Recorder) ReadOdometerNow() {
	r.odoNow.Store(true)
	r.nudge()
}

// queueMarker asks the loop to write a marker (safe from any goroutine; dropped if 64 are waiting).
func (r *Recorder) queueMarker(at time.Time, kind, detail string) {
	select {
	case r.evq <- markerEv{at, kind, detail}:
	default:
	}
	r.nudge()
}

// ClearBoost ends an odometer boost at once (a no-op when there is none).
func (r *Recorder) ClearBoost() { r.clearBoost("asked to stop") }

// clearBoost is ClearBoost with a reason for the log.
func (r *Recorder) clearBoost(why string) {
	r.boostMu.Lock()
	was := r.boostEvr != 0
	r.boostEvr, r.boostTil = 0, time.Time{}
	r.boostMu.Unlock()
	if was {
		r.cfg.Log("odometer boost ended: " + why)
		r.queueMarker(r.clk.Now(), "odometer-boost", "ended: "+why)
	}
}

// expireBoost clears a boost whose time has run out. Called from the loop.
func (r *Recorder) expireBoost(now time.Time) {
	r.boostMu.Lock()
	over := r.boostEvr != 0 && !now.Before(r.boostTil)
	r.boostMu.Unlock()
	if over {
		r.clearBoost("time ran out")
	}
}

// boost returns the boost interval when a boost is in force at now.
func (r *Recorder) boost(now time.Time) (time.Duration, bool) {
	r.boostMu.Lock()
	defer r.boostMu.Unlock()
	if r.boostEvr == 0 || !now.Before(r.boostTil) {
		return 0, false
	}
	return r.boostEvr, true
}

// Status returns the latest snapshot.
func (r *Recorder) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.status
	s.Latest = map[string]Reading{}
	for k, v := range r.status.Latest {
		s.Latest[k] = v
	}
	s.Marks = append([]Mark(nil), r.status.Marks...)
	return s
}

// publish copies what a screen shows. Called from the loop only.
func (r *Recorder) publish() {
	missed := 0
	for _, v := range r.stats.Misses {
		missed += v
	}
	for _, v := range r.stats.Skipped {
		missed += v
	}
	volts := r.adapterV
	if v, ok := r.latest["voltage"]; ok && r.state == Recording {
		volts = v.Value
	}
	st := Status{DBDir: r.st.Dir(), State: r.state, BusActive: !r.busSince.IsZero(), Volts: volts, Reads: r.stats.Reads["coolant"], Missed: missed}
	if r.sessID != 0 {
		st.SessionStart = r.sessStart
	}
	lat := map[string]Reading{}
	for k, v := range r.latest {
		lat[k] = v
	}
	st.Latest = lat
	if r.state == Listening && !r.lastTraffic.IsZero() {
		st.SilentFor, st.ListenGap, st.NextListen = r.clk.Now().Sub(r.lastTraffic), r.listenGap, r.nextListen
	}
	if r.state == Searching {
		st.NextSearch, st.SearchTry, st.SearchWait, st.SearchWhy = r.nextSearch, r.rung, r.searchWait, r.searchWhy
		st.SearchNextWait = r.cfg.Ladder[min(r.rung, len(r.cfg.Ladder)-1)]
		st.SearchMaxWait = r.cfg.Ladder[len(r.cfg.Ladder)-1]
	}
	st.Marks = append([]Mark(nil), r.recent...)
	if every, on := r.boost(r.clk.Now()); on {
		r.boostMu.Lock()
		st.Boosted, st.BoostEvery, st.BoostUntil = true, every, r.boostTil
		r.boostMu.Unlock()
	}
	r.mu.Lock()
	r.status = st
	r.mu.Unlock()
}

func (r *Recorder) drainMarks() {
	for {
		select {
		case e := <-r.evq:
			r.marker(e.at, e.kind, e.detail)
		case m := <-r.markq:
			r.marker(m.At, "mark", m.Label)
			r.recent = append(r.recent, m)
			if len(r.recent) > 12 {
				r.recent = r.recent[len(r.recent)-12:]
			}
		default:
			return
		}
	}
}

func (r *Recorder) tickRecording(now time.Time) time.Duration {
	var due []*chanState
	for _, c := range r.scheduled {
		if !c.next.After(now) {
			due = append(due, c)
		}
	}
	// Fast before slow, then group by header so the adapter switches headers as little as possible.
	sort.SliceStable(due, func(i, j int) bool {
		if due[i].interval != due[j].interval {
			return due[i].interval < due[j].interval
		}
		return due[i].ch.Header < due[j].ch.Header
	})
	for _, c := range due {
		p, at, err := r.request(c.ch)
		if err != nil {
			r.lost(at, err)
			return 0
		}
		r.keep(c.ch, p, at)
		if c.ch.Name == "coolant" && p != nil {
			r.lastEngine = at
		} else if p != nil && c.ch.Header == "7E0" {
			r.lastEngine = at
		}
		c.next = c.next.Add(c.interval)
		if end := r.clk.Now(); !c.next.After(end) { // behind: drop the missed slots instead of queueing them
			r.stats.Skipped[c.ch.Name] += int(end.Sub(c.next)/c.interval) + 1
			c.next = end.Add(c.interval)
		}
		if r.clk.Now().Sub(r.lastFlush) >= r.cfg.FlushEvery {
			r.flush(r.clk.Now())
		}
	}
	now = r.clk.Now()
	if now.Sub(r.lastEngine) >= r.cfg.EndAfter {
		// One last try at the odometer while the bus may still be awake. If the car is already
		// silent it finds nothing, and the summary uses the newest value stored earlier.
		r.readOdometer()
		if r.state != Recording {
			return 0 // the link dropped during the read; the loss handler ends the session
		}
		now = r.clk.Now()
		r.endSession(now)
		r.marker(now, "session-end", "engine ECU silent")
		r.cfg.Log("session ended: engine ECU silent")
		r.state = Listening
		r.lastTraffic = time.Time{}
		r.busSince = time.Time{}
		return 0
	}
	if !r.odoDue.IsZero() && !now.Before(r.odoDue) {
		r.odoDue = time.Time{}
		r.readOdometer()
		if r.state != Recording {
			return 0
		}
		now = r.clk.Now()
		for _, c := range r.scheduled {
			if c.next.Before(now) {
				c.next = now // no catching up after the capture
			}
		}
	}
	// A periodic odometer read, faster while boosted (see BoostOdometer): read again whenever the interval
	// has passed since the last read. Not while the once-per-session read is still pending, so it never
	// puts the 5 s capture into the first seconds of a cold start; that read counts as the last one.
	every, on := r.boost(now)
	if p := r.cfg.OdometerEvery; p > 0 && (!on || p < every) {
		every, on = p, true
	}
	asked := r.odoNow.Load() && r.odoDue.IsZero() // ReadOdometerNow, once the session's own read is done
	if asked {
		r.odoNow.Store(false)
		asked = now.Sub(r.lastOdo) >= odoNowSpacing // a read this recent is as good: skip the 5 s capture
	}
	if asked || on && r.odoDue.IsZero() && now.Sub(r.lastOdo) >= every {
		r.readOdometer()
		if r.state != Recording {
			return 0
		}
		now = r.clk.Now()
		for _, c := range r.scheduled {
			if c.next.Before(now) {
				c.next = now // no catching up after the capture
			}
		}
	}
	if r.cfg.DTCEvery > 0 && now.Sub(r.lastDTC) >= r.cfg.DTCEvery {
		r.lastDTC = now
		r.readSession(true)
		if r.state != Recording {
			return 0
		}
		now = r.clk.Now()
		for _, c := range r.scheduled {
			if c.next.Before(now) {
				c.next = now // the code read took time; no catching up
			}
		}
	}
	next := now.Add(time.Hour)
	for _, c := range r.scheduled {
		if c.next.Before(next) {
			next = c.next
		}
	}
	if d := next.Sub(now); d > 0 {
		return d
	}
	return 0
}
