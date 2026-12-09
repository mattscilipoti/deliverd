// startup.go: obdx -startup, a manual cold-start tracker. Start it just before
// turning the car on. It waits for the engine ECU to wake, then logs one row
// every few seconds through warm-up (coolant, rpm, run time, load, ambient,
// voltage) to a JSONL time series, and ends with a summary row (starting
// coolant vs ambient, seconds to reach 70 and 80 degC). Cold-start behaviour is
// where a developing head-gasket or coolant problem tends to show first.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"obdx/events"
	"obdx/units"
)

// StartupRow is one JSONL line: a timed point, or the final summary.
type StartupRow struct {
	Kind       string   `json:"kind"` // startup-point | startup-summary
	Session    string   `json:"session"`
	Time       string   `json:"time"`
	TS         int      `json:"t_s"` // seconds since the first reply from the engine ECU
	OdometerMi *int     `json:"odometer_mi,omitempty"`
	CoolantC   *int     `json:"coolant_c,omitempty"`
	CoolantHvC *int     `json:"coolant_hybrid_c,omitempty"`
	RPM        *int     `json:"rpm,omitempty"`
	RunTimeS   *int     `json:"run_time_s,omitempty"`
	SpeedKmh   *int     `json:"speed_kmh,omitempty"`
	LoadPct    *int     `json:"load_pct,omitempty"`
	AmbientC   *int     `json:"ambient_c,omitempty"`
	VoltageV   *float64 `json:"voltage_v,omitempty"`
	// Summary only:
	StartCoolantC *int  `json:"start_coolant_c,omitempty"`
	ColdStart     *bool `json:"cold_start,omitempty"` // starting coolant within 8 degC of ambient
	SecsTo70      *int  `json:"secs_to_70c,omitempty"`
	SecsTo80      *int  `json:"secs_to_80c,omitempty"`
	Points        *int  `json:"points,omitempty"`
}

func appendJSON(file string, v any) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	b, _ := json.Marshal(v)
	_, err = f.WriteString(string(b) + "\n")
	return err
}

func runStartup(send func(string, time.Duration) string, listen func(time.Duration) string,
	file string, every, maxMin, waitMin, endC int, coldOnly bool) {
	for _, c := range initCmds {
		send(c, 8*time.Second)
	}
	session := time.Now().Format("2006-01-02T15:04:05")
	say := func(format string, a ...any) { // per-point chatter: interactive runs only
		if !quiet {
			fmt.Printf(format, a...)
		}
	}
	say("waiting up to %d min for the car to wake (start it now)...\n", waitMin)
	rlog("waiting up to %d min for the engine ECU to answer", waitMin)
	waitStart := time.Now()
	deadline := time.Now().Add(time.Duration(waitMin) * time.Minute)
	var first Snapshot
	for {
		first = readLive(send)
		if first.CoolantC != nil {
			break
		}
		if time.Now().After(deadline) {
			fmt.Println(stamped("startup: the car never answered; nothing logged"))
			rlog("RESULT never-answered: engine ECU silent for %d min, nothing logged", waitMin)
			setOutcome(events.ResultNoCar, fmt.Sprintf("engine ECU silent for %d min", waitMin), 0)
			return
		}
		time.Sleep(3 * time.Second)
	}
	if coldOnly && first.AmbientC != nil && *first.CoolantC-*first.AmbientC > 8 {
		fmt.Println(stamped(fmt.Sprintf("startup: not a cold start (coolant %s, ambient %s); nothing logged", units.Full(float64(*first.CoolantC)), units.Full(float64(*first.AmbientC)))))
		setOutcome(events.ResultSkipped, fmt.Sprintf("not a cold start: coolant %s vs ambient %s", units.Full(float64(*first.CoolantC)), units.Full(float64(*first.AmbientC))), 0)
		rlog("RESULT skipped-not-cold: coolant %s vs ambient %s (limit +%s), ECU answered after %ds, nothing logged", units.Full(float64(*first.CoolantC)), units.Full(float64(*first.AmbientC)), units.Span(8), int(time.Since(waitStart).Seconds()))
		return
	}
	t0 := time.Now()
	if first.AmbientC != nil {
		rlog("engine ECU answered after %ds: coolant %s, ambient %s; tracking warm-up", int(time.Since(waitStart).Seconds()), units.Full(float64(*first.CoolantC)), units.Full(float64(*first.AmbientC)))
	} else {
		rlog("engine ECU answered after %ds: coolant %s, ambient unknown; tracking warm-up", int(time.Since(waitStart).Seconds()), units.Full(float64(*first.CoolantC)))
	}
	say("car awake: coolant %d C. Logging every %ds until %d C or %d min.\n", *first.CoolantC, every, endC, maxMin)

	// Odometer once, from the broadcast frame (passive).
	var odo *int
	send("ATCRA611", 3*time.Second)
	for _, f := range parseFrames(listen(4 * time.Second)) {
		var b []int
		for _, t := range strings.Fields(f.data) {
			var n int
			fmt.Sscanf(t, "%x", &n)
			b = append(b, n)
		}
		if f.id == "611" && len(b) >= 8 {
			odo = ip(b[5]<<16 | b[6]<<8 | b[7])
		}
	}
	send("ATCRA", 3*time.Second)
	send("ATAR", 3*time.Second)

	var (
		points, misses int
		startC         = *first.CoolantC
		startAmb       *int
		to70, to80     *int
	)
	cur := first
	endReason := ""
	for {
		ts := int(time.Since(t0).Seconds())
		row := StartupRow{Kind: "startup-point", Session: session, Time: cur.Time, TS: ts,
			CoolantC: cur.CoolantC, CoolantHvC: cur.CoolantHvC, RPM: cur.RPM, RunTimeS: cur.RunTimeS,
			SpeedKmh: cur.SpeedKmh, LoadPct: cur.LoadPct, AmbientC: cur.AmbientC, VoltageV: cur.VoltageV}
		if points == 0 {
			row.OdometerMi = odo
		}
		if cur.CoolantC == nil {
			misses++
		} else {
			misses = 0
			if startAmb == nil && cur.AmbientC != nil {
				startAmb = cur.AmbientC
			}
			if *cur.CoolantC >= 70 && to70 == nil {
				to70 = ip(ts)
			}
			if *cur.CoolantC >= 80 && to80 == nil {
				to80 = ip(ts)
			}
		}
		must(appendJSON(file, row), "write point")
		points++
		if cur.CoolantC != nil {
			rpm := 0
			if cur.RPM != nil {
				rpm = *cur.RPM
			}
			say("%4ds  coolant %3d C  rpm %4d\n", ts, *cur.CoolantC, rpm)
		}
		if cur.CoolantC != nil && *cur.CoolantC >= endC {
			endReason = fmt.Sprintf("coolant reached %s", units.Full(float64(endC)))
			break
		}
		if ts >= maxMin*60 {
			endReason = fmt.Sprintf("%d min limit", maxMin)
			break
		}
		if misses >= 12 {
			endReason = "the car stopped answering"
			break
		}
		next := time.Now().Add(time.Duration(every) * time.Second)
		for time.Now().Before(next) {
			time.Sleep(200 * time.Millisecond)
		}
		cur = readLive(send)
	}

	sum := StartupRow{Kind: "startup-summary", Session: session, Time: time.Now().Format(time.RFC3339),
		TS: int(time.Since(t0).Seconds()), OdometerMi: odo, StartCoolantC: ip(startC),
		AmbientC: startAmb, SecsTo70: to70, SecsTo80: to80, Points: ip(points)}
	if startAmb != nil {
		cold := startC-*startAmb <= 8
		sum.ColdStart = &cold
	}
	must(appendJSON(file, sum), "write summary")
	desc := fmt.Sprintf("done: %d points, start %s", points, units.Full(float64(startC)))
	if startAmb != nil {
		desc += fmt.Sprintf(" (ambient %s)", units.Full(float64(*startAmb)))
	}
	if to70 != nil {
		desc += fmt.Sprintf(", %s at %ds", units.Full(70), *to70)
	}
	if to80 != nil {
		desc += fmt.Sprintf(", %s at %ds", units.Full(80), *to80)
	}
	fmt.Println(stamped("startup " + desc + " -> " + file))
	setOutcome(events.ResultOK, strings.TrimPrefix(desc, "done: ")+"; ended: "+endReason, points)
	rlog("RESULT success: %s; ended because %s -> %s", strings.TrimPrefix(desc, "done: "), endReason, file)
}
