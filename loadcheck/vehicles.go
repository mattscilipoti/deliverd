package main

import (
	"fmt"
	"path/filepath"

	"deliverd/common/vehicle"
)

// Cargo is a usable cargo box for one seat configuration.
type Cargo struct {
	Dims
	Estimated bool   // true when derived rather than measured
	Note      string // where the dimensions come from
}

type Vehicle struct {
	Name      string
	SeatsUp   Cargo
	SeatsDown Cargo
	// Manufacturer-listed cargo volumes in ft³, shown so the box can be sanity-checked.
	ListedUpFt3, ListedDownFt3 float64
	// PayloadLb is the combined weight limit for occupants and cargo, in lb.
	PayloadLb   float64
	PayloadNote string
}

// DefaultOccupantsLb is the starting occupant weight: one driver.
const DefaultOccupantsLb = vehicle.DefaultDriverLb

func (v Vehicle) Cargo(seatsDown bool) Cargo {
	if seatsDown {
		return v.SeatsDown
	}
	return v.SeatsUp
}

func (v Vehicle) Listed(seatsDown bool) float64 {
	if seatsDown {
		return v.ListedDownFt3
	}
	return v.ListedUpFt3
}

// Vehicles is the selectable list; the first entry is the default. It starts as the 2013 Prius v and is replaced by the
// shared vehicles file (common/vehicle) when the program starts: see UseSharedVehicles.
var Vehicles = []Vehicle{fromShared(vehicle.Default())}

// fromShared is a shared vehicle as loadcheck shows it. A vehicle whose seats-up box was not recorded uses its seats-down
// box for both, and says so in the note.
func fromShared(v vehicle.Vehicle) Vehicle {
	box := func(c vehicle.Cargo) Cargo {
		return Cargo{Dims: Dims{L: c.L, W: c.W, H: c.H}, Estimated: c.Estimated, Note: c.Note}
	}
	out := Vehicle{
		Name: v.DisplayName(), SeatsUp: box(v.SeatsUp), SeatsDown: box(v.SeatsDown),
		ListedUpFt3: v.ListedUpFt3, ListedDownFt3: v.ListedDownFt3, PayloadLb: v.PayloadLb, PayloadNote: v.PayloadNote,
	}
	if v.SeatsUp.IsZero() {
		out.SeatsUp = out.SeatsDown
		out.SeatsUp.Estimated = true
		out.SeatsUp.Note = "no seats-up box is recorded for this vehicle; the seats-down box is used"
	}
	if out.PayloadNote == "" {
		out.PayloadNote = "from the vehicles file"
	}
	return out
}

// HiddenVehicles are the names of the shared vehicles left out of Vehicles because they have no cargo box (picr does not
// require one): the screen says so, so a vehicle is never missing without a reason.
var HiddenVehicles []string

// UseSharedVehicles replaces Vehicles with the shared vehicles file's (the active vehicle first, then the others; a vehicle
// with no cargo box, or one that was deleted, is left out). dir is the file's folder (vehicle.Dir). With no file the list is
// the default vehicle.
func UseSharedVehicles(dir string) error {
	list, err := vehicle.Load(filepath.Join(dir, vehicle.FileName))
	var out []Vehicle
	HiddenVehicles = nil
	seen := map[string]bool{}
	for _, v := range append([]vehicle.Vehicle{vehicle.Current(list)}, list...) { // the active vehicle first
		if v.Deleted || seen[v.ID] {
			continue
		}
		seen[v.ID] = true
		if v.SeatsDown.IsZero() {
			HiddenVehicles = append(HiddenVehicles, v.DisplayName())
			continue
		}
		out = append(out, fromShared(v))
	}
	if len(out) > 0 {
		Vehicles = out
	}
	return err
}

func seatsLabel(down bool) string {
	if down {
		return "rear seats down"
	}
	return "rear seats up"
}

func (v Vehicle) describe(seatsDown bool) string {
	c := v.Cargo(seatsDown)
	kind := "measured"
	if c.Estimated {
		kind = "estimated"
	}
	if v.Listed(seatsDown) <= 0 {
		return fmt.Sprintf("Box (%s) is %s: %s.", seatsLabel(seatsDown), kind, c.Note)
	}
	return fmt.Sprintf("The maker lists %.1f ft³ for this car (%s). Box is %s: %s.",
		v.Listed(seatsDown), seatsLabel(seatsDown), kind, c.Note)
}
