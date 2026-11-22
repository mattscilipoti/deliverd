// The vehicles: the cars you can deliver in, one of them active. Each has a name (by default its year, make and model),
// a cargo box (height x width x depth), a payload and the driver's weight. The active one sets the limits the fit alerts
// check a route against: the longest item it takes (the longest side of the box, a very basic guide), the weight it carries
// (payload less the driver) and roughly how many boxed items. They are kept in .vehicles.json beside the settings, and the
// active one is copied into Settings.Vehicle (not saved there) so every check that already has the settings can read it.
//
// Sizes are stored in inches and weights in pounds. The Units setting (US or Metric) says what a bare number means and
// what is shown first; a typed suffix (1500mm, 150cm, 34in, 400kg, 900lb) is always understood.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DefaultDriverLb is the driver's weight taken off the payload when a vehicle has none of its own: the 175 lb picr has always
// used (the user kept it on 2026-11-20 when 200 lb was suggested).
const DefaultDriverLb = 175.0

// Millimetres and centimetres in an inch, and kilograms in a pound.
const (
	mmPerInch = 25.4
	cmPerInch = 2.54
	kgPerLb   = 0.45359237
)

// A Vehicle is a car you deliver in.
type Vehicle struct {
	Name      string  `json:"name,omitempty"` // empty: the year, make and model
	Year      int     `json:"year,omitempty"`
	Make      string  `json:"make,omitempty"`
	Model     string  `json:"model,omitempty"`
	CargoH    float64 `json:"cargoH,omitempty"`    // inches; the cargo box's height, width and depth, in any order
	CargoW    float64 `json:"cargoW,omitempty"`    // inches
	CargoD    float64 `json:"cargoD,omitempty"`    // inches
	PayloadLb float64 `json:"payloadLb,omitempty"` // the most it carries with people and cargo: the door plaque's figure
	DriverLb  float64 `json:"driverLb,omitempty"`  // 0: not given, DefaultDriverLb is used
	Note      string  `json:"note,omitempty"`      // where the numbers came from
	Active    bool    `json:"active,omitempty"`
	// What the vehicle costs to run per mile, apart from fuel's price: its own average mpg (from your fuel log) with the EPA
	// rating beside it for comparison, and the wear allowance (maintenance, repairs, tires, battery). 0 is "not set": the
	// defaults below are used, and the Vehicles screen says so. The dates are when each was last set by hand or read.
	MPG      float64   `json:"mpg,omitempty"`
	MPGSetAt time.Time `json:"mpgSetAt,omitzero"`
	EPAMPG   float64   `json:"epaMpg,omitempty"`
	EPAAt    time.Time `json:"epaAt,omitzero"`
	// Fuel is the grade of gasoline it takes, "regular" or "premium"; blank is by model (FuelGrade): premium for a Miata, which
	// Mazda specifies at 91 octane.
	Fuel        string    `json:"fuel,omitempty"`
	WearPerMile float64   `json:"wearPerMile,omitempty"` // USD
	WearSetAt   time.Time `json:"wearSetAt,omitzero"`
}

// mpgReported is the date the user reported their own average for this vehicle without setting it on a screen: only the Prius v
// has one (2026-10-31), and the zero time for any other.
func (v Vehicle) mpgReported() time.Time {
	if v.Make == "Toyota" && v.Model == "Prius v" {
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
func (v Vehicle) WearDefault() (perMile float64, source string) {
	model := strings.ToLower(v.Model)
	switch {
	case strings.EqualFold(v.Make, "Toyota") && strings.EqualFold(strings.TrimSpace(v.Model), "Prius v"):
		return DefaultWearPerMile, "Prius v estimate (COSTS.md)"
	case strings.EqualFold(v.Make, "Mazda") && (strings.Contains(model, "miata") || strings.Contains(model, "mx-5")):
		return DefaultWearMiata, "Miata estimate (COSTS.md)"
	}
	return DefaultWearGeneric, "AAA 2025 average, 11.04c/mi"
}

// The grades of gasoline a vehicle can take.
const (
	FuelRegular = "regular"
	FuelPremium = "premium"
)

// FuelGrade is the grade the vehicle takes: the one typed, else premium for a Mazda MX-5 Miata (the owner's manual lists 91
// octane or above), else regular.
func (v Vehicle) FuelGrade() string {
	switch strings.ToLower(strings.TrimSpace(v.Fuel)) {
	case FuelPremium:
		return FuelPremium
	case FuelRegular:
		return FuelRegular
	}
	model := strings.ToLower(v.Model)
	if strings.EqualFold(v.Make, "Mazda") && (strings.Contains(model, "miata") || strings.Contains(model, "mx-5")) {
		return FuelPremium
	}
	return FuelRegular
}

// MPGKnown is whether the vehicle has an mpg to work net pay out with: its own average, or its EPA rating.
func (v Vehicle) MPGKnown() bool { return v.MPG > 0 || v.EPAMPG > 0 }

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
		s.WearPerMile, _ = v.WearDefault()
	}
}

// priusVBoxIn is the Prius v's cargo box, seats down, in inches: deliverd's estimate (not measured), the one MaxItemsInCar was packed for.
var priusVBoxIn = [3]float64{89, 42, 31}

// DefaultVehicle is the 2013 Toyota Prius v picr started with: the 915 lb on its door plaque, and the box deliverd estimated.
func DefaultVehicle() Vehicle {
	return Vehicle{
		Year: 2013, Make: "Toyota", Model: "Prius v",
		CargoH: priusVBoxIn[0], CargoW: priusVBoxIn[1], CargoD: priusVBoxIn[2], PayloadLb: 915,
		Note:   "payload from the door plaque; the 89x42x31 in box (seats down) is deliverd's estimate, not a measurement",
		Active: true,
		MPG:    DefaultMPG, EPAMPG: DefaultEPAMPG, EPAAt: EPARetrieved, WearPerMile: DefaultWearPerMile,
	}
}

// FitKey names the cargo space a Fit was judged against: the box's three sides (in any order) and the cargo weight it takes,
// to a tenth. Two vehicles with the same box and weight have the same key, so a Fit set for one still holds for the other.
func (v Vehicle) FitKey() string {
	d := []float64{v.CargoH, v.CargoW, v.CargoD}
	sort.Float64s(d)
	return fmt.Sprintf("%.1fx%.1fx%.1f/%.1f", d[0], d[1], d[2], v.CargoLb())
}

// DisplayName is the name, or the year, make and model.
func (v Vehicle) DisplayName() string {
	if n := strings.TrimSpace(v.Name); n != "" {
		return n
	}
	return v.DefaultName()
}

// DefaultName is the year, make and model, as many as there are; "Vehicle" when there are none.
func (v Vehicle) DefaultName() string {
	var parts []string
	if v.Year > 0 {
		parts = append(parts, strconv.Itoa(v.Year))
	}
	if m := strings.TrimSpace(v.Make); m != "" {
		parts = append(parts, m)
	}
	if m := strings.TrimSpace(v.Model); m != "" {
		parts = append(parts, m)
	}
	if len(parts) == 0 {
		return "Vehicle"
	}
	return strings.Join(parts, " ")
}

// LongestIn is the longest side of the cargo box, the longest item that can lie in it: 0 when no box is given (then no length
// check is made).
func (v Vehicle) LongestIn() float64 { return math.Max(v.CargoH, math.Max(v.CargoW, v.CargoD)) }

// Driver is the driver's weight taken off the payload.
func (v Vehicle) Driver() float64 {
	if v.DriverLb > 0 {
		return v.DriverLb
	}
	return DefaultDriverLb
}

// CargoLb is the payload less the driver, at least 0: what the cargo may weigh. 0 when there is no payload (then no weight check is made).
func (v Vehicle) CargoLb() float64 { return math.Max(v.PayloadLb-v.Driver(), 0) }

// BoxVolume is the cargo box's volume in cubic inches.
func (v Vehicle) BoxVolume() float64 { return v.CargoH * v.CargoW * v.CargoD }

// MaxItems is roughly how many boxed items the vehicle takes: MaxItemsInCar (packed into the Prius v's box) scaled by the volume
// of this vehicle's box. With no box it is MaxItemsInCar.
func (v Vehicle) MaxItems() int {
	ref := priusVBoxIn[0] * priusVBoxIn[1] * priusVBoxIn[2]
	if v.BoxVolume() <= 0 {
		return MaxItemsInCar
	}
	return max(int(math.Round(float64(MaxItemsInCar)*v.BoxVolume()/ref)), 1)
}

// Validate rejects a vehicle that cannot be kept.
func (v Vehicle) Validate() error {
	for _, x := range []float64{v.CargoH, v.CargoW, v.CargoD, v.PayloadLb, v.DriverLb} {
		if math.IsNaN(x) || math.IsInf(x, 0) || x < 0 {
			return errors.New("sizes and weights must be numbers, 0 or more")
		}
	}
	if f := strings.ToLower(strings.TrimSpace(v.Fuel)); f != "" && f != FuelRegular && f != FuelPremium {
		return errors.New("fuel must be regular or premium")
	}
	if v.Year < 0 || v.Year > 2100 {
		return errors.New("the year is not a year")
	}
	if v.DisplayName() == "Vehicle" && strings.TrimSpace(v.Name) == "" {
		return errors.New("a vehicle needs a name, or a year, make or model")
	}
	if v.PayloadLb > 0 && v.PayloadLb <= v.Driver() {
		return fmt.Errorf("the payload (%g lb) must be more than the driver (%g lb)", v.PayloadLb, v.Driver())
	}
	return nil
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
func (v Vehicle) CannotFit(r Route) bool {
	tooLong, tooHeavy := v.Fits(r, UnitsUS)
	return tooLong != "" || tooHeavy != ""
}

// Fits says how a route's longest item and total weight stand against the vehicle: each is "" when it fits or is not given, or
// a sentence saying how it is too much.
func (v Vehicle) Fits(r Route, u UnitSystem) (tooLong, tooHeavy string) {
	if long := v.LongestIn(); long > 0 && r.MaxDimIn > long {
		tooLong = fmt.Sprintf("an item %s long, more than the %s of the %s's cargo box", LengthText(r.MaxDimIn, u, true), LengthText(long, u, true), v.DisplayName())
	}
	if cargo := v.CargoLb(); v.PayloadLb > 0 && r.TotalLb > cargo {
		tooHeavy = fmt.Sprintf("%s in all, more than the %s the %s takes (payload %s less the %s driver)", WeightText(r.TotalLb, u, true), WeightText(cargo, u, true), v.DisplayName(), WeightText(v.PayloadLb, u, true), WeightText(v.Driver(), u, true))
	}
	return tooLong, tooHeavy
}

// The vehicles file: every vehicle, one active.

const vehiclesFile = ".vehicles.json"

func (s Store) vehiclesPath() string { return filepath.Join(s.Dir, vehiclesFile) }

type savedVehicles struct {
	Vehicles []Vehicle `json:"vehicles"`
}

// Normalise leaves exactly one vehicle active: the first that was, else the first. An empty list is the default vehicle.
func NormaliseVehicles(list []Vehicle) []Vehicle {
	if len(list) == 0 {
		return []Vehicle{DefaultVehicle()}
	}
	active := -1
	for i := range list {
		if list[i].Active && active < 0 {
			active = i
		}
		list[i].Active = false
	}
	list[max(active, 0)].Active = true
	return list
}

// ActiveVehicle is the active vehicle of a normalised list.
func ActiveVehicle(list []Vehicle) Vehicle {
	for _, v := range list {
		if v.Active {
			return v
		}
	}
	if len(list) > 0 {
		return list[0]
	}
	return DefaultVehicle()
}

// LoadVehicles reads the vehicles; with none saved, the list is the default vehicle alone.
func (s Store) LoadVehicles() ([]Vehicle, error) {
	if s.Dir == "" {
		return NormaliseVehicles(nil), nil
	}
	data, err := os.ReadFile(s.vehiclesPath())
	if errors.Is(err, os.ErrNotExist) {
		return NormaliseVehicles(nil), nil
	}
	if err != nil {
		return NormaliseVehicles(nil), err
	}
	var f savedVehicles
	if err := json.Unmarshal(data, &f); err != nil {
		return NormaliseVehicles(nil), fmt.Errorf("%s is not valid: %w", vehiclesFile, err)
	}
	for _, v := range f.Vehicles {
		if err := v.Validate(); err != nil {
			return NormaliseVehicles(nil), fmt.Errorf("%s: %s: %w", vehiclesFile, v.DisplayName(), err)
		}
	}
	return NormaliseVehicles(f.Vehicles), nil
}

// SaveVehicles writes the list whole, through a temporary file, like the settings.
func (s Store) SaveVehicles(list []Vehicle) error {
	if s.Dir == "" {
		return errors.New("saving is unavailable: no config directory (use -dir)")
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(savedVehicles{Vehicles: NormaliseVehicles(list)}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.vehiclesPath())
}

// shortUnit is a measure without the space before its unit: "25lb", "89in".
func shortUnit(s string) string { return strings.ReplaceAll(s, " ", "") }
