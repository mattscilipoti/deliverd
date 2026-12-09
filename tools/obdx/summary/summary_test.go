package summary

import (
	"testing"
	"time"

	"obdx/store"
)

type fake map[string][]float64 // one reading per second from the start

// codes is the detail text per channel and second (tests that need trouble codes set it).
var codes = map[string]map[int]string{}

var t0 = time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)

func (f fake) Series(name string, since time.Time) ([]store.Reading, error) {
	var out []store.Reading
	for i, v := range f[name] {
		at := t0.Add(time.Duration(i) * time.Second)
		if !at.Before(since) {
			out = append(out, store.Reading{Name: name, Time: at, Value: v})
		}
	}
	return out, nil
}

func (f fake) Details(name string, since time.Time) ([]store.Detail, error) {
	var out []store.Detail
	for sec := 0; sec < 100; sec++ {
		if txt, ok := codes[name][sec]; ok {
			out = append(out, store.Detail{Time: t0.Add(time.Duration(sec) * time.Second), Text: txt})
		}
	}
	return out, nil
}

func TestComputeTotals(t *testing.T) {
	src := fake{
		"coolant":    {30, 50, 90, 88},
		"rpm":        {0, 1200, 0, 1500, 1400}, // two starts
		"speed":      {0, 40, 80, 20},
		"voltage":    {12.6, 12.1, 13.9},
		"odometer":   {100000, 100003},
		"dtc_stored": {0, 2},
	}
	s, err := Compute(src, t0, t0.Add(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if s.DurS != 10 || s.EngineStarts != 2 || s.JoinedRunning || s.CoolantRows != 4 {
		t.Errorf("counts: %+v", s)
	}
	if *s.CoolantMaxC != 90 || *s.CoolantFirstC != 30 || *s.CoolantEndC != 88 || *s.SpeedMaxKmh != 80 || *s.VoltageMinV != 12.1 || *s.RPMMax != 1500 {
		t.Errorf("extremes: %+v", s)
	}
	if s.Miles == nil || *s.Miles != 3 || s.DTCStoredMax != 2 {
		t.Errorf("miles/dtc: %+v", s)
	}
	if s.AmbientC != nil || s.InvMG1MaxC != nil {
		t.Error("a channel with no readings must stay nil, not zero")
	}
}

func TestComputeStopsAtEnd(t *testing.T) {
	s, _ := Compute(fake{"coolant": {10, 20, 30, 99}}, t0, t0.Add(2*time.Second))
	if *s.CoolantMaxC != 30 {
		t.Errorf("readings after the session end counted: max %v", *s.CoolantMaxC)
	}
}

func TestJoinedRunningAndSingleOdometer(t *testing.T) {
	s, _ := Compute(fake{"rpm": {900, 900, 0, 800}, "odometer": {5}}, t0, t0.Add(5*time.Second))
	if !s.JoinedRunning || s.EngineStarts != 1 {
		t.Errorf("joined/starts: %+v", s)
	}
	if s.Miles != nil || *s.OdoStartMi != 5 {
		t.Error("one odometer read gives no distance")
	}
}

func TestHybridCoolantRunTimeLoadAndWarmSeconds(t *testing.T) {
	src := fake{
		"coolant":        {60, 69, 70, 85, 90},
		"coolant_hybrid": {58, 80, 88},
		"run_time":       {20, 50, 80},
		"load":           {10, 30, 50},
	}
	s, _ := Compute(src, t0, t0.Add(10*time.Second))
	if s.WarmS != 3 {
		t.Errorf("warm seconds = %d, want 3 (70, 85, 90)", s.WarmS)
	}
	if *s.CoolantHybridMaxC != 88 || *s.CoolantHybridEndC != 88 || *s.RunTimeFirstS != 20 || *s.RunTimeEndS != 80 || *s.LoadMaxPct != 50 || *s.LoadAvgPct != 30 {
		t.Errorf("%+v", s)
	}
}

func TestCodesAtTheLastCheck(t *testing.T) {
	defer func() { codes = map[string]map[int]string{} }()
	codes["dtc_stored"] = map[int]string{1: "P0300 P0301"}
	// checked at 0 s (none), 1 s (two codes), and the pending channel was clean both times
	src := fake{"dtc_stored": {0, 2}, "dtc_pending": {0, 0}}
	s, _ := Compute(src, t0, t0.Add(10*time.Second))
	if len(s.DTCStored) != 2 || s.DTCStored[0] != "P0300" {
		t.Errorf("stored = %v", s.DTCStored)
	}
	if s.DTCPending == nil || len(s.DTCPending) != 0 {
		t.Errorf("pending = %#v, want an empty list (checked, clean)", s.DTCPending)
	}
	if s.DTCPermanent != nil {
		t.Errorf("permanent = %#v, want nil (never checked)", s.DTCPermanent)
	}
	// the last check was clean again: the earlier codes are history, not current
	s, _ = Compute(fake{"dtc_stored": {2, 0}}, t0, t0.Add(10*time.Second))
	if s.DTCStored == nil || len(s.DTCStored) != 0 {
		t.Errorf("stored = %#v, want []", s.DTCStored)
	}
	// a count with no text is unknown, never "clean"
	s, _ = Compute(fake{"dtc_stored": {1}}, t0, t0.Add(10*time.Second))
	if s.DTCStored != nil {
		t.Errorf("stored = %#v, want nil when the text is missing", s.DTCStored)
	}
}

func TestMarkChange(t *testing.T) {
	clean, one, other := []string{}, []string{"P0300"}, []string{"P0301"}
	cases := []struct {
		cur, prev []string
		want      *bool
	}{
		{clean, clean, ptr(false)}, {one, clean, ptr(true)}, {one, one, ptr(false)}, {one, other, ptr(true)},
		{nil, clean, nil}, {clean, nil, nil},
	}
	for i, c := range cases {
		cur, prev := Summary{DTCStored: c.cur}, Summary{DTCStored: c.prev}
		MarkChange(&cur, &prev)
		if (cur.DTCStoredChanged == nil) != (c.want == nil) || (c.want != nil && *cur.DTCStoredChanged != *c.want) {
			t.Errorf("case %d: got %v want %v", i, cur.DTCStoredChanged, c.want)
		}
	}
	MarkChange(&Summary{}, nil) // no panic with no previous session
}

func ptr(b bool) *bool { return &b }

// A car whose odometer cannot be read still gets a distance: speed integrated over time, and the change in
// distance since codes were cleared. Each is its own field and the odometer's Miles stays nil.
func TestComputeDistanceWithoutOdometer(t *testing.T) {
	speed := make([]float64, 3601) // one hour at 100 km/h, one reading a second
	for i := range speed {
		speed[i] = 100
	}
	src := fake{"speed": speed, "dist_cleared": {1000, 1100}}
	s, err := Compute(src, t0, t0.Add(3600*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if s.Miles != nil || s.OdoStartMi != nil {
		t.Errorf("no odometer was read, but Miles = %v", s.Miles)
	}
	if s.MilesFromSpeed == nil || *s.MilesFromSpeed < 62.0 || *s.MilesFromSpeed > 62.2 { // 100 km = 62.14 mi
		t.Errorf("MilesFromSpeed = %v, want about 62.1", s.MilesFromSpeed)
	}
	if s.SpeedCoveredS != 3600 {
		t.Errorf("SpeedCoveredS = %d, want 3600", s.SpeedCoveredS)
	}
	if s.DistClearedDeltaKm == nil || *s.DistClearedDeltaKm != 100 {
		t.Errorf("DistClearedDeltaKm = %v, want 100", s.DistClearedDeltaKm)
	}
}

// A gap longer than 5 s is not counted (a stall would otherwise be driven at the last speed), and codes
// cleared mid-session (the distance drops) give no delta.
func TestSpeedGapsAndClearedCodes(t *testing.T) {
	rs := []store.Reading{
		{Time: t0, Value: 36},                       // 36 km/h for 10 s = 0.1 km, but 10 s is over the limit: skipped
		{Time: t0.Add(10 * time.Second), Value: 36}, // 36 km/h for 2 s = 0.02 km
		{Time: t0.Add(12 * time.Second), Value: 0},
	}
	km, covered := integrateKm(rs)
	if km < 0.0199 || km > 0.0201 || covered != 2 {
		t.Errorf("integrateKm = %.4f km over %d s, want 0.02 km over 2 s", km, covered)
	}
	s, err := Compute(fake{"dist_cleared": {500, 20}}, t0, t0.Add(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if s.DistClearedDeltaKm != nil {
		t.Errorf("distance dropped (codes cleared) but delta = %v", *s.DistClearedDeltaKm)
	}
}

// A gas car (the Miata) has no hybrid ECU: ambient comes from the engine ECU's channel, and the Prius channel wins when both exist.
func TestAmbientFallsBackToTheEngineECU(t *testing.T) {
	gas := fake{"coolant": {20, 40}, "rpm": {0, 800}, "ambient_ecu": {7, 7}}
	sm, err := Compute(gas, t0, t0.Add(10*time.Second))
	if err != nil || sm.AmbientC == nil || *sm.AmbientC != 7 {
		t.Fatalf("ambient from the engine ECU: %v, %v", sm.AmbientC, err)
	}
	both := fake{"coolant": {20, 40}, "ambient": {11, 11}, "ambient_ecu": {7, 7}}
	sm, _ = Compute(both, t0, t0.Add(10*time.Second))
	if sm.AmbientC == nil || *sm.AmbientC != 11 {
		t.Errorf("the hybrid ECU's ambient should win when present: %v", sm.AmbientC)
	}
}

// Engine starts on a gas car without stop-start: the start is the rpm going from 0 up; a stall and restart is a second start.
func TestGasEngineStarts(t *testing.T) {
	sm, _ := Compute(fake{"rpm": {0, 0, 850, 900, 0, 0, 800}, "coolant": {20, 20, 21, 22, 23, 23, 24}}, t0, t0.Add(10*time.Second))
	if sm.EngineStarts != 2 || sm.JoinedRunning {
		t.Errorf("starts %d joined %v, want 2 and false", sm.EngineStarts, sm.JoinedRunning)
	}
}
