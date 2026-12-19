// Revisions: the terms (pay, miles, time) an offer had before you edited them, kept quietly on the route so the
// pattern of offers changing after they are posted can be studied later. Nothing shows them yet (see TODO.md,
// "Track how an offer changes over time?"); they are saved with the route.

package main

import (
	"math"
	"strconv"
	"time"
)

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

// Previous is the route as it was before its latest change to pay, miles or time: the same route with the terms of
// the revision before the last. ok is false for a route whose terms have not changed.
func (r Route) Previous() (Route, bool) {
	n := len(r.Revisions)
	if n < 2 {
		return r, false
	}
	p := r.Revisions[n-2]
	r.Pay, r.Miles, r.Duration = p.Pay, p.Miles, p.Duration
	return r, true
}

// termChange is how the offer's pay, miles or time (field fPay, fMiles or fDuration) moved from the previous terms to
// the current ones: dir is +1 up, -1 down, 0 for none (or none that shows); delta is the size of the move as the form
// writes the field ("$4.43", "2", "15m"), without a sign.
func termChange(r Route, field int) (dir int, delta string) {
	prev, ok := r.Previous()
	if !ok {
		return 0, ""
	}
	var now, was float64
	var write func(float64) string
	switch field {
	case fPay:
		now, was, write = r.Pay, prev.Pay, money
	case fMiles:
		now, was, write = r.Miles, prev.Miles, func(f float64) string { return strconv.FormatFloat(math.Round(f*10)/10, 'f', -1, 64) }
	case fDuration:
		now, was, write = r.Duration.Hours(), prev.Duration.Hours(), func(f float64) string { return FormatDuration(time.Duration(math.Round(f*60)) * time.Minute) }
	default:
		return 0, ""
	}
	if now == was || write(math.Abs(now-was)) == write(0) {
		return 0, ""
	}
	if now > was {
		return 1, write(now - was)
	}
	return -1, write(was - now)
}

// Change is the direction a table column's value moved with the offer's latest change to its pay, miles or time:
// +1 up, -1 down, 0 for none. Only the three columns that are those numbers show it; the columns worked out from
// them move too, but marking each one buries the change.
func (c column) Change(r Route) int {
	field := map[SortKey]int{SortPay: fPay, SortMiles: fMiles, SortDuration: fDuration}
	f, ok := field[c.key]
	if !ok {
		return 0
	}
	dir, _ := termChange(r, f)
	return dir
}

// Arrow marks a direction with a skinny arrow: ↑ up, ↓ down, a space for none.
func Arrow(dir int) string {
	switch {
	case dir > 0:
		return "↑"
	case dir < 0:
		return "↓"
	}
	return " "
}

// formChange is what the form shows after the pay, miles or time of the route it shows when that changed: the
// arrow, the delta sign and the size, green for up and red for down ("↑ Δ$4.43"); "" for none.
func formChange(r Route, field int) string {
	dir, delta := termChange(r, field)
	if dir == 0 {
		return ""
	}
	st := badStyle
	if dir > 0 {
		st = okStyle
	}
	return st.Render(Arrow(dir) + " Δ" + delta)
}

// logDelta is what the activity log adds after a pay, miles or time that the latest edit changed: " (Δ+$4.43)",
// " (Δ-2)"; "" for one that did not change.
func logDelta(r Route, field int) string {
	dir, delta := termChange(r, field)
	switch {
	case dir > 0:
		return " (Δ+" + delta + ")"
	case dir < 0:
		return " (Δ-" + delta + ")"
	}
	return ""
}
