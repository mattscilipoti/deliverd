package recorder

import (
	"testing"
	"time"

	"obdx/sampling"
)

// TestBudgetVariants measures, with the fake car at 0.16 s per request, how many
// scheduled fast readings are dropped under different plans. It only reports.
func TestBudgetVariants(t *testing.T) {
	hv := []string{"hv_2101", "hv_2161", "hv_2162", "hv_2170", "hv_2171", "hv_2174", "hv_2175"}
	mk := func(slowS float64, slow []string) sampling.Plan {
		p := sampling.Default()
		p.Slow = sampling.Group{IntervalS: slowS, Channels: slow}
		return p
	}
	def := sampling.Default().Slow.Channels
	cases := []struct {
		name string
		plan sampling.Plan
	}{
		{"default (slow 30 s, 12 channels)", mk(30, def)},
		{"slow 60 s", mk(60, def)},
		{"slow 30 s without the 7 hv blocks", mk(30, def[:5])},
		{"slow 120 s", mk(120, def)},
		{"no slow channels", mk(30, nil)},
	}
	_ = hv
	defer func(l time.Duration) { testLatency = l }(testLatency)
	for _, lat := range []time.Duration{160 * time.Millisecond, 95 * time.Millisecond, 60 * time.Millisecond} {
		testLatency = lat
		for _, c := range cases {
			r := newRig(t, c.plan, always)
			r.runFor(time.Hour)
			lost := r.rec.stats.Skipped["coolant"]
			t.Logf("%3d ms/request  %-38s fast readings dropped: %4.1f%%  (coolant rows %d, header switches %d)", lat.Milliseconds(), c.name,
				100*float64(lost)/3600, r.rec.stats.Reads["coolant"], r.car.headers)
		}
	}
}
