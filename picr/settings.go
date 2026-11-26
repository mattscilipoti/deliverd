// Vehicle and cost Settings (mpg, gas, IRS rate, wear, home state/city/ZIP): defaults, validation,
// net-pay maths, the stale-costs warning, and loading and saving them as .settings.json.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CostBasis is how a route's driving cost is worked out for its net pay. The
// numbers are saved in settings files, so add new bases at the end.
type CostBasis int

const (
	// BasisIRS charges the IRS standard mileage rate per mile. It already
	// covers fuel, so it is not added to the gas cost.
	BasisIRS CostBasis = iota
	// BasisGas charges only the fuel: miles / MPG * price per gallon.
	BasisGas
	// BasisEstimate charges fuel plus a per-mile allowance for wear:
	// maintenance, repairs, tires and a battery reserve.
	BasisEstimate
	// BasisRoute is the estimate (fuel plus wear) on the route's own miles and time only: the drive
	// from home, or from wherever you are, to the pickup is not counted. It is the first basis and
	// the default, since it does not depend on where you happen to be.
	BasisRoute
	// BasisAfterTax is the route-only estimate (gas + wear, travel not counted) less the income and
	// self-employment tax the pay would owe (see tax.go). It is the one basis that is not the cost of driving.
	BasisAfterTax
)

// DefaultBasis is the basis a new settings file starts on: the one that includes income tax. A saved settings
// file keeps the basis it was saved with.
const DefaultBasis = BasisAfterTax

// The two choices that make up how net pay is worked out are independent, and the x and m keys switch each:
//   - the cost basis (x): "Vehicle" is this car's own projected cost, gas plus wear; "IRS rate" is the IRS
//     standard mileage rate; "Gas only" is fuel alone; "+ tax" takes off the tax the pay would owe;
//   - the miles scope (m): "route miles" is the route's own miles and time; "all miles" adds the drive to the pickup.
//
// basisOrder is the order x steps through the cost bases, and the numbers shown ("1/4"): the one with tax first
// (the default), then the vehicle's own cost, then the IRS rate alone, then gas alone. BasisRoute is not in it:
// it is the old "vehicle, route miles only" basis, which is now BasisEstimate with MilesRoute (LoadSettings
// converts a saved one), and in code it still means "Vehicle".
var basisOrder = []CostBasis{BasisAfterTax, BasisEstimate, BasisIRS, BasisGas}

// canonical is the basis as it stands in basisOrder (the old BasisRoute is the vehicle's cost).
func (b CostBasis) canonical() CostBasis {
	if b == BasisRoute {
		return BasisEstimate
	}
	return b
}

// String names the cost basis alone; Settings.BasisName adds the miles scope.
func (b CostBasis) String() string {
	switch b {
	case BasisAfterTax:
		return "Vehicle + tax"
	case BasisRoute, BasisEstimate:
		return "Vehicle"
	case BasisGas:
		return "Gas only"
	}
	return "IRS rate"
}

// Position is where the basis is in the x key's order, from 1, and how many there are.
func (b CostBasis) Position() (n, of int) {
	for i, o := range basisOrder {
		if o == b.canonical() {
			return i + 1, len(basisOrder)
		}
	}
	return 0, len(basisOrder)
}

// Next is the x key's order (basisOrder), round again; an unknown basis starts it over.
func (b CostBasis) Next() CostBasis {
	for i, o := range basisOrder {
		if o == b.canonical() {
			return basisOrder[(i+1)%len(basisOrder)]
		}
	}
	return basisOrder[0]
}

// MilesScope is which miles, and which time, net pay is worked out on, whatever the cost basis is: always the
// route's own, plus none, one, or the longer of the two drives that go with it. The numbers are saved in settings
// files, so add new ones at the end (MilesFrom was "all miles" when there were two).
type MilesScope int

const (
	// MilesDefault (0) is a settings value that has not chosen: the miles the cost basis used to carry with it
	// (route only for BasisRoute and BasisAfterTax, with the drive from home for the others). LoadSettings
	// replaces it with a choice, so it is only seen in code that builds a Settings by hand.
	MilesDefault MilesScope = iota
	// MilesRoute counts the route's own miles and time only, so a route's net does not depend on where you
	// happen to be, or on where you go home to.
	MilesRoute
	// MilesFrom adds the drive from home (or from wherever you are) to the pickup, and its time: Route.TravelMiles.
	MilesFrom
	// MilesTo adds the drive home from the destination, and its time: Route.HomeMiles.
	MilesTo
	// MilesLonger adds whichever of those two drives is longer in miles.
	MilesLonger
	// MilesHere adds the drive from Here (where you are now, here.go) to the pickup. It is temporary: it is
	// engaged for one row by the h key (or m) and put back to DefaultMiles on leaving the row, so it is never saved.
	MilesHere
)

// DefaultMiles is the scope a new settings file starts on.
const DefaultMiles = MilesRoute

// milesOrder is the order m steps through the scopes, and the numbers shown ("1/5").
var milesOrder = []MilesScope{MilesRoute, MilesLonger, MilesFrom, MilesTo, MilesHere}

func (m MilesScope) String() string {
	switch m {
	case MilesFrom:
		return "route + from home"
	case MilesTo:
		return "route + to home"
	case MilesLonger:
		return "route + longer leg"
	case MilesHere:
		return "route + from here"
	}
	return "route only"
}

// Position is where the scope is in the m key's order, from 1, and how many there are.
func (m MilesScope) Position() (n, of int) {
	for i, o := range milesOrder {
		if o == m {
			return i + 1, len(milesOrder)
		}
	}
	return 1, len(milesOrder)
}

// Next is the m key's order, round again.
func (m MilesScope) Next() MilesScope {
	for i, o := range milesOrder {
		if o == m {
			return milesOrder[(i+1)%len(milesOrder)]
		}
	}
	return milesOrder[0]
}

// Scope is the miles scope in force: the chosen one, or for a MilesDefault the habit of the basis.
func (s Settings) Scope() MilesScope {
	if s.Miles >= MilesRoute && s.Miles <= MilesHere {
		return s.Miles
	}
	if s.Basis == BasisRoute || s.Basis == BasisAfterTax {
		return MilesRoute
	}
	return MilesFrom
}

// Leg is the drive that the miles scope adds to the route's own miles and time: its miles, its time, and what to
// call it ("" for none, "travel" for the drive to the pickup, "drive home" for the drive home). A drive that has
// not been looked up or typed is 0 miles and no time, so it adds nothing.
func (s Settings) Leg(r Route) (miles float64, d time.Duration, name string) {
	from := func() (float64, time.Duration, string) { return r.TravelMiles, r.TravelDuration, "travel" }
	home := func() (float64, time.Duration, string) { return r.HomeMiles, r.HomeDuration, "drive home" }
	switch s.Scope() {
	case MilesFrom:
		return from()
	case MilesTo:
		return home()
	case MilesHere:
		return r.Here.FromMiles, r.Here.FromDuration, "from here" // 0 until h has measured it
	case MilesLonger:
		if r.HomeMiles > r.TravelMiles {
			return home()
		}
		return from()
	}
	return 0, 0, ""
}

// TravelLeg is the drive the travel alert measures: the one the miles scope adds to the net (inNet), or, on "route only", which
// adds none, the longer of the drive from home and the drive home, which the net leaves out. name is "from home", "to home" or
// "from here"; it is "" when there is no drive.
func (s Settings) TravelLeg(r Route) (miles float64, d time.Duration, name string, inNet bool) {
	switch s.Scope() {
	case MilesFrom:
		return r.TravelMiles, r.TravelDuration, "from home", true
	case MilesTo:
		return r.HomeMiles, r.HomeDuration, "to home", true
	case MilesHere:
		return r.Here.FromMiles, r.Here.FromDuration, "from here", true
	case MilesLonger:
		if r.HomeMiles > r.TravelMiles {
			return r.HomeMiles, r.HomeDuration, "to home", true
		}
		return r.TravelMiles, r.TravelDuration, "from home", true
	}
	if r.HomeMiles > r.TravelMiles { // route only: the longer leg, to warn about
		return r.HomeMiles, r.HomeDuration, "to home", false
	}
	return r.TravelMiles, r.TravelDuration, "from home", false
}

// TravelKept is the share of the route's hourly and per-mile pay left once TravelLeg is driven: the smaller of the two, 1 when
// there is no drive.
func (s Settings) TravelKept(r Route) float64 {
	m, d, _, _ := s.TravelLeg(r)
	kept := 1.0
	if d > 0 {
		kept = math.Min(kept, float64(r.Duration)/float64(r.Duration+d))
	}
	if m > 0 {
		kept = math.Min(kept, r.Miles/(r.Miles+m))
	}
	return kept
}

// BasisName is the cost basis and the miles scope together: "Vehicle + tax · route miles".
func (s Settings) BasisName() string { return s.Basis.String() + " · " + s.Scope().String() }

// Defaults for Settings. The gas price and IRS rate go stale; edit them on the
// costs screen (g) rather than here.
const (
	// DefaultEPAMPG is the EPA combined rating of a 2013 Prius v on fueleconomy.gov, read 2026-11-01,
	// shown beside mpg for comparison (the first-published rating, 42, is in COSTS.md).
	DefaultEPAMPG = 41.0

	DefaultMPG       = 41.0   // the user's own average, reported 2026-10-31 (fueleconomy.gov lists the 2013 Prius v at 41 combined; older ratings said 42)
	DefaultGasPerGal = 4.0896 // AAA average regular, Washington DC metro area, 2026-10-31
	// DefaultPremiumSpread is what premium costs over regular until the EIA's own figures are fetched: an approximation from
	// memory of recent years' US average difference (about 90 cents), not looked up on a date; see COSTS.md.
	DefaultPremiumSpread = 0.90
	DefaultIRSPerMile    = 0.76 // IRS business rate, Jul 1 - Dec 31 2026 (Announcement 2026-11)

	// DefaultWearPerMile is a rough allowance for a 2013 Prius v past 150,000
	// miles, not counting fuel, insurance or registration (those don't change
	// with the route) or depreciation. Two estimates disagreed, so this is
	// their midpoint, not a measured figure (details in COSTS.md):
	//   - low, about 12.6 c/mi: AAA 2025 maintenance, repair and tires (11.04
	//     c/mi, new cars) and a RepairPal + YourMechanic + tires build-up (9.2
	//     c/mi), averaged, plus 2.5 c/mi battery reserve ($2,500 OEM over ~100,000 mi).
	//   - high, about 23.8 c/mi: a 2021 Prius ownership-cost tool the user found,
	//     $4,254/yr maintenance and repair at ~20,000 mi/yr = 21.3 c/mi, plus the
	//     same battery reserve.
	// Replace it with your own service records.
	DefaultWearPerMile = 0.18
)

// Where each default came from, in a few words, as the costs screen shows it beside the number
// (the long version is COSTS.md). Keep these in step with the comments above.
var (
	MPGReported  = time.Date(2026, time.October, 31, 0, 0, 0, 0, time.UTC) // when you reported your own average
	EPARetrieved = time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC) // when the EPA rating was read on fueleconomy.gov
)

// DefaultsUpdated is when the default gas price and IRS rate above were looked up.
var DefaultsUpdated = time.Date(2026, time.October, 31, 0, 0, 0, 0, time.UTC)

// CostsStaleMonths is how long the costs can go without being saved before the
// main screen warns that they may be out of date.
var CostsStaleMonths = 3

// Settings are the vehicle and cost numbers behind net pay.
type Settings struct {
	// MPG and WearPerMile are the active vehicle's (UseVehicle), kept with it in .vehicles.json: not saved here. A settings
	// file from before vehicles has them, and LoadSettings moves them to the active vehicle.
	MPG       float64 `json:"-"`
	GasPerGal float64 `json:"gasPerGal"` // USD, regular grade; a vehicle that takes premium pays PremiumSpread more
	// PremiumSpread is how much more a gallon of premium costs than regular, in USD: the EIA's weekly figures' difference when
	// fetched, else DefaultPremiumSpread.
	PremiumSpread float64   `json:"premiumSpread,omitempty"`
	IRSPerMile    float64   `json:"irsPerMile"`            // USD
	WearPerMile   float64   `json:"-"`                     // USD: maintenance, repairs, tires, battery
	HomeState     string    `json:"homeState"`             // two letters; the state left out of an origin's initials
	HomeCity      string    `json:"homeCity,omitempty"`    // "Glen Burnie, MD": where the first trip of a day starts from
	HomeZip       string    `json:"homeZip,omitempty"`     // five digits; the smallest of the address, the city and the ZIP is used
	HomeAddress   string    `json:"homeAddress,omitempty"` // "123 Main St": the street address, the most exact home; sent to OpenStreetMap
	Timezone      string    `json:"timezone,omitempty"`    // "America/New_York": the zone times are shown in and days end in
	TimeFormat    string    `json:"timeFormat,omitempty"`  // "24-hour" (15:45) or "12-hour" (3:45pm): how clock times are shown
	Basis         CostBasis `json:"basis"`
	// Units is how sizes and weights are shown and what a bare number means (vehicle.go); a typed suffix always wins.
	Units UnitSystem `json:"units,omitempty"`
	// Vehicle is the active vehicle, whose cargo box and payload the fit alerts check (vehicle.go). It is kept in
	// .vehicles.json, not here: LoadSettings and the vehicles screen fill it in.
	Vehicle Vehicle `json:"-"`
	// legacyCosts is set when the file read had its own mpg and wear (see LoadSettings).
	legacyCosts bool
	// Miles is which miles net pay counts (route's own, or with the drive to the pickup), apart from the basis.
	Miles MilesScope `json:"miles,omitempty"`
	// The tax rates behind the after-tax basis (tax.go), as fractions: 0.12 is 12%. Marginal rates for the
	// income the gig pay lands on top of, not the average on all your income.
	FedRate    float64 `json:"fedRate"`    // federal income tax
	StateRate  float64 `json:"stateRate"`  // Maryland income tax
	CountyRate float64 `json:"countyRate"` // county income tax, collected with the state's
	// NetHrTarget is the net $/hr you call a good job, for the analysis screen; 0 means none, and the
	// analysis then calls the top quarter of offers good.
	NetHrTarget float64   `json:"netHrTarget"`
	FedSetAt    time.Time `json:"fedSetAt,omitzero"`
	StateSetAt  time.Time `json:"stateSetAt,omitzero"`
	CountySetAt time.Time `json:"countySetAt,omitzero"`
	// The last gas price fetched from the EIA, kept even when you type your own price so the two can
	// be compared: GasRef is the price, GasSource says what it was ("EIA PADD 1B, week of
	// 2026-10-26") and GasFetched when. GasManual is set when GasPerGal is your own, so the weekly
	// refresh updates the reference but leaves your price alone.
	GasRef     float64   `json:"gasRef,omitempty"`
	GasSource  string    `json:"gasSource,omitempty"`
	GasFetched time.Time `json:"gasFetched,omitzero"`
	GasManual  bool      `json:"gasManual,omitempty"`
	// When each cost was last changed by hand on the costs screen (zero: never, so the default stands).
	MPGSetAt  time.Time `json:"-"`
	GasSetAt  time.Time `json:"gasSetAt,omitzero"`
	IRSSetAt  time.Time `json:"irsSetAt,omitzero"`
	WearSetAt time.Time `json:"-"`
	// UpdatedAt is when the numbers were last saved on the costs screen. The
	// zero value means unknown.
	UpdatedAt time.Time `json:"updatedAt"`
}

// DefaultTimezone is where times are shown when no zone is saved: the zone of DefaultHomeState.
const DefaultTimezone = "America/New_York"

// The clock formats a user can set, and the default: 24-hour.
const (
	Clock24Hour    = "24-hour"
	Clock12Hour    = "12-hour"
	DefaultTimeFmt = Clock24Hour
)

// Clock24 is whether clock times are shown as 15:45 rather than 3:45pm. It is set from the user's
// TimeFormat setting at startup (SetClock) and read wherever a time is formatted; typing either form is
// always understood.
var Clock24 = true

// SetClock makes the named format the one times are shown in; blank or unknown leaves it alone.
func SetClock(format string) {
	switch format {
	case Clock24Hour:
		Clock24 = true
	case Clock12Hour:
		Clock24 = false
	}
}

// clockLayout is the Go layout of a clock time in the format being shown: 15:04 or 3:04pm.
func clockLayout() string {
	if Clock24 {
		return "15:04"
	}
	return "3:04pm"
}

// ApplyTimezone makes the named zone the local one, so every time is shown in it and the day
// ends in it, wherever the program runs (a container is usually on UTC). Blank leaves the system's zone.
func ApplyTimezone(name string) error {
	if name == "" {
		return nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return fmt.Errorf("timezone %q: %w", name, err)
	}
	time.Local = loc
	return nil
}

func DefaultSettings() Settings {
	return Settings{
		MPG: DefaultMPG, GasPerGal: DefaultGasPerGal, IRSPerMile: DefaultIRSPerMile,
		WearPerMile: DefaultWearPerMile, FedRate: DefaultFedRate, StateRate: DefaultStateRate, CountyRate: DefaultCountyRate,
		HomeState: DefaultHomeState, Timezone: DefaultTimezone, TimeFormat: DefaultTimeFmt, Basis: DefaultBasis, Miles: DefaultMiles, UpdatedAt: DefaultsUpdated,
		Vehicle: DefaultVehicle(),
	}
}

// Validate rejects numbers that would break the cost maths. A zero Settings
// (no costs) is not valid for saving but is fine as "no costs" in tests.
func (s Settings) Validate() error {
	for _, v := range []float64{s.MPG, s.GasPerGal, s.IRSPerMile, s.WearPerMile, s.NetHrTarget} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return errors.New("settings must be non-negative numbers")
		}
	}
	if s.MPG <= 0 {
		return errors.New("mpg must be more than zero")
	}
	for _, v := range []float64{s.FedRate, s.StateRate, s.CountyRate} {
		if math.IsNaN(v) || v < 0 || v >= 1 {
			return errors.New("tax rates must be from 0% up to (not including) 100%")
		}
	}
	if s.TimeFormat != "" && s.TimeFormat != Clock24Hour && s.TimeFormat != Clock12Hour {
		return errors.New(`timeFormat must be "24-hour" or "12-hour"`)
	}
	if s.Timezone != "" {
		if _, err := time.LoadLocation(s.Timezone); err != nil {
			return errors.New("timezone must be a name like America/New_York")
		}
	}
	if s.HomeState != "" {
		if code, ok := NormalizeState(s.HomeState); !ok || code != s.HomeState {
			return errors.New("home state must be a two-letter US state code like MD")
		}
	}
	if len(s.HomeAddress) > MaxHomeAddress {
		return fmt.Errorf("home address must be %d characters or fewer", MaxHomeAddress)
	}
	if z := s.HomeZip; z != "" && (len(z) != 5 || strings.Trim(z, "0123456789") != "") {
		return errors.New("home ZIP must be five digits")
	}
	if s.Basis < BasisIRS || s.Basis > BasisAfterTax {
		return errors.New("unknown cost basis")
	}
	if s.Miles < MilesDefault || s.Miles > MilesHere {
		return errors.New("unknown miles scope")
	}
	return nil
}

func (s Settings) GasCost(miles float64) float64 {
	if s.MPG <= 0 {
		return 0
	}
	return miles / s.MPG * s.PricePerGal()
}

func (s Settings) IRSCost(miles float64) float64 { return miles * s.IRSPerMile }

// Cost is the driving cost of miles on the chosen basis.
func (s Settings) Cost(miles float64) float64 {
	switch s.Basis {
	case BasisGas:
		return s.GasCost(miles)
	case BasisEstimate, BasisRoute, BasisAfterTax:
		return s.GasCost(miles) + miles*s.WearPerMile
	}
	return s.IRSCost(miles)
}

// Spread is the premium over regular: the fetched one, else the default.
func (s Settings) Spread() float64 {
	if s.PremiumSpread > 0 {
		return s.PremiumSpread
	}
	return DefaultPremiumSpread
}

// PricePerGal is what a gallon costs for the active vehicle: the gas price, plus the premium spread when it takes premium.
func (s Settings) PricePerGal() float64 {
	if s.Vehicle.FuelGrade() == FuelPremium {
		return s.GasPerGal + s.Spread()
	}
	return s.GasPerGal
}

// gradeNote says the gallon is premium, in a working line: " premium" for a vehicle that takes it, else nothing.
func (s Settings) gradeNote() string {
	if s.Vehicle.FuelGrade() == FuelPremium {
		return " premium"
	}
	return ""
}

// CountsTravel is whether net pay counts a drive beyond the route's own miles: the miles scope says.
func (s Settings) CountsTravel() bool { return s.Scope() != MilesRoute }

// DrivenMiles is the miles the cost is charged on: the route's, and the drive the miles scope adds.
func (s Settings) DrivenMiles(r Route) float64 {
	extra, _, _ := s.Leg(r)
	return r.Miles + extra
}

// DrivenDuration is the time the net pay is spread over: the route's, and the time of the drive the scope adds.
func (s Settings) DrivenDuration(r Route) time.Duration {
	_, extra, _ := s.Leg(r)
	return r.Duration + extra
}

// Net is the pay less the cost of every mile driven: the route's and, on most bases, the travel to it.
// On the after-tax basis it is also less the tax the pay owes.
func (s Settings) Net(r Route) float64 {
	net := r.Pay - s.Cost(s.DrivenMiles(r))
	if s.Basis == BasisAfterTax {
		net -= s.Tax(r).Total()
	}
	return net
}

// NetPerHour spreads the net pay over the route's time and, on most bases, the travel time.
func (s Settings) NetPerHour(r Route) float64 { return s.Net(r) / s.DrivenDuration(r).Hours() }

// StaleWarning returns a warning when the costs were last saved more than
// CostsStaleMonths before now, or have no date; otherwise "".
func (s Settings) StaleWarning(now time.Time) string {
	if s.UpdatedAt.IsZero() {
		return "Costs have no update date. Check gas and the IRS rate (g), then save."
	}
	if now.After(s.UpdatedAt.AddDate(0, CostsStaleMonths, 0)) {
		return fmt.Sprintf("Costs last updated %s, over %d months ago. Check gas and the IRS rate (g), then save.",
			s.UpdatedAt.Format("2006-01-02"), CostsStaleMonths)
	}
	return ""
}

// BasisLine is the table's line about how net pay is worked out, in two parts: "Basis(n/4), <name>" (how the
// head shows the miles scope is in basisline.go) and the working.
func (s Settings) BasisLine() (head, detail string) {
	n, of := s.Basis.Position()
	head = fmt.Sprintf("Basis(%d/%d), %s", n, of, s.BasisName())
	switch s.Basis {
	case BasisAfterTax:
		detail = fmt.Sprintf("pay - gas ($%.3f/mi) - wear ($%.3f/mi) - tax on the pay less the IRS mileage deduction ($%.3f/mi)",
			s.GasCost(1), s.WearPerMile, s.IRSPerMile)
	case BasisRoute, BasisEstimate:
		detail = fmt.Sprintf("pay - gas ($%.3f/mi) - wear ($%.3f/mi) = $%.3f/mi (against IRS $%.3f/mi)",
			s.GasCost(1), s.WearPerMile, s.Cost(1), s.IRSPerMile)
	case BasisGas:
		detail = fmt.Sprintf("pay - gas ($%.2f/gal at %g mpg = $%.3f/mi) (against IRS $%.3f/mi)",
			s.PricePerGal(), s.MPG, s.GasCost(1), s.IRSPerMile)
	default:
		detail = fmt.Sprintf("pay - IRS rate ($%.3f/mi)", s.IRSPerMile)
	}
	return head, detail + "; " + s.scopeNote()
}

// scopeNote says what the miles scope leaves in or out.
func (s Settings) scopeNote() string {
	switch s.Scope() {
	case MilesFrom:
		return "travel included"
	case MilesTo:
		return "drive home included"
	case MilesLonger:
		return "the longer of the drive to the pickup and the drive home included"
	case MilesHere:
		return "the drive from Here to the pickup included"
	}
	return "route only: travel not counted"
}

// Describe is the basis line as one string.
func (s Settings) Describe() string {
	head, detail := s.BasisLine()
	return head + ": " + detail
}

// settingsFile starts with a dot so List never offers it as a saved set.
const settingsFile = ".settings.json"

func (s Store) settingsPath() string { return filepath.Join(s.Dir, settingsFile) }

// LoadSettings returns the saved settings, or the defaults if none are saved, with the active vehicle from .vehicles.json.
func (s Store) LoadSettings() (Settings, error) {
	set, err := s.loadSettings()
	if list, verr := s.LoadVehicles(); verr == nil { // a bad vehicles file is reported by the caller that loads the list
		if set.legacyCosts { // a settings file from before vehicles: its mpg and wear go to the active vehicle, once
			for i := range list {
				if list[i].Active && list[i].MPGSetAt.IsZero() && list[i].WearSetAt.IsZero() {
					list[i].MPG, list[i].MPGSetAt, list[i].WearPerMile, list[i].WearSetAt = set.MPG, set.MPGSetAt, set.WearPerMile, set.WearSetAt
				}
			}
			set.legacyCosts = false
			if s.Dir != "" && s.SaveVehicles(list) == nil {
				_ = s.SaveSettings(set) // without them now, so the move is not repeated
			}
		}
		set.UseVehicle(ActiveVehicle(list))
	}
	return set, err
}

func (s Store) loadSettings() (Settings, error) {
	if s.Dir == "" {
		return DefaultSettings(), nil
	}
	data, err := os.ReadFile(s.settingsPath())
	if errors.Is(err, os.ErrNotExist) {
		return DefaultSettings(), nil
	}
	if err != nil {
		return DefaultSettings(), err
	}
	var set Settings
	if err := json.Unmarshal(data, &set); err != nil {
		return DefaultSettings(), fmt.Errorf("%s is not valid: %w", settingsFile, err)
	}
	if set.HomeState == "" {
		set.HomeState = DefaultHomeState // saved before the home state was a setting
	}
	if set.Timezone == "" {
		set.Timezone = DefaultTimezone // saved before the zone was a setting
	}
	if set.TimeFormat == "" {
		set.TimeFormat = DefaultTimeFmt // saved before the clock format was a setting
	}
	if set.GasSource != "" && set.GasRef == 0 && !set.GasManual {
		set.GasRef = set.GasPerGal // saved before the reference was kept: the price was the EIA's
	}
	var legacy struct { // from before the mpg and wear were the vehicle's
		Moved     bool       `json:"vehicleCosts"`
		Basis     *CostBasis `json:"basis"`
		MPG       *float64   `json:"mpg"`
		Wear      *float64   `json:"wearPerMile"`
		MPGSetAt  time.Time  `json:"mpgSetAt"`
		WearSetAt time.Time  `json:"wearSetAt"`
	}
	set.MPG, set.WearPerMile = DefaultMPG, DefaultWearPerMile
	if json.Unmarshal(data, &legacy) == nil {
		if legacy.MPG != nil {
			set.MPG, set.legacyCosts = *legacy.MPG, true
		}
		if legacy.Wear != nil {
			set.WearPerMile, set.legacyCosts = *legacy.Wear, true
		}
		set.MPGSetAt, set.WearSetAt = legacy.MPGSetAt, legacy.WearSetAt
	}
	var rates struct {
		Fed    *float64 `json:"fedRate"`
		State  *float64 `json:"stateRate"`
		County *float64 `json:"countyRate"`
	}
	if json.Unmarshal(data, &rates) == nil { // saved before the tax rates existed: adopt their defaults
		if rates.Fed == nil {
			set.FedRate = DefaultFedRate
		}
		if rates.State == nil {
			set.StateRate = DefaultStateRate
		}
		if rates.County == nil {
			set.CountyRate = DefaultCountyRate
		}
	}
	if legacy.Wear == nil && !legacy.Moved {
		set.Basis = BasisEstimate // saved before the estimate basis existed: adopt it (its wear is the default, set above)
	}
	// Saved before the miles scope was its own choice: it is what the basis carried, and the old "vehicle, route
	// miles only" basis is the vehicle's cost with route miles.
	if set.Miles == MilesDefault {
		set.Miles = set.Scope()
	}
	if set.Basis == BasisRoute {
		set.Basis = BasisEstimate
	}
	// Saved before the dates of hand-set costs were kept: call them the date of the last save.
	for _, c := range []struct {
		at       *time.Time
		set, ref float64
	}{
		{&set.MPGSetAt, set.MPG, DefaultMPG}, {&set.IRSSetAt, set.IRSPerMile, DefaultIRSPerMile},
		{&set.WearSetAt, set.WearPerMile, DefaultWearPerMile},
	} {
		if c.at.IsZero() && c.set != c.ref {
			*c.at = set.UpdatedAt
		}
	}
	if set.GasManual && set.GasSetAt.IsZero() {
		set.GasSetAt = set.UpdatedAt
	}
	if err := set.Validate(); err != nil {
		return DefaultSettings(), fmt.Errorf("%s: %w", settingsFile, err)
	}
	return set, nil
}

func (s Store) SaveSettings(set Settings) error {
	if set.Miles == MilesHere {
		set.Miles = DefaultMiles // "route + from here" is for one row, never saved
	}
	if s.Dir == "" {
		return errors.New("saving is unavailable: no config directory (use --dir)")
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(struct { // vehicleCosts: the mpg and wear are in .vehicles.json, so a missing one is not an old file
		Settings
		VehicleCosts bool `json:"vehicleCosts"`
	}{set, true}, "", "  ")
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
	return os.Rename(tmp.Name(), s.settingsPath())
}

// Home is where the first trip starts from; Empty if neither city nor ZIP is set.
func (s Settings) Home() Place {
	return Place{Street: s.HomeAddress, City: s.HomeCity, Zip: s.HomeZip}
}

// MaxHomeAddress is the longest home address (a street address, without the city) that is saved.
const MaxHomeAddress = 80

// postedHint is the hint in the Posted field. The same time is shown both ways (15:45 and 3:45pm), with and without the date, so
// both clocks and both shapes are covered, and the two forms are seen to mean one thing.
func postedHint() string {
	return "15:45, 11/2 3:45pm" // the same time both ways: 24-hour and 12-hour, with and without the date, all read in either setting
}
