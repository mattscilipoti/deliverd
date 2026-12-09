// monitor.go: the state of one coolmon session. Readings come in through
// Ingest (from the poller, or from tests); Monitor keeps the time-stamped
// series, the sampling statistics (actual interval, missed, delayed, invalid,
// stale readings), the engine and inverter alert levels with their history, and
// the data the report is built from. It does no I/O except the session log.
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"obdx/units"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Clock lets the simulator run faster than real time (-simx).
type Clock struct {
	start time.Time
	mult  float64
}

func NewClock(mult float64) *Clock { return &Clock{start: time.Now(), mult: mult} }
func (c *Clock) Now() time.Time {
	if c.mult == 1 {
		return time.Now()
	}
	return c.start.Add(time.Duration(float64(time.Since(c.start)) * c.mult))
}
func (c *Clock) Sleep(d time.Duration) { time.Sleep(time.Duration(float64(d) / c.mult)) }

// Chan is one polled value.
type Chan struct {
	Name, Label, Header, Cmd string
	Svc, PID                 int
	Off, N                   int
	Scale, Add               float64
	Target                   time.Duration
	Inverter                 bool
	Spec                     *InvSpec
}

// CommStat is the sampling health of one channel.
type CommStat struct {
	Target                          time.Duration
	Count, Invalid, Missed, Delayed int
	Last                            time.Time
	sumGap                          time.Duration
	nGap                            int
	Unsupported                     bool
	LastErr                         string
	negStreak                       int
}

func (c *CommStat) Actual() (time.Duration, bool) {
	if c.nGap == 0 {
		return 0, false
	}
	return c.sumGap / time.Duration(c.nGap), true
}

type AlertEvent struct {
	T      time.Time
	System string // engine | inverter
	From   int
	To     int
	Reason string
	ECT    float64
	Rate   float64
}

type TripPt struct {
	T          time.Time
	ECT        float64
	RPM, Speed float64
	Phase      Phase
}

type phStat struct {
	N        int
	Sum, Max float64
	Secs     float64
}

type InvChan struct {
	Spec   *InvSpec
	Series *Series
}

type Monitor struct {
	mu       sync.Mutex
	Clock    *Clock
	Th       Thresholds
	Eng      *EngineState
	Inv      map[string]*InvChan
	InvOrder []string
	Comm     map[string]*CommStat
	Vals     map[string]Reading // latest iat, load, ambient, speed, rpm

	Level, InvLevel      int
	Assess               Assessment
	InvReason            string
	levelSince           time.Time
	consecHot            int
	FactoryWarn, InvWarn bool
	Events               []AlertEvent
	Trip                 []TripPt
	notes                []string // comm events: disconnects, reconnects
	Connected            bool
	Disconnects          int

	Meta               SessionMeta
	DTCInitial, DTCEnd []string
	phase              map[Phase]*phStat
	lastPhaseT         time.Time
	Secs70, Secs80     float64
	logw               *os.File
	Speak              func(system string, level int)
	hist               map[string][]baseRow
	lastSpoken         time.Time
}

type SessionMeta struct {
	ID, Service, Profile string
	Start                time.Time
	Miles                int
	MilesSrc             string
	AmbientC, InitECT    *float64
	InitInv              map[string]float64
}

func NewMonitor(clock *Clock, th Thresholds, meta SessionMeta, logPath string) *Monitor {
	m := &Monitor{Clock: clock, Th: th, Eng: NewEngineState(), Inv: map[string]*InvChan{}, Comm: map[string]*CommStat{},
		Vals: map[string]Reading{}, Level: 0, Meta: meta, phase: map[Phase]*phStat{}, Connected: true}
	if logPath != "" {
		os.MkdirAll(filepath.Dir(logPath), 0o755)
		m.logw, _ = os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	}
	m.log(map[string]any{"kind": "session", "id": meta.ID, "service": meta.Service, "profile": meta.Profile,
		"miles": meta.Miles, "miles_src": meta.MilesSrc, "start": meta.Start.Format(time.RFC3339)})
	return m
}

func (m *Monitor) log(v map[string]any) {
	if m.logw == nil {
		return
	}
	b, _ := json.Marshal(v)
	m.logw.Write(append(b, '\n'))
}

func (m *Monitor) AddChannel(c Chan) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Comm[c.Name] = &CommStat{Target: c.Target}
	if c.Inverter {
		m.Inv[c.Name] = &InvChan{Spec: c.Spec, Series: NewSeries(15 * time.Minute)}
		m.InvOrder = append(m.InvOrder, c.Name)
	}
}

func (m *Monitor) Note(s string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notes = append(m.notes, m.Clock.Now().Format("15:04:05")+" "+s)
	m.log(map[string]any{"kind": "note", "t": m.Clock.Now().Format(time.RFC3339Nano), "msg": s})
}

func (m *Monitor) SetConnected(up bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Connected && !up {
		m.Disconnects++
		m.notes = append(m.notes, m.Clock.Now().Format("15:04:05")+" Bluetooth disconnected")
	} else if !m.Connected && up {
		m.notes = append(m.notes, m.Clock.Now().Format("15:04:05")+" Bluetooth reconnected")
	}
	m.Connected = up
	m.log(map[string]any{"kind": "link", "t": m.Clock.Now().Format(time.RFC3339Nano), "up": up})
}

// Fail records a reading that did not decode (no data, error, negative reply).
func (m *Monitor) Fail(ch string, t time.Time, err string, neg bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.Comm[ch]
	if c == nil {
		return
	}
	c.Invalid++
	c.LastErr = err
	if neg {
		c.negStreak++
		if c.negStreak >= 3 && ch != "ect" && ch != "rpm" && ch != "speed" {
			c.Unsupported = true
		}
	}
	m.log(map[string]any{"kind": "sample", "t": t.Format(time.RFC3339Nano), "ch": ch, "ok": false, "err": err})
}

// Ingest records one valid reading (value in the channel's unit: degC, rpm, km/h, %).
func (m *Monitor) Ingest(ch string, t time.Time, v float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.Comm[ch]
	if c != nil {
		c.negStreak = 0
		if !c.Last.IsZero() {
			gap := t.Sub(c.Last)
			c.sumGap += gap
			c.nGap++
			if gap > 2*c.Target {
				c.Delayed++
			}
			if gap > 3*c.Target {
				c.Missed += int(gap/c.Target) - 1
			}
		}
		c.Last = t
		c.Count++
	}
	m.log(map[string]any{"kind": "sample", "t": t.Format(time.RFC3339Nano), "ch": ch, "ok": true, "v": v})
	switch ch {
	case "ect":
		m.Eng.noteECT(t, v)
		if m.Meta.InitECT == nil {
			x := v
			m.Meta.InitECT = &x
		}
		if v >= CriticalC {
			m.consecHot++
		} else {
			m.consecHot = 0
		}
		if m.Secs70 == 0 && v >= 70 && m.Eng.StartECT < 70 {
			m.Secs70 = t.Sub(m.Eng.Started).Seconds()
		}
		if m.Secs80 == 0 && v >= 80 && m.Eng.StartECT < 80 {
			m.Secs80 = t.Sub(m.Eng.Started).Seconds()
		}
	case "rpm":
		m.Eng.noteRPM(t, v)
	case "speed":
		m.Eng.speed.Add(t, v)
	case "load":
		m.Eng.load.Add(t, v)
	}
	m.Vals[ch] = Reading{t, v}
	if ic := m.Inv[ch]; ic != nil {
		ic.Series.Add(t, v)
	}
	if ch == "ect" {
		m.assessLocked(t)
		if p := m.Eng.Phase(t); true {
			r, _ := m.Vals["rpm"]
			s, _ := m.Vals["speed"]
			m.Trip = append(m.Trip, TripPt{t, v, r.V, s.V, p})
			ps := m.phase[p]
			if ps == nil {
				ps = &phStat{}
				m.phase[p] = ps
			}
			ps.N++
			ps.Sum += v
			ps.Max = math.Max(ps.Max, v)
		}
	}
}

// Tick re-evaluates with the clock, so stale data is noticed with no new reading.
func (m *Monitor) Tick() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.assessLocked(m.Clock.Now())
}

func (m *Monitor) assessLocked(now time.Time) {
	a := AssessEngine(m.Eng, m.Th, now, m.FactoryWarn, m.Level, m.consecHot, 5*time.Second)
	// Hold a lower level for 45 s before stepping down, so a brief dip in the
	// fitted rate does not flap the driver message. Escalation is immediate.
	if a.Level < m.Level && m.Level < 5 && now.Sub(m.levelSince) < 45*time.Second && a.Level > 0 {
		a.Level, a.Reason = m.Level, a.Reason+" (holding level 45 s)"
	} else if a.Level < m.Level-1 && m.Level < 5 && a.Level > 0 {
		a.Level = m.Level - 1 // step down one level at a time
	}
	if a.Level != m.Level && a.Level > 0 {
		ect, _ := m.Eng.ect.Last()
		m.Events = append(m.Events, AlertEvent{now, "engine", m.Level, a.Level, a.Reason, ect.V, a.R60})
		m.log(map[string]any{"kind": "alert", "t": now.Format(time.RFC3339Nano), "system": "engine", "from": m.Level, "to": a.Level,
			"reason": a.Reason, "ect_c": ect.V, "rate_f_min": a.R60})
		m.Level, m.levelSince = a.Level, now
		m.speakLocked("engine", a.Level)
	} else if a.Level >= 4 && now.Sub(m.lastSpoken) > time.Duration(30-5*(a.Level-4)*2)*time.Second {
		m.speakLocked("engine", a.Level) // repeat high alerts
	}
	m.Assess = a
	m.assessInverter(now)
}

func (m *Monitor) speakLocked(system string, level int) {
	m.lastSpoken = m.Clock.Now()
	if m.Speak != nil {
		m.Speak(system, level)
	}
}

func (m *Monitor) assessInverter(now time.Time) {
	lvl, reason := 0, "no inverter temperature parameter is available (see Limits tab)"
	for _, name := range m.InvOrder {
		ic := m.Inv[name]
		cs := m.Comm[name]
		if cs.Unsupported || !ic.Spec.Verified {
			continue
		}
		last, ok := ic.Series.Last()
		if !ok {
			continue
		}
		if lvl == 0 {
			lvl, reason = 1, "inverter temperatures normal"
		}
		sp := ic.Spec
		l, why := 1, ""
		switch {
		case sp.StopC != nil && last.V >= *sp.StopC:
			l, why = 5, fmt.Sprintf("%s at or above its stop limit %s", sp.Label, units.Full(*sp.StopC))
		case sp.HighC != nil && last.V >= *sp.HighC:
			l, why = 4, fmt.Sprintf("%s at or above %s", sp.Label, units.Full(*sp.HighC))
		case sp.WarnC != nil && last.V >= *sp.WarnC:
			l, why = 3, fmt.Sprintf("%s at or above %s", sp.Label, units.Full(*sp.WarnC))
		}
		if sp.RiseFPerMin != nil && l < 2 {
			r30, ok30 := ic.Series.RatePerMin(now, 30*time.Second)
			r60, ok60 := ic.Series.RatePerMin(now, 60*time.Second)
			if ok30 && ok60 && r30*1.8 >= *sp.RiseFPerMin && r60*1.8 >= *sp.RiseFPerMin {
				l, why = 2, fmt.Sprintf("%s rising %s", sp.Label, units.RateAbsF(r60*1.8))
			}
		}
		if l > lvl {
			lvl, reason = l, why
		}
	}
	for _, c := range m.dtcAll() {
		if c == "P0A93" && lvl < 3 {
			lvl, reason = 3, "trouble code P0A93 (inverter cooling system performance) is stored"
		}
	}
	if m.InvWarn {
		lvl, reason = 5, "factory hybrid-system overheating warning (marked by driver)"
	}
	if lvl != m.InvLevel {
		m.Events = append(m.Events, AlertEvent{T: now, System: "inverter", From: m.InvLevel, To: lvl, Reason: reason})
		m.log(map[string]any{"kind": "alert", "t": now.Format(time.RFC3339Nano), "system": "inverter", "from": m.InvLevel, "to": lvl, "reason": reason})
		m.InvLevel = lvl
		if lvl > 0 {
			m.speakLocked("inverter", lvl)
		}
	}
	m.InvReason = reason
}

func (m *Monitor) dtcAll() []string {
	if len(m.DTCEnd) > 0 {
		return m.DTCEnd
	}
	return m.DTCInitial
}

func (m *Monitor) ToggleFactory(inverter bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if inverter {
		m.InvWarn = !m.InvWarn
	} else {
		m.FactoryWarn = !m.FactoryWarn
	}
	m.assessLocked(m.Clock.Now())
}

func (m *Monitor) SetDTCs(initial bool, codes []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sort.Strings(codes)
	if initial {
		m.DTCInitial = codes
	} else {
		m.DTCEnd = codes
	}
	m.log(map[string]any{"kind": "dtc", "initial": initial, "codes": codes, "t": m.Clock.Now().Format(time.RFC3339)})
}

// NewCodes are codes present at the end that were not there at the start.
func (m *Monitor) NewCodes() []string {
	had := map[string]bool{}
	for _, c := range m.DTCInitial {
		had[c] = true
	}
	var out []string
	for _, c := range m.DTCEnd {
		if !had[c] {
			out = append(out, c)
		}
	}
	return out
}

// Stale reports whether channel ch has not delivered for max(3x target, 5 s).
func (m *Monitor) staleLocked(ch string, now time.Time) bool {
	c := m.Comm[ch]
	if c == nil || c.Unsupported || c.Last.IsZero() {
		return false
	}
	lim := max(3*c.Target, 5*time.Second)
	return now.Sub(c.Last) > lim
}

func (m *Monitor) AbnormalEngine() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Level >= 2
}
