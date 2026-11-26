// Normalising the form's fields as you leave them: what was typed is replaced by what it means
// ("5 39" by "5h:39m", "e" by "easy", "3pm" by the full date, time and zone), so it can be
// reviewed before Enter adds the route. A field that does not read is left as typed, with the
// reason on the error line.

package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// normalizeField rewrites field i's value in the form the route would show it in, or says why it
// cannot be read. A blank field is left alone.
func (m *model) normalizeField(i int) {
	in := &m.inputs[i]
	v := strings.TrimSpace(in.Value())
	if i == fHere { // not a route's: kept for the next measurement (here.go), blank clears it
		m.setHerePlace(v)
		return
	}
	if v == "" {
		return
	}
	trim := func(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
	out, err := v, error(nil)
	switch i {
	case fPay:
		var f float64
		var cents bool
		if f, cents, err = ParsePay(v); err == nil {
			out = trim(f)
			m.payRead, m.payReadAs = "", ""
			if cents {
				m.payRead, m.payReadAs = v, out // payNote (panel.go) says so under the form, and when the dollars look wrong too
			}
		}
	case fMiles:
		var f float64
		if f, err = ParseNumber(v, "miles"); err == nil {
			out = trim(f)
		}
	case fFromHome, fToHome:
		var miles float64
		var d time.Duration
		if miles, d, err = ParseLeg(v, strings.ToLower(fieldLabels[i])); err == nil {
			out = FormatLeg(miles, d)
		}
	case fDuration:
		var d time.Duration
		if d, err = ParseRouteDuration(v); err == nil {
			out = FormatDuration(d)
			if bareHours(v) { // 2 was typed and 2h:00m is shown: not recoverable (it could have been minutes), so say so
				m.noteChange(i, "Duration read as", v, out, true)
			}
		}
	case fDeliveries, fItems:
		if n, aerr := strconv.Atoi(v); aerr != nil || n < 1 {
			err = fmt.Errorf("%s must be a whole number, 1 or more", strings.ToLower(fieldLabels[i]))
		} else {
			out = strconv.Itoa(n)
		}
	case fFitConfirmed:
		posted := m.postedOfForm()
		var t time.Time
		if t, err = bidTime(v, bidBase(posted, m.now())); err == nil {
			out = flagText(t, posted)
		} else {
			err = fmt.Errorf("confirmed time: %w", err)
		}
	case fBidOffered, fBidAccepted, fBidDenied:
		posted := m.postedOfForm()
		var t time.Time
		if t, err = bidTime(v, bidBase(posted, m.now())); err == nil {
			out = flagText(t, posted)
		} else {
			err = fmt.Errorf("%s time: %w", map[int]string{fBidOffered: "offer", fBidAccepted: "accept", fBidDenied: "deny"}[i], err)
		}
	case fPosted, fClosed:
		base := m.now()
		if i == fClosed {
			if p, perr := ParseWhen(m.inputs[fPosted].Value(), m.now()); perr == nil {
				base = p // a time alone is on the day it was posted
			}
		}
		var t time.Time
		if t, err = ParseWhen(v, base); err == nil {
			out = whenInput(t)
		} else {
			err = fmt.Errorf("%s: %w", strings.ToLower(fieldLabels[i]), err)
		}
	case fFit:
		var f Fit
		if f, err = ParseFit(v); err == nil {
			out = f.String()
		}
	case fPickups:
		var b bool
		if b, err = ParseBool(v, "multi-pickup"); err == nil {
			out = map[bool]string{true: "y", false: "n"}[b]
		}
	case fOrigin, fDestination:
		out = WithHomeState(v, m.settings.HomeState)
	case fHeaviest, fTotalLb, fMaxDim:
		var f float64
		if f, err = ParseNumber(v, strings.ToLower(fieldLabels[i])); err == nil {
			out = trim(f)
		}
	}
	if err != nil {
		m.err = err
		return
	}
	if out != in.Value() {
		in.SetValue(out)
	}
	m.err = nil
}

// defaultOriginFromVendor, on leaving the Vendor field of a new route, decides what Origin suggests. It never
// fills Origin in: the suggestion is shown gray in the empty field and is saved only if Tab takes it.
//   - The vendor is the last route's: the suggestion is that route's origin.
//   - The vendor changed: the place that vendor was last picked up from, if the history knows one.
//
// An Origin you typed is left alone, and nothing happens while editing a route.
func (m *model) defaultOriginFromVendor() {
	if m.editing >= 0 {
		return
	}
	if strings.TrimSpace(m.inputs[fOrigin].Value()) != "" {
		m.originSuggest = ""
		return
	}
	vendor := strings.TrimSpace(m.inputs[fVendor].Value())
	if strings.EqualFold(vendor, strings.TrimSpace(m.lastVendor)) && m.lastOrigin != "" {
		m.originSuggest = m.lastOrigin
		return
	}
	m.originSuggest = m.history.OriginFor(vendor)
}

// originGhostShown is true while the empty Origin has the cursor and a suggestion for it: until you tab into
// Origin it shows its ordinary hint, then the suggestion, then Tab takes it.
func (m model) originGhostShown() bool {
	return m.originSuggest != "" && m.mode == modeForm && m.focus == fOrigin
}
