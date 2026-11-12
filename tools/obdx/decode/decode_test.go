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
