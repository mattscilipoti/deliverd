package units

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func use(t *testing.T, u Unit) {
	old := primary
	Set(u)
	t.Cleanup(func() { primary = old })
}

func TestFormatsFahrenheitFirstByDefault(t *testing.T) {
	use(t, F)
	if got := Full(40); got != "104 F (40 C)" {
		t.Errorf("Full: %q", got)
	}
	if got := Short(40); got != "104 F" {
		t.Errorf("Short: %q", got)
	}
	if got := FullF(221); got != "221 F (105 C)" {
		t.Errorf("FullF: %q", got)
	}
	if got := Delta(2); got != "+3.6 F" {
		t.Errorf("Delta: %q", got)
	}
	if got := RateF(2); got != "+2.0 F/min" {
		t.Errorf("RateF: %q", got)
	}
	if got := Rate(2); got != "+3.6 F/min" {
		t.Errorf("Rate: %q", got)
	}
}

func TestFormatsCelsiusWhenConfigured(t *testing.T) {
	use(t, C)
	if got := Full(40); got != "40 C (104 F)" {
		t.Errorf("Full: %q", got)
	}
	if got := Short(40); got != "40 C" {
		t.Errorf("Short: %q", got)
	}
	if got := FullF(221); got != "105 C (221 F)" {
		t.Errorf("FullF: %q", got)
	}
	if got := RateF(3.6); got != "+2.0 C/min" {
		t.Errorf("RateF: %q", got)
	}
	if got := Delta(2); got != "+2.0 C" {
		t.Errorf("Delta: %q", got)
	}
	if v := ValueF(176); v < 79.99 || v > 80.01 {
		t.Errorf("ValueF(176) = %v, want 80", v)
	}
}

func TestToyotaReferenceValuesConvertExactly(t *testing.T) {
	for _, c := range [][2]float64{{167, 75}, {176, 80}, {212, 100}, {221, 105}} {
		if got := FtoC(c[0]); got < c[1]-1e-9 || got > c[1]+1e-9 {
			t.Errorf("%v F = %v C, want %v", c[0], got, c[1])
		}
	}
}

func TestLoadFrom(t *testing.T) {
	dir := t.TempDir()
	write := func(s string) string {
		p := filepath.Join(dir, "c.json")
		os.WriteFile(p, []byte(s), 0o644)
		return p
	}
	if s, err := LoadFrom(filepath.Join(dir, "missing.json")); err != nil || s.TempUnit != F {
		t.Errorf("missing file should default to F: %v %v", s, err)
	}
	if s, err := LoadFrom(write(`{"temp_unit":"C"}`)); err != nil || s.TempUnit != C {
		t.Errorf("C: %v %v", s, err)
	}
	if s, err := LoadFrom(write(`{"temp_unit":"celsius"}`)); err != nil || s.TempUnit != C {
		t.Errorf("celsius: %v %v", s, err)
	}
	if s, err := LoadFrom(write(`{}`)); err != nil || s.TempUnit != F {
		t.Errorf("empty config defaults to F: %v %v", s, err)
	}
	if s, err := LoadFrom(write(`{"temp_unit":"kelvin"}`)); err == nil || s.TempUnit != F || !strings.Contains(err.Error(), "kelvin") {
		t.Errorf("bad unit: %v %v", s, err)
	}
	if s, err := LoadFrom(write(`not json`)); err == nil || s.TempUnit != F {
		t.Errorf("bad json: %v %v", s, err)
	}
}

func TestInitUsesConfigDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	os.MkdirAll(filepath.Join(dir, "obdx"), 0o755)
	os.WriteFile(filepath.Join(dir, "obdx", "config.json"), []byte(`{"temp_unit":"C"}`), 0o644)
	old := primary
	t.Cleanup(func() { primary = old })
	if err := Init(); err != nil || Primary() != C {
		t.Fatalf("Init: err=%v primary=%v", err, Primary())
	}
	os.Remove(filepath.Join(dir, "obdx", "config.json"))
	if err := Init(); err != nil || Primary() != F {
		t.Fatalf("Init without a file should give F: err=%v primary=%v", err, Primary())
	}
}
