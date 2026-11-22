package main

import "time"

// Entry actions.
const (
	ActionPickup   = "pickup"
	ActionDelivery = "delivery"
	ActionBreak    = "break"
	ActionGas      = "gas"
	ActionHome     = "home"
)

// Summary is the money and time rollup for one session.
type Summary struct {
	DurationSec  int64   `json:"duration_sec"`
	BreakSec     int64   `json:"break_sec"`
	ActiveSec    int64   `json:"active_sec"`
	GrossCents   int64   `json:"gross_cents"`
	ExpenseCents int64   `json:"expense_cents"`
	NetCents     int64   `json:"net_cents"`
	Miles        float64 `json:"miles"`
	// Rates are nil when their denominator is zero.
	GrossPerHour *float64 `json:"gross_per_hour"`
	NetPerHour   *float64 `json:"net_per_hour"`
	GrossPerMile *float64 `json:"gross_per_mile"`
	NetPerMile   *float64 `json:"net_per_mile"`
}

// summarize rolls up a session. now stands in for the end of an open session.
// entries must be ordered by occurred_at. A break runs from a break entry to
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
	for i, e := range entries {
		out.GrossCents += int64(e.PayCents)
		out.ExpenseCents += int64(e.ExpenseCents)
		if e.Odometer != nil {
			o := *e.Odometer
			if minOdo == nil || o < *minOdo {
				minOdo = &o
			}
			if maxOdo == nil || o > *maxOdo {
				maxOdo = &o
			}
		}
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
	for _, o := range []*float64{s.StartOdometer, s.EndOdometer} {
		if o == nil {
			continue
		}
		v := *o
		if minOdo == nil || v < *minOdo {
			minOdo = &v
		}
		if maxOdo == nil || v > *maxOdo {
			maxOdo = &v
		}
	}
	if minOdo != nil && maxOdo != nil {
		out.Miles = *maxOdo - *minOdo
	}

	out.NetCents = out.GrossCents - out.ExpenseCents
	out.ActiveSec = out.DurationSec - out.BreakSec
	if out.ActiveSec < 0 {
		out.ActiveSec = 0
	}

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
