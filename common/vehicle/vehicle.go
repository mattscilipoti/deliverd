// Package vehicle is the one description of the cars deliverd's apps work with, kept in one file all of them read:
// <config dir>/deliverd/vehicles.json (development data: common/devdata/vehicles.json). picr, loadcheck and later triplog and
// obdx all take a vehicle's name, cargo boxes, payload, mpg and wear from here, so a number is changed in one place.
//
// A vehicle has an ID (stable; the name can change), a tombstone (Deleted) and an HLC stamp so that copying the file between
// devices can be merged later; nothing stamps the HLC yet. Sizes are inches and weights pounds; each cargo box is
// length x width x height (picr treats its box as "any order" and only uses the longest side and the volume).
//
// This package has no screen code and no dependencies outside the standard library.

package vehicle

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// DefaultDriverLb is the driver's weight taken off the payload when a vehicle has none of its own: the 175 lb picr and loadcheck
// have always used (kept on 2026-11-20 when 200 lb was suggested).
const DefaultDriverLb = 175.0

// The Prius v's cost figures (the 2013 Toyota Prius v is the default vehicle). picr's cost defaults are these.
const (
	PriusEPAMPG      = 41.0 // EPA combined, fueleconomy.gov, read 2026-11-01
	PriusMPG         = 41.0 // the owner's own average, reported 2026-10-31
	PriusWearPerMile = 0.18 // USD a mile past 150,000 miles: see picr/COSTS.md
)

// When the Prius v's own average was reported and its EPA rating was read.
var (
	PriusMPGReported  = time.Date(2026, time.October, 31, 0, 0, 0, 0, time.UTC)
	PriusEPARetrieved = time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
)

// Cargo is a usable cargo box for one seat configuration, in inches.
type Cargo struct {
	L         float64 `json:"l,omitempty"`
	W         float64 `json:"w,omitempty"`
	H         float64 `json:"h,omitempty"`
	Estimated bool    `json:"estimated,omitempty"` // derived rather than measured
	Note      string  `json:"note,omitempty"`      // where the dimensions come from
}

// Longest is the longest side.
func (c Cargo) Longest() float64 { return math.Max(c.L, math.Max(c.W, c.H)) }

// Volume is the box's volume in cubic inches.
func (c Cargo) Volume() float64 { return c.L * c.W * c.H }

// IsZero is a box that was not given.
func (c Cargo) IsZero() bool { return c.L == 0 && c.W == 0 && c.H == 0 }

// A Vehicle is a car you deliver in.
type Vehicle struct {
	ID      string `json:"id,omitempty"`
	HLC     string `json:"hlc,omitempty"`     // change stamp for a later sync; not stamped yet
	Deleted bool   `json:"deleted,omitempty"` // tombstone: kept in the file so a sync can tell it was removed
	Short   string `json:"short,omitempty"`   // the short name a trip log uses, such as "Prius v"
	Name    string `json:"name,omitempty"`    // empty: the year, make and model
	Year    int    `json:"year,omitempty"`
	Make    string `json:"make,omitempty"`
	Model   string `json:"model,omitempty"`
	VIN     string `json:"vin,omitempty"`
	// Powertrain is "gas", "hybrid" or "plug-in" (a plug-in hybrid); blank is not given. A model sold in more than one kind (a
	// Camry, an Escape, a RAV4) has quite different mpg in each, so lookups use it to pick the right EPA ratings.
	Powertrain string `json:"powertrain,omitempty"`

	SeatsUp   Cargo `json:"seatsUp,omitzero"`   // the rear seats up
	SeatsDown Cargo `json:"seatsDown,omitzero"` // the rear seats down: the box picr checks routes against
	// Manufacturer-listed cargo volumes in ft³, shown so the boxes can be sanity-checked.
	ListedUpFt3   float64 `json:"listedUpFt3,omitempty"`
	ListedDownFt3 float64 `json:"listedDownFt3,omitempty"`
	ListedNote    string  `json:"listedNote,omitempty"` // where the listed volumes come from, and when
	PayloadLb     float64 `json:"payloadLb,omitempty"`   // the most it carries with people and cargo: the door plaque's figure
	PayloadNote   string  `json:"payloadNote,omitempty"` // where the payload figure comes from
	DriverLb      float64 `json:"driverLb,omitempty"`    // 0: not given, DefaultDriverLb is used
	Note          string  `json:"note,omitempty"`        // where the numbers came from
	Active        bool    `json:"active,omitempty"`
	OdometerMi    float64 `json:"odometerMi,omitempty"`

	// What the vehicle costs to run per mile, apart from fuel's price: its own average mpg (from the fuel log) with the EPA rating
	// beside it for comparison, and the wear allowance (maintenance, repairs, tires, battery). 0 is "not set". The dates are when
	// each was last set by hand or read.
	MPG      float64   `json:"mpg,omitempty"`
	MPGSetAt time.Time `json:"mpgSetAt,omitzero"`
	EPAMPG   float64   `json:"epaMpg,omitempty"`
	EPAAt    time.Time `json:"epaAt,omitzero"`
	// Fuel is the grade of gasoline it takes, "regular" or "premium"; blank is by model (FuelGrade).
	Fuel        string    `json:"fuel,omitempty"`
	WearPerMile float64   `json:"wearPerMile,omitempty"` // USD
	WearSetAt   time.Time `json:"wearSetAt,omitzero"`
}

// legacy is what picr's own .vehicles.json held before the shared file: one cargo box (the seats-down box) in any order.
type legacy struct {
	CargoH float64 `json:"cargoH"`
	CargoW float64 `json:"cargoW"`
	CargoD float64 `json:"cargoD"`
}

// UnmarshalJSON reads a vehicle, taking picr's old cargoH/cargoW/cargoD as the seats-down box when there is none.
func (v *Vehicle) UnmarshalJSON(data []byte) error {
	type plain Vehicle
	if err := json.Unmarshal(data, (*plain)(v)); err != nil {
		return err
	}
	var old legacy
	if err := json.Unmarshal(data, &old); err != nil {
		return err
	}
	if v.SeatsDown.IsZero() && (old.CargoH != 0 || old.CargoW != 0 || old.CargoD != 0) {
		v.SeatsDown = Cargo{L: old.CargoH, W: old.CargoW, H: old.CargoD}
	}
	return nil
}

// NewID is a random identifier for a vehicle.
func NewID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Default is the 2013 Toyota Prius v the apps started with. Where picr and loadcheck held the same number (payload 915 lb, the
// 89x42x31 in box seats down, 175 lb driver) they agreed; the seats-up box and listed volumes are loadcheck's.
func Default() Vehicle {
	return Vehicle{
		ID: "prius-v-2013", Short: "Prius v", Year: 2013, Make: "Toyota", Model: "Prius v", Powertrain: PowertrainHybrid,
		SeatsUp: Cargo{L: 38, W: 42, H: 31, Note: "owner-measured on a 2016 Prius v (same generation), PriusChat; rear seats slid fully back"},
		// Toyota lists 67.3 ft³ but no dimensions. Width and height are measured; the length is solved so the box matches the
		// listed volume: 67.3 * 1728 / (42 * 31) = 89.3, rounded down.
		SeatsDown: Cargo{L: 89, W: 42, H: 31, Estimated: true,
			Note: "width and height owner-measured on a 2016 Prius v (same generation), PriusChat; length estimated from the listed volume"},
		ListedUpFt3: 34.3, ListedDownFt3: 67.3, ListedNote: "Toyota's listed cargo volumes, 2013 Prius v", PayloadLb: 915, PayloadNote: "from the driver's door plaque",
		Note:   "payload from the driver's door plaque; the 89x42x31 in box (seats down) is deliverd's estimate, not a measurement",
		Active: true,
		MPG:    PriusMPG, EPAMPG: PriusEPAMPG, EPAAt: PriusEPARetrieved, WearPerMile: PriusWearPerMile,
	}
}

// The grades of gasoline a vehicle can take.
const (
	FuelRegular = "regular"
	FuelPremium = "premium"
)

// The powertrains a vehicle can have.
const (
	PowertrainGas    = "gas"
	PowertrainHybrid = "hybrid"
	PowertrainPlugIn = "plug-in" // a plug-in hybrid
)

// ParsePowertrain is the canonical powertrain for what was typed ("", "gas", "gasoline", "hybrid", "hev", "plug-in", "plugin",
// "plug-in hybrid", "phev"); ok is false for anything else.
func ParsePowertrain(s string) (p string, ok bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return "", true
	case "gas", "gasoline", "petrol", "ice":
		return PowertrainGas, true
	case "hybrid", "hev":
		return PowertrainHybrid, true
	case "plug-in", "plugin", "plug in", "plug-in hybrid", "plugin hybrid", "phev":
		return PowertrainPlugIn, true
	}
	return "", false
}

// CubicInchesPerFt3 is the cubic inches in a cubic foot.
const CubicInchesPerFt3 = 1728.0

// BoxFt3 is a cargo box's volume in cubic feet.
func (c Cargo) BoxFt3() float64 { return c.Volume() / CubicInchesPerFt3 }

// IsMiata is a Mazda MX-5 Miata, which takes premium and has its own wear estimate.
func (v Vehicle) IsMiata() bool {
	model := strings.ToLower(v.Model)
	return strings.EqualFold(v.Make, "Mazda") && (strings.Contains(model, "miata") || strings.Contains(model, "mx-5"))
}

// IsPriusV is a Toyota Prius v.
func (v Vehicle) IsPriusV() bool {
	return strings.EqualFold(v.Make, "Toyota") && strings.EqualFold(strings.TrimSpace(v.Model), "Prius v")
}

// FuelGrade is the grade the vehicle takes: the one typed, else premium for a Mazda MX-5 Miata (the owner's manual lists 91
// octane or above), else regular.
func (v Vehicle) FuelGrade() string {
	switch strings.ToLower(strings.TrimSpace(v.Fuel)) {
	case FuelPremium:
		return FuelPremium
	case FuelRegular:
		return FuelRegular
	}
	if v.IsMiata() {
		return FuelPremium
	}
	return FuelRegular
}

// MPGKnown is whether the vehicle has an mpg to work net pay out with: its own average, or its EPA rating.
func (v Vehicle) MPGKnown() bool { return v.MPG > 0 || v.EPAMPG > 0 }

// FitKey names the cargo space a Fit was judged against: the box's three sides (in any order) and the cargo weight it takes, to a
// tenth. Two vehicles with the same box and weight have the same key, so a Fit set for one still holds for the other.
func (v Vehicle) FitKey() string {
	d := []float64{v.SeatsDown.L, v.SeatsDown.W, v.SeatsDown.H}
	for i := range d { // sort three numbers
		for j := i + 1; j < len(d); j++ {
			if d[j] < d[i] {
				d[i], d[j] = d[j], d[i]
			}
		}
	}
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

// LongestIn is the longest side of the seats-down box, the longest item that can lie in it: 0 when no box is given (then no
// length check is made).
func (v Vehicle) LongestIn() float64 { return v.SeatsDown.Longest() }

// Driver is the driver's weight taken off the payload.
func (v Vehicle) Driver() float64 {
	if v.DriverLb > 0 {
		return v.DriverLb
	}
	return DefaultDriverLb
}

// CargoLb is the payload less the driver, at least 0: what the cargo may weigh. 0 when there is no payload (then no weight check is made).
func (v Vehicle) CargoLb() float64 { return math.Max(v.PayloadLb-v.Driver(), 0) }

// BoxVolume is the seats-down box's volume in cubic inches.
func (v Vehicle) BoxVolume() float64 { return v.SeatsDown.Volume() }

// Validate rejects a vehicle that cannot be kept.
func (v Vehicle) Validate() error {
	if v.ListedUpFt3 < 0 || v.ListedDownFt3 < 0 || math.IsNaN(v.ListedUpFt3) || math.IsNaN(v.ListedDownFt3) {
		return errors.New("cargo volumes must be numbers, 0 or more")
	}
	for _, x := range []float64{v.SeatsDown.L, v.SeatsDown.W, v.SeatsDown.H, v.SeatsUp.L, v.SeatsUp.W, v.SeatsUp.H, v.PayloadLb, v.DriverLb} {
		if math.IsNaN(x) || math.IsInf(x, 0) || x < 0 {
			return errors.New("sizes and weights must be numbers, 0 or more")
		}
	}
	if f := strings.ToLower(strings.TrimSpace(v.Fuel)); f != "" && f != FuelRegular && f != FuelPremium {
		return errors.New("fuel must be regular or premium")
	}
	if _, ok := ParsePowertrain(v.Powertrain); !ok {
		return errors.New("powertrain must be gas, hybrid or plug-in")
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
