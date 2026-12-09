package decode

import "testing"

func TestDecoders(t *testing.T) {
	cases := []struct {
		ch   string
		in   []byte
		want float64
		text string
	}{
		{"coolant", []byte{0x41, 0x05, 0x7B}, 83, ""},
		{"rpm", []byte{0x41, 0x0C, 0x0B, 0xB8}, 750, ""},
		{"speed", []byte{0x41, 0x0D, 0x3C}, 60, ""},
		{"load", []byte{0x41, 0x04, 0xFF}, 100, ""},
		{"voltage", []byte{0x41, 0x42, 0x37, 0xDC}, 14.300, ""},
		{"run_time", []byte{0x41, 0x1F, 0x01, 0x2C}, 300, ""},
		{"ambient", []byte{0x41, 0x46, 0x39}, 17, ""},
		{"ambient_ecu", []byte{0x41, 0x46, 0x39}, 17, ""},
		{"map", []byte{0x41, 0x0B, 0x63}, 99, ""},
		{"fuel_trim_st", []byte{0x41, 0x06, 0x80}, 0, ""},
		{"fuel_trim_lt", []byte{0x41, 0x07, 0x8A}, 7.8, ""},
		{"fuel_trim_lt", []byte{0x41, 0x07, 0x70}, -12.5, ""},
		{"timing", []byte{0x41, 0x0E, 0x90}, 8, ""},
		{"maf", []byte{0x41, 0x10, 0x01, 0xF4}, 5, ""},
		{"dist_cleared", []byte{0x41, 0x31, 0x03, 0xE8}, 1000, ""},
		{"odometer", []byte{0x00, 0, 0, 0, 0, 0x04, 0x0A, 0x4C}, 264780, ""},
		{"dtc_stored", []byte{0x43, 0x00}, 0, ""},
		{"dtc_stored", []byte{0x43, 0x02, 0x01, 0x33, 0x00, 0x00}, 1, "P0133"},
		{"dtc_pending", []byte{0x47, 0x01, 0xC1, 0x23}, 1, "U0123"},
	}
	for _, c := range cases {
		d, ok := For(c.ch)
		if !ok {
			t.Fatalf("%s: no decoder", c.ch)
		}
		r, err := d.Fn(c.in)
		if err != nil || r.Value != c.want || r.Text != c.text {
			t.Errorf("%s % X = %+v, %v; want %v %q", c.ch, c.in, r, err, c.want, c.text)
		}
	}
}

func TestBadInput(t *testing.T) {
	for ch, in := range map[string][]byte{
		"coolant":    {0x41, 0x0C, 0x7B}, // wrong PID echo
		"rpm":        {0x41, 0x0C, 0x0B}, // short
		"odometer":   {1, 2, 3},
		"dtc_stored": {0x47, 0},
	} {
		d, _ := For(ch)
		if _, err := d.Fn(in); err == nil {
			t.Errorf("%s % X: expected an error", ch, in)
		}
	}
}

func TestRawOnlyHasNoDecoder(t *testing.T) {
	if _, ok := For("hv_2101"); ok {
		t.Error("hv_2101 must stay raw only until verified")
	}
}

// The bytes below are real replies from the car (archive/db-2026-11), paired with Car Scanner readings
// on 2026-11-16 (OBD-NOTES.md, section 9). Byte minus 40 is degrees C.
func TestInverterDecodersAgainstRealReplies(t *testing.T) {
	cold2170 := []byte{0x61, 0x70, 0x38, 0x38, 0x38, 0x80}
	after2170 := []byte{0x61, 0x70, 0x3E, 0x3F, 0x53, 0x00} // 22, 23, 43 C: the app's MG1 max was 43 C
	after2171 := []byte{0x61, 0x71, 0x3C, 0x3D, 0x47, 0x00} // 20, 21, 31 C: the app's MG2 max was 31 C
	cold2175 := []byte{0x61, 0x75, 0x40, 0x01, 0xF4, 0x2B}  // last byte 3 C: the app's inverter coolant was 3
	after2175 := []byte{0x61, 0x75, 0x20, 0x0C, 0xB2, 0x3B} // last byte 19 C: the app's was 19
	for _, c := range []struct {
		ch   string
		in   []byte
		want float64
	}{
		{"mg1_inv", cold2170, 16}, {"mg1_inv_max", cold2170, 16},
		{"mg1_inv", after2170, 22}, {"mg1_inv_max", after2170, 43},
		{"mg2_inv", after2171, 20}, {"mg2_inv_max", after2171, 31},
		{"inv_coolant", cold2175, 3}, {"inv_coolant", after2175, 19},
	} {
		d, ok := For(c.ch)
		if !ok {
			t.Fatalf("%s: no decoder", c.ch)
		}
		if r, err := d.Fn(c.in); err != nil || r.Value != c.want {
			t.Errorf("%s % X: got %v, %v; want %v", c.ch, c.in, r.Value, err, c.want)
		}
	}
}

func TestInverterDecodersRefuseWrongOrShortReplies(t *testing.T) {
	bad := map[string][]byte{
		"mg1_inv":     {0x61, 0x71, 0x38, 0x38, 0x38}, // the other block
		"mg1_inv_max": {0x61, 0x70, 0x38, 0x38},       // too short for byte 2
		"mg2_inv":     {0x41, 0x05, 0x7B},             // not a block reply
		"inv_coolant": {0x61, 0x75, 0x40, 0x01, 0xF4}, // 2175 must be 6 bytes: the last byte is the coolant
	}
	for ch, p := range bad {
		d, _ := For(ch)
		if _, err := d.Fn(p); err == nil {
			t.Errorf("%s accepted % X", ch, p)
		}
	}
}

func TestDerivedChannelsKnowTheirBlock(t *testing.T) {
	if s, ok := Source("inv_coolant"); !ok || s != "hv_2175" {
		t.Errorf("inv_coolant source %q %v", s, ok)
	}
	if got := DerivedOf("hv_2170"); len(got) != 2 || got[0] != "mg1_inv" || got[1] != "mg1_inv_max" {
		t.Errorf("hv_2170 derives %v", got)
	}
	if len(DerivedOf("hv_2174")) != 0 || len(DerivedOf("hv_2161")) != 0 {
		t.Error("blocks that are not yet settled must stay raw only")
	}
}
