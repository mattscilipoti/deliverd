// report.go: baselines, charts and the final maintenance report. Baselines are
// per-phase summaries of past sessions (baselines.jsonl); they are compared for
// information only and never lower an alert or override a Toyota limit.
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"obdx/units"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type baseRow struct {
	Time     string  `json:"time"`
	Phase    string  `json:"phase"`
	N        int     `json:"n"`
	MeanC    float64 `json:"mean_c"`
	MaxC     float64 `json:"max_c"`
	AmbientC float64 `json:"ambient_c"`
	HasAmb   bool    `json:"has_ambient"`
	Secs80   float64 `json:"secs_to_80c,omitempty"`
}

func loadBaselines(path string) map[string][]baseRow {
	out := map[string][]baseRow{}
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, l := range strings.Split(string(b), "\n") {
		var r baseRow
		if json.Unmarshal([]byte(l), &r) == nil && r.Phase != "" {
			out[r.Phase] = append(out[r.Phase], r)
		}
	}
	return out
}

// SaveBaselines appends one row per phase with at least 30 readings, so a few
// seconds of a phase cannot become a baseline.
func (m *Monitor) SaveBaselines(path string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	os.MkdirAll(filepath.Dir(path), 0o755)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return 0
	}
	defer f.Close()
	n := 0
	for p, s := range m.phase {
		if s.N < 30 || p == PhaseEngineOff || p == PhaseUnknown || p == PhaseRestart {
			continue
		}
		r := baseRow{Time: m.Clock.Now().Format(time.RFC3339), Phase: p.String(), N: s.N, MeanC: s.Sum / float64(s.N), MaxC: s.Max}
		if a, ok := m.Vals["ambient"]; ok {
			r.AmbientC, r.HasAmb = a.V, true
		}
		if p == PhaseColdWarmup {
			r.Secs80 = m.Secs80
		}
		b, _ := json.Marshal(r)
		f.Write(append(b, '\n'))
		n++
	}
	return n
}

// BaselineNote compares the running mean of the current phase with history.
func (m *Monitor) BaselineNote(p Phase) string {
	rows := m.hist[p.String()]
	ps := m.phase[p]
	if len(rows) < 3 {
		return fmt.Sprintf("baseline for %s: %d earlier sessions (needs 3)", p, len(rows))
	}
	if ps == nil || ps.N < 30 {
		return fmt.Sprintf("baseline for %s: collecting (%d earlier sessions)", p, len(rows))
	}
	var sum float64
	for _, r := range rows {
		sum += r.MeanC
	}
	mean := sum / float64(len(rows))
	var v float64
	for _, r := range rows {
		v += (r.MeanC - mean) * (r.MeanC - mean)
	}
	sd := math.Sqrt(v / float64(len(rows)))
	now := ps.Sum / float64(ps.N)
	tag := "in line with history"
	if now > mean+math.Max(3, 2*sd) {
		tag = "RUNNING WARMER THAN HISTORY (information only)"
	}
	return fmt.Sprintf("%s: now %s vs history %s (%s, n=%d) %s", p, units.Full(now), units.Full(mean), units.Delta(now-mean), len(rows), tag)
}

// Drift compares the mean of the latest sessions with the earlier ones per phase.
func driftLines(h map[string][]baseRow) []string {
	var out []string
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		rows := h[k]
		if len(rows) < 8 {
			continue
		}
		recent, early := rows[len(rows)-4:], rows[:len(rows)-4]
		avg := func(rs []baseRow) float64 {
			var s float64
			for _, r := range rs {
				s += r.MeanC
			}
			return s / float64(len(rs))
		}
		d := avg(recent) - avg(early)
		out = append(out, fmt.Sprintf("%s: latest 4 sessions %s vs the %d before (ambient not corrected)", k, units.Delta(d), len(early)))
	}
	return out
}

const sparkRunes = "▁▂▃▄▅▆▇█"

func spark(vals []float64, width int, lo, hi float64) string {
	if len(vals) == 0 {
		return strings.Repeat(" ", width)
	}
	if hi <= lo {
		hi = lo + 1
	}
	var sb strings.Builder
	rs := []rune(sparkRunes)
	for i := 0; i < width; i++ {
		a, b := i*len(vals)/width, (i+1)*len(vals)/width
		if b <= a {
			b = a + 1
		}
		if b > len(vals) {
			b = len(vals)
		}
		var s float64
		for _, v := range vals[a:b] {
			s += v
		}
		x := (s/float64(b-a) - lo) / (hi - lo)
		idx := int(math.Round(x * float64(len(rs)-1)))
		sb.WriteRune(rs[max(0, min(len(rs)-1, idx))])
	}
	return sb.String()
}

// chart draws vals (in the primary unit, see tripVals) as a w x h character plot
// with a left axis and marks for Toyota's 176 F thermostat, 212 F warmed-up top
// and 221 F stop value (shown at their Celsius equivalents when C is primary).
func chart(vals []float64, w, h int) []string {
	if len(vals) == 0 {
		return []string{"(no data)"}
	}
	lo, hi := units.ValueF(60), units.ValueF(230)
	grid := make([][]rune, h)
	for r := range grid {
		grid[r] = []rune(strings.Repeat(" ", w))
	}
	row := func(f float64) int {
		return max(0, min(h-1, h-1-int(math.Round((f-lo)/(hi-lo)*float64(h-1)))))
	}
	for _, ref := range []struct {
		f float64
		c rune
	}{{units.ValueF(176), '·'}, {units.ValueF(212), '-'}, {units.ValueF(221), '='}} {
		for x := 0; x < w; x++ {
			grid[row(ref.f)][x] = ref.c
		}
	}
	for x := 0; x < w; x++ {
		a, b := x*len(vals)/w, (x+1)*len(vals)/w
		if b <= a {
			b = a + 1
		}
		if b > len(vals) {
			b = len(vals)
		}
		var s float64
		for _, v := range vals[a:b] {
			s += v
		}
		grid[row(s/float64(b-a))][x] = '█'
	}
	out := make([]string, h)
	for r := range grid {
		f := hi - float64(r)*(hi-lo)/float64(h-1)
		out[r] = fmt.Sprintf("%3.0f%s │%s", f, units.Symbol(), string(grid[r]))
	}
	return out
}

// tripVals is the trip's coolant series in the user's primary unit, for the chart.
func (m *Monitor) tripVals() []float64 {
	v := make([]float64, len(m.Trip))
	for i, p := range m.Trip {
		v[i] = units.Value(p.ECT)
	}
	return v
}

func fmtDur(d time.Duration) string {
	d = d.Round(time.Second)
	return fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60)
}

// Report builds the maintenance report text (Markdown).
func (m *Monitor) Report() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var b strings.Builder
	w := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	end := m.Clock.Now()
	w("# Cooling system test report")
	w("")
	w("- Vehicle: 2013 Toyota Prius v, 1.8 L 2ZR-FXE, adapter Veepeak OBDCheck BLE+")
	w("- Date: %s (session %s, %s)", m.Meta.Start.Format("2006-01-02 15:04 MST"), m.Meta.ID, fmtDur(end.Sub(m.Meta.Start)))
	if m.Meta.Miles > 0 {
		w("- Mileage: %d mi (%s)", m.Meta.Miles, m.Meta.MilesSrc)
	} else {
		w("- Mileage: not recorded")
	}
	w("- Cooling system serviced: %s", m.Meta.Service)
	w("- Sampling profile: %s", m.Meta.Profile)
	w("")

	ectMax, ectMin := m.Eng.ect.Max, m.Eng.ect.Min
	abnormal := []string{}
	for _, e := range m.Events {
		if e.To >= 3 && e.To > e.From {
			abnormal = append(abnormal, fmt.Sprintf("%s level %d (%s) at %s: %s", e.System, e.To, levelNames[e.To], e.T.Format("15:04:05"), e.Reason))
		}
	}
	if m.Eng.ect.n > 0 && ectMax > WarmMaxC {
		abnormal = append(abnormal, fmt.Sprintf("engine coolant exceeded Toyota's warmed-up range (max %s)", units.Full(ectMax)))
	}
	if n := m.NewCodes(); len(n) > 0 {
		abnormal = append(abnormal, "new trouble codes after the drive: "+strings.Join(n, ", "))
	}
	w("## Result")
	w("")
	if m.Eng.ect.n == 0 {
		w("- **Not enough data.** No engine coolant reading was recorded.")
	} else if len(abnormal) == 0 {
		w("1. **No abnormal temperature behavior detected** in this session (%d engine coolant readings).", m.Comm["ect"].Count)
	} else {
		w("2. **Abnormal behavior detected** (details below).")
		for _, a := range abnormal {
			w("   - %s", a)
		}
	}
	w("3. **Mechanical verification is still required.** OBD temperatures cannot show that all trapped air is out of the system or that coolant is circulating correctly. Toyota's bleeding procedure and a hands-on inspection (level, hoses, leaks, fan, a cold-engine recheck) remain necessary. This report does not declare the cooling system healthy.")
	w("")

	w("## Engine coolant")
	w("")
	if m.Eng.ect.n > 0 {
		w("- Initial: %s; maximum %s at %s; minimum %s", units.Full(m.Meta.StartECT()), units.Full(ectMax), m.Eng.ect.MaxAt.Format("15:04:05"), units.Full(ectMin))
		if m.Secs70 > 0 || m.Secs80 > 0 {
			w("- Warm-up from %s: %s to %s, %s to %s (thermostat range starts)", units.Full(m.Eng.StartECT), secsOrDash(m.Secs70), units.Full(70), secsOrDash(m.Secs80), units.Full(80))
		} else if m.Eng.StartECT >= ColdStartC {
			w("- Warm-up: the engine was already warm at the start, so there is no cold-start curve in this session.")
		}
		var above float64
		for i := 1; i < len(m.Trip); i++ {
			if m.Trip[i].ECT > WarmMaxC {
				above += m.Trip[i].T.Sub(m.Trip[i-1].T).Seconds()
			}
		}
		w("- Time above 212 F: %.0f s. Peak 60 s rise seen: %s", above, m.peakRise())
		w("- Stability: after warm-up the coolant stayed between %s", m.warmBand())
	}
	w("")
	w("```")
	for _, l := range chart(m.tripVals(), 72, 14) {
		w("%s", l)
	}
	w("      %s → %s   (· %s thermostat, - %s top of normal, = %s stop)", m.Meta.Start.Format("15:04"), end.Format("15:04"), units.FullF(176), units.FullF(212), units.FullF(221))
	w("```")
	w("")
	w("Time by phase:")
	var ps []Phase
	for p := range m.phase {
		ps = append(ps, p)
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i] < ps[j] })
	for _, p := range ps {
		s := m.phase[p]
		w("- %s: %d readings, mean %s, max %s", p, s.N, units.Full(s.Sum/float64(s.N)), units.Full(s.Max))
	}
	w("")

	w("## Inverter cooling")
	w("")
	any := false
	for _, n := range m.InvOrder {
		ic, cs := m.Inv[n], m.Comm[n]
		if cs.Unsupported || ic.Series.n == 0 {
			continue
		}
		any = true
		tag := ""
		if !ic.Spec.Verified {
			tag = " (UNVERIFIED parameter, not used for alerts)"
		}
		w("- %s: max %s, min %s%s", ic.Spec.Label, units.Full(ic.Series.Max), units.Full(ic.Series.Min), tag)
	}
	if !any {
		w("- **Unavailable.** No inverter temperature parameter could be read. Toyota-specific addresses for this car are not verified (see README.md), so the inverter was not monitored. Only trouble codes (P0A93) and the factory warning can be used.")
	}
	w("")

	w("## Trouble codes (read only; coolmon never clears codes)")
	w("")
	w("- Before: %s", codesText(m.DTCInitial))
	w("- After: %s", codesText(m.DTCEnd))
	w("- New since the start: %s", codesText(m.NewCodes()))
	w("")

	w("## Alerts generated")
	w("")
	if len(m.Events) == 0 {
		w("- none")
	}
	for _, e := range m.Events {
		w("- %s %s: level %d → %d (%s): %s", e.T.Format("15:04:05"), e.System, e.From, e.To, levelNames[e.To], e.Reason)
	}
	w("")

	w("## Sampling quality")
	w("")
	w("| channel | target | actual mean | readings | missed | delayed | invalid | note |")
	w("|---|---|---|---|---|---|---|---|")
	names := make([]string, 0, len(m.Comm))
	for n := range m.Comm {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		c := m.Comm[n]
		act := "-"
		if a, ok := c.Actual(); ok {
			act = fmt.Sprintf("%.2f s", a.Seconds())
		}
		note := ""
		if c.Unsupported {
			note = "not supported by the car"
		}
		w("| %s | %.0f s | %s | %d | %d | %d | %d | %s |", n, c.Target.Seconds(), act, c.Count, c.Missed, c.Delayed, c.Invalid, note)
	}
	w("")
	w("Bluetooth disconnections: %d", m.Disconnects)
	for _, n := range m.notes {
		w("- %s", n)
	}
	w("")

	w("## Recommended follow-up")
	w("")
	w("- Recheck the coolant level in the reservoir when the engine is fully cold, and again after a few drive cycles (never open a hot reservoir or radiator cap).")
	w("- Look for leaks at the drain, hose and water-pump areas after the car has cooled.")
	w("- Confirm that the Toyota bleeding procedure for the serviced system was completed.")
	if len(abnormal) > 0 {
		w("- Have the abnormal events above inspected before relying on the car for long trips.")
	}
	if !any {
		w("- To monitor the inverter, find its parameter address on this car (README.md, `-discover`) and enter it in inverter-pids.json.")
	}
	if d := driftLines(m.hist); len(d) > 0 {
		w("")
		w("## Long-term drift (information only)")
		w("")
		for _, l := range d {
			w("- %s", l)
		}
	}
	return b.String()
}

func (s SessionMeta) StartECT() float64 {
	if s.InitECT != nil {
		return *s.InitECT
	}
	return 0
}

func secsOrDash(s float64) string {
	if s == 0 {
		return "not reached"
	}
	return fmtDur(time.Duration(s * float64(time.Second)))
}

func codesText(c []string) string {
	if len(c) == 0 {
		return "none"
	}
	out := make([]string, len(c))
	for i, x := range c {
		out[i] = x
		if d, ok := CoolingCodes[x]; ok {
			out[i] += " (" + d + ")"
		}
	}
	return strings.Join(out, ", ")
}

func (m *Monitor) peakRise() string {
	var peak float64
	for i := range m.Trip {
		if m.Trip[i].Phase == PhaseColdWarmup || m.Trip[i].Phase == PhaseEngineOff {
			continue
		}
		for j := i - 1; j >= 0 && m.Trip[i].T.Sub(m.Trip[j].T) <= 60*time.Second; j-- {
			if m.Trip[i].T.Sub(m.Trip[j].T) >= 50*time.Second {
				peak = math.Max(peak, m.Trip[i].ECT-m.Trip[j].ECT)
				break
			}
		}
	}
	return fmt.Sprintf("%s in 60 s (warmed-up phases only)", units.Span(peak))
}

func (m *Monitor) warmBand() string {
	lo, hi, n := 1e9, -1e9, 0
	for _, p := range m.Trip {
		if p.Phase == PhaseColdWarmup || p.Phase == PhaseEngineOff {
			continue
		}
		lo, hi, n = math.Min(lo, p.ECT), math.Max(hi, p.ECT), n+1
	}
	if n == 0 {
		return "(no warmed-up readings)"
	}
	return fmt.Sprintf("%s and %s (%d readings)", units.Full(lo), units.Full(hi), n)
}
