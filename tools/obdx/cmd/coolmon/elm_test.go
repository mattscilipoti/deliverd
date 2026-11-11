package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSingleFrameECT(t *testing.T) {
	d, err := Positive("7E8 03 41 05 5A\r\r>", 1, 5)
	if err != nil || len(d) != 1 || d[0] != 0x5A {
		t.Fatalf("%v %v", d, err)
	}
	v, _ := readVal(d, 0, 1, 1, -40)
	if v != 50 {
		t.Fatalf("ect %v", v)
	}
}

func TestMultiFrameReassembly(t *testing.T) {
	// Taken from probe2.log: 21 01 reply of the hybrid ECU.
	txt := "7EA 10 18 61 01 00 65 4A 37\n7EA 21 65 53 00 00 00 06 30\n7EA 22 2C 29 51 80 19 A7 26\n7EA 23 8E 38 FD A6 00 00 00"
	p := Frames(txt)["7EA"]
	if len(p) != 0x18 || p[0] != 0x61 || p[1] != 0x01 || p[2] != 0x00 || p[3] != 0x65 {
		t.Fatalf("%x len %d", p, len(p))
	}
}

func TestNoDataAndNegative(t *testing.T) {
	if _, err := Positive("NO DATA", 1, 5); err == nil {
		t.Fatal("want error")
	}
	if _, err := Positive("7EA 03 7F 21 12", 0x21, 0xC3); err == nil || !strings.Contains(err.Error(), "negative") {
		t.Fatalf("%v", err)
	}
}

func TestDTCDecode(t *testing.T) {
	c, err := ParseDTCs("7E8 04 43 01 0A 93", 0x43)
	if err != nil || len(c) != 1 || c[0] != "P0A93" {
		t.Fatalf("%v %v", c, err)
	}
	c, _ = ParseDTCs("7E8 02 43 00", 0x43)
	if len(c) != 0 {
		t.Fatalf("%v", c)
	}
}

// coolmon must never clear trouble codes: no source file may send service 04.
func TestNeverClearsCodes(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		for _, bad := range []string{`"04"`, `"0400"`, `ATZ04`} {
			if strings.Contains(string(b), "Query(") && strings.Contains(string(b), "Query(\"7E0\", "+bad) {
				t.Errorf("%s sends %s", f, bad)
			}
		}
	}
}
