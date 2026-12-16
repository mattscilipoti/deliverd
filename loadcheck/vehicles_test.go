package main

import (
	"math"
	"path/filepath"
	"strings"
	"testing"

	"deliverd/common/vehicle"
)

// The estimated seats-down box should land close to the listed volume, so the
// default can't silently drift from the figure Toyota publishes.
func TestPresetsMatchListedVolume(t *testing.T) {
	for _, v := range Vehicles {
		for _, down := range []bool{false, true} {
			c := v.Cargo(down)
			boxFt3 := c.Volume() / cubicInchesPerCubicFoot
			listed := v.Listed(down)
			if c.Estimated && math.Abs(boxFt3-listed)/listed > 0.02 {
				t.Errorf("%s %s: estimated box %.1f ft³ is not within 2%% of listed %.1f ft³",
					v.Name, seatsLabel(down), boxFt3, listed)
			}
			if boxFt3 > listed*1.02 {
				t.Errorf("%s %s: box %.1f ft³ exceeds listed %.1f ft³", v.Name, seatsLabel(down), boxFt3, listed)
			}
		}
	}
}

func TestDefaultIsPriusVSeatsDown(t *testing.T) {
	m := newModel(options{seatsDown: true, merge: true})
	want := Vehicles[0].SeatsDown.Dims
	if m.load.Space != want || m.custom {
		t.Errorf("Space=%v custom=%v, want %v preset", m.load.Space, m.custom, want)
	}
	if !strings.Contains(Vehicles[0].Name, "2013 Toyota Prius v") {
		t.Errorf("default vehicle = %q", Vehicles[0].Name)
	}
}

func TestToggleSeats(t *testing.T) {
	m := press(newTestModel(true), "esc", "r")
	if m.seatsDown || m.load.Space != Vehicles[0].SeatsUp.Dims {
		t.Errorf("seatsDown=%v Space=%v, want seats-up preset", m.seatsDown, m.load.Space)
	}
	m = press(m, "r")
	if !m.seatsDown || m.load.Space != Vehicles[0].SeatsDown.Dims {
		t.Errorf("seatsDown=%v Space=%v, want seats-down preset", m.seatsDown, m.load.Space)
	}
}

func TestOverrideAndReset(t *testing.T) {
	m := newModel(options{seatsDown: true, merge: true, override: Dims{L: 50}})
	if !m.custom || m.load.Space.L != 50 || m.load.Space.W != Vehicles[0].SeatsDown.W {
		t.Errorf("Space=%v custom=%v, want only length overridden", m.load.Space, m.custom)
	}
	// Choosing a seat configuration goes back to the vehicle preset.
	m = press(m, "esc", "r", "r")
	if m.custom || m.load.Space != Vehicles[0].SeatsDown.Dims {
		t.Errorf("Space=%v custom=%v, want preset restored", m.load.Space, m.custom)
	}
}

func TestViewNamesVehicleAndListedVolume(t *testing.T) {
	v := newTestModel(true).View()
	for _, want := range []string{"2013 Toyota Prius v", "rear seats down", "estimated", "67.3 ft³"} {
		if !strings.Contains(v, want) {
			t.Errorf("view missing %q", want)
		}
	}
}

func TestSharedVehiclesFileFeedsTheList(t *testing.T) {
	saved := Vehicles
	t.Cleanup(func() { Vehicles = saved })
	dir := t.TempDir()
	van := vehicle.Vehicle{Make: "Ford", Model: "Transit", SeatsDown: vehicle.Cargo{L: 120, W: 60, H: 50}, PayloadLb: 1500, Active: true}
	nobox := vehicle.Vehicle{Make: "Bike"}
	if err := vehicle.Save(filepath.Join(dir, vehicle.FileName), []vehicle.Vehicle{van, vehicle.Default(), nobox}); err != nil {
		t.Fatal(err)
	}
	if err := UseSharedVehicles(dir); err != nil {
		t.Fatal(err)
	}
	if len(Vehicles) != 2 || Vehicles[0].Name != "Ford Transit" || Vehicles[1].SeatsUp.L != 38 {
		t.Fatalf("active first, the boxless one left out: %+v", Vehicles)
	}
	if v := Vehicles[0]; v.SeatsUp.Dims != v.SeatsDown.Dims || !v.SeatsUp.Estimated {
		t.Errorf("no seats-up box recorded: the seats-down box stands in, marked as such: %+v", v.SeatsUp)
	}
	if got := Vehicles[0].describe(true); strings.Contains(got, "lists") {
		t.Errorf("no listed volume, so none is claimed: %q", got)
	}
}

func TestVehiclesWithoutABoxAreNamedNotSilentlyDropped(t *testing.T) {
	saved, savedHidden := Vehicles, HiddenVehicles
	t.Cleanup(func() { Vehicles, HiddenVehicles = saved, savedHidden })
	dir := t.TempDir()
	nobox := vehicle.Vehicle{Make: "Mazda", Model: "3", Active: true} // the active one has no box either
	van := vehicle.Vehicle{Make: "Ford", Model: "Transit", SeatsDown: vehicle.Cargo{L: 120, W: 60, H: 50}}
	gone := vehicle.Vehicle{Make: "Old", Model: "Car", Deleted: true}
	if err := vehicle.Save(filepath.Join(dir, vehicle.FileName), []vehicle.Vehicle{nobox, van, gone, {Make: "Bike"}}); err != nil {
		t.Fatal(err)
	}
	if err := UseSharedVehicles(dir); err != nil {
		t.Fatal(err)
	}
	if len(Vehicles) != 1 || Vehicles[0].Name != "Ford Transit" {
		t.Errorf("only the one with a box is listed: %+v", Vehicles)
	}
	if len(HiddenVehicles) != 2 || HiddenVehicles[0] != "Mazda 3" || HiddenVehicles[1] != "Bike" {
		t.Errorf("each hidden vehicle is named once, and a deleted one is not hidden but gone: %v", HiddenVehicles)
	}
	m := startModel(options{})
	if v := m.View(); !strings.Contains(v, "2 vehicle(s) not listed, no cargo box: Mazda 3, Bike") {
		t.Errorf("the screen says which are missing:\n%s", v)
	}
}
