// Tests for the warm-up measurement after a cold start.
package coldstart

import (
	"testing"
	"time"
)

func ramp(from, to float64) [][2]float64 { // coolant 1 s samples, 0.1 C per second
	var out [][2]float64
	for s := 0.0; ; s++ {
		v := from + 0.1*s
		if v > to {
			return out
		}
		out = append(out, [2]float64{s, v})
	}
}

func TestWarmUpReachesBothTargets(t *testing.T) {
	c := rd("coolant", ramp(14, 90)...)
	w := MeasureWarmUp(c, Start{At: at(0)}, time.Time{}, DefaultWarmUp())
	if !w.Reached70 || w.Secs70 != 560*time.Second || !w.Reached80 || w.Secs80 != 660*time.Second || !w.Complete {
		t.Fatalf("%+v", w)
	}
}

func TestWarmUpLimit(t *testing.T) {
	c := rd("coolant", ramp(14, 90)...)
	p := DefaultWarmUp()
	p.Limit = 5 * time.Minute // 14 C + 30 C = 44 C: neither target
	w := MeasureWarmUp(c, Start{At: at(0)}, time.Time{}, p)
	if w.Reached70 || w.Reached80 || !w.Complete {
		t.Fatalf("%+v", w)
	}
}

// A coolant gap before the target must not be reported as a slow or fast warm-up.
func TestWarmUpGapBreaksMeasurement(t *testing.T) {
	c := rd("coolant", [2]float64{0, 14}, [2]float64{1, 15}, [2]float64{300, 75})
	w := MeasureWarmUp(c, Start{At: at(0)}, time.Time{}, DefaultWarmUp())
	if w.Reached70 || w.Complete {
		t.Fatalf("%+v", w)
	}
}

func TestWarmUpStopsAtNextStart(t *testing.T) {
	c := rd("coolant", ramp(14, 90)...)
	w := MeasureWarmUp(c, Start{At: at(0)}, at(300), DefaultWarmUp())
	if w.Reached70 {
		t.Fatalf("%+v", w)
	}
}

func TestWarmUpNoData(t *testing.T) {
	w := MeasureWarmUp(nil, Start{At: at(0)}, time.Time{}, DefaultWarmUp())
	if w.Complete || w.Samples != 0 {
		t.Fatalf("%+v", w)
	}
}

// A series that stops before the window ends must not read as complete.
func TestWarmUpTruncatedSeriesIsIncomplete(t *testing.T) {
	c := rd("coolant", ramp(14, 40)...) // stops at 260 s, limit is 15 minutes
	w := MeasureWarmUp(c, Start{At: at(0)}, time.Time{}, DefaultWarmUp())
	if w.Complete || w.Reached70 {
		t.Fatalf("%+v", w)
	}
}

func TestWarmUpTruncatedBeforeNextStartIsIncomplete(t *testing.T) {
	c := rd("coolant", ramp(14, 40)...)
	w := MeasureWarmUp(c, Start{At: at(0)}, at(600), DefaultWarmUp())
	if w.Complete {
		t.Fatalf("%+v", w)
	}
}
