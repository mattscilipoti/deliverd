// Package mobile is the Go side of the phone recorder: the obdx recorder with the Bluetooth link, the
// foreground service and the screen left to Android. It is built into an .aar with gomobile, so
// everything exported here uses only what gomobile can carry across: strings, numbers, bools, errors
// and small interfaces (Kotlin implements Transport, Link and Logger; Go implements Engine).
//
// The recorder itself (package recorder) is unchanged. It already knows nothing about Bluetooth: it
// works through recorder.Adapter and a reconnect callback, and this package turns a Kotlin Transport
// into that callback. Desktop-only pieces (the /tmp lock, the control socket, the systemd sleep
// lock) live in the obdx command, not here: on Android the foreground service plays that part.
//
// "Release the adapter" (so another app can use the one BLE connection) is done on the Kotlin side:
// close the Link and make Transport.Connect fail until the person resumes, then call Wake.
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"obdx/carcheck"
	"obdx/dialect"
	"obdx/recorder"
	"obdx/sampling"
	"obdx/sim"
	"obdx/store"
)

// Link is one open Bluetooth connection to the adapter, implemented in Kotlin. Methods report a lost
// link by returning an error (Kotlin throws), after which the recorder searches again.
type Link interface {
	// Send writes one adapter command and returns its reply text, waiting at most timeoutMs.
	Send(cmd string, timeoutMs int64) (string, error)
	// Listen runs monitor-all for ms milliseconds and returns the frames captured.
	Listen(ms int64) (string, error)
}

// Transport opens a Link, implemented in Kotlin. Connect is called by the recorder on its back-off
// ladder, so it may scan or reconnect to the last address and should fail rather than wait long.
type Transport interface {
	Connect() (Link, error)
}

// Logger receives one line per recorder state change (for the notification and the app's log).
type Logger interface {
	Line(msg string)
}

// Engine is a running recorder.
type Engine struct {
	rec    *recorder.Recorder
	cancel context.CancelFunc
	done   chan struct{}

	quiet      quietTimers // how the recorder backs off a silent bus, for the screen's explanation (the numbers live in one place: Start)
	odoPlanned bool        // the car's plan reads the odometer (a Prius does; a gas car has no known source)

	mu     sync.Mutex
	runErr error
}

// adapter wraps a Link as a recorder.Adapter, converting durations to milliseconds.
type adapter struct{ l Link }

func (a adapter) Send(cmd string, timeout time.Duration) (string, error) {
	return a.l.Send(cmd, timeout.Milliseconds())
}

func (a adapter) Listen(d time.Duration) (string, error) {
	return a.l.Listen(d.Milliseconds())
}

// Dialects lists the OBD_dialects the recorder knows (package dialect), one per line as "id<TAB>name", for the
// phone's chooser. The first line is the default.
func Dialects() string {
	var sb strings.Builder
	ids := dialect.IDs()
	sort.SliceStable(ids, func(i, j int) bool { return ids[i] == dialect.Default && ids[j] != dialect.Default })
	for _, id := range ids {
		p, _ := dialect.Get(id)
		sb.WriteString(id + "\t" + p.Name + "\n")
	}
	return sb.String()
}

// DBFolder is the folder name that data recorded for an OBD_dialect, with no VIN to say which vehicle it was, was kept in: the default
// dialect "db", the others "db-<id>". Vehicles identified by VIN have their own folder (db-<last 6 of the VIN>, see garage.go);
// these names are now the pre-VIN folders that migrate.go copies from, and the one a hand-chosen dialect still records into.
func DBFolder(dialectID string) string {
	if dialectID == "" || dialectID == dialect.Default {
		return "db"
	}
	return "db-" + dialectID
}

// Start opens the databases in dir, loads the sampling plan from configPath (empty: the vehicle's own plan)
// and starts recording in the background. vehicle is a profile id from Vehicles (empty: the default car); it
// sets the adapter start-up commands, the voltage thresholds and the channels read. log may be nil.
func Start(dir, configPath, vehicle string, t Transport, log Logger) (*Engine, error) {
	if t == nil {
		return nil, errors.New("mobile: no transport")
	}
	prof, err := dialect.Get(vehicle)
	if err != nil {
		return nil, err
	}
	plan := prof.Plan()
	label := prof.Label()
	if configPath != "" {
		label += " (plan from " + filepath.Base(configPath) + ")"
		p, err := sampling.LoadFrom(configPath)
		if err != nil {
			say(log, "sampling config ignored: "+err.Error()) // LoadFrom returns the defaults with the error
		}
		plan = p
	}
	st, err := store.Open(dir, "android")
	if err != nil {
		return nil, err
	}
	say(log, "core: "+Build())
	_ = st.Marker(time.Now(), "build", Build()) // which code made this recording
	_ = st.Marker(time.Now(), "dialect", label) // which OBD_dialect, and which state of it, read this vehicle (each session's note says it too)
	say(log, "vehicle: "+prof.ID+" ("+prof.Name+"), database "+dir)
	// A car parked at home for hours is listened to rarely: after 10 min of a silent bus every 5 s, after 30 min every 10 s (the most
	// a drive's first seconds can be missed), and back to continuous at the first traffic. Saves the phone's and the adapter's power.
	quiet := quietTimers{AfterS: 600, GapS: 5, LongAfterS: 1800, LongGapS: 10}
	cfg := recorder.Config{Log: func(s string) { say(log, s) }, Init: prof.Init, Dialect: label, VoltsLow: prof.VoltsLow, VoltsHigh: prof.VoltsHigh,
		QuietAfter: time.Duration(quiet.AfterS) * time.Second, QuietGap: time.Duration(quiet.GapS) * time.Second,
		QuietLongAfter: time.Duration(quiet.LongAfterS) * time.Second, QuietLongGap: time.Duration(quiet.LongGapS) * time.Second}
	rec, err := recorder.New(nil, st, plan, recorder.RealClock{}, cfg, func() (recorder.Adapter, error) {
		l, err := t.Connect()
		if err != nil {
			return nil, err
		}
		return adapter{l}, nil
	})
	if err != nil {
		st.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	e := &Engine{rec: rec, cancel: cancel, done: make(chan struct{}), odoPlanned: plan.Has("odometer"), quiet: quiet}
	go func() {
		err := rec.Run(ctx)
		e.mu.Lock()
		e.runErr = err
		e.mu.Unlock()
		close(e.done)
	}()
	return e, nil
}

func say(l Logger, s string) {
	if l != nil {
		l.Line(s)
	}
}

// Stop ends the recorder and waits for it to close the database. It returns the error Run ended with.
func (e *Engine) Stop() error {
	e.cancel()
	<-e.done
	e.mu.Lock()
	defer e.mu.Unlock()
	if errors.Is(e.runErr, context.Canceled) {
		return nil
	}
	return e.runErr
}

// Wake makes the recorder look for the adapter now instead of waiting out its back-off, and starts the waits again
// from the shortest. It acts only while the recorder is searching: the recorder's own wake treats a live link as lost
// (it was made for a laptop waking from suspend), which would end a recording in progress if the button were pressed
// mid-drive.
func (e *Engine) Wake() {
	switch e.rec.Status().State {
	case recorder.Watching, recorder.Recording, recorder.Paused:
		return
	}
	e.rec.Wake()
}

// Mark saves a note at the current time (a marker in the database).
func (e *Engine) Mark(label string) { e.rec.Mark(label) }

// OdometerTypedPrefix starts the label of a marker that holds an odometer reading the person typed in. The number
// that follows is miles. It is the user's reading, not a recorded one, and it is the anchor for a car whose odometer
// cannot be read: the distance driven since (summary.MilesFromSpeed) is added to it.
const OdometerTypedPrefix = "odometer typed: "

// SetOdometer saves the odometer reading the person read off the dash (miles) as a marker at the current time.
func (e *Engine) SetOdometer(miles int64) error {
	if miles <= 0 || miles > 2000000 {
		return fmt.Errorf("mobile: odometer %d mi is not plausible", miles)
	}
	e.rec.Mark(fmt.Sprintf("%s%d mi", OdometerTypedPrefix, miles))
	return nil
}

// ReadOdometerNow asks for one odometer read at the next pass; the reading shows up in StatusJSON's latest
// "odometer" (with its own time) about 5 seconds later. It does nothing unless recording, or when the last read is
// under 10 seconds old. For the triplog app, which wants the miles of the moment a button was tapped.
func (e *Engine) ReadOdometerNow() { e.rec.ReadOdometerNow() }

// State is "searching", "watching", "recording" or "paused".
func (e *Engine) State() string { return string(e.rec.State()) }

// StatusJSON is the recorder's status for a notification or screen. Times are Unix milliseconds
// (0 when not set). Latest maps a channel name to its newest value and time.
func (e *Engine) StatusJSON() string {
	s := e.rec.Status()
	type reading struct {
		Value   float64 `json:"value"`
		Text    string  `json:"text,omitempty"`
		AtMs    int64   `json:"at_ms"`
		Label   string  `json:"label"`   // "Engine coolant"
		Display string  `json:"display"` // "194 F (90 C)": the value with its unit, Fahrenheit first (see describe)
	}
	out := struct {
		State          string             `json:"state"`
		SessionStartMs int64              `json:"session_start_ms"`
		BusActive      bool               `json:"bus_active"`
		Volts          float64            `json:"volts"`
		Reads          int                `json:"reads"`
		Missed         int                `json:"missed"`
		DBDir          string             `json:"db_dir"`
		Latest         map[string]reading `json:"latest"`
		// Searching: when the next look for the adapter is due (epoch ms; 0 when a try is under way or none has failed), how
		// many tries have failed, the wait just chosen, the wait that follows if the next try fails, and why the last failed.
		NextLookMs int64 `json:"next_look_ms"`
		LookTry    int   `json:"look_try"`
		LookWaitS  int64 `json:"look_wait_s"`
		LookNextS  int64 `json:"look_next_wait_s"`
		LookMaxS   int64 `json:"look_max_wait_s"`
		// Whether this car's plan reads the odometer at all: when it does not, the person can type it (the screen offers that).
		OdoPlanned bool `json:"odometer_planned"`
		// How a silent bus is backed off (seconds): after QuietAfter listen every QuietGap, after QuietLongAfter every QuietLongGap.
		Quiet   quietTimers `json:"quiet"`
		LookWhy string      `json:"look_why,omitempty"`
		// Watching: how long the bus has been silent, the gap between listens now (0: continuous) and when the next listen is due.
		SilentS      int64 `json:"silent_s"`
		ListenGapS   int64 `json:"listen_gap_s"`
		NextListenMs int64 `json:"next_listen_ms"`
	}{State: string(s.State), BusActive: s.BusActive, Volts: s.Volts, Reads: s.Reads, Missed: s.Missed, DBDir: s.DBDir, Latest: map[string]reading{}}
	if !s.SessionStart.IsZero() {
		out.SessionStartMs = s.SessionStart.UnixMilli()
	}
	out.OdoPlanned, out.Quiet = e.odoPlanned, e.quiet
	if s.State == recorder.Watching {
		out.SilentS, out.ListenGapS = int64(s.SilentFor.Seconds()), int64(s.WatchGap.Seconds())
		if !s.NextListen.IsZero() {
			out.NextListenMs = s.NextListen.UnixMilli()
		}
	}
	if s.State == recorder.Searching {
		if !s.NextSearch.IsZero() {
			out.NextLookMs = s.NextSearch.UnixMilli()
		}
		out.LookTry, out.LookWaitS, out.LookNextS, out.LookWhy = s.SearchTry, int64(s.SearchWait.Seconds()), int64(s.SearchNextWait.Seconds()), s.SearchWhy
		out.LookMaxS = int64(s.SearchMaxWait.Seconds())
	}
	for k, v := range s.Latest {
		label, display := describe(k, v.Value, v.Text)
		out.Latest[k] = reading{Value: v.Value, Text: v.Text, AtMs: v.At.UnixMilli(), Label: label, Display: display}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// StartSimulated is Start with a simulated car (package sim) instead of Bluetooth, for debug runs and the
// emulator-free check on a phone. The cycle lengths are in seconds; zero takes the default (20 s asleep, 4 s
// waking, 240 s awake). Use a database folder of its own: simulated readings must never mix with real ones.
func StartSimulated(dir, configPath, vehicle string, asleepS, wakeS, awakeS int64, log Logger) (*Engine, error) {
	car := sim.New(sim.Options{
		Asleep: time.Duration(asleepS) * time.Second,
		Wake:   time.Duration(wakeS) * time.Second,
		Awake:  time.Duration(awakeS) * time.Second,
	})
	return Start(dir, configPath, vehicle, simTransport{car}, log)
}

// simTransport opens the one simulated car, as a Kotlin Transport opens the real adapter.
type simTransport struct{ car *sim.Car }

func (t simTransport) Connect() (Link, error) { return simLink{t.car}, nil }

// simLink converts the Kotlin-shaped Link calls (milliseconds) to the simulator's.
type simLink struct{ car *sim.Car }

func (l simLink) Send(cmd string, timeoutMs int64) (string, error) {
	return l.car.Send(cmd, time.Duration(timeoutMs)*time.Millisecond)
}

func (l simLink) Listen(ms int64) (string, error) {
	return l.car.Listen(time.Duration(ms) * time.Millisecond)
}

// Check is the one-shot car check (package carcheck) for the phone's Check button: it connects through t,
// reads the VIN, the lamp, the trouble codes, the readiness monitors and the clear history once, and returns
// the report text. It writes nothing to the car and nothing to a recorder database; the one-line JSON result is
// returned too, after a line of "---", so Kotlin can keep it. Do not run it while the recorder runs: the adapter
// takes one connection (Kotlin refuses, as it does for Start). note is free text kept with the result.
func Check(vehicle, note string, t Transport) (string, error) {
	if t == nil {
		return "", errors.New("mobile: no transport")
	}
	if vehicle == "auto" { // the screen's Auto choice: the vehicle is not known yet, so read it as generic (standard channels, no odometer)
		vehicle = dialect.Generic
	}
	prof, err := dialect.Get(vehicle)
	if err != nil {
		return "", err
	}
	l, err := t.Connect()
	if err != nil {
		return "", err
	}
	a := adapter{l}
	send := func(cmd string, timeout time.Duration) string {
		s, err := a.Send(cmd, timeout)
		if err != nil {
			return "NO DATA"
		}
		return s
	}
	listen := func(d time.Duration) string {
		s, _ := a.Listen(d)
		return s
	}
	res := carcheck.Run(send, listen, carcheck.Options{Init: prof.Init, Odometer: prof.Powertrain == dialect.Hybrid, Note: note})
	return res.Report() + "\n---\n" + res.JSON(), nil
}

// CheckSimulated runs Check against the simulated car, for trying the button without a car. The simulator
// answers only what the recorder asks, so most of the report says "no reply"; it proves the plumbing only.
func CheckSimulated(vehicle, note string) (string, error) {
	return Check(vehicle, note, simTransport{sim.New(sim.Options{Asleep: time.Millisecond, Wake: time.Millisecond, Awake: time.Hour})})
}

// quietTimers are the silent-bus back-off settings in seconds, passed to the screen so it never repeats the numbers.
type quietTimers struct {
	AfterS     int64 `json:"after_s"`
	GapS       int64 `json:"gap_s"`
	LongAfterS int64 `json:"long_after_s"`
	LongGapS   int64 `json:"long_gap_s"`
}
