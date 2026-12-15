// Package dialect holds the OBD_dialects: for a group of vehicles that read and translate OBD the same way, how to start the
// adapter, which channels to read, and the guesses that depend on the powertrain (the ignition and running voltages). It also
// holds the offline VIN table (Match, ForVIN) that says which dialect fits a vehicle. The channel registry (sampling.Registry)
// is shared by every vehicle; a dialect picks from it. A dialect is never a vehicle: the vehicle (one VIN, its own database
// folder) lives in mobile/garage.go.
//
// A dialect names a group of vehicles, never one vehicle or one model year: its name has no year and no trim ("Toyota Prius v"), it holds
// no purchase dates and no "used car" notes. Those are the vehicle's (mobile/garage.go: the VIN, the year read from it, the nickname, the
// folder). What a dialect does say about years is where it was checked (Verification.Years), so a vehicle of another year is shown as not
// verified rather than borrowing the claim.
//
// prius-v is the original behaviour, unchanged (checked on a 2013). mazda-nc is the Miata (NC), plan verified on a 2012 on 2026-12-02;
// hyundai-elantra is the Elantra (MD), protocol, VIN and supported PIDs verified on a 2014 on 2026-12-06; buick-encore is the Encore
// (1.4 L turbo), protocol, VIN and supported PIDs verified on a 2018 on 2026-12-13. A vehicle is only known to answer a channel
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
	Powertrain string
	Init       []string // adapter start-up commands
	VoltsLow   float64  // adapter volts at or below this on an active bus mean ignition on
	VoltsHigh  float64  // at or above this the car is running (hybrid ready, or the alternator charging)
	Plan       func() sampling.Plan
	Odometer   string       // where the odometer comes from (OdoCAN611), or "" when it has no known source: the plan then leaves it out and the screen offers typing it
	Verified   Verification // what has been checked on a real vehicle, and what has not
	Note       string       // anything else worth saying about this dialect (never about one vehicle)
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
	Years      []int  // the model years it was checked on; empty: not tied to a year (a dialect checked on nothing, or the generic one)
}

// For is the claim for a vehicle of this model year (0: not known). A year the checks were not made on gets no level: the dialect is assumed
// to read it the same, which is a guess, not a check.
func (v Verification) For(year int) Verification {
	if len(v.Years) == 0 || containsYear(v.Years, year) {
		return v
	}
	ys := make([]string, len(v.Years))
	for i, y := range v.Years {
		ys[i] = fmt.Sprint(y)
	}
	was := "model year not known"
	if year > 0 {
		was = fmt.Sprintf("model year %d", year)
	}
	return Verification{Level: Unverified,
		NotChecked: fmt.Sprintf("%s: the checks (%s) were made on %s only; the vehicle is assumed to read the same", was, v.Checked, strings.Join(ys, ", "))}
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

// Data comes in two places. The dialect, shared by every vehicle that reads OBD the same way (all Prius v): the adapter start-up, the
// voltage guesses, the channel plan, how the replies decode (package decode), and which model years were checked. The vehicle: its VIN,
// its model year, its name, its recordings (its own database folder, db-<last 6 of the VIN>), its odometer anchor and its baselines.
// When a model year turns out to read differently, it gets a dialect of its own, with only that difference stated.
var priusV = Dialect{
	ID: "prius-v", Name: "Toyota Prius v", Powertrain: Hybrid, Odometer: OdoCAN611,
	Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
	Plan:     sampling.Default,
	Verified: Verification{Level: FullyVerified, Years: []int{2013}, Checked: "start-up, thresholds, channel plan and odometer on a 2013 (OBD-NOTES.md)"},
	Note:     "the original dialect; the 2012 and the 2013 share it (a 2012 has not been connected: shown as not verified)",
	Match:    Match{VINPrefixes: []string{"JTDZN3EU"}}, // the Prius v family's VIN start, any model year
}

var all = []Dialect{
	priusV,
	{
		ID: "mazda-nc", Name: "Mazda MX-5 Miata (NC)", Powertrain: Gas,
		Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
		Plan:     gasPlan,
		Verified: Verification{Level: Partly, Years: []int{2012}, Checked: "protocol, VIN and all 14 plan PIDs on a 2012 (2026-12-02, OBD-NOTES.md 11.1)", NotChecked: "voltage thresholds (a guess); odometer source (not found)"},
		Match:    Match{VINPrefixes: []string{"JM1NC"}}, // read on the car 2026-12-02
	},
	{
		ID: "mazda-3", Name: "Mazda 3 (BL)", Powertrain: Gas,
		Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
		Plan:     gasPlan,
		Verified: Verification{Level: Partly, Years: []int{2011}, Checked: "protocol, VIN and the supported-PID lists on a 2011 (2026-12-15, OBD-NOTES.md 11.6)", NotChecked: "values on a drive; voltage thresholds (a guess); odometer source (none known)"},
		Match:    Match{VINPrefixes: []string{"JM1BL1VF", "JM1BL"}}, // JM1BL1VF read on the car 2026-12-15; JM1BL is the family (a guess)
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
		ID: "hyundai-elantra", Name: "Hyundai Elantra (MD)", Powertrain: Gas,
		Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
		Plan:     elantraPlan,
		Verified: Verification{Level: Partly, Years: []int{2014}, Checked: "protocol, VIN and the supported-PID lists on a 2014 (2026-12-06, OBD-NOTES.md 11.4)", NotChecked: "values on a drive; voltage thresholds (a guess); odometer source (none known)"},
		Match:    Match{VINPrefixes: []string{"5NPDH4AE", "5NPDH", "KMHDH"}}, // 5NPDH4AE read on the car 2026-12-06; the other two are guesses (Alabama and Korea builds)
	},
	{
		ID: "buick-encore", Name: "Buick Encore (1.4 L turbo)", Powertrain: Gas,
		Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
		Plan:     encorePlan,
		Verified: Verification{Level: Partly, Years: []int{2018}, Checked: "protocol, VIN and the supported-PID lists on a 2018 (2026-12-13, OBD-NOTES.md 11.2)", NotChecked: "values on a drive; voltage thresholds (a guess); odometer source (none known); boost (PID 70 is not supported)"},
		Match:    Match{VINPrefixes: []string{"KL4CJGSB", "KL4"}}, // KL4CJGSB read on the car 2026-12-13; KL4 is the make's code (a guess)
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

// encorePlan is the gas plan: every channel in it is in the 2018 Encore's supported lists (OBD-NOTES.md 11.2), including maf. Boost has no
// PID of its own on this car (0170 is not supported); the manifold pressure (map) is what there is.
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
