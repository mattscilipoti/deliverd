// Revisions: the terms (pay, miles, time) an offer had before you edited them, kept quietly on the route so the
// pattern of offers changing after they are posted can be studied later. Nothing shows them yet (see TODO.md,
// "Track how an offer changes over time?"); they are saved with the route.

package main

import "time"

// Revision is the terms an offer had from a moment on. From is when you noticed the terms, not when the vendor
// changed them: the route's PostedAt for the terms it was entered with, the time of the edit for a change.
type Revision struct {
	From     time.Time     `json:"from"` // saved in UTC, held in local time
	Pay      float64       `json:"pay"`
	Miles    float64       `json:"miles"`
	Duration time.Duration `json:"duration"`
}

// sameTerms reports that two routes ask the same pay, miles and time.
func sameTerms(a, b Route) bool {
	return a.Pay == b.Pay && a.Miles == b.Miles && a.Duration == b.Duration
}

// Revised is the route after an edit: next carries the revisions of prev, plus (when the pay, miles or time
// changed) the old terms first, if no revision has been kept yet, and the new terms as of now. Other edits,
// such as a note or a fit, keep the revisions as they were.
func Revised(prev, next Route, now time.Time) Route {
	next.Revisions = prev.Revisions
	if sameTerms(prev, next) {
		return next
	}
	if len(next.Revisions) == 0 {
		from := prev.PostedAt
		if from.IsZero() {
			from = now // posted time unknown: the first we know of it
		}
		next.Revisions = []Revision{{From: from, Pay: prev.Pay, Miles: prev.Miles, Duration: prev.Duration}}
	}
	next.Revisions = append(append([]Revision(nil), next.Revisions...), Revision{From: now, Pay: next.Pay, Miles: next.Miles, Duration: next.Duration})
	return next
}
