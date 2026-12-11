package mobile

import (
	"strings"
	"testing"
)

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

func TestDialectVerifiedAndLabel(t *testing.T) {
	if v := DialectVerified("mazda-nc", 2012); !strings.HasPrefix(v, "partly verified: checked ") {
		t.Errorf("mazda-nc: %q", v)
	}
	if v := DialectVerified("prius-v", 2013); !strings.HasPrefix(v, "verified") {
		t.Errorf("prius-v: %q", v)
	}
	// The claim is for the model year checked: a 2012 Prius v, or a vehicle with no year, is not verified, and says why.
	if v := DialectVerified("prius-v", 2012); !strings.HasPrefix(v, "not verified") || !strings.Contains(v, "model year 2012") {
		t.Errorf("prius-v 2012: %q", v)
	}
	if v := DialectVerified("prius-v", 0); !strings.HasPrefix(v, "not verified") {
		t.Errorf("prius-v, no year: %q", v)
	}
	if DialectVerified("nope", 2013) != "" || DialectLabel("nope") != "" {
		t.Error("an unknown dialect must give blank")
	}
	if l := DialectLabel("hyundai-elantra"); !strings.HasPrefix(l, "hyundai-elantra ") || len(l) != len("hyundai-elantra ")+8 {
		t.Errorf("label %q", l)
	}
}
