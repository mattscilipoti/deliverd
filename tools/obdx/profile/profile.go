// Package profile describes one car to the recorder: how to start the adapter, which channels
// to read, and the guesses that depend on the powertrain (the ignition and running voltages).
// The channel registry (sampling.Registry) is shared by every car; a profile picks from it.
//
// prius-v is the original behaviour, unchanged. mazda-nc is the 2012 Miata (NC) Grand Touring;
// hyundai-elantra is the 2014 Elantra (verified protocol, VIN and supported PIDs 2026-12-06); buick-encore is the 2018 Encore (1.4 L turbo). The Miata's plan is verified on the car (2026-12-02);
// nothing here is verified on the Encore yet: the channel lists are the standard SAE J1979 ones, and a car is only known to answer a channel
// after a capture (OBD-NOTES.md has a section per car).
package profile

import (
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

// Profile is one car.
type Profile struct {
	ID         string
	Name       string
	Family     string // the model this car belongs to ("prius-v"): cars of one family share the start-up, thresholds and plan, until a year or a car is found to differ
	Year       int    // model year; 0 when not known
	Powertrain string
	Init       []string // adapter start-up commands
	VoltsLow   float64  // adapter volts at or below this on an active bus mean ignition on
	VoltsHigh  float64  // at or above this the car is running (hybrid ready, or the alternator charging)
	Plan       func() sampling.Plan
	Note       string // what is and is not verified
}

// initCAN11 is ELM reset, echo off, linefeeds off, headers on, protocol 6 (CAN 11-bit, 500 kbaud).
var initCAN11 = []string{"ATZ", "ATE0", "ATL0", "ATH1", "ATSP6"}

// Default is the profile used when none is chosen: the Prius v, so nothing changes for existing users.
const Default = "prius-v"

// Generic is the profile for a car whose VIN matches no profile: standard channels only, nothing assumed.
const Generic = "generic-obd2"

// Data comes in three layers. Shared by every car of a family (all Prius v): the adapter start-up, the voltage
// guesses, the channel plan and how the replies decode (package decode). Particular to a model year: what has been
// verified for that year and anything found to differ (a year's own plan or thresholds, noted in Note). Unique to one
// car: its recordings (its own database folder, db-<id>), its VIN and its odometer anchor. A year's profile is
// derived from its family's, so a fix to the family reaches every year, and a difference is stated where it is found.
var priusV = Profile{
	ID: "prius-v", Name: "2013 Toyota Prius v", Family: "prius-v", Year: 2013, Powertrain: Hybrid,
	Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
	Plan: sampling.Default,
	Note: "verified on the car (OBD-NOTES.md)",
}

// derive is a car of the same family as base, in another year: everything is inherited, only the name, year and note
// are its own.
func derive(base Profile, id, name string, year int, note string) Profile {
	p := base
	p.ID, p.Name, p.Year, p.Note = id, name, year, note
	return p
}

var all = []Profile{
	priusV,
	derive(priusV, "prius-v-2012", "2012 Toyota Prius v (bought 2026-12-03, own database)", 2012,
		"inherits the 2013 Prius v's plan; nothing verified on this car yet: first drive to confirm the hybrid blocks, the odometer frame and the thresholds"),
	{
		// A second Prius v, for looking at a car you might buy. Same adapter start-up and channel plan as
		// prius-v (so the odometer and hybrid blocks are read), but its own database folder, so the
		// candidate's rows never mix with your own car's. Verified only to the extent prius-v is: the same
		// generation is assumed, so an earlier or later car may not answer every channel.
		ID: "prius-v-used", Name: "Prius v being checked (used car, own database)", Family: "prius-v", Powertrain: Hybrid,
		Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
		Plan: sampling.Default,
		Note: "same as prius-v, kept apart from your own car's data",
	},
	{
		ID: "mazda-nc", Name: "2012 Mazda MX-5 Miata (NC) Grand Touring", Family: "mazda-nc", Year: 2012, Powertrain: Gas,
		Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
		Plan: gasPlan,
		Note: "protocol, VIN and all 14 plan PIDs verified on the car (OBD-NOTES.md 11.1, 2026-12-02); voltage thresholds are still a guess and the odometer source is not found",
	},
	{
		// A car with no profile of its own (its VIN matched none). Records only the standard SAE J1979 channels, with the
		// adapter finding the protocol by itself, so nothing is assumed about the car: no hybrid blocks, no odometer.
		// Its data goes in the car's own folder (by VIN). A profile of its own comes once a capture shows what it answers.
		ID: Generic, Name: "Unknown car (standard OBD-II only)", Family: Generic, Powertrain: Gas,
		Init: []string{"ATZ", "ATE0", "ATL0", "ATH1", "ATSP0"}, VoltsLow: 12.25, VoltsHigh: 13.5,
		Plan: gasPlan,
		Note: "not verified on any car: the standard channels the car answers are found out while recording",
	},
	{
		ID: "hyundai-elantra", Name: "2014 Hyundai Elantra (MD)", Family: "hyundai-elantra", Year: 2014, Powertrain: Gas,
		Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
		Plan: elantraPlan,
		Note: "protocol, VIN and the supported-PID lists verified on the car (OBD-NOTES.md 11.4, 2026-12-06); values not yet checked on a drive; voltage thresholds are a guess; no odometer source",
	},
	{
		ID: "buick-encore", Name: "2018 Buick Encore Essence (1.4 L turbo)", Family: "buick-encore", Year: 2018, Powertrain: Gas,
		Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
		Plan: encorePlan,
		Note: "unverified, and not started: nothing captured from this car yet",
	},
	{
		ID: "hyundai-elantra", Name: "2014 Hyundai Elantra", Family: "hyundai-elantra", Year: 2014, Powertrain: Gas,
		Init: initCAN11, VoltsLow: 12.25, VoltsHigh: 13.5,
		Plan: gasPlan,
		Note: "unverified: first driven 2026-12-06 with the phone logger; the gas plan's standard PIDs are assumed, protocol (CAN 11/500) is a guess, and there is no odometer source",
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

// Get returns a profile by ID; blank means Default.
func Get(id string) (Profile, error) {
	if id == "" {
		id = Default
	}
	for _, p := range all {
		if p.ID == id {
			return p, nil
		}
	}
	return Profile{}, fmt.Errorf("unknown vehicle profile %q (known: %s)", id, strings.Join(IDs(), ", "))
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
