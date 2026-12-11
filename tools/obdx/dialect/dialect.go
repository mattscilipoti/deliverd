// Package dialect holds the OBD_dialects: for a group of vehicles that read and translate OBD the same way, how to start the
// adapter, which channels to read, and the guesses that depend on the powertrain (the ignition and running voltages). It also
// holds the offline VIN table (Match, ForVIN) that says which dialect fits a vehicle. The channel registry (sampling.Registry)
// is shared by every vehicle; a dialect picks from it. A dialect is never a vehicle: the vehicle (one VIN, its own database
// folder) lives in mobile/garage.go.
//
// prius-v is the original behaviour, unchanged. mazda-nc is the 2012 Miata (NC) Grand Touring (plan verified on the car 2026-12-02);
// hyundai-elantra is the 2014 Elantra (protocol, VIN and supported PIDs verified 2026-12-06); buick-encore is the 2018 Encore
// (1.4 L turbo), unverified: its channel list is the standard SAE J1979 one, and a vehicle is only known to answer a channel
// after a capture (OBD-NOTES.md has a section per vehicle).
package dialect

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"obdx/sampling"
)

// Powertrains.
const (
	Hybrid = "hybrid"
	Gas    = "gas"
)

// Dialect is one car.
type Dialect struct {
	ID         string
	Name       string
	Extends    string // the dialect this one is derived from ("prius-v" for the 2012 Prius v): everything is inherited, only what is stated differs; "" for a base
	Year       int    // model year; 0 when not known
	Powertrain string
	Init       []string // adapter start-up commands
	VoltsLow   float64  // adapter volts at or below this on an active bus mean ignition on
	VoltsHigh  float64  // at or above this the car is running (hybrid ready, or the alternator charging)
	Plan       func() sampling.Plan
	Odometer   string       // where the odometer comes from (OdoCAN611), or "" when it has no known source: the plan then leaves it out and the screen offers typing it
	Verified   Verification // what has been checked on a real vehicle, and what has not
	Note       string       // anything else worth saying about this dialect
	Match      Match        // which vehicles this OBD_dialect applies to, by the start of the VIN and the model year
}

// Level says how far a dialect has been checked on a real vehicle.
type Level string

const (
	Unverified    Level = "not verified" // nothing captured or checked: the standard channels may or may not answer
	Partly        Level = "partly verified"
	FullyVerified Level = "verified" // everything the plan reads has been checked on the vehicle
)

// Verification is what has been checked and what has not, in words, with dates: the claim a screen shows next to a vehicle. It never says more
// than was checked on the vehicle (OBD-NOTES.md has the section for each).
type Verification struct {
	Level      Level
	Checked    string // "protocol, VIN, all 14 plan PIDs (2026-12-02)"
	NotChecked string // "voltage thresholds (a guess); odometer source"
}

// Text is the level and, when there is anything to say, what was and was not checked.
func (v Verification) Text() string {
	t := string(v.Level)
	if v.Checked != "" {
		t += ": checked " + v.Checked
	}
	if v.NotChecked != "" {
		t += "; not checked: " + v.NotChecked
	}
	return t
}

// Odometer sources.
const OdoCAN611 = "can-611" // CAN ID 611, bytes 5-7 (the Toyota hybrids)

// Match says which vehicles an OBD_dialect fits. A VIN fits when it starts with one of VINPrefixes; Years narrows that to
// the listed model years (empty: any year). ForVIN picks the best fit, so a year's own dialect wins over its family's.
// The prefixes are the offline table: no network is needed to choose how to read a vehicle.
type Match struct {
	VINPrefixes []string
	Years       []int
}

// initCAN11 is ELM reset, echo off, linefeeds off, headers on, protocol 6 (CAN 11-bit, 500 kbaud).
var initCAN11 = []string{"ATZ", "ATE0", "ATL0", "ATH1", "ATSP6"}

// InitCAN11 is the start-up used to read a VIN before any dialect is known (the dialect comes from the VIN).
func InitCAN11() []string { return append([]string(nil), initCAN11...) }

// Generic is the profile for a car whose VIN matches no profile: standard channels only, nothing assumed.
const Generic = "generic-obd2"

// Data comes in three layers. Shared by every car of a family (all Prius v): the adapter start-up, the voltage
// guesses, the channel plan and how the replies decode (package decode). Particular to a model year: what has been
// verified for that year and anything found to differ (a year's own plan or thresholds, noted in Note). Unique to one
// car: its recordings (its own database folder, db-<id>), its VIN and its odometer anchor. A year's profile is
// derived from its family's, so a fix to the family reaches every year, and a difference is stated where it is found.
var priusV = Dialect{
	ID: "prius-v", Name: "2013 Toyota Prius v", Year: 2013, Powertrain: Hybrid, Odometer: OdoCAN611,
	Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
	Plan:     sampling.Default,
	Verified: Verification{Level: FullyVerified, Checked: "start-up, thresholds, channel plan and odometer on the car (OBD-NOTES.md)"},
	Note:     "the original dialect",
	// The 2013 car's VIN family; the 2012 car (own dialect below) shares the prefix and wins for model year 2012.
	Match: Match{VINPrefixes: []string{"JTDZN3EU"}},
}

// derive is a car of the same family as base, in another year: everything is inherited, only the name, year and note
// are its own.
func derive(base Dialect, id, name string, year int, note string) Dialect {
	p := base
	p.ID, p.Name, p.Year, p.Note, p.Extends = id, name, year, note, base.ID
	p.Verified = Verification{Level: Unverified, NotChecked: "everything: nothing is checked on this vehicle itself (the plan is inherited from " + base.ID + ")"} // a derived dialect has checked nothing of its own, whatever its base has
	p.Match = Match{VINPrefixes: base.Match.VINPrefixes, Years: []int{year}}
	return p
}

var all = []Dialect{
	priusV,
	derive(priusV, "prius-v-2012", "2012 Toyota Prius v", 2012,
		"inherits the 2013 Prius v's plan; nothing verified on this car yet: first drive to confirm the hybrid blocks, the odometer frame and the thresholds"),
	{
		// A second Prius v, for looking at a car you might buy. Same adapter start-up and channel plan as
		// prius-v (so the odometer and hybrid blocks are read), but its own database folder, so the
		// candidate's rows never mix with your own car's. Verified only to the extent prius-v is: the same
		// generation is assumed, so an earlier or later car may not answer every channel.
		ID: "prius-v-used", Name: "Prius v being checked (used car, own database)", Powertrain: Hybrid,
		Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
		Odometer: OdoCAN611,
		Plan:     sampling.Default,
		Verified: Verification{Level: Unverified, NotChecked: "everything: the same generation as prius-v is assumed"},
		Note:     "same as prius-v, kept apart from your own car's data",
	},
	{
		ID: "mazda-nc", Name: "2012 Mazda MX-5 Miata (NC) Grand Touring", Year: 2012, Powertrain: Gas,
		Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
		Plan:     gasPlan,
		Verified: Verification{Level: Partly, Checked: "protocol, VIN and all 14 plan PIDs on the car (2026-12-02, OBD-NOTES.md 11.1)", NotChecked: "voltage thresholds (a guess); odometer source (not found)"},
		Match:    Match{VINPrefixes: []string{"JM1NC"}}, // read on the car 2026-12-02
	},
	{
		// A car with no profile of its own (its VIN matched none). Records only the standard SAE J1979 channels, with the
		// adapter finding the protocol by itself, so nothing is assumed about the car: no hybrid blocks, no odometer.
		// Its data goes in the car's own folder (by VIN). A profile of its own comes once a capture shows what it answers.
		ID: Generic, Name: "Unknown car (standard OBD-II only)", Powertrain: Gas,
		Init: []string{"ATZ", "ATE0", "ATL0", "ATH1", "ATSP0"}, VoltsLow: 12.25, VoltsHigh: 13.5,
		Plan:     gasPlan,
		Verified: Verification{Level: Unverified, NotChecked: "everything: the standard channels the car answers are found out while recording"},
	},
	{
		ID: "hyundai-elantra", Name: "2014 Hyundai Elantra (MD)", Year: 2014, Powertrain: Gas,
		Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
		Plan:     elantraPlan,
		Verified: Verification{Level: Partly, Checked: "protocol, VIN and the supported-PID lists on the car (2026-12-06, OBD-NOTES.md 11.4)", NotChecked: "values on a drive; voltage thresholds (a guess); odometer source (none known)"},
		Match:    Match{VINPrefixes: []string{"5NPDH4AE", "5NPDH", "KMHDH"}}, // 5NPDH4AE read on the car 2026-12-06; the other two are guesses (Alabama and Korea builds)
	},
	{
		ID: "buick-encore", Name: "2018 Buick Encore Essence (1.4 L turbo)", Year: 2018, Powertrain: Gas,
		Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
		Plan:     encorePlan,
		Verified: Verification{Level: Unverified, NotChecked: "everything: nothing captured from this car yet"},
		Match:    Match{VINPrefixes: []string{"KL4"}}, // a guess from the make's code
	},
}

// gasPlan is the standard-PID plan for a gas car with a single engine ECU on 7E0. There is no
// hybrid ECU, so ambient comes from the engine ECU, and the odometer has no known source yet, so it
// is left out (blank, never guessed). Same fast/slow/session rhythm as the Prius plan.
func gasPlan() sampling.Plan {
	return sampling.Plan{
		Fast: sampling.Group{IntervalS: 1, Channels: []string{"coolant", "rpm", "speed", "load", "throttle"}},
		Slow: sampling.Group{IntervalS: 30, Channels: []string{"ambient_ecu", "voltage", "intake_air", "run_time",
			"map", "fuel_trim_st", "fuel_trim_lt", "timing", "maf", "dist_cleared"}},
		Session: sampling.Group{IntervalS: 3600, Channels: []string{"dtc_stored", "dtc_pending", "dtc_permanent"}},
	}
}

// elantraPlan is the gas plan without mass air flow: the 2014 Elantra's 0100 list has no PID 10 (it measures air by
// manifold pressure, which it does advertise). Everything else in the plan is in its supported lists (OBD-NOTES.md 11.4).
func elantraPlan() sampling.Plan {
	p := gasPlan()
	var slow []string
	for _, n := range p.Slow.Channels {
		if n != "maf" {
			slow = append(slow, n)
		}
	}
	p.Slow.Channels = slow
	return p
}

// encorePlan starts as the gas plan; it will gain boost once a capture shows which PID answers.
func encorePlan() sampling.Plan { return gasPlan() }

// ForVIN returns the ID of the OBD_dialect that fits a VIN and model year, or "" when none does (the caller then uses Generic).
// Among the dialects whose prefix matches, the longest prefix wins; among those, one that lists the year beats one that fits any year.
func ForVIN(vin string, year int) string {
	vin = strings.ToUpper(strings.TrimSpace(vin))
	best, bestLen, bestYear := "", 0, false
	for _, d := range all {
		for _, pre := range d.Match.VINPrefixes {
			if !strings.HasPrefix(vin, pre) {
				continue
			}
			if len(d.Match.Years) > 0 && !containsYear(d.Match.Years, year) {
				continue
			}
			byYear := len(d.Match.Years) > 0
			if len(pre) > bestLen || (len(pre) == bestLen && byYear && !bestYear) {
				best, bestLen, bestYear = d.ID, len(pre), byYear
			}
		}
	}
	return best
}

func containsYear(ys []int, y int) bool {
	for _, v := range ys {
		if v == y {
			return true
		}
	}
	return false
}

// Get returns an OBD_dialect by ID. There is no default: a blank ID is an error, so nothing is ever recorded under a dialect nobody chose.
func Get(id string) (Dialect, error) {
	if id == "" {
		return Dialect{}, fmt.Errorf("no OBD_dialect given (known: %s)", strings.Join(IDs(), ", "))
	}
	for _, p := range all {
		if p.ID == id {
			return p, nil
		}
	}
	return Dialect{}, fmt.Errorf("unknown OBD_dialect %q (known: %s)", id, strings.Join(IDs(), ", "))
}

// IDs lists the profile IDs, sorted.
func IDs() []string {
	var ids []string
	for _, p := range all {
		ids = append(ids, p.ID)
	}
	sort.Strings(ids)
	return ids
}

// Fingerprint is eight hex digits that change whenever anything that decides what is recorded changes: the adapter start-up, the
// voltage thresholds or the channel plan. It needs no version number kept by hand: edit the plan and it moves.
func (d Dialect) Fingerprint() string {
	b, _ := json.Marshal(struct {
		Init      []string
		Low, High float64
		Plan      any
	}{d.Init, d.VoltsLow, d.VoltsHigh, d.Plan()})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:4])
}

// Label says which OBD_dialect, and which state of it, made a recording: "hyundai-elantra 9c1e4a07". It is written into every
// session's note and into a marker when the recorder starts, so rows recorded under an older plan can be told apart later.
func (d Dialect) Label() string { return d.ID + " " + d.Fingerprint() }
