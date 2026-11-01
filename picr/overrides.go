// Where the costs came from: each number on the costs screen has one line beside it in a fixed
// shape, "User 26-10-31, EPA 41 26-11-01, Δ +4 (+9.8%)": when you set the number by hand, the source's
// number and the date it was retrieved, and how far yours is from it in units and percent. The
// supporting detail (fueleconomy.gov and so on) is in the sources block lower on the screen.

package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// shortDate is yy-mm-dd (26-11-01): the lines beside the costs must fit 80 columns, and some of the
// numbers are revised yearly, so the year matters.
const shortDate = "06-01-02"

const dateFmt = "2006-01-02"

// A costNote is the text beside one cost, and whether yours differs from the source's number.
type costNote struct {
	text    string
	differs bool
}

// delta is "Δ +4 (+9.8%)" for value against ref, or "Δ 0 (0%)" when they are the same to the
// precision shown. format writes an amount without a sign.
func delta(ref, value float64, format func(float64) string) (text string, differs bool) {
	if format(value) == format(ref) {
		return "Δ 0 (0%)", false
	}
	sign := "+"
	if value < ref {
		sign = "-"
	}
	pct := "n/a"
	if ref != 0 {
		pct = fmt.Sprintf("%s%.1f%%", sign, math.Abs(value-ref)/math.Abs(ref)*100)
	}
	return fmt.Sprintf("Δ %s%s (%s)", sign, format(math.Abs(value-ref)), pct), true
}

// A costSpec describes one cost on the costs screen.
type costSpec struct {
	valueText     string  // what is typed now
	saved         float64 // the saved value
	setAt         time.Time
	manual        bool    // a number you set, rather than the source's
	manualDefault string  // when it was set, if it never was on this screen (your mpg was reported)
	label         string  // the source: EPA, EIA, AAA, IRS, Est.
	ref           float64 // the source's number
	refDate       string
	format        func(float64) string // an amount with its unit, for the source's number
	deltaFmt      func(float64) string // an amount without a sign, for the difference
}

// line builds "User date, SRC ref date, Δ diff (pct)". Parts that don't apply are left out.
func (c costSpec) line(now time.Time) costNote {
	v, err := strconv.ParseFloat(strings.TrimSpace(c.valueText), 64)
	var parts []string
	if c.manual {
		date := c.manualDefault
		switch {
		case err == nil && c.deltaFmt(v) != c.deltaFmt(c.saved):
			date = now.Format(shortDate) // changed on this screen, not saved yet
		case !c.setAt.IsZero():
			date = c.setAt.Format(shortDate)
		}
		if date == "" {
			date = now.Format(shortDate)
		}
		parts = append(parts, "User "+date)
	}
	parts = append(parts, c.label+" "+c.format(c.ref)+" "+c.refDate)
	differs := false
	if err == nil && !math.IsNaN(v) {
		var d string
		d, differs = delta(c.ref, v, c.deltaFmt)
		parts = append(parts, d)
	}
	return costNote{text: strings.Join(parts, ", "), differs: differs}
}

// costNotes has the line for each of the costs screen's number fields (mpg, gas, IRS rate, wear), as typed now.
func (m model) costNotes() []costNote {
	dollars := func(f float64) string { return fmt.Sprintf("$%.2f", f) }
	cents := func(f float64) string { return fmt.Sprintf("$%.3f", f) }
	mpg := func(f float64) string { return strconv.FormatFloat(math.Round(f*10)/10, 'f', -1, 64) }
	same := func(typed string, ref float64, f func(float64) string) bool {
		v, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return err == nil && f(v) == f(ref)
	}
	s, in := m.settings, func(i int) string { return m.costInputs[i].Value() }
	defaults := DefaultsUpdated.Format(shortDate)

	gas := costSpec{valueText: in(1), saved: s.GasPerGal, setAt: s.GasSetAt, label: "AAA", ref: DefaultGasPerGal, refDate: defaults, format: dollars, deltaFmt: dollars}
	if s.GasRef > 0 {
		gas.label, gas.ref, gas.refDate = "EIA", s.GasRef, s.GasFetched.Format(shortDate)
	}
	gas.manual = !same(in(1), gas.ref, dollars)

	return []costNote{
		costSpec{valueText: in(0), saved: s.MPG, setAt: s.MPGSetAt, manual: true, manualDefault: MPGReported.Format(shortDate),
			label: "EPA", ref: DefaultEPAMPG, refDate: EPARetrieved.Format(shortDate), format: mpg, deltaFmt: mpg}.line(m.now()),
		gas.line(m.now()),
		costSpec{valueText: in(2), saved: s.IRSPerMile, setAt: s.IRSSetAt, manual: !same(in(2), DefaultIRSPerMile, cents),
			label: "IRS", ref: DefaultIRSPerMile, refDate: defaults, format: cents, deltaFmt: cents}.line(m.now()),
		costSpec{valueText: in(3), saved: s.WearPerMile, setAt: s.WearSetAt, manual: !same(in(3), DefaultWearPerMile, cents),
			label: "Est.", ref: DefaultWearPerMile, refDate: defaults, format: cents, deltaFmt: cents}.line(m.now()),
	}
}

// markSetByHand records today as the date of each cost the save changed to something other than
// its source's number, and clears the date of one changed back.
func markSetByHand(old, next *Settings, now time.Time) {
	stamp := func(oldV, newV, ref float64, at *time.Time) {
		switch {
		case oldV == newV:
		case newV == ref:
			*at = time.Time{}
		default:
			*at = now
		}
	}
	stamp(old.MPG, next.MPG, DefaultMPG, &next.MPGSetAt)
	gasRef := DefaultGasPerGal
	if next.GasRef > 0 {
		gasRef = next.GasRef
	}
	stamp(old.GasPerGal, next.GasPerGal, gasRef, &next.GasSetAt)
	stamp(old.IRSPerMile, next.IRSPerMile, DefaultIRSPerMile, &next.IRSSetAt)
	stamp(old.WearPerMile, next.WearPerMile, DefaultWearPerMile, &next.WearSetAt)
}

// homePurposes say, beside the home fields, what each is used for and what leaves your computer.
// Home state, home city and home ZIP, in that order.
var homePurposes = [3]string{
	"fills in bare starts, short labels, EIA gas region",
	"origin for road miles; sent to OpenStreetMap",
	"origin for road miles; looked up offline",
}
