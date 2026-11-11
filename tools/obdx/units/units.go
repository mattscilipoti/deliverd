// Package units formats temperatures for people. Readings are stored and passed
// around in degrees Celsius (the data files keep their _c fields); this package
// turns them into text in the user's chosen primary unit.
//
// The primary unit comes from ~/.config/obdx/config.json (the folder is
// os.UserConfigDir()/obdx):
//
//	{"temp_unit": "F"}     or     {"temp_unit": "C"}
//
// With no file, or an unusable value, it is Fahrenheit. Layout rule: wherever
// there is room a temperature shows both units, primary first ("104 F (40 C)");
// where space is tight it shows the primary unit only ("104 F").
package units

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Unit is a temperature scale.
type Unit string

const (
	F Unit = "F"
	C Unit = "C"
)

// Settings is the user's config file.
type Settings struct {
	TempUnit Unit `json:"temp_unit"`
}

var primary = F

// Primary is the unit shown first (and alone in tight spaces).
func Primary() Unit { return primary }

// Set changes the primary unit for this process (tests and one-off overrides).
func Set(u Unit) { primary = u }

// Symbol is the primary unit's letter, "F" or "C".
func Symbol() string { return string(primary) }

// ConfigPath is where the settings file lives.
func ConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "obdx", "config.json")
}

// Parse accepts "F", "C", "fahrenheit", "celsius" in any case.
func Parse(s string) (Unit, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "f", "fahrenheit", "°f":
		return F, true
	case "c", "celsius", "°c":
		return C, true
	}
	return F, false
}

// LoadFrom reads a settings file. A missing file is fine and gives Fahrenheit. An
// unreadable file or an unknown unit also gives Fahrenheit, with an error to report.
func LoadFrom(path string) (Settings, error) {
	s := Settings{TempUnit: F}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	var raw struct {
		TempUnit string `json:"temp_unit"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return s, fmt.Errorf("%s: %w", path, err)
	}
	if raw.TempUnit == "" {
		return s, nil
	}
	u, ok := Parse(raw.TempUnit)
	if !ok {
		return s, fmt.Errorf("%s: temp_unit %q is not F or C; using F", path, raw.TempUnit)
	}
	s.TempUnit = u
	return s, nil
}

// Init loads the user's config file and sets the primary unit. The returned error
// is only a warning: the unit is always set (to F when the config is unusable).
func Init() error {
	s, err := LoadFrom(ConfigPath())
	primary = s.TempUnit
	return err
}

// CtoF and FtoC convert absolute temperatures.
func CtoF(c float64) float64 { return c*1.8 + 32 }
func FtoC(f float64) float64 { return (f - 32) / 1.8 }

// Value is a Celsius temperature expressed in the primary unit (for axes and sparklines).
func Value(c float64) float64 {
	if primary == F {
		return CtoF(c)
	}
	return c
}

// ValueF is a Fahrenheit temperature (a Toyota reference value, say) in the primary unit.
func ValueF(f float64) float64 { return Value(FtoC(f)) }

// DeltaValue is a Celsius difference (or rate) expressed in the primary unit.
func DeltaValue(dc float64) float64 {
	if primary == F {
		return dc * 1.8
	}
	return dc
}

// DeltaValueF turns a difference or rate given in Fahrenheit into the primary unit.
func DeltaValueF(df float64) float64 {
	if primary == F {
		return df
	}
	return df / 1.8
}

// Short is the compact form, primary unit only: "104 F".
func Short(c float64) string { return fmt.Sprintf("%.0f %s", Value(c), primary) }

// Full shows both units, primary first: "104 F (40 C)" or "40 C (104 F)".
func Full(c float64) string {
	if primary == F {
		return fmt.Sprintf("%.0f F (%.0f C)", CtoF(c), c)
	}
	return fmt.Sprintf("%.0f C (%.0f F)", c, CtoF(c))
}

// FullF is Full for a value defined in Fahrenheit, such as Toyota's 221 F.
func FullF(f float64) string { return Full(FtoC(f)) }

// Delta formats a Celsius difference in the primary unit: "+3.6 F".
func Delta(dc float64) string { return fmt.Sprintf("%+.1f %s", DeltaValue(dc), primary) }

// RateF formats a rate given in Fahrenheit per minute in the primary unit: "+3.6 F/min".
func RateF(fPerMin float64) string { return fmt.Sprintf("%+.1f %s/min", DeltaValueF(fPerMin), primary) }

// Rate formats a rate given in Celsius per minute: "+2.0 C/min" or "+3.6 F/min".
func Rate(cPerMin float64) string { return fmt.Sprintf("%+.1f %s/min", DeltaValue(cPerMin), primary) }

// Span formats a Celsius difference without a sign: "5.4 F" for 3 C.
func Span(dc float64) string { return fmt.Sprintf("%.1f %s", DeltaValue(dc), primary) }

// RateAbsF is RateF without the leading plus sign, for sentences such as "rising 3.6 F/min".
func RateAbsF(fPerMin float64) string {
	return fmt.Sprintf("%.1f %s/min", DeltaValueF(fPerMin), primary)
}
