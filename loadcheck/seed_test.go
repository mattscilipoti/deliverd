package main

import "testing"

func TestSeedLoadsAreValidAndCoverTheEdgeCases(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	n, err := SeedDev(s)
	if err != nil || n != len(SeedLoads) {
		t.Fatalf("seeded %d, %v", n, err)
	}
	if n2, _ := SeedDev(s); n2 != 0 {
		t.Error("a store with loads is not seeded again")
	}
	veh := Vehicles[0]
	space := veh.Cargo(true).Dims
	limit := veh.PayloadLb - DefaultOccupantsLb
	var over, tooBig, full, nearMax bool
	for _, l := range SeedLoads {
		sets, err := s.Load(l.Name)
		if err != nil {
			t.Fatalf("%s: %v", l.Name, err)
		}
		var vol, wt float64
		fits := true
		for _, it := range sets {
			vol += it.TotalVolume()
			wt += it.TotalWeight()
			fits = fits && FitsInside(it.Dims, space)
		}
		over = over || wt > limit
		tooBig = tooBig || !fits
		full = full || vol/space.Volume() > 0.95
		nearMax = nearMax || (len(sets) == 1 && fits && vol/space.Volume() > 0.95)
	}
	if !over || !tooBig || !full || !nearMax {
		t.Errorf("edge cases missing: overweight=%v too big=%v full=%v near max=%v", over, tooBig, full, nearMax)
	}
}
