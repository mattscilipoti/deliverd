// Seed data for development: example saved loads that a development run (devmode.go) starts with, so every screen
// has something to show. They are written into loadcheck/devdata the first time that folder is empty, never into
// real data and never into a -dir folder. Sizes are for the 2013 Prius v, rear seats down: a 89 × 42 × 31 in box
// and a 915 lb limit shared with a 175 lb driver, so 740 lb of cargo.

package main

// SeedLoads are the example loads, in the order they are written (the last written is listed first).
var SeedLoads = []struct {
	Name string
	Sets []ItemSet
}{
	{"1 Almost empty", []ItemSet{
		{Qty: 1, Weight: 6, Dims: Dims{L: 16, W: 12, H: 10}},
	}},
	{"2 Grocery run", []ItemSet{
		{Qty: 6, Weight: 18, Dims: Dims{L: 18, W: 14, H: 12}},
		{Qty: 2, Weight: 30, Dims: Dims{L: 24, W: 16, H: 16}},
		{Qty: 1, Weight: 9, Dims: Dims{L: 20, W: 20, H: 6}},
	}},
	{"3 Full - two big crates", []ItemSet{
		// Two 44 in slices of the 89 in length tile the box to within an inch: 99% of its volume, 150 lb.
		{Qty: 2, Weight: 75, Dims: Dims{L: 44, W: 42, H: 31}},
	}},
	{"4 Heavy - tile bags", []ItemSet{
		// Little volume (about 14% of the box) but 800 lb: over the 740 lb cargo limit.
		{Qty: 16, Weight: 50, Dims: Dims{L: 24, W: 16, H: 4}},
	}},
	{"5 Irregular shapes", []ItemSet{
		{Qty: 1, Weight: 28, Dims: Dims{L: 72, W: 12, H: 3}},  // ladder
		{Qty: 2, Weight: 9, Dims: Dims{L: 84, W: 4, H: 4}},    // pipes
		{Qty: 1, Weight: 40, Dims: Dims{L: 48, W: 30, H: 1}},  // glass panel
		{Qty: 1, Weight: 15, Dims: Dims{L: 20, W: 20, H: 20}}, // cube
		{Qty: 3, Weight: 4, Dims: Dims{L: 30, W: 10, H: 2}},   // planks
	}},
	{"6 Edge - near max size", []ItemSet{
		// Each side is within an inch of the box, so it fits only lying one way.
		{Qty: 1, Weight: 110, Dims: Dims{L: 88.5, W: 41.5, H: 30.5}},
	}},
	{"7 Edge - too big", []ItemSet{
		// A 4 × 8 ft plywood sheet is longer than the box and wider than it: does not fit at all.
		{Qty: 1, Weight: 57, Dims: Dims{L: 96, W: 48, H: 0.75}},
		{Qty: 2, Weight: 20, Dims: Dims{L: 30, W: 20, H: 12}},
	}},
	{"8 Edge - volume fits, packer fails", []ItemSet{
		// Four 22 in slices of the 89 in length tile the box to within an inch (98% of its volume, 240 lb), but the
		// packer's first pass places only two of them. A real fit that the checker can't prove; try s on the layout screen.
		{Qty: 4, Weight: 60, Dims: Dims{L: 22, W: 42, H: 31}},
	}},
}

// SeedDev writes the example loads into an empty store and reports how many it wrote.
func SeedDev(s Store) (int, error) {
	if names, err := s.List(); err != nil || len(names) > 0 {
		return 0, err
	}
	for i, l := range SeedLoads {
		if err := s.Save(l.Name, l.Sets); err != nil {
			return i, err
		}
	}
	return len(SeedLoads), nil
}
