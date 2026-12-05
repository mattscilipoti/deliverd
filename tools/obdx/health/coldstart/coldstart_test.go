// Tests for the cold-start protocol. The scenarios copy the real cases seen in
// obdx-2026-11.db (COLDSTART.md): a clean cold start, a recorder that joined
// mid-drive, hybrid restarts inside a drive, and missing coolant or ambient.
package coldstart

import (
	"testing"
	"time"

	"obdx/store"
)

var t0 = time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)

func at(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }

func rd(name string, pts ...[2]float64) []store.Reading {
	var out []store.Reading
	for _, p := range pts {
		out = append(out, store.Reading{Name: name, Time: at(p[0]), Value: p[1]})
	}
	return out
}

// rpmRun gives 1 s rpm samples from a to b: value v.
func rpmRun(a, b, v float64) [][2]float64 {
	var out [][2]float64
	for t := a; t <= b; t++ {
		out = append(out, [2]float64{t, v})
	}
	return out
}

func kinds(s []Start) []Kind {
	var k []Kind
	for _, x := range s {
		k = append(k, x.Kind)
	}
	return k
}

func eq(a, b []Kind) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A cold morning: run_time 23 s at +30 s (so the drive began at about +7 s),
// engine starts at +10 s with coolant 14 C and ambient 8 C.
func TestColdStart(t *testing.T) {
	rpm := append(rpmRun(0, 9, 0), rpmRun(10, 20, 900)...)
	in := Input{
		Rpm:     rd("rpm", rpm...),
		Coolant: rd("coolant", [2]float64{9, 14}, [2]float64{10, 14}, [2]float64{20, 20}),
		Ambient: rd("ambient", [2]float64{0, 8}, [2]float64{30, 8}),
		RunTime: rd("run_time", [2]float64{30, 23}),
	}
	got := Detect(in, Default())
	if !eq(kinds(got), []Kind{Cold}) {
		t.Fatalf("got %v", got)
	}
	if got[0].CoolantC != 14 || got[0].AmbientC != 8 || !got[0].HaveCoolant {
		t.Errorf("values: %+v", got[0])
	}
}

// The recorder woke mid-drive: first run_time is 628 s. One missed entry, and
// later engine starts are restarts, never cold, even if coolant looks low.
func TestJoinedMidDriveIsMissed(t *testing.T) {
	rpm := append(append(rpmRun(0, 9, 900), rpmRun(10, 19, 0)...), rpmRun(20, 40, 900)...)
	in := Input{
		Rpm:     rd("rpm", rpm...),
		Coolant: rd("coolant", [2]float64{20, 30}),
		Ambient: rd("ambient", [2]float64{0, 10}),
		RunTime: rd("run_time", [2]float64{5, 628}, [2]float64{35, 658}),
	}
	got := Detect(in, Default())
	if !eq(kinds(got), []Kind{Missed, Restart}) {
		t.Fatalf("got %v", kinds(got))
	}
}

// Two drives; the second drive starts warm and is cool, not cold. Restarts in
// the first drive are restarts.
func TestCoolAndRestart(t *testing.T) {
	var rpm [][2]float64
	rpm = append(rpm, rpmRun(0, 4, 0)...)
	rpm = append(rpm, rpmRun(5, 40, 900)...)  // first start, cold
	rpm = append(rpm, rpmRun(41, 60, 0)...)   // engine off, still driving
	rpm = append(rpm, rpmRun(61, 90, 900)...) // restart
	rpm = append(rpm, rpmRun(91, 3000, 0)...) // parked
	rpm = append(rpm, rpmRun(3001, 3010, 900)...)
	in := Input{
		Rpm:     rd("rpm", rpm...),
		Coolant: rd("coolant", [2]float64{5, 10}, [2]float64{61, 80}, [2]float64{3001, 73}),
		Ambient: rd("ambient", [2]float64{0, 8}, [2]float64{3000, 8}),
		RunTime: rd("run_time", [2]float64{30, 28}, [2]float64{60, 58}, [2]float64{90, 88}, [2]float64{3030, 29}),
	}
	got := Detect(in, Default())
	if !eq(kinds(got), []Kind{Cold, Restart, Cool}) {
		t.Fatalf("got %v", kinds(got))
	}
}

// A recorder blip (missed samples) inside one drive must not start a new drive.
func TestGapInsideDriveIsSameDrive(t *testing.T) {
	rt := rd("run_time", [2]float64{30, 28}, [2]float64{60, 58}, [2]float64{200, 198})
	if d := drives(rt, 60*time.Second); len(d) != 1 {
		t.Fatalf("want 1 drive, got %d", len(d))
	}
	rt = rd("run_time", [2]float64{30, 28}, [2]float64{60, 58}, [2]float64{9000, 40})
	if d := drives(rt, 60*time.Second); len(d) != 2 {
		t.Fatalf("a reset must start a new drive, got %d", len(d))
	}
}

// Missing coolant near the start: unclear, never cold.
func TestMissingCoolantIsUnclear(t *testing.T) {
	rpm := append(rpmRun(0, 9, 0), rpmRun(10, 20, 900)...)
	in := Input{
		Rpm:     rd("rpm", rpm...),
		Coolant: rd("coolant", [2]float64{300, 14}), // far from the start
		Ambient: rd("ambient", [2]float64{0, 8}),
		RunTime: rd("run_time", [2]float64{30, 23}),
	}
	got := Detect(in, Default())
	if !eq(kinds(got), []Kind{Unclear}) || got[0].HaveCoolant {
		t.Fatalf("got %+v", got)
	}
}

// Ignition on with no engine start (07:23 on Nov 16): nothing to report.
func TestIgnitionOnNoEngine(t *testing.T) {
	in := Input{
		Rpm:     rd("rpm", rpmRun(0, 100, 0)...),
		Coolant: rd("coolant", [2]float64{5, 12}),
		Ambient: rd("ambient", [2]float64{0, 8}),
		RunTime: rd("run_time", [2]float64{20, 18}, [2]float64{50, 48}),
	}
	if got := Detect(in, Default()); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

// Without run_time the drive cannot be identified: unclear.
func TestNoRunTimeIsUnclear(t *testing.T) {
	rpm := append(rpmRun(0, 9, 0), rpmRun(10, 20, 900)...)
	in := Input{Rpm: rd("rpm", rpm...), Coolant: rd("coolant", [2]float64{10, 14}), Ambient: rd("ambient", [2]float64{0, 8})}
	got := Detect(in, Default())
	if !eq(kinds(got), []Kind{Unclear}) {
		t.Fatalf("got %v", got)
	}
}

// An rpm data gap hides whether the engine stopped, so it is not a start.
func TestRpmGapIsNotAStart(t *testing.T) {
	in := Input{
		Rpm:     rd("rpm", [2]float64{0, 0}, [2]float64{60, 900}),
		Coolant: rd("coolant", [2]float64{60, 14}),
		Ambient: rd("ambient", [2]float64{0, 8}),
		RunTime: rd("run_time", [2]float64{30, 23}),
	}
	if got := Detect(in, Default()); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

// Load reads a gas car's ambient from the engine ECU's channel when there is no hybrid-ECU reading.
func TestLoadFallsBackToAmbientECU(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Round(0)
	st.Add(now, "rpm", []byte{0x41, 0x0C, 0x0B, 0xB8})
	st.Add(now, "ambient_ecu", []byte{0x41, 0x46, 0x2F}) // 7 C
	if err := st.Flush(); err != nil {
		t.Fatal(err)
	}
	st.Close()
	rd, err := store.OpenReader(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	defer rd.Close()
	in, err := Load(rd, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Ambient) != 1 || in.Ambient[0].Value != 7 {
		t.Errorf("ambient = %v, want one reading of 7 C from ambient_ecu", in.Ambient)
	}
}
