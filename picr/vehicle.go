// The vehicles: the cars you can deliver in, one of them active. Each has a name (by default its year, make and model),
// a cargo box (height x width x depth), a payload and the driver's weight. The active one sets the limits the fit alerts
// check a route against: the longest item it takes (the longest side of the box, a very basic guide), the weight it carries
// (payload less the driver) and roughly how many boxed items. They are kept in the shared vehicles file (common/vehicle: <config dir>/deliverd/vehicles.json, which loadcheck reads too), and the
// active one is copied into Settings.Vehicle (not saved there) so every check that already has the settings can read it.
//
// Sizes are stored in inches and weights in pounds. The Units setting (US or Metric) says what a bare number means and
// what is shown first; a typed suffix (1500mm, 150cm, 34in, 400kg, 900lb) is always understood.

package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"deliverd/common/vehicle"
)

// A Vehicle is a car you deliver in: the shared description in common/vehicle. picr's cargo box is its SeatsDown box.
type Vehicle = vehicle.Vehicle

// DefaultDriverLb is the driver's weight taken off the payload when a vehicle has none of its own.
const DefaultDriverLb = vehicle.DefaultDriverLb

// Millimetres and centimetres in an inch, and kilograms in a pound.
const (
	mmPerInch = 25.4
	cmPerInch = 2.54
	kgPerLb   = 0.45359237
)

// The grades of gasoline a vehicle can take.
const (
	FuelRegular = vehicle.FuelRegular
	FuelPremium = vehicle.FuelPremium
)

// mpgReported is the date the user reported their own average for this vehicle without setting it on a screen: only the Prius v
// has one (2026-10-31), and the zero time for any other.
func mpgReported(v Vehicle) time.Time {
	if v.IsPriusV() {
		return MPGReported
	}
	return time.Time{}
}

// DefaultWearGeneric is the wear allowance for a vehicle with no estimate of its own: AAA's 2025 weighted average for
// maintenance, repairs and tires, 11.04 cents a mile (new cars), to the cent.
const DefaultWearGeneric = 0.11

// DefaultWearMiata is the estimate for a Mazda MX-5 Miata: three sources agree with AAA's average to within about a cent (see
// COSTS.md), so it is the same 0.11.
const DefaultWearMiata = 0.11

// WearDefault is the wear allowance used when the vehicle has none of its own, and where it came from: the Prius v's midpoint
// estimate, the Miata's, or AAA's average for anything else.
func WearDefault(v Vehicle) (perMile float64, source string) {
	switch {
	case v.IsPriusV():
		return DefaultWearPerMile, "Prius v estimate (COSTS.md)"
	case v.IsMiata():
		return DefaultWearMiata, "Miata estimate (COSTS.md)"
	}
	return DefaultWearGeneric, "AAA 2025 average, 11.04c/mi"
}

// UseVehicle makes v the active vehicle in the settings: the cargo limits the fit alerts check, and the mpg and wear every net
// pay is worked out with: its own mpg, else its EPA rating, else (a vehicle that has neither, which the screens warn about) the
// default; and its own wear, else the estimate for its model.
func (s *Settings) UseVehicle(v Vehicle) {
	s.Vehicle = v
	s.MPG, s.MPGSetAt = v.MPG, v.MPGSetAt
	if s.MPG <= 0 {
		s.MPG = v.EPAMPG
	}
	if s.MPG <= 0 {
		s.MPG = DefaultMPG
	}
	s.WearPerMile, s.WearSetAt = v.WearPerMile, v.WearSetAt
	if s.WearPerMile <= 0 && v.WearSetAt.IsZero() { // a wear of 0 that was set by hand is kept
		s.WearPerMile, _ = WearDefault(v)
	}
}

// MaxItems is roughly how many boxed items the vehicle takes: MaxItemsInCar (packed into the Prius v's box) scaled by the volume
// of this vehicle's box. With no box it is MaxItemsInCar.
func MaxItems(v Vehicle) int {
	ref := vehicle.Default().BoxVolume() // the Prius v's box, seats down
	if v.BoxVolume() <= 0 {
		return MaxItemsInCar
	}
	return max(int(math.Round(float64(MaxItemsInCar)*v.BoxVolume()/ref)), 1)
}

// A UnitSystem is how sizes and weights are shown and what a bare number means.
type UnitSystem int

const (
	UnitsUS     UnitSystem = iota // inches and pounds
	UnitsMetric                   // centimetres and kilograms
)

func (u UnitSystem) String() string { return [...]string{"US (in, lb)", "Metric (cm, kg)"}[u] }

// Next is the other system.
func (u UnitSystem) Next() UnitSystem { return (u + 1) % 2 }

// Short names the units in a label: "in" and "lb", or "cm" and "kg".
func (u UnitSystem) Length() string { return [...]string{"in", "cm"}[u] }
func (u UnitSystem) Weight() string { return [...]string{"lb", "kg"}[u] }

var measureRE = regexp.MustCompile(`^\s*([0-9][0-9.,]*)\s*([a-zA-Z"]*)\s*$`)

// splitMeasure is a typed measure's number and its lower case suffix ("" for none).
func splitMeasure(s, what string) (float64, string, error) {
	m := measureRE.FindStringSubmatch(s)
	if m == nil {
		return 0, "", fmt.Errorf("%s must be a number, like 34 or 1500mm", what)
	}
	n, err := ParseNumber(strings.ReplaceAll(m[1], ",", ""), what)
	return n, strings.ToLower(m[2]), err
}

// ParseLength reads a length in inches: a bare number is in the unit system's unit, and a suffix (in, ", mm, cm, m) says its own.
func ParseLength(s, what string, u UnitSystem) (float64, error) {
	n, suffix, err := splitMeasure(s, what)
	if err != nil {
		return 0, err
	}
	switch suffix {
	case "":
		if u == UnitsMetric {
			return n / cmPerInch, nil
		}
		return n, nil
	case "in", `"`, "inch", "inches":
		return n, nil
	case "mm":
		return n / mmPerInch, nil
	case "cm":
		return n * 10 / mmPerInch, nil
	case "m":
		return n * 1000 / mmPerInch, nil
	}
	return 0, fmt.Errorf("%s: %q is not a length unit (in, mm, cm, m)", what, suffix)
}

// ParseWeight reads a weight in pounds: a bare number is in the unit system's unit, and a suffix (lb, lbs, kg, g) says its own.
func ParseWeight(s, what string, u UnitSystem) (float64, error) {
	n, suffix, err := splitMeasure(s, what)
	if err != nil {
		return 0, err
	}
	switch suffix {
	case "":
		if u == UnitsMetric {
			return n / kgPerLb, nil
		}
		return n, nil
	case "lb", "lbs", "pound", "pounds":
		return n, nil
	case "kg":
		return n / kgPerLb, nil
	}
	return 0, fmt.Errorf("%s: %q is not a weight unit (lb, kg)", what, suffix)
}

// LengthText is a length in inches in the unit system, with the other unit after it: "89 in (226 cm)", or "226 cm (89 in)".
// short leaves the other unit out. 0 is "".
func LengthText(in float64, u UnitSystem, short bool) string {
	if in <= 0 {
		return ""
	}
	us, metric := fmt.Sprintf("%s in", trimNum(in, 1)), fmt.Sprintf("%.0f cm", in*cmPerInch)
	return pairText(us, metric, u, short)
}

// WeightText is a weight in pounds in the unit system, with the other unit after it: "740 lb (336 kg)".
func WeightText(lb float64, u UnitSystem, short bool) string {
	if lb <= 0 {
		return ""
	}
	us, metric := fmt.Sprintf("%s lb", trimNum(lb, 1)), fmt.Sprintf("%.0f kg", lb*kgPerLb)
	return pairText(us, metric, u, short)
}

func pairText(us, metric string, u UnitSystem, short bool) string {
	first, second := us, metric
	if u == UnitsMetric {
		first, second = metric, us
	}
	if short {
		return first
	}
	return first + " (" + second + ")"
}

// trimNum is f with at most places decimals and no trailing zeros.
func trimNum(f float64, places int) string {
	return strconv.FormatFloat(math.Round(f*math.Pow(10, float64(places)))/math.Pow(10, float64(places)), 'f', -1, 64)
}

// CannotFit is a load that is over the vehicle's longest side or its cargo weight: it cannot go in, whatever Fit was typed.
func CannotFit(v Vehicle, r Route) bool {
	tooLong, tooHeavy := Fits(v, r, UnitsUS)
	return tooLong != "" || tooHeavy != ""
}

// Fits says how a route's longest item and total weight stand against the vehicle: each is "" when it fits or is not given, or
// a sentence saying how it is too much.
func Fits(v Vehicle, r Route, u UnitSystem) (tooLong, tooHeavy string) {
	if long := v.LongestIn(); long > 0 && r.MaxDimIn > long {
		tooLong = fmt.Sprintf("an item %s long, more than the %s of the %s's cargo box", LengthText(r.MaxDimIn, u, true), LengthText(long, u, true), v.DisplayName())
	}
	if cargo := v.CargoLb(); v.PayloadLb > 0 && r.TotalLb > cargo {
		tooHeavy = fmt.Sprintf("%s in all, more than the %s the %s takes (payload %s less the %s driver)", WeightText(r.TotalLb, u, true), WeightText(cargo, u, true), v.DisplayName(), WeightText(v.PayloadLb, u, true), WeightText(v.Driver(), u, true))
	}
	return tooLong, tooHeavy
}

// shortUnit is a measure without the space before its unit: "25lb", "89in".
func shortUnit(s string) string { return strings.ReplaceAll(s, " ", "") }

// DefaultVehicle is the 2013 Toyota Prius v picr started with (common/vehicle's default).
func DefaultVehicle() Vehicle { return vehicle.Default() }

// The vehicles file. It is shared with the other apps (common/vehicle): Store.VehiclesDir is its folder, set by main to the
// shared one. Left empty (a test, or --dir) it is the hidden .vehicles.json in the store's own directory, so nothing outside it is touched.

func (s Store) vehiclesPath() string {
	if s.VehiclesDir != "" {
		return filepath.Join(s.VehiclesDir, vehicle.FileName)
	}
	if s.Dir == "" {
		return ""
	}
	return filepath.Join(s.Dir, legacyVehiclesFile) // hidden, so it is not taken for a saved set
}

// legacyVehiclesFile is where picr kept its vehicles before the shared file: beside the settings.
const legacyVehiclesFile = ".vehicles.json"

// NormaliseVehicles leaves exactly one vehicle active, each with an ID; an empty list is the default vehicle.
func NormaliseVehicles(list []Vehicle) []Vehicle { return vehicle.Normalise(list) }

// ActiveVehicle is the active vehicle of a normalised list.
func ActiveVehicle(list []Vehicle) Vehicle { return vehicle.Current(list) }

// LoadVehicles reads the vehicles; with none saved, the list is the default vehicle alone. When the shared file is not there
// yet but picr's old one is (<Dir>/.vehicles.json), that is imported into the shared file; the old file is left where it is.
func (s Store) LoadVehicles() ([]Vehicle, error) {
	path := s.vehiclesPath()
	if path == "" {
		return NormaliseVehicles(nil), nil
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) && s.Dir != "" && s.VehiclesDir != "" {
		old := filepath.Join(s.Dir, legacyVehiclesFile)
		if _, err := os.Stat(old); err == nil {
			list, err := vehicle.Load(old)
			if err != nil {
				return list, err
			}
			return list, vehicle.Save(path, list)
		}
	}
	return vehicle.Load(path)
}

// SaveVehicles writes the list whole, through a temporary file, like the settings.
func (s Store) SaveVehicles(list []Vehicle) error {
	if s.vehiclesPath() == "" {
		return errors.New("saving is unavailable: no config directory (use --dir)")
	}
	return vehicle.Save(s.vehiclesPath(), list)
}
