// Package recorder is the one process that talks to the OBD adapter. It reads the
// channels of a sampling plan on schedule and gives the raw replies to the store
// (see ../DATA-STORE.md). It knows nothing about Bluetooth: it works through the
// Adapter interface and an injectable clock, so the whole loop is tested with a
// fake car.
//
// States: searching (adapter lost, reconnecting), watching (adapter connected, engine
// ECU not answering: one cheap request every WatchEvery), recording (the plan runs),
// and paused (a job from Do has the adapter). Only read services are ever sent.
package recorder

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"obdx/elm"
	"obdx/sampling"
	"obdx/store"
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

func (RealClock) Now() time.Time { return time.Now() }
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
	Watching  State = "watching"
	Recording State = "recording"
	Paused    State = "paused"
)

// Config holds the timings; zero values take the defaults.
type Config struct {
	WatchEvery   time.Duration // watching: gap between coolant probes (default 3 s)
	SearchEvery  time.Duration // searching: gap between reconnect attempts (default 30 s)
	EndAfter     time.Duration // recording: no engine reply for this long ends the session (default 2 min)
	FlushEvery   time.Duration // commit interval (default 1 s)
	ReplyTimeout time.Duration // per request (default 4 s)
	ListenFor    time.Duration // odometer capture (default 4 s)
}

func (c *Config) defaults() {
	set := func(p *time.Duration, d time.Duration) {
		if *p == 0 {
			*p = d
		}
	}
	set(&c.WatchEvery, 3*time.Second)
	set(&c.SearchEvery, 30*time.Second)
	set(&c.EndAfter, 2*time.Minute)
	set(&c.FlushEvery, time.Second)
	set(&c.ReplyTimeout, 4*time.Second)
	set(&c.ListenFor, 4*time.Second)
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

	state      State
	header     string // header the adapter is currently set to
	lastEngine time.Time
	lastWatch  time.Time
	lastFlush  time.Time
	sessID     int64
	sessStart  time.Time
	lastSearch time.Time
	jobs       chan job
	stats      Stats
}

// New builds a recorder. The plan must have passed Validate. reconnect may be nil.
func New(ad Adapter, st *store.Store, plan sampling.Plan, clk Clock, cfg Config, reconnect func() (Adapter, error)) (*Recorder, error) {
	cfg.defaults()
	r := &Recorder{ad: ad, st: st, clk: clk, cfg: cfg, reconnect: reconnect, jobs: make(chan job, 1),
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

// Run loops until ctx ends, then writes a stop marker and flushes.
func (r *Recorder) Run(ctx context.Context) error {
	now := r.clk.Now()
	r.marker(now, "recorder-start", "")
	r.state = Watching
	if err := r.initAdapter(); err != nil {
		r.lost(r.clk.Now(), err)
	}
	for ctx.Err() == nil {
		d := r.Tick()
		r.clk.Sleep(ctx, d)
	}
	r.endSession(r.clk.Now())
	r.marker(r.clk.Now(), "recorder-stop", "")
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
	for _, c := range initCmds {
		if _, err := r.ad.Send(c, 8*time.Second); err != nil {
			return err
		}
	}
	return nil
}

// lost handles a link error: end the session, note it, go searching.
func (r *Recorder) lost(now time.Time, err error) {
	r.endSession(now)
	r.marker(now, "adapter-lost", err.Error())
	r.state = Searching
	r.lastSearch = now
}

func (r *Recorder) endSession(now time.Time) {
	if r.sessID != 0 {
		r.st.EndSession(r.sessID, r.sessStart, r.lastEngine)
		r.sessID = 0
	}
}

// Tick does the work that is due now and returns how long to sleep.
func (r *Recorder) Tick() time.Duration {
	now := r.clk.Now()
	select {
	case j := <-r.jobs:
		r.runJob(j)
		return 0
	default:
	}
	var wait time.Duration
	switch r.state {
	case Searching:
		wait = r.tickSearching(now)
	case Watching:
		wait = r.tickWatching(now)
	case Recording:
		wait = r.tickRecording(now)
	}
	if now = r.clk.Now(); now.Sub(r.lastFlush) >= r.cfg.FlushEvery {
		r.flush(now)
	}
	if wait > r.cfg.FlushEvery {
		wait = r.cfg.FlushEvery // stay responsive to jobs and shutdown
	}
	return wait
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
	if now.Sub(r.lastSearch) < r.cfg.SearchEvery {
		return r.cfg.SearchEvery - now.Sub(r.lastSearch)
	}
	r.lastSearch = now
	if r.reconnect != nil {
		ad, err := r.reconnect()
		if err != nil {
			return r.cfg.SearchEvery
		}
		r.ad = ad
	}
	if err := r.initAdapter(); err != nil {
		return r.cfg.SearchEvery
	}
	r.marker(now, "adapter-regained", "")
	r.state = Watching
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

func (r *Recorder) tickWatching(now time.Time) time.Duration {
	if d := r.cfg.WatchEvery - now.Sub(r.lastWatch); d > 0 && !r.lastWatch.IsZero() {
		return d
	}
	r.lastWatch = now
	probe, _ := sampling.Lookup("coolant")
	p, at, err := r.request(probe)
	if err != nil {
		r.lost(at, err)
		return 0
	}
	if p == nil {
		return r.cfg.WatchEvery
	}
	r.st.Add(at, probe.Name, p)
	r.stats.Reads[probe.Name]++
	r.startSession(at)
	return 0
}

func (r *Recorder) startSession(now time.Time) {
	id, err := r.st.StartSession(now, "ecu-awake", "")
	if err == nil {
		r.sessID, r.sessStart = id, now
	}
	r.stats.Sessions++
	r.state = Recording
	r.lastEngine = now
	r.readSession()
	now = r.clk.Now()
	for _, c := range r.scheduled {
		c.next = now
	}
}

// readSession reads the once-per-session channels (odometer, trouble codes).
func (r *Recorder) readSession() {
	for _, c := range r.session {
		if c.Kind == sampling.KindPassive {
			r.readOdometer()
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
		r.endSession(now)
		r.marker(now, "session-end", "engine ECU silent")
		r.state = Watching
		r.lastWatch = time.Time{}
		return 0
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
