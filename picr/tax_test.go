package main

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 0.005 }

// A $100 route of 50 miles at the IRS 76c: the deduction is $38 and the profit $62, worked by hand:
// SE = 62 x 0.9235 x 0.153 = 8.76; income = 62 - 8.76/2 = 57.62; fed = 57.62 x 0.8 x 0.12 = 5.53;
// state = 57.62 x 0.0475 = 2.74; county = 57.62 x 0.027 = 1.56.
func TestTaxWorkedByHand(t *testing.T) {
	s := DefaultSettings()
	tx := s.Tax(Route{Pay: 100, Miles: 50})
	for name, p := range map[string][2]float64{
		"deduction": {tx.Deduction, 38}, "profit": {tx.Profit, 62}, "se": {tx.SE, 8.76},
		"fed": {tx.Fed, 5.53}, "state": {tx.State, 2.74}, "county": {tx.County, 1.56}, "total": {tx.Total(), 18.58},
	} {
		if !near(p[0], p[1]) {
			t.Errorf("%s = %.4f, want %.2f", name, p[0], p[1])
		}
	}
}

func TestTaxIsZeroWhenTheMileageDeductionIsMoreThanThePay(t *testing.T) {
	tx := DefaultSettings().Tax(Route{Pay: 30, Miles: 60}) // deduction $45.60
	if tx.Total() != 0 || tx.Profit != 0 || tx.Rate() != 0 {
		t.Errorf("tax = %+v, want none", tx)
	}
}

func TestAfterTaxBasisSubtractsTheTax(t *testing.T) {
	s := DefaultSettings()
	r := Route{Pay: 100, Miles: 50, Duration: 2 * 3600e9, TravelMiles: 30}
	s.Basis = BasisRoute
	route := s.Net(r)
	s.Basis = BasisAfterTax
	if got, want := s.Net(r), route-s.Tax(r).Total(); !near(got, want) {
		t.Errorf("after-tax net %.2f, want route net %.2f less tax = %.2f", got, route, want)
	}
	if s.CountsTravel() {
		t.Error("the after-tax basis counts travel")
	}
}

func TestBasisCycleReachesAfterTaxAndComesBack(t *testing.T) {
	b, seen := BasisRoute, map[CostBasis]bool{}
	for i := 0; i < 5; i++ {
		seen[b] = true
		b = b.Next()
	}
	if len(seen) != 5 || b != BasisRoute || !seen[BasisAfterTax] {
		t.Errorf("cycle visited %v and ended at %v", seen, b)
	}
}

func TestOldSettingsFileGetsTheTaxDefaults(t *testing.T) {
	dir := t.TempDir()
	store := Store{Dir: dir}
	old := `{"mpg":41,"gasPerGal":4,"irsPerMile":0.76,"wearPerMile":0.18,"basis":3,"updatedAt":"2026-10-31T00:00:00Z"}`
	if err := writeFile(store.settingsPath(), old); err != nil {
		t.Fatal(err)
	}
	s, err := store.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if s.FedRate != DefaultFedRate || s.StateRate != DefaultStateRate || s.CountyRate != DefaultCountyRate || s.Basis != BasisRoute {
		t.Errorf("loaded %+v", s)
	}
}

func TestBreakdownKeepsItsHeightOnTheAfterTaxBasis(t *testing.T) {
	s := DefaultSettings()
	s.Basis = BasisAfterTax
	lines := breakdownLines(Route{Pay: 100, Miles: 50, Duration: 3600e9}, s)
	if len(lines) != breakdownRows {
		t.Errorf("%d lines, want %d:\n%v", len(lines), breakdownRows, lines)
	}
}
