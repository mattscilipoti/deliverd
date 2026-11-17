package summary

import (
	"testing"
	"time"

	"obdx/store"
)

type fake map[string][]float64 // one reading per second from the start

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
