package mobile

import "testing"

func TestDescribeGivesUnitsAndFahrenheitFirst(t *testing.T) {
	for _, c := range []struct {
		name  string
		v     float64
		text  string
		label string
		want  string
	}{
		{"coolant", 90, "", "Engine coolant", "194 F (90 C)"},
		{"rpm", 1500, "", "Engine rpm", "1500 rpm"},
		{"speed", 100, "", "Vehicle speed", "100 km/h (62 mph)"},
		{"voltage", 13.84, "", "Control module voltage", "13.8 V"},
		{"load", 42.4, "", "Calculated load", "42 %"},
		{"odometer", 26866, "", "Odometer", "26866 mi"},
		{"dtc_stored", 1, "P0420", "Stored trouble codes", "P0420"},
		{"no-such-channel", 3.14159, "", "no-such-channel", "3.1"},
	} {
		label, got := describe(c.name, c.v, c.text)
		if label != c.label || got != c.want {
			t.Errorf("%s: got %q, %q; want %q, %q", c.name, label, got, c.label, c.want)
		}
	}
}
