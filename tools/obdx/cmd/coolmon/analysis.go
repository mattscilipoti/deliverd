// analysis.go: the cooling-system logic of coolmon, with no I/O. Time-stamped
// series and rates, driving-phase detection, and the progressive alert levels
// for the engine coolant. Everything uses the reading timestamps, never an
// assumed sample interval. The rise thresholds are PROVISIONAL software
// heuristics (not Toyota specifications); the absolute limits are Toyota's.
package main

import (
	"fmt"
	"math"
	"time"

	"obdx/units"
)

// Toyota reference values (from the task brief; the 221 F stop value is the
// water-pump inspection procedure's stop temperature).
const (
	WarmMinC     = 75.0  // 167 F: bottom of Toyota's warmed-up range
	WarmMaxC     = 100.0 // 212 F: top of Toyota's warmed-up range
	ThermoOpenC  = 80.0  // 176 F: thermostat starts to open (176-183 F)
	CriticalC    = 105.0 // 221 F: stop the engine
	ColdStartC   = 70.0  // below this at session start = cold start (heuristic)
	capWarmupC   = 80.0  // below this, trend alerts are capped at Normal
	capUnderThrC = 95.0  // below this, trend alerts are capped at Watch
)

func CtoF(c float64) float64 { return c*1.8 + 32 }

type Reading struct {
	T time.Time
	V float64 // degC
}

// Series is a time-stamped history that keeps only the last `keep`.
type Series struct {
	pts      []Reading
	keep     time.Duration
	Max, Min float64
	MaxAt    time.Time
	n        int
}

func NewSeries(keep time.Duration) *Series { return &Series{keep: keep} }

func (s *Series) Add(t time.Time, v float64) {
	if s.n == 0 || v > s.Max {
		s.Max, s.MaxAt = v, t
	}
	if s.n == 0 || v < s.Min {
		s.Min = v
	}
	s.n++
	s.pts = append(s.pts, Reading{t, v})
	cut := 0
	for cut < len(s.pts)-1 && t.Sub(s.pts[cut].T) > s.keep {
		cut++
	}
	s.pts = s.pts[cut:]
}

func (s *Series) Last() (Reading, bool) {
	if len(s.pts) == 0 {
		return Reading{}, false
	}
	return s.pts[len(s.pts)-1], true
}

func (s *Series) window(now time.Time, win time.Duration) []Reading {
	i := len(s.pts)
	for i > 0 && now.Sub(s.pts[i-1].T) <= win {
		i--
	}
	return s.pts[i:]
}

// Delta is last minus first value in the window (degC), over the span found.
func (s *Series) Delta(now time.Time, win time.Duration) (float64, bool) {
	w := s.window(now, win)
	if len(w) < 2 {
		return 0, false
	}
	return w[len(w)-1].V - w[0].V, true
}

// RatePerMin is the least-squares slope over the window, degC per minute. It
// needs 3+ points spanning at least 60% of the window, so one jittery reading
// cannot make a trend. Sensor resolution is 1 degC, hence a fit, not endpoints.
func (s *Series) RatePerMin(now time.Time, win time.Duration) (float64, bool) {
	w := s.window(now, win)
	if len(w) < 3 || w[len(w)-1].T.Sub(w[0].T) < time.Duration(float64(win)*0.6) {
		return 0, false
	}
	t0 := w[0].T
	var sx, sy, sxx, sxy float64
	for _, p := range w {
		x := p.T.Sub(t0).Seconds()
		sx += x
		sy += p.V
		sxx += x * x
		sxy += x * p.V
	}
	n := float64(len(w))
	den := n*sxx - sx*sx
	if den == 0 {
		return 0, false
	}
	return (n*sxy - sx*sy) / den * 60, true
}

func (s *Series) Mean(now time.Time, win time.Duration) (float64, bool) {
	w := s.window(now, win)
	if len(w) == 0 {
		return 0, false
	}
	var t float64
	for _, p := range w {
		t += p.V
	}
	return t / float64(len(w)), true
}

func (s *Series) MinMax(now time.Time, win time.Duration) (lo, hi float64, ok bool) {
	w := s.window(now, win)
	if len(w) == 0 {
		return 0, 0, false
	}
	lo, hi = w[0].V, w[0].V
	for _, p := range w {
		lo, hi = math.Min(lo, p.V), math.Max(hi, p.V)
	}
	return lo, hi, true
}

// Phase is the driving situation. Trend alerts treat phases differently.
type Phase int

const (
	PhaseUnknown Phase = iota
	PhaseEngineOff
	PhaseRestart
	PhaseColdWarmup
	PhaseHeavyAccel
	PhaseHill
	PhaseHighway
	PhaseStopGo
	PhaseWarm
)

var phaseNames = map[Phase]string{
	PhaseUnknown: "Unknown", PhaseEngineOff: "Hybrid engine off", PhaseRestart: "Hybrid engine restart",
	PhaseColdWarmup: "Cold warm-up", PhaseHeavyAccel: "Heavy acceleration", PhaseHill: "Hill climbing",
	PhaseHighway: "Steady highway", PhaseStopGo: "Stop-and-go", PhaseWarm: "Warmed-up normal",
}

func (p Phase) String() string { return phaseNames[p] }

// Thresholds are the provisional rise bands in degF per minute.
type Thresholds struct{ Watch, Caution, High, Urgent float64 }

var DefaultThresholds = Thresholds{2, 4, 6, 10}

// levelFor maps a rise rate to an alert level 1-4 (Urgent is still level 4;
// level 5 is only ever the absolute limit or a factory warning).
func (t Thresholds) levelFor(fPerMin float64) int {
	switch {
	case fPerMin >= t.High:
		return 4
	case fPerMin >= t.Caution:
		return 3
	case fPerMin >= t.Watch:
		return 2
	}
	return 1
}

// floorOf is the lowest rate (F/min) of a level's band.
func (t Thresholds) floorOf(level int) float64 {
	switch level {
	case 4:
		return t.High
	case 3:
		return t.Caution
	}
	return t.Watch
}

var levelNames = [6]string{"", "NORMAL", "WATCH", "CAUTION", "HIGH CAUTION", "CRITICAL"}

// Driver text per level: the engine messages from the brief. None tells the
// driver to open a hot cap, or that slowing down will fix overheating.
var engineAdvice = [6]string{
	"",
	"Cooling system temperatures normal. Continue driving.",
	"Coolant temperature is increasing. Monitoring trend.",
	"Coolant temperature rising faster than expected. Ease acceleration, reduce engine load, and prepare to stop safely.",
	"Coolant temperature rising rapidly. Find a safe place to pull over.",
	"CRITICAL ENGINE TEMPERATURE. Stop safely and shut down the hybrid system. Do not continue driving.",
}

var engineSpeech = [6]string{
	"",
	"Engine coolant temperature normal.",
	"Engine coolant temperature increasing.",
	"Engine coolant temperature rising. Reduce engine load.",
	"Temperature rising rapidly. Prepare to stop.",
	"Engine overheating. Stop safely and shut down.",
}

// EngineState tracks what is needed to classify the phase.
type EngineState struct {
	Started    time.Time // first valid ECT
	StartECT   float64
	WarmedOnce bool // reached thermostat range, or started warm
	EngineOn   bool
	OffSince   time.Time
	OnSince    time.Time
	hadOff     bool
	ect        *Series
	rpm, speed *Series
	load       *Series
}

func NewEngineState() *EngineState {
	return &EngineState{ect: NewSeries(15 * time.Minute), rpm: NewSeries(2 * time.Minute),
		speed: NewSeries(2 * time.Minute), load: NewSeries(2 * time.Minute)}
}

func (e *EngineState) noteECT(t time.Time, v float64) {
	if e.Started.IsZero() {
		e.Started, e.StartECT = t, v
		if v >= ColdStartC {
			e.WarmedOnce = true
		}
	}
	if v >= ThermoOpenC {
		e.WarmedOnce = true
	}
	e.ect.Add(t, v)
}

func (e *EngineState) noteRPM(t time.Time, v float64) {
	on := v > 50
	switch {
	case on && !e.EngineOn:
		e.OnSince = t
	case !on && (e.EngineOn || e.OffSince.IsZero()):
		e.OffSince = t
		e.hadOff = true
	}
	e.EngineOn = on
	e.rpm.Add(t, v)
}

// Phase classifies the situation at `now`.
func (e *EngineState) Phase(now time.Time) Phase {
	if _, ok := e.rpm.Last(); !ok {
		if e.ect.n == 0 {
			return PhaseUnknown
		}
	} else if !e.EngineOn {
		return PhaseEngineOff
	}
	ect, _ := e.ect.Last()
	if !e.WarmedOnce && ect.V < ThermoOpenC {
		return PhaseColdWarmup
	}
	if e.hadOff && e.EngineOn && now.Sub(e.OnSince) < 30*time.Second && e.rpm.n > 1 && !e.OnSince.IsZero() {
		return PhaseRestart
	}
	if l, ok := e.load.Last(); ok && (l.V >= 85) {
		return PhaseHeavyAccel
	}
	if r, ok := e.rpm.Last(); ok && r.V >= 3800 {
		return PhaseHeavyAccel
	}
	if m, ok := e.load.Mean(now, 30*time.Second); ok && m >= 65 {
		return PhaseHill
	}
	if avg, ok := e.speed.Mean(now, 60*time.Second); ok {
		lo, hi, _ := e.speed.MinMax(now, 60*time.Second)
		if avg >= 80 && hi-lo < 25 {
			return PhaseHighway
		}
		if avg < 40 && lo < 5 && hi > 15 {
			return PhaseStopGo
		}
	}
	return PhaseWarm
}

// Assessment is the engine alert result.
type Assessment struct {
	Level            int
	Reason           string
	Phase            Phase
	R10, R30, R60    float64 // degF per minute (valid only if the matching Ok flag)
	Ok10, Ok30, Ok60 bool
	Urgent           bool
	Stale            bool
	AboveNormal      bool
}

// AssessEngine applies the alert rules. prevLevel is used to hold the level
// through stale data (never silently fall back to Normal on lost comms).
func AssessEngine(e *EngineState, th Thresholds, now time.Time, factoryWarn bool, prev int, consecHot int, staleAfter time.Duration) Assessment {
	a := Assessment{Level: 1, Phase: e.Phase(now)}
	last, ok := e.ect.Last()
	if !ok {
		a.Level, a.Reason = 0, "no engine coolant reading yet"
		return a
	}
	if r, ok := e.ect.RatePerMin(now, 10*time.Second); ok {
		a.R10, a.Ok10 = r*1.8, true
	}
	if r, ok := e.ect.RatePerMin(now, 30*time.Second); ok {
		a.R30, a.Ok30 = r*1.8, true
	}
	if r, ok := e.ect.RatePerMin(now, 60*time.Second); ok {
		a.R60, a.Ok60 = r*1.8, true
	}
	if now.Sub(last.T) > staleAfter {
		a.Stale = true
	}
	// Absolute and factory conditions override every trend calculation.
	if factoryWarn {
		a.Level, a.Reason = 5, "factory high-temperature warning (marked by driver)"
		return a
	}
	if last.V >= CriticalC && consecHot >= 2 {
		a.Level, a.Reason = 5, fmt.Sprintf("coolant at or above %s", units.Full(CriticalC))
		return a
	}
	if prev == 5 && last.V >= CriticalC-3 { // stay critical until clearly cooling
		a.Level, a.Reason = 5, fmt.Sprintf("coolant still within %s of the %s stop limit", units.Span(3), units.Full(CriticalC))
		return a
	}
	if last.V > WarmMaxC {
		a.AboveNormal = true
	}
	lvl := 1
	reason := "temperatures behaving normally"
	if a.Ok60 && a.Ok30 && a.Phase != PhaseColdWarmup && a.Phase != PhaseEngineOff {
		// Sustained: needs both the 30 s and 60 s fits.
		// The 60 s fit sets the band; the 30 s fit must still show at least
		// half of that band's rate (the sensor has 1 C steps, so a 30 s fit
		// alone is too noisy to decide a band).
		l := th.levelFor(a.R60)
		if l > 1 && a.R30 < th.floorOf(l)*0.5 {
			l--
		}
		a.Urgent = a.R30 >= th.Urgent && a.R60 >= th.Urgent
		if a.Phase == PhaseRestart {
			l = 1 // the first 30 s after an engine restart are not judged
		}
		switch {
		case last.V < capWarmupC:
			l = 1
		case last.V < capUnderThrC:
			l = min(l, 2)
		}
		if (a.Phase == PhaseHeavyAccel || a.Phase == PhaseHill) && last.V <= WarmMaxC && l > 1 {
			l-- // heat rise is expected under load, so one band lower
		}
		if l > 1 {
			lvl = l
			reason = "sustained rise (provisional heuristic)"
		}
	}
	if a.AboveNormal && lvl < 2 {
		lvl, reason = 2, fmt.Sprintf("above Toyota warmed-up range (%s)", units.Full(WarmMaxC))
	}
	a.Level, a.Reason = lvl, reason
	if a.Stale && prev > lvl {
		a.Level, a.Reason = prev, "coolant data stale; holding the last alert level"
	}
	return a
}
