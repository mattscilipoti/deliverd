// Estimates: a missing odometer reading worked out from the time. The raw entry is never changed; an
// estimate is a separate, labelled value, with the readings it came from, so the chain of evidence shows
// what was written and what was derived. An Offer entry usually has only a time (nobody reads the
// odometer while driving), so this is how it gets a reading. Any entry without one is estimated alike.

package core

import (
	"fmt"
	"time"
)

// Estimate is an odometer reading derived for an entry that has none.
type Estimate struct {
	Index    int // of the entry in the session's entries
	Odometer float64
	Why      string // the readings it was worked out from, to show as evidence
}

type anchor struct {
	at  time.Time
	odo float64
	src string
}

// Estimates works out a reading for each entry that lacks one (an expense never has its own), by time,
// between the nearest readings before and after it: the session's start and end, and the other entries.
// Nothing is estimated without a reading on both sides, in time order and not going backwards.
func Estimates(s Session, entries []Entry) []Estimate {
	var anchors []*anchor // one per entry index, nil where none; plus the ends
	var start, end *anchor
	if s.StartOdometer != nil {
		start = &anchor{s.StartedAt, *s.StartOdometer, "session start"}
	}
	if s.EndOdometer != nil && s.EndedAt != nil {
		end = &anchor{*s.EndedAt, *s.EndOdometer, "session end"}
	}
	for _, e := range entries {
		if e.Odometer != nil && e.TimeKnown() {
			anchors = append(anchors, &anchor{e.OccurredAt, *e.Odometer, e.OccurredAt.Local().Format("15:04") + " " + e.Action})
		} else {
			anchors = append(anchors, nil)
		}
	}
	var out []Estimate
	for i, e := range entries {
		if e.Odometer != nil || e.Action == ActionExpense || !e.TimeKnown() {
			continue
		}
		prev, next := start, end
		for j := i - 1; j >= 0; j-- {
			if anchors[j] != nil {
				prev = anchors[j]
				break
			}
		}
		for j := i + 1; j < len(entries); j++ {
			if anchors[j] != nil {
				next = anchors[j]
				break
			}
		}
		if prev == nil || next == nil || next.odo < prev.odo || !next.at.After(prev.at) || e.OccurredAt.Before(prev.at) || e.OccurredAt.After(next.at) {
			continue
		}
		f := float64(e.OccurredAt.Sub(prev.at)) / float64(next.at.Sub(prev.at))
		odo := round1(prev.odo + f*(next.odo-prev.odo))
		out = append(out, Estimate{i, odo, fmt.Sprintf("by time, between %.1f (%s) and %.1f (%s)", prev.odo, prev.src, next.odo, next.src)})
	}
	return out
}
