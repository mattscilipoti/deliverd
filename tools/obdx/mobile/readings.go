// readings.go: turns a channel's newest value into text for a person: its label ("Engine coolant"), and the value with its unit,
// temperatures in Fahrenheit first with Celsius in parentheses (the unit setting, default F: see package units). The unit comes from
// the end of the channel's decode text in the sampling registry ("A - 40 (C)"); a channel without one is named here. The screen
// shows label, value and the age of the reading, and does no unit arithmetic of its own.
package mobile

import (
	"fmt"
	"strings"

	"obdx/dialect"
	"obdx/sampling"
	"obdx/units"
)

// describe returns (not exported: gomobile cannot return two values) a channel's label and its value as text. An unknown channel keeps its name and a plain number; a channel that
// carries text (trouble codes) shows the text.
func describe(name string, value float64, text string) (label, display string) {
	c, ok := sampling.Lookup(name)
	label = name
	if ok && c.Label != "" {
		label = c.Label
	}
	if text != "" {
		return label, text
	}
	switch unitOf(name, c.Decode) {
	case "C":
		return label, units.Full(value)
	case "km/h":
		return label, fmt.Sprintf("%.0f km/h (%.0f mph)", value, value*0.621371)
	case "km":
		return label, fmt.Sprintf("%.0f km (%.0f mi)", value, value*0.621371)
	case "miles":
		return label, fmt.Sprintf("%.0f mi", value)
	case "V":
		return label, fmt.Sprintf("%.1f V", value)
	case "%":
		return label, fmt.Sprintf("%.0f %%", value)
	case "s":
		return label, fmt.Sprintf("%.0f s", value)
	case "rpm":
		return label, fmt.Sprintf("%.0f rpm", value)
	}
	return label, fmt.Sprintf("%.1f", value)
}

// unitOf is the unit at the end of a decode text, "(C)" -> "C"; rpm has none there.
func unitOf(name, decode string) string {
	if name == "rpm" {
		return "rpm"
	}
	if i := strings.LastIndex(decode, "("); i >= 0 && strings.HasSuffix(decode, ")") {
		return decode[i+1 : len(decode)-1]
	}
	return ""
}

// DialectVerified says how far an OBD_dialect has been checked on a real vehicle of this model year (0: not known), and what has and has not
// been checked: "partly verified: checked protocol, VIN and all 14 plan PIDs (2026-12-02); not checked: voltage thresholds (a guess); odometer
// source". A year the checks were not made on is "not verified" and says so. Blank for an unknown id.
func DialectVerified(id string, year int) string {
	d, err := dialect.Get(id)
	if err != nil {
		return ""
	}
	return d.Verified.For(year).Text()
}

// DialectLabel is the id and fingerprint a session's note carries ("hyundai-elantra 9c1e4a07"); blank for an unknown id.
func DialectLabel(id string) string {
	d, err := dialect.Get(id)
	if err != nil {
		return ""
	}
	return d.Label()
}
