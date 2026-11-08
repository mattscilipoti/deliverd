// Summary: the money and time rollup for one session ($/hour, $/mile, breaks, miles). A port of
// triplog/api/summary.go; its test cases are the shared spec.

package main

import "time"

// Summary is the money and time rollup for one session.
type Summary struct {
	DurationSec  int64
	BreakSec     int64
	ActiveSec    int64
	GrossCents   int64
	ExpenseCents int64
	NetCents     int64
	Miles        float64
	// Rates are nil when their denominator is zero.
	GrossPerHour *float64
	NetPerHour   *float64
	GrossPerMile *float64
	NetPerMile   *float64
}

// summarize rolls up a session. now stands in for the end of an open session.
// entries must be ordered by OccurredAt. A break runs from a break entry to
// the next entry (or the end of the session if it is the last one).
// Hourly rates use total session time, so breaks count against $/hour;
// ActiveSec is reported for drivers who want to see it without breaks.
func summarize(s Session, entries []Entry, now time.Time) Summary {
	end := now
	if s.EndedAt != nil {
		end = *s.EndedAt
	}
	var out Summary
	if d := end.Sub(s.StartedAt); d > 0 {
		out.DurationSec = int64(d.Seconds())
	}

	var minOdo, maxOdo *float64
	widen := func(o *float64) {
		if o == nil {
			return
		}
		v := *o
		if minOdo == nil || v < *minOdo {
			minOdo = &v
		}
		if maxOdo == nil || v > *maxOdo {
			maxOdo = &v
		}
	}
	for i, e := range entries {
		out.GrossCents += int64(e.PayCents)
		out.ExpenseCents += int64(e.ExpenseCents)
		widen(e.Odometer)
		if e.Action == ActionBreak {
			breakEnd := end
			if i+1 < len(entries) {
				breakEnd = entries[i+1].OccurredAt
			}
			if d := breakEnd.Sub(e.OccurredAt); d > 0 {
				out.BreakSec += int64(d.Seconds())
			}
		}
	}
	// Session-level odometer readings widen the range.
	widen(s.StartOdometer)
	widen(s.EndOdometer)
	if minOdo != nil && maxOdo != nil {
		out.Miles = *maxOdo - *minOdo
	}

	out.NetCents = out.GrossCents - out.ExpenseCents
	out.ActiveSec = max(out.DurationSec-out.BreakSec, 0)

	hours := float64(out.DurationSec) / 3600
	out.GrossPerHour = rate(out.GrossCents, hours)
	out.NetPerHour = rate(out.NetCents, hours)
	out.GrossPerMile = rate(out.GrossCents, out.Miles)
	out.NetPerMile = rate(out.NetCents, out.Miles)
	return out
}

// rate returns dollars per unit, or nil when per is zero.
func rate(cents int64, per float64) *float64 {
	if per <= 0 {
		return nil
	}
	v := float64(cents) / 100 / per
	return &v
}
