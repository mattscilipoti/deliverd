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
	if c.ref > 0 { // a vehicle with no EPA rating of its own has none to compare with
		parts = append(parts, c.label+" "+c.format(c.ref)+" "+c.refDate)
	}
	differs := false
	if err == nil && !math.IsNaN(v) && c.ref > 0 {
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

	// The mpg and wear are the active vehicle's: its own EPA rating and date to compare with, and its name in front.
	veh := s.Vehicle
	manualDefault := ""
	if veh.Make == "Toyota" && veh.Model == "Prius v" {
		manualDefault = MPGReported.Format(shortDate) // the average the user reported for it on 2026-10-31
	}
	wearRef, _ := veh.WearDefault()
	gasForVehicle := func(n costNote) costNote { // the typed price is regular; a vehicle that takes premium pays the spread more
		if veh.FuelGrade() == FuelPremium {
			n.text += fmt.Sprintf(" · %s takes premium: +$%.2f = $%.2f/gal", veh.DisplayName(), s.Spread(), s.PricePerGal())
		}
		return n
	}
	forVehicle := func(n costNote) costNote {
		n.text = veh.DisplayName() + ": " + n.text
		return n
	}
	return []costNote{
		forVehicle(costSpec{valueText: in(0), saved: s.MPG, setAt: s.MPGSetAt, manual: true, manualDefault: manualDefault,
			label: "EPA", ref: veh.EPAMPG, refDate: veh.EPAAt.Format(shortDate), format: mpg, deltaFmt: mpg}.line(m.now())),
		gasForVehicle(gas.line(m.now())),
		costSpec{valueText: in(2), saved: s.IRSPerMile, setAt: s.IRSSetAt, manual: !same(in(2), DefaultIRSPerMile, cents),
			label: "IRS", ref: DefaultIRSPerMile, refDate: defaults, format: cents, deltaFmt: cents}.line(m.now()),
		forVehicle(costSpec{valueText: in(3), saved: s.WearPerMile, setAt: s.WearSetAt, manual: !same(in(3), wearRef, cents),
			label: "Est.", ref: wearRef, refDate: defaults, format: cents, deltaFmt: cents}.line(m.now())),
	}
}

// taxNotes has the line for each of the costs screen's tax fields (federal %, state %, county %, target $/hr), as typed now:
// the same "User date, SRC reference date, difference" as the cost fields, in percent. The target has no source: it is yours.
func (m model) taxNotes() []costNote {
	pct := func(f float64) string { return strconv.FormatFloat(math.Round(f*100)/100, 'f', -1, 64) + "%" }
	same := func(typed string, ref float64) bool {
		v, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return err == nil && pct(v) == pct(ref)
	}
	s, in := m.settings, func(i int) string { return m.costInputs[firstTaxField+i].Value() }
	rules := TaxRulesDate.Format(shortDate)
	spec := func(i int, saved float64, setAt time.Time, ref float64, label string) costNote {
		return costSpec{valueText: in(i), saved: saved * 100, setAt: setAt, manual: !same(in(i), ref*100),
			label: label, ref: ref * 100, refDate: rules, format: pct, deltaFmt: pct}.line(m.now())
	}
	target := costNote{text: "none: the top quarter of offers counts as good"}
	if v, err := strconv.ParseFloat(strings.TrimSpace(in(3)), 64); err == nil && v > 0 {
		target.text = "your target for a good job's net $/hr (analysis screen)"
	}
	return []costNote{
		spec(0, s.FedRate, s.FedSetAt, DefaultFedRate, "IRS MFJ 12%"),
		spec(1, s.StateRate, s.StateSetAt, DefaultStateRate, "MD"),
		spec(2, s.CountyRate, s.CountySetAt, DefaultCountyRate, "Anne Arundel"),
		target,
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
	wearRef, _ := next.Vehicle.WearDefault()
	stamp(old.WearPerMile, next.WearPerMile, wearRef, &next.WearSetAt)
	stamp(old.FedRate, next.FedRate, DefaultFedRate, &next.FedSetAt)
	stamp(old.StateRate, next.StateRate, DefaultStateRate, &next.StateSetAt)
	stamp(old.CountyRate, next.CountyRate, DefaultCountyRate, &next.CountySetAt)
}

// homePurposes say, beside the home fields, what each is used for and what leaves your computer.
// Home state, home city, home ZIP and home address, in that order.
var homePurposes = [4]string{
	"fills in bare starts, short labels, EIA gas region",
	"where travel starts; sent to OpenStreetMap",
	"where travel starts; looked up offline",
	"the exact start, if given; sent to OpenStreetMap",
}
