// Overrides: when a cost on the costs screen differs from the number picr would have used (the
// EIA's gas price, or the default for mpg, the IRS rate and wear), a note beside it shows that
// number and how far yours is from it, in dollars and percent.

package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// compare says how value differs from ref: "yours +$0.30 (+7.1%)". format writes an amount without a sign.
func compare(ref, value float64, format func(float64) string) string {
	diff := value - ref
	sign := "+"
	if diff < 0 {
		sign = "-"
	}
	pct := "n/a"
	if ref != 0 {
		pct = fmt.Sprintf("%s%.1f%%", sign, math.Abs(diff)/math.Abs(ref)*100)
	}
	return fmt.Sprintf("yours %s%s (%s)", sign, format(math.Abs(diff)), pct)
}

// overrideNote is "<label> <ref>: yours <diff> (<pct>)", or "" when value is the reference (to the
// precision shown) or isn't a number yet.
func overrideNote(label string, ref float64, valueText string, format func(float64) string) string {
	v, err := strconv.ParseFloat(strings.TrimSpace(valueText), 64)
	if err != nil || math.IsNaN(v) || format(v) == format(ref) {
		return ""
	}
	return label + " " + format(ref) + ": " + compare(ref, v, format)
}

// overrideNotes has a note for each of the costs screen's number fields (mpg, gas, IRS rate, wear), as typed now.
func (m model) overrideNotes() []string {
	dollars := func(f float64) string { return fmt.Sprintf("$%.2f", f) }
	cents := func(f float64) string { return fmt.Sprintf("$%.3f", f) }
	mpg := func(f float64) string { return fmt.Sprintf("%g mpg", math.Round(f*10)/10) }
	gasLabel, gasRef := "default", DefaultGasPerGal
	if m.settings.GasRef > 0 {
		gasLabel, gasRef = "EIA", m.settings.GasRef
	}
	return []string{
		overrideNote("default", DefaultMPG, m.costInputs[0].Value(), mpg),
		overrideNote(gasLabel, gasRef, m.costInputs[1].Value(), dollars),
		overrideNote("default", DefaultIRSPerMile, m.costInputs[2].Value(), cents),
		overrideNote("default", DefaultWearPerMile, m.costInputs[3].Value(), cents),
	}
}
