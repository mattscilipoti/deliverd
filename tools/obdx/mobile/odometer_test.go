package mobile

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"obdx/store"
)

// odoFixture writes a car's database: an odometer read 30 min ago, 10 min of driving at 36 km/h (6 km = 3.73 mi) from 20 min
// ago, and optionally a typed reading 5 min ago followed by 2 min of driving.
func odoFixture(t *testing.T, typed bool) string {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	odoFrame := func(mi int) []byte { return []byte{0, 0, 0, 0, 0, byte(mi >> 16), byte(mi >> 8), byte(mi)} }
	if err := st.Add(now.Add(-30*time.Minute), "odometer", odoFrame(61234)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= 600; i++ { // one reading a second for 10 minutes
		st.Add(now.Add(-20*time.Minute+time.Duration(i)*time.Second), "speed", []byte{0x41, 0x0D, 36})
	}
	if typed {
		st.Marker(now.Add(-5*time.Minute), "mark", OdometerTypedPrefix+"61250 mi")
		for i := 0; i <= 120; i++ {
			st.Add(now.Add(-2*time.Minute+time.Duration(i)*time.Second), "speed", []byte{0x41, 0x0D, 36})
		}
	}
	if err := st.Flush(); err != nil {
		t.Fatal(err)
	}
	st.Close()
	return dir
}

func odo(t *testing.T, dir string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(OdometerInfo(dir)), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestOdometerReadFromTheCarThenEstimated(t *testing.T) {
	m := odo(t, odoFixture(t, false))
	// The base is the read at 30 min ago; the driving started 20 min ago, after it, so it counts: 3.73 mi.
	if m["kind"] != "read" || m["base_mi"] != 61234.0 || m["approx"] != true {
		t.Fatalf("%v", m)
	}
	if est := m["estimate_mi"].(float64); math.Abs(est-61237.73) > 0.1 {
		t.Errorf("estimate %.2f, want about 61237.73", est)
	}
	if c := m["covered_s"].(float64); c < 590 || c > 601 {
		t.Errorf("covered %v s, want about 600", c)
	}
}

func TestOdometerTypedBeatsAnOlderReadAndCountsOnlyDrivingAfterIt(t *testing.T) {
	m := odo(t, odoFixture(t, true))
	// The typed reading (5 min ago) is newer than the read (30 min ago); only the 2 min of driving after it count: 1.2 km = 0.75 mi.
	if m["kind"] != "typed" || m["base_mi"] != 61250.0 || m["read_mi"] != 61234.0 || m["typed_mi"] != 61250.0 {
		t.Fatalf("%v", m)
	}
	if d := m["driven_mi"].(float64); math.Abs(d-0.75) > 0.05 {
		t.Errorf("driven %.2f mi, want about 0.75", d)
	}
	if m["approx"] != true {
		t.Errorf("0.75 mi driven since the reading should make it approximate: %v", m)
	}
}

func TestOdometerNoneAndNoFolder(t *testing.T) {
	if m := odo(t, t.TempDir()); m["kind"] != "none" {
		t.Errorf("empty folder: %v", m)
	}
	if m := odo(t, "/nonexistent/dir"); m["kind"] != "none" {
		t.Errorf("no folder: %v", m)
	}
	if _, ok := parseTyped("odometer typed: 26871 mi"); !ok {
		t.Error("a typed label was not parsed")
	}
	if _, ok := parseTyped("mark from the phone"); ok {
		t.Error("an ordinary mark was taken for an odometer")
	}
}
