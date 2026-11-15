// Summary: the money and time rollup for one session ($/hour, $/mile, breaks, gaps, miles). A port of
// triplog/api/summary.go; its test cases are the shared spec (extended here for ended_at and gap_before,
// which the api and mobile copies do not have yet).

package core

import "time"

// Summary is the money and time rollup for one session.
type Summary struct {
	DurationSec int64
	BreakSec    int64
	GapSec      int64 // time left out of the rates: stretches of kind off (not worked)
	// Worked time that was not a delivery, by what the reviewer called it; all of it counts in the rates.
	WaitingSec, RelocatingSec, DelaySec int64
	ActiveSec                           int64
	GrossCents                          int64
	ExpenseCents                        int64
	ReimbursedCents                     int64 // of ExpenseCents, paid back: no longer counted against net pay
	NetCents                            int64
	Miles                               float64 // odometer range, less GapMiles
	GapMiles                            float64 // miles driven in the gaps, left out of Miles
	// Rates are nil when their denominator is zero.
	GrossPerHour *float64
	NetPerHour   *float64
	GrossPerMile *float64
	NetPerMile   *float64
}

// Summarize rolls up a session. now stands in for the end of an open session.
// entries must be ordered by OccurredAt. A break runs from a break entry to
// the next entry (or the end of the session if it is the last one).
// Hourly rates use total session time, so breaks count against $/hour;
// ActiveSec is reported for drivers who want to see it without breaks.
//
// An entry's ended_at, when it has one, is when it stopped; a break with none runs to the next entry. No
// entry runs past the next one, so no minute is counted twice. An entry with a gap_kind says what the
// stretch from the end of the entry before it (or the session start) to its own time was. Kind off is not
// worked: that time and the odometer miles driven in it are left out of the rates. The other kinds
// (worked, waiting, relocating, delay) are worked time and stay in; waiting, relocating and delay are
// also totalled so they can be reported. A gap after a break starts where the break ends, and one after
// a break with no end adds nothing, since the break already ran to it.
// Entries with neither field behave as they always did.
func Summarize(s Session, entries []Entry, now time.Time) Summary {
	end := now
	if s.EndedAt != nil {
		end = *s.EndedAt
	}
	var out Summary
	if d := end.Sub(s.StartedAt); d > 0 {
		out.DurationSec = int64(d.Seconds())
	}

	// spanEnd is when entry i stopped.
	spanEnd := func(i int) time.Time {
		e := entries[i]
		next := end
		if i+1 < len(entries) {
			next = entries[i+1].OccurredAt
		}
		switch {
		case e.EndedAt != nil:
			if e.EndedAt.Before(next) {
				return *e.EndedAt
			}
			return next
		case e.Action == ActionBreak:
			return next
		}
		return e.OccurredAt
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
		out.ReimbursedCents += int64(e.ReimbursedCents)
		widen(e.Odometer)
		if e.Action == ActionBreak {
			if d := spanEnd(i).Sub(e.OccurredAt); d > 0 {
				out.BreakSec += int64(d.Seconds())
			}
		}
	}
	// Gaps: from where the entry before stopped (or the session started) to the entry marked as after one.
	lastOdo, prevEnd := s.StartOdometer, s.StartedAt
	for i, e := range entries {
		if e.GapKind != nil {
			from, to := prevEnd, e.OccurredAt
			if from.Before(s.StartedAt) {
				from = s.StartedAt
			}
			if to.After(end) {
				to = end
			}
			secs := int64(max(to.Sub(from), 0).Seconds())
			switch *e.GapKind {
			case GapOff:
				out.GapSec += secs
				if e.Odometer != nil && lastOdo != nil && *e.Odometer > *lastOdo {
					out.GapMiles += *e.Odometer - *lastOdo
				}
			case "waiting":
				out.WaitingSec += secs
			case "relocating":
				out.RelocatingSec += secs
			case "delay":
				out.DelaySec += secs
			}
		}
		prevEnd = spanEnd(i)
		if e.Odometer != nil {
			lastOdo = e.Odometer
		}
	}
	out.GapSec = min(out.GapSec, out.DurationSec)
	// Session-level odometer readings widen the range.
	widen(s.StartOdometer)
	widen(s.EndOdometer)
	if minOdo != nil && maxOdo != nil {
		out.Miles = max(*maxOdo-*minOdo-out.GapMiles, 0)
	}

	out.NetCents = out.GrossCents - out.ExpenseCents + out.ReimbursedCents // expenses paid back no longer cost anything
	out.ActiveSec = max(out.DurationSec-out.BreakSec-out.GapSec, 0)

	hours := float64(out.DurationSec-out.GapSec) / 3600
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
