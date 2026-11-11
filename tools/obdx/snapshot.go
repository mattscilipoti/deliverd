// snapshot.go: obdx -snapshot, a cron-friendly vehicle snapshot logger. Each run
// reads a few standard PIDs, stored trouble codes and the odometer (broadcast
// CAN ID 611), then appends one JSON line to a file only when a rule says it is
// worth keeping (a warm-engine sample, up to 4 a day; weekly; DTC change) or
// when -force is given. A run with no adapter in range exits silently.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"obdx/events"
)

// Snapshot is one JSONL row. Nil fields mean "not read".
type Snapshot struct {
	Time       string   `json:"time"`
	Reason     string   `json:"reason"` // warm-sample (older rows: daily-warm), weekly, dtc-change, forced
	OdometerMi *int     `json:"odometer_mi,omitempty"`
	CoolantC   *int     `json:"coolant_c,omitempty"`        // 0105 from the engine ECU (7E8)
	CoolantHvC *int     `json:"coolant_hybrid_c,omitempty"` // 0105 from the hybrid ECU (7EA)
	RPM        *int     `json:"rpm,omitempty"`
	RunTimeS   *int     `json:"run_time_s,omitempty"` // 011F, seconds since engine start
	SpeedKmh   *int     `json:"speed_kmh,omitempty"`
	AmbientC   *int     `json:"ambient_c,omitempty"` // 0146 from the hybrid ECU
	LoadPct    *int     `json:"load_pct,omitempty"`
	VoltageV   *float64 `json:"voltage_v,omitempty"` // 0142
	DTCStored  []string `json:"dtc_stored"`          // mode 03
	DTCPending []string `json:"dtc_pending"`         // mode 07
	EngineOK   bool     `json:"engine_warm"`
}

func ip(v int) *int { return &v }

// pidBytes returns the data bytes of a mode-01 reply per responding ECU id.
func pidBytes(text string, pid int) map[string][]int {
	out := map[string][]int{}
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) < 4 || len(f[0]) != 3 {
			continue
		}
		var b []int
		for _, t := range f[1:] {
			var n int
			if _, err := fmt.Sscanf(t, "%x", &n); err != nil || len(t) != 2 {
				break
			}
			b = append(b, n)
		}
		if len(b) >= 4 && b[0] <= 7 && b[1] == 0x41 && b[2] == pid {
			out[f[0]] = b[3 : 1+b[0]]
		}
	}
	return out
}

// dtcList decodes a single-frame mode 03/07 reply (43/47, then a count byte, then
// 2-byte codes). Multi-frame replies are returned as "multiframe:<raw>" so they
// are kept, not decoded. [unverified on this car beyond the no-code case]
func dtcList(text string, respSvc int) []string {
	codes := []string{}
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) < 3 || len(f[0]) != 3 {
			continue
		}
		var b []int
		for _, t := range f[1:] {
			var n int
			if _, err := fmt.Sscanf(t, "%x", &n); err != nil || len(t) != 2 {
				break
			}
			b = append(b, n)
		}
		if len(b) >= 3 && b[0]>>4 == 1 {
			codes = append(codes, "multiframe:"+strings.TrimSpace(l))
			continue
		}
		if len(b) < 3 || b[1] != respSvc {
			continue
		}
		payload := b[2 : 1+b[0]] // count, then pairs
		for i := 1; i+1 < len(payload); i += 2 {
			if payload[i] == 0 && payload[i+1] == 0 {
				continue
			}
			a, c := payload[i], payload[i+1]
			codes = append(codes, fmt.Sprintf("%c%d%X%02X", "PCBU"[a>>6], (a>>4)&3, a&0xF, c))
		}
	}
	return codes
}

func runSnapshot(send func(string, time.Duration) string, listen func(time.Duration) string,
	file string, force bool, minC, minRunS, maxWarm, warmGapMin int) {
	for _, c := range initCmds {
		send(c, 8*time.Second)
	}
	s := readLive(send)
	s.DTCStored = dtcList(send("03", 5*time.Second), 0x43)
	s.DTCPending = dtcList(send("07", 5*time.Second), 0x47)

	// Odometer: passive broadcast ID 611, bytes 5-7 big-endian = miles.
	send("ATCRA611", 3*time.Second)
	for _, f := range parseFrames(listen(4 * time.Second)) {
		var b []int
		for _, t := range strings.Fields(f.data) {
			var n int
			fmt.Sscanf(t, "%x", &n)
			b = append(b, n)
		}
		if f.id == "611" && len(b) >= 8 {
			s.OdometerMi = ip(b[5]<<16 | b[6]<<8 | b[7])
		}
	}
	send("ATCRA", 3*time.Second)
	send("ATAR", 3*time.Second)

	s.EngineOK = s.RPM != nil && *s.RPM > 0 && s.CoolantC != nil && *s.CoolantC >= minC &&
		s.RunTimeS != nil && *s.RunTimeS >= minRunS

	prev := readSnapshots(file)
	switch reason := decide(s, prev, force, maxWarm, time.Duration(warmGapMin)*time.Minute); reason {
	case "":
		fmt.Println(stamped("snapshot skipped (no rule matched)"))
		setOutcome(events.ResultSkipped, "no rule matched", 0)
	default:
		s.Reason = reason
		must(appendSnapshot(file, s), "append snapshot")
		fmt.Println(stamped("snapshot written: " + reason + " -> " + file))
		setOutcome(events.ResultOK, reason, 1)
	}
}

// decide returns why this snapshot should be kept, or "" to skip it.
func decide(s Snapshot, prev []Snapshot, force bool, maxWarm int, warmGap time.Duration) string {
	if force {
		return "forced"
	}
	now, _ := time.Parse(time.RFC3339, s.Time)
	day := now.Format("2006-01-02")
	warmToday, lastWarm, anyLast := 0, time.Time{}, time.Time{}
	var last *Snapshot
	for i := range prev {
		t, err := time.Parse(time.RFC3339, prev[i].Time)
		if err != nil {
			continue
		}
		if t.After(anyLast) {
			anyLast = t
			last = &prev[i]
		}
		if prev[i].EngineOK && t.Local().Format("2006-01-02") == day {
			warmToday++
			if t.After(lastWarm) {
				lastWarm = t
			}
		}
	}
	// Up to maxWarm warm samples per local day, at least warmGap apart, so they
	// spread across the day and land in different load bands.
	if s.EngineOK && warmToday < maxWarm && (lastWarm.IsZero() || now.Sub(lastWarm) >= warmGap) {
		return "warm-sample"
	}
	if s.OdometerMi != nil && (anyLast.IsZero() || now.Sub(anyLast) >= 7*24*time.Hour) {
		return "weekly"
	}
	if last != nil && strings.Join(s.DTCStored, ",") != strings.Join(last.DTCStored, ",") {
		return "dtc-change"
	}
	return ""
}

func readSnapshots(file string) []Snapshot {
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Snapshot
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var s Snapshot
		if json.Unmarshal(sc.Bytes(), &s) == nil {
			out = append(out, s)
		}
	}
	return out
}

func appendSnapshot(file string, s Snapshot) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	b, _ := json.Marshal(s)
	_, err = io.WriteString(f, string(b)+"\n")
	return err
}

// readLive reads the standard live PIDs (coolant, rpm, run time, speed, load,
// ambient, voltage) from the engine/hybrid ECUs. Fields stay nil when an ECU
// does not answer (for example, with the car off).
func readLive(send func(string, time.Duration) string) Snapshot {
	s := Snapshot{Time: time.Now().Format(time.RFC3339)}
	engine := func(pid string, n int) []int { // reply from the engine ECU 7E8
		v, ok := pidBytes(send("01"+pid, 4*time.Second), n)["7E8"]
		if !ok {
			return nil
		}
		return v
	}
	if r := pidBytes(send("0105", 4*time.Second), 0x05); len(r) > 0 {
		if v, ok := r["7E8"]; ok && len(v) >= 1 {
			s.CoolantC = ip(v[0] - 40)
		}
		if v, ok := r["7EA"]; ok && len(v) >= 1 {
			s.CoolantHvC = ip(v[0] - 40)
		}
	}
	if v := engine("0C", 0x0C); len(v) >= 2 {
		s.RPM = ip((v[0]*256 + v[1]) / 4)
	}
	if v := engine("1F", 0x1F); len(v) >= 2 {
		s.RunTimeS = ip(v[0]*256 + v[1])
	}
	if v := engine("0D", 0x0D); len(v) >= 1 {
		s.SpeedKmh = ip(v[0])
	}
	if v := engine("04", 0x04); len(v) >= 1 {
		s.LoadPct = ip(v[0] * 100 / 255)
	}
	if v, ok := pidBytes(send("0146", 4*time.Second), 0x46)["7EA"]; ok && len(v) >= 1 {
		s.AmbientC = ip(v[0] - 40)
	}
	if v := engine("42", 0x42); len(v) >= 2 {
		x := float64(v[0]*256+v[1]) / 1000
		s.VoltageV = &x
	}
	return s
}
