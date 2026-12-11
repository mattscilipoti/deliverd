package coldstart

import (
	"time"

	"obdx/store"
)

// Warm-up targets in C. 158 F and 176 F are the same marks startup.go reports.
const (
	Target70C = 70.0
	Target80C = 80.0
)

// WarmUp is how long a start took to bring coolant to each target.
type WarmUp struct {
	Secs70, Secs80 time.Duration // valid when Reached70 / Reached80
	Reached70      bool
	Reached80      bool
	Samples        int  // coolant readings used
	Complete       bool // readings had no gap longer than MaxGap up to the last target reached (or the limit)
}

// WarmUpParams bound the measurement. Provisional, like the rest of the protocol.
type WarmUpParams struct {
	Limit  time.Duration // stop looking this long after the start (startup.go uses 15 minutes)
	MaxGap time.Duration // a coolant gap longer than this breaks the measurement
}

// DefaultWarmUp returns the draft-1 values.
func DefaultWarmUp() WarmUpParams {
	return WarmUpParams{Limit: 15 * time.Minute, MaxGap: 10 * time.Second}
}

// MeasureWarmUp reads the coolant series after a start. It does not decide
// whether the start was cold; callers pass cold starts. If the series has a gap
// longer than MaxGap, or the start was not seen with coolant, targets after the
// gap are not reported (Complete is false), so a missing reading is never a fast
// or slow warm-up. nextStart bounds the search (zero means no bound).
func MeasureWarmUp(coolant []store.Reading, s Start, nextStart time.Time, p WarmUpParams) WarmUp {
	var w WarmUp
	end := s.At.Add(p.Limit)
	if !nextStart.IsZero() && nextStart.Before(end) {
		end = nextStart
	}
	prev := s.At
	w.Complete = true
	for _, c := range coolant {
		if c.Time.Before(s.At) {
			continue
		}
		if c.Time.After(end) {
			break
		}
		if c.Time.Sub(prev) > p.MaxGap {
			w.Complete = false
			break
		}
		prev = c.Time
		w.Samples++
		if !w.Reached70 && c.Value >= Target70C {
			w.Reached70, w.Secs70 = true, c.Time.Sub(s.At)
		}
		if !w.Reached80 && c.Value >= Target80C {
			w.Reached80, w.Secs80 = true, c.Time.Sub(s.At)
			break
		}
	}
	if w.Samples == 0 {
		w.Complete = false
	}
	// Without the last target, the series must run to the end of the window:
	// a series that stops early leaves a gap nobody saw.
	if w.Complete && !w.Reached80 && end.Sub(prev) > p.MaxGap {
		w.Complete = false
	}
	return w
}
