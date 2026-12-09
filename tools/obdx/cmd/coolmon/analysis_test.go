package main

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)

// feed adds ECT readings every dt seconds with a rise of cPerMin, plus rpm 1500.
func feed(e *EngineState, start float64, from, secs int, cPerMin float64) time.Time {
	var now time.Time
	for s := from; s <= from+secs; s++ {
		now = t0.Add(time.Duration(s) * time.Second)
		e.noteRPM(now, 1500)
		e.noteECT(now, start+cPerMin*float64(s-from)/60)
	}
	return now
}

func TestRateUsesTimestamps(t *testing.T) {
	s := NewSeries(time.Hour)
	for _, sec := range []int{0, 7, 13, 30, 41, 60} { // irregular arrival
		s.Add(t0.Add(time.Duration(sec)*time.Second), 80+float64(sec)/60*3)
	}
	r, ok := s.RatePerMin(t0.Add(60*time.Second), 60*time.Second)
	if !ok || r < 2.95 || r > 3.05 {
		t.Fatalf("rate %v ok=%v, want ~3 C/min", r, ok)
	}
}

func TestSingleReadingNoTrend(t *testing.T) {
	s := NewSeries(time.Hour)
	s.Add(t0, 85)
	s.Add(t0.Add(60*time.Second), 95)
	if _, ok := s.RatePerMin(t0.Add(60*time.Second), 60*time.Second); ok {
		t.Fatal("two points must not produce a trend")
	}
}

func TestColdWarmupIsNotOverheating(t *testing.T) {
	e := NewEngineState()
	now := feed(e, 20, 0, 120, 25) // 45 F/min rise from a cold start
	a := AssessEngine(e, DefaultThresholds, now, false, 1, 0, 5*time.Second)
	if a.Phase != PhaseColdWarmup || a.Level != 1 {
		t.Fatalf("phase %v level %d", a.Phase, a.Level)
	}
}

func TestWarmRiseLevels(t *testing.T) {
	cases := []struct {
		cPerMin float64
		want    int
	}{{0.3, 1}, {1.4, 2}, {2.5, 3}, {4, 4}, {7, 4}}
	for _, c := range cases {
		e := NewEngineState()
		now := feed(e, 96, 0, 70, c.cPerMin) // F/min = 1.8*C/min
		a := AssessEngine(e, DefaultThresholds, now, false, 1, 0, 5*time.Second)
		if a.Level != c.want {
			t.Errorf("%.1f C/min (%.1f F/min): level %d want %d (%s)", c.cPerMin, c.cPerMin*1.8, a.Level, c.want, a.Reason)
		}
	}
}

func TestBelowThermostatCapsTrend(t *testing.T) {
	e := NewEngineState()
	feed(e, 60, 0, 10, 0)
	e.noteECT(t0.Add(11*time.Second), 81) // thermostat range reached: warmed once
	now := feed(e, 75, 12, 70, 3)         // fast rise (5.4 F/min) but still under 80 C
	a := AssessEngine(e, DefaultThresholds, now, false, 1, 0, 5*time.Second)
	if a.Level > 1 {
		t.Fatalf("level %d at %.0f C, want capped", a.Level, 76.0)
	}
}

func TestCriticalAbsoluteOverridesTrend(t *testing.T) {
	e := NewEngineState()
	now := feed(e, 105, 0, 70, 0) // flat at 105 C
	a := AssessEngine(e, DefaultThresholds, now, false, 1, 2, 5*time.Second)
	if a.Level != 5 {
		t.Fatalf("level %d", a.Level)
	}
	a = AssessEngine(e, DefaultThresholds, now, false, 1, 1, 5*time.Second)
	if a.Level == 5 {
		t.Fatal("one reading alone should not latch critical")
	}
}

func TestFactoryWarningIsCritical(t *testing.T) {
	e := NewEngineState()
	now := feed(e, 88, 0, 70, 0)
	if a := AssessEngine(e, DefaultThresholds, now, true, 1, 0, 5*time.Second); a.Level != 5 {
		t.Fatal("factory warning must be level 5")
	}
}

func TestEngineShutdownKeepsSensorValid(t *testing.T) {
	e := NewEngineState()
	feed(e, 90, 0, 70, 0)
	now := t0.Add(80 * time.Second)
	e.noteRPM(now, 0)
	e.noteECT(now, 90)
	a := AssessEngine(e, DefaultThresholds, now, false, 1, 0, 5*time.Second)
	if a.Phase != PhaseEngineOff || a.Level != 1 || a.Stale {
		t.Fatalf("%+v", a)
	}
}

func TestStaleHoldsLevel(t *testing.T) {
	e := NewEngineState()
	feed(e, 90, 0, 70, 0)
	a := AssessEngine(e, DefaultThresholds, t0.Add(100*time.Second), false, 4, 0, 5*time.Second)
	if !a.Stale || a.Level != 4 {
		t.Fatalf("%+v", a)
	}
}

func TestAboveNormalRangeFloor(t *testing.T) {
	e := NewEngineState()
	now := feed(e, 101, 0, 70, 0)
	if a := AssessEngine(e, DefaultThresholds, now, false, 1, 0, 5*time.Second); a.Level != 2 {
		t.Fatalf("level %d", a.Level)
	}
}
