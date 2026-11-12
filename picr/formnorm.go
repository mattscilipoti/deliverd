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
	if v == "" {
		return
	}
	trim := func(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
	out, err := v, error(nil)
	switch i {
	case fPay:
		var f float64
		if f, err = ParseMoney(v); err == nil {
			out = trim(f)
		}
	case fMiles:
		var f float64
		if f, err = ParseNumber(v, "miles"); err == nil {
			out = trim(f)
		}
	case fDuration, fTravelDuration:
		var d time.Duration
		if d, err = ParseDuration(v); err == nil {
			out = FormatDuration(d)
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
	case fHeaviest, fTotalLb, fMaxDim, fTravelMiles:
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

// defaultOriginFromVendor, on leaving the Vendor field of a new route, decides what Origin starts with:
//   - Vendor the same as the last route's, and that route had an Origin: Origin is that one, carried over and
//     saved with the route; the first key typed replaces it.
//   - Vendor changed: Origin starts empty, and shows the place that vendor was last picked up from as a gray
//     suggestion; it is only taken (and saved) when Tab is pressed on it.
//
// An Origin you typed yourself is never touched, and nothing happens while editing a route that has its own.
func (m *model) defaultOriginFromVendor() {
	if m.editing >= 0 {
		return
	}
	if cur := strings.TrimSpace(m.inputs[fOrigin].Value()); cur != "" && !m.prefilled[fOrigin] {
		m.originSuggest = ""
		return
	}
	vendor := strings.TrimSpace(m.inputs[fVendor].Value())
	if strings.EqualFold(vendor, strings.TrimSpace(m.lastVendor)) && m.lastOrigin != "" {
		m.inputs[fOrigin].SetValue(m.lastOrigin)
		m.inputs[fOrigin].CursorStart()
		m.prefilled[fOrigin] = true // typing replaces it, like the other starting values
		m.originSuggest = ""
		return
	}
	m.inputs[fOrigin].SetValue("")
	m.prefilled[fOrigin] = false
	m.originSuggest = m.history.OriginFor(vendor)
}
