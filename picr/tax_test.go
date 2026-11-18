package main

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"math"
	"strings"
	"testing"
	"time"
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
	b, seen := BasisAfterTax, map[string]bool{}
	for i := 0; i < 4; i++ {
		seen[b.String()] = true
		b = b.Next()
	}
	if len(seen) != 4 || b != BasisAfterTax {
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
	if s.FedRate != DefaultFedRate || s.StateRate != DefaultStateRate || s.CountyRate != DefaultCountyRate || s.Basis != BasisEstimate || s.Miles != MilesRoute {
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

// routeOnlySettings is DefaultSettings on the vehicle-only, route-miles basis: the one most older tests were
// written against, before the default included tax.
func routeOnlySettings() Settings {
	s := DefaultSettings()
	s.Basis = BasisRoute
	return s
}

func TestTheCostBasisAndTheMilesScopeAreTwoChoicesWithTheirOwnNames(t *testing.T) {
	want := map[CostBasis]string{BasisAfterTax: "Vehicle + tax", BasisRoute: "Vehicle", BasisEstimate: "Vehicle", BasisIRS: "IRS rate", BasisGas: "Gas only"}
	for b, name := range want {
		if b.String() != name {
			t.Errorf("%d is %q, want %q", b, b.String(), name)
		}
	}
	if DefaultBasis != BasisAfterTax || DefaultMiles != MilesRoute || DefaultSettings().BasisName() != "Vehicle + tax · route only" {
		t.Errorf("the default is %q", DefaultSettings().BasisName())
	}
	var order []string
	for b, n := BasisAfterTax, 0; n < 4; b, n = b.Next(), n+1 {
		order = append(order, b.String())
	}
	if strings.Join(order, "|") != "Vehicle + tax|Vehicle|IRS rate|Gas only" {
		t.Errorf("x order: %v", order)
	}
	s := DefaultSettings()
	var scopes []string
	for sc, n := s.Scope(), 0; n < 4; sc, n = sc.Next(), n+1 {
		scopes = append(scopes, sc.String())
	}
	if strings.Join(scopes, "|") != "route only|route + longer leg|route + from home|route + to home" {
		t.Errorf("m order: %v", scopes)
	}
	// The two are independent: x keeps the scope, m keeps the basis.
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{{Pay: 40, Miles: 20, Duration: time.Hour, Deliveries: 1}}
	m = press(m, tea.KeyEsc)
	if v := plainText(m.View()); !strings.Contains(v, "Basis(1/4), Vehicle + tax [route only]: pay - gas") {
		t.Errorf("the info line:\n%s", v)
	}
	m = typeInto(m, "m")
	if m.settings.BasisName() != "Vehicle + tax · route + longer leg" || !strings.Contains(m.status, "Miles(2/5): route + longer leg") {
		t.Errorf("after m: %q, status %q", m.settings.BasisName(), m.status)
	}
	m = typeInto(m, "m")
	m = typeInto(m, "x")
	if m.settings.BasisName() != "Vehicle · route + from home" || !strings.HasPrefix(m.status, "Basis: Vehicle · route + from home") {
		t.Errorf("after x: %q, status %q", m.settings.BasisName(), m.status)
	}
	if again := newModel(Store{Dir: m.store.Dir}); again.settings.BasisName() != "Vehicle · route + from home" {
		t.Errorf("not saved: %q", again.settings.BasisName())
	}
}

func TestAnOldSavedBasisBecomesACostBasisAndAMilesScope(t *testing.T) {
	for saved, want := range map[int]string{0: "IRS rate · route + from home", 1: "Gas only · route + from home", 2: "Vehicle · route + from home", 3: "Vehicle · route only", 4: "Vehicle + tax · route only"} {
		store := Store{Dir: t.TempDir()}
		old := fmt.Sprintf(`{"mpg":41,"gasPerGal":4,"irsPerMile":0.76,"wearPerMile":0.18,"basis":%d,"updatedAt":"2026-10-31T00:00:00Z"}`, saved)
		if err := writeFile(store.settingsPath(), old); err != nil {
			t.Fatal(err)
		}
		s, err := store.LoadSettings()
		if err != nil || s.BasisName() != want || s.Miles == MilesDefault || s.Basis == BasisRoute {
			t.Errorf("saved basis %d loads as %q (%+v), want %q; err %v", saved, s.BasisName(), s.Miles, want, err)
		}
	}
}

func TestTheMilesScopeAddsNoDriveOneDriveOrTheLongerOne(t *testing.T) {
	// 20 mi in 1 h; 8 mi in 20 m to the pickup; 12 mi in 25 m home.
	r := Route{Pay: 60, Miles: 20, Duration: time.Hour, Deliveries: 1, TravelMiles: 8, TravelDuration: 20 * time.Minute, HomeMiles: 12, HomeDuration: 25 * time.Minute}
	for _, c := range []struct {
		scope MilesScope
		miles float64
		d     time.Duration
		leg   string
	}{
		{MilesRoute, 20, time.Hour, ""},
		{MilesFrom, 28, 80 * time.Minute, "travel"},
		{MilesTo, 32, 85 * time.Minute, "drive home"},
		{MilesLonger, 32, 85 * time.Minute, "drive home"}, // 12 mi home is longer than 8 mi to the pickup
	} {
		s := routeOnlySettings()
		s.Miles = c.scope
		if _, _, leg := s.Leg(r); s.DrivenMiles(r) != c.miles || s.DrivenDuration(r) != c.d || leg != c.leg {
			t.Errorf("%v: %v mi %v %q, want %v mi %v %q", c.scope, s.DrivenMiles(r), s.DrivenDuration(r), leg, c.miles, c.d, c.leg)
		}
	}
	short := r
	short.HomeMiles, short.HomeDuration = 3, 10*time.Minute
	s := routeOnlySettings()
	s.Miles = MilesLonger
	if _, _, leg := s.Leg(short); leg != "travel" || s.DrivenMiles(short) != 28 {
		t.Errorf("the longer leg is the drive to the pickup here: %q %v", leg, s.DrivenMiles(short))
	}
	// A drive that was never looked up adds nothing.
	s.Miles = MilesTo
	if got := s.DrivenMiles(Route{Miles: 20, Duration: time.Hour}); got != 20 {
		t.Errorf("no drive home known: %v mi", got)
	}
	// The breakdown says which drive is in it.
	for scope, want := range map[MilesScope]string{
		MilesRoute: "20.0 mi route (travel of 8.0 mi not counted)", MilesFrom: "20.0 mi route + 8.0 mi travel = 28.0 mi",
		MilesTo: "20.0 mi route + 12.0 mi drive home = 32.0 mi", MilesLonger: "20.0 mi route + 12.0 mi drive home = 32.0 mi",
	} {
		s := routeOnlySettings()
		s.Miles = scope
		if got := strings.Join(breakdownLines(r, s), "\n"); !strings.Contains(got, want) {
			t.Errorf("%v: breakdown lacks %q:\n%s", scope, want, got)
		}
	}
}
