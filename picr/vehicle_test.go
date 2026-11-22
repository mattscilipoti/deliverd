package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAVehicleIsNamedByYearMakeModelUnlessGivenAName(t *testing.T) {
	v := Vehicle{Year: 2013, Make: "Toyota", Model: "Prius v"}
	if v.DisplayName() != "2013 Toyota Prius v" {
		t.Errorf("name = %q", v.DisplayName())
	}
	v.Name = "Blue car"
	if v.DisplayName() != "Blue car" || v.DefaultName() != "2013 Toyota Prius v" {
		t.Errorf("a given name wins: %q, default %q", v.DisplayName(), v.DefaultName())
	}
	if (Vehicle{Make: "Ford"}).DisplayName() != "Ford" {
		t.Error("as many parts as there are")
	}
}

func TestTheCargoWeightIsThePayloadLessTheDriver(t *testing.T) {
	p := DefaultVehicle()
	if p.CargoLb() != 740 || p.Driver() != DefaultDriverLb || DefaultDriverLb != 175 {
		t.Errorf("the Prius v: payload 915 less the default 175 lb driver = 740, got %g (driver %g)", p.CargoLb(), p.Driver())
	}
	p.DriverLb = 240
	if p.CargoLb() != 675 {
		t.Errorf("a heavier driver: %g", p.CargoLb())
	}
	if (Vehicle{PayloadLb: 100, DriverLb: 200}).CargoLb() != 0 {
		t.Error("never negative")
	}
}

func TestTheLongestItemIsTheLongestSideOfTheBoxInAnyOrder(t *testing.T) {
	for _, v := range []Vehicle{{CargoH: 89, CargoW: 42, CargoD: 31}, {CargoH: 31, CargoW: 89, CargoD: 42}, {CargoH: 42, CargoW: 31, CargoD: 89}} {
		if v.LongestIn() != 89 {
			t.Errorf("%+v: %g", v, v.LongestIn())
		}
	}
}

func TestTheItemCountScalesWithTheBox(t *testing.T) {
	if got := DefaultVehicle().MaxItems(); got != MaxItemsInCar {
		t.Errorf("the Prius v box is the one 60 was packed for: %d", got)
	}
	if got := (Vehicle{}).MaxItems(); got != MaxItemsInCar {
		t.Errorf("no box given: %d", got)
	}
	twice := Vehicle{CargoH: 89 * 2, CargoW: 42, CargoD: 31}
	if twice.MaxItems() != 2*MaxItemsInCar {
		t.Errorf("twice the volume, twice the items: %d", twice.MaxItems())
	}
}

func TestVehicleValidation(t *testing.T) {
	for name, v := range map[string]Vehicle{
		"nothing to call it":   {},
		"negative size":        {Make: "Ford", CargoH: -1},
		"payload under driver": {Make: "Ford", PayloadLb: 150},
		"a year of 3000":       {Make: "Ford", Year: 3000},
	} {
		if v.Validate() == nil {
			t.Errorf("%s should be rejected", name)
		}
	}
	if err := DefaultVehicle().Validate(); err != nil {
		t.Error(err)
	}
	if err := (Vehicle{Name: "Mine"}).Validate(); err != nil {
		t.Errorf("a name alone is enough: %v", err)
	}
}

func nearEnough(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func TestLengthsAndWeightsReadTheirSuffixesWhateverTheUnits(t *testing.T) {
	for _, c := range []struct {
		in   string
		u    UnitSystem
		want float64
	}{
		{"34", UnitsUS, 34}, {"34in", UnitsUS, 34}, {`34"`, UnitsUS, 34}, {"34 in", UnitsMetric, 34},
		{"1500mm", UnitsUS, 1500 / 25.4}, {"150 cm", UnitsUS, 1500 / 25.4}, {"1.5m", UnitsMetric, 1500 / 25.4},
		{"150", UnitsMetric, 1500 / 25.4}, {"1,500mm", UnitsUS, 1500 / 25.4},
	} {
		got, err := ParseLength(c.in, "length", c.u)
		if err != nil || !nearEnough(got, c.want) {
			t.Errorf("ParseLength(%q, %v) = %g, %v; want %g", c.in, c.u, got, err, c.want)
		}
	}
	for _, c := range []struct {
		in   string
		u    UnitSystem
		want float64
	}{
		{"900", UnitsUS, 900}, {"900lb", UnitsMetric, 900}, {"900 lbs", UnitsUS, 900},
		{"400kg", UnitsUS, 400 / 0.45359237}, {"400", UnitsMetric, 400 / 0.45359237},
	} {
		got, err := ParseWeight(c.in, "weight", c.u)
		if err != nil || !nearEnough(got, c.want) {
			t.Errorf("ParseWeight(%q, %v) = %g, %v; want %g", c.in, c.u, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "abc", "12 furlongs", "-5", "1.2.3x"} {
		if _, err := ParseLength(bad, "length", UnitsUS); err == nil {
			t.Errorf("ParseLength(%q) should fail", bad)
		}
	}
	if _, err := ParseWeight("5 mm", "weight", UnitsUS); err == nil {
		t.Error("a length unit is not a weight")
	}
}

func TestMeasuresAreShownInBothUnitsTheChosenOneFirst(t *testing.T) {
	if got := LengthText(89, UnitsUS, false); got != "89 in (226 cm)" {
		t.Errorf("%q", got)
	}
	if got := LengthText(89, UnitsMetric, false); got != "226 cm (89 in)" {
		t.Errorf("%q", got)
	}
	if got := WeightText(740, UnitsUS, false); got != "740 lb (336 kg)" {
		t.Errorf("%q", got)
	}
	if got := WeightText(740, UnitsMetric, true); got != "336 kg" {
		t.Errorf("short leaves the other unit out: %q", got)
	}
	if LengthText(0, UnitsUS, false) != "" || WeightText(0, UnitsUS, false) != "" {
		t.Error("nothing for 0")
	}
}

func TestExactlyOneVehicleIsActive(t *testing.T) {
	list := NormaliseVehicles([]Vehicle{{Name: "a"}, {Name: "b"}})
	if !list[0].Active || list[1].Active {
		t.Errorf("none was active: the first is: %+v", list)
	}
	list = NormaliseVehicles([]Vehicle{{Name: "a", Active: true}, {Name: "b", Active: true}, {Name: "c"}})
	if !list[0].Active || list[1].Active || list[2].Active {
		t.Errorf("several were: the first is: %+v", list)
	}
	list = NormaliseVehicles([]Vehicle{{Name: "a"}, {Name: "b", Active: true}})
	if list[0].Active || !list[1].Active || ActiveVehicle(list).Name != "b" {
		t.Errorf("the one that was: %+v", list)
	}
	if list := NormaliseVehicles(nil); len(list) != 1 || list[0].DisplayName() != "2013 Toyota Prius v" || !list[0].Active {
		t.Errorf("none at all is the Prius v: %+v", list)
	}
}

func TestVehiclesAreSavedAndReadBack(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	list, err := s.LoadVehicles()
	if err != nil || len(list) != 1 || list[0].DisplayName() != "2013 Toyota Prius v" {
		t.Fatalf("no file: the default vehicle: %+v, %v", list, err)
	}
	van := Vehicle{Year: 2020, Make: "Ford", Model: "Transit", CargoH: 120, CargoW: 60, CargoD: 50, PayloadLb: 3000, DriverLb: 200, Active: true}
	list = append([]Vehicle{van}, list...)
	if err := s.SaveVehicles(list); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadVehicles()
	if err != nil || len(got) != 2 || got[0] != van || got[1].Active {
		t.Errorf("got %+v, %v", got, err)
	}
	set, err := s.LoadSettings()
	if err != nil || set.Vehicle != van {
		t.Errorf("the settings carry the active vehicle: %+v, %v", set.Vehicle, err)
	}
	if names, _ := s.List(); len(names) != 0 {
		t.Errorf("the vehicles file is not a saved set: %v", names)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, vehiclesFile), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := s.LoadVehicles(); err == nil || len(got) != 1 || got[0].DisplayName() != "2013 Toyota Prius v" {
		t.Errorf("a bad file says so and the default vehicle stands in: %+v, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, vehiclesFile), []byte(`{"vehicles":[{"make":"Ford","cargoH":-3}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadVehicles(); err == nil {
		t.Error("an invalid vehicle is refused")
	}
}

func TestAVehicleThatCannotTakeTheLoadStopsTheVerdict(t *testing.T) {
	r := clean(dup(60, 12, 3*time.Hour, 5))
	r.TotalLb = 800
	for name, s := range map[string]Settings{"Prius v": {Vehicle: DefaultVehicle()}, "van": {Vehicle: Vehicle{Make: "Ford", Model: "Transit", CargoH: 120, CargoW: 60, CargoD: 50, PayloadLb: 3000}}} {
		kinds := RowAlerts(Warnings([]Route{r}, []int{0}, s))[1]
		adv, ok := RouteAdvice(r, []Route{r}, nil, s, kinds)
		stopped := ok && adv.V == verdictSkip && len(adv.Stops) > 0
		if want := name == "Prius v"; stopped != want {
			t.Errorf("%s with 800 lb: stopped = %v (%+v), want %v", name, stopped, adv, want)
		}
		if name == "Prius v" && !strings.Contains(strings.Join(adv.Stops, " "), "does not fit") {
			t.Errorf("the reason is that it does not fit: %+v", adv.Stops)
		}
	}
}

func TestAFitOnlyCountsForTheCargoSpaceItWasJudgedFor(t *testing.T) {
	prius := DefaultVehicle()
	van := Vehicle{Make: "Ford", Model: "Transit", CargoH: 100, CargoW: 60, CargoD: 48, PayloadLb: 1500}
	twin := prius
	twin.Name, twin.CargoH, twin.CargoW, twin.CargoD = "Other badge", 31, 89, 42 // the same box in another order
	old := Route{Fit: FitNo}                                                     // saved before vehicles: judged for the Prius v
	if old.FitStale(prius) || old.FitStale(twin) || !old.FitStale(van) {
		t.Error("an old route's Fit is the Prius v's, and holds for a vehicle with the same box and weight")
	}
	got := old.ForVehicle(van)
	if got.Fit != FitUnchecked || got.FitConfirmed() || old.Fit != FitNo {
		t.Errorf("for the van the Fit is ? and unconfirmed, and the saved route is unchanged: %+v", got)
	}
	conf := Route{Fit: FitTight, FitConfirmedAt: time.Now(), FitVehicle: van.FitKey()}
	if conf.FitStale(van) || !conf.FitStale(prius) || !conf.ForVehicle(van).FitConfirmed() || conf.ForVehicle(prius).FitConfirmed() {
		t.Error("a confirmation goes stale with the Fit")
	}
	if (Route{Fit: FitNo}).FitStale(Vehicle{}) {
		t.Error("a vehicle with no numbers makes nothing stale")
	}
}

func TestSwitchingVehicleMakesAStaleNoFitUnknownAndRaisesTheFitNotKnownAlert(t *testing.T) {
	s := DefaultSettings()
	s.Vehicle = DefaultVehicle()
	r := Route{Pay: 5000, Miles: 20, Duration: time.Hour, Deliveries: 2, Fit: FitNo, PostedAt: time.Now()}
	ws := Warnings([]Route{r}, []int{0}, s)
	if !hasWarning(ws, AlertNoFit) {
		t.Fatal("a no for the Prius v does not fit it")
	}
	s.Vehicle = Vehicle{Make: "Ford", Model: "Transit", CargoH: 100, CargoW: 60, CargoD: 48, PayloadLb: 1500}
	ws = Warnings([]Route{r}, []int{0}, s)
	if hasWarning(ws, AlertNoFit) || !hasWarning(ws, AlertFitUnsure) {
		t.Errorf("for the van the Fit is not known: %+v", ws)
	}
	if got := Ranked([]Route{r, {Pay: 100, Fit: FitEasy, Duration: time.Hour}}, SortNetPerHour, Filter{}, s); len(got) == 0 || rankTier(r, s.Vehicle) != 0 {
		t.Error("the stale no no longer sinks the route")
	}
}

func hasWarning(ws []Warning, k AlertKind) bool {
	for _, w := range ws {
		if w.Kind == k {
			return true
		}
	}
	return false
}

func TestEditingARouteKeepsItsFitVehicleUnlessTheFitChanges(t *testing.T) {
	m := newModel(Store{})
	m.settings.Vehicle = Vehicle{Make: "Ford", Model: "Transit", CargoH: 100, CargoW: 60, CargoD: 48, PayloadLb: 1500}
	m.routes = []Route{{Pay: 50, Miles: 10, Duration: time.Hour, Deliveries: 2, Fit: FitNo}} // saved before vehicles
	m.editing = 0
	m.loadForm(m.routes[0])
	got, err := m.parseForm()
	if err != nil || got.FitVehicle != "" || !got.FitStale(m.settings.Vehicle) {
		t.Fatalf("an edit that leaves the Fit alone keeps it for the old vehicle: %q, %v", got.FitVehicle, err)
	}
	m.inputs[fFit].SetValue("easy")
	got, err = m.parseForm()
	if err != nil || got.FitVehicle != m.settings.Vehicle.FitKey() || got.FitStale(m.settings.Vehicle) {
		t.Errorf("a Fit typed now is for the active vehicle: %q, %v", got.FitVehicle, err)
	}
}

func TestALoadOverTheMaxDimOrTotalIsANoWhateverFitWasTyped(t *testing.T) {
	prius := DefaultVehicle()
	long := Route{Fit: FitEasy, FitConfirmedAt: time.Now(), MaxDimIn: 95}
	heavy := Route{Fit: FitUnknown, TotalLb: 800}
	for name, r := range map[string]Route{"too long": long, "too heavy": heavy} {
		if got := r.ForVehicle(prius); got.Fit != FitNo || got.FitConfirmed() {
			t.Errorf("%s: Fit %v, confirmed %v; want No, unconfirmed", name, got.Fit, got.FitConfirmed())
		}
	}
	ok := Route{Fit: FitEasy, MaxDimIn: 89, TotalLb: 740}
	if ok.ForVehicle(prius).Fit != FitEasy {
		t.Error("at the limit it fits")
	}
	s := DefaultSettings()
	s.Vehicle = prius
	if rankTier(long, prius) != 2 {
		t.Error("it sinks with the ones that do not fit")
	}
	s.Vehicle = Vehicle{CargoH: 120, CargoW: 60, CargoD: 50, PayloadLb: 1500}
	if got := long.ForVehicle(s.Vehicle); got.Fit == FitNo {
		t.Error("a bigger vehicle takes it (its Fit is for another vehicle, so ?)")
	}
}

func TestAFormOverTheMaxDimOrTotalSavesFitNoForThisVehicle(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{{Pay: 50, Miles: 10, Duration: time.Hour, Deliveries: 2, Fit: FitEasy, FitConfirmedAt: time.Now(), MaxDimIn: 95}}
	m.editing = 0
	m.loadForm(m.routes[0])
	if got := m.inputs[fFit].Value(); got != "no" {
		t.Errorf("an item over the box shows Fit no, got %q", got)
	}
	r, err := m.parseForm()
	if err != nil || r.Fit != FitNo || r.FitConfirmed() || r.FitVehicle != m.settings.Vehicle.FitKey() {
		t.Errorf("saved as no for this vehicle, the earlier easy lost: %+v, %v", r, err)
	}
	m.inputs[fFit].SetValue("easy") // typed over it: still over the limit
	if r, _ := m.parseForm(); r.Fit != FitNo {
		t.Errorf("typing easy cannot make 95 in fit an 89 in box: %v", r.Fit)
	}
}

func TestTheAlertsLineGivesTheBestPossibleNetWhenTheTimeIsTooLong(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{{Pay: 4000, Miles: 17, Duration: 3*time.Hour + 32*time.Minute, Deliveries: 1, Fit: FitEasy, PostedAt: time.Now()}}
	kinds := []AlertKind{AlertSpeed}
	best, at, ok := m.bestPossible(m.routes[0], kinds)
	if !ok || best <= m.settings.NetPerHour(m.routes[0]) {
		t.Fatalf("at 5 mph the time is 3h24m, a little better: %v %v", best, ok)
	}
	if at.Duration >= m.routes[0].Duration {
		t.Error("the route as it would be has the shorter time")
	}
	if line := plainText(m.alertsLine(m.routes[0], kinds, RowAdvice{})); !strings.Contains(line, "best possible net $") || !strings.Contains(line, "/hr ▲ (now $") && !strings.Contains(line, "/hr ► (now $") && !strings.Contains(line, "/hr ▼ (now $") {
		t.Errorf("alerts line: %q", line)
	}
	if _, _, ok := m.bestPossible(m.routes[0], nil); ok {
		t.Error("no alert, no best possible")
	}
	if line := plainText(m.alertsLine(m.routes[0], nil, RowAdvice{})); strings.Contains(line, "best possible") {
		t.Errorf("no alert: %q", line)
	}
}

func TestMultiPickupShowsNoInGrayWhenFocusedAndTabTakesIt(t *testing.T) {
	m := newModel(Store{})
	m.setFocus(fPickups)
	form := plainText(m.formView())
	line := ""
	for _, l := range strings.Split(form, "\n") {
		if strings.Contains(l, "Multi-pickup") {
			line = l
		}
	}
	if !strings.Contains(line, "n") || strings.Contains(line, "y or n") || !strings.Contains(line, TabCue) {
		t.Errorf("focused and empty: a gray n and the Tab cue: %q", line)
	}
	if m.inputs[fPickups].Value() != "" {
		t.Error("only a suggestion until Tab takes it")
	}
	if !m.acceptSuggestion() || m.inputs[fPickups].Value() != "n" {
		t.Errorf("Tab takes it: %q", m.inputs[fPickups].Value())
	}
	if m.acceptSuggestion() {
		t.Error("nothing more to take once it has a value")
	}
	if b, err := ParseBool("n", "multi-pickup"); err != nil || b {
		t.Error("n reads as no")
	}
}

func TestAVehicleThatTakesPremiumPaysTheSpreadForGas(t *testing.T) {
	miata := Vehicle{Year: 2012, Make: "Mazda", Model: "MX-5 Miata", MPG: 24}
	prius := DefaultVehicle()
	if miata.FuelGrade() != FuelPremium || prius.FuelGrade() != FuelRegular {
		t.Fatal("a Miata takes premium by model, a Prius v regular")
	}
	if (Vehicle{Make: "Mazda", Model: "Miata", Fuel: "regular"}).FuelGrade() != FuelRegular {
		t.Error("what is typed wins")
	}
	if (Vehicle{Fuel: "diesel", Make: "X"}).Validate() == nil {
		t.Error("only regular or premium")
	}
	s := DefaultSettings()
	s.GasPerGal = 4
	s.PremiumSpread = 0.8
	s.UseVehicle(prius)
	reg := s.GasCost(24) / 24 * s.MPG // $/gal
	if math.Abs(reg-4) > 1e-9 {
		t.Errorf("regular price %v", reg)
	}
	s.UseVehicle(miata)
	if math.Abs(s.PricePerGal()-4.8) > 1e-9 || math.Abs(s.GasCost(24)-4.8) > 1e-9 { // 24 mi at 24 mpg is one gallon
		t.Errorf("premium price %v, cost of one gallon %v", s.PricePerGal(), s.GasCost(24))
	}
	s.PremiumSpread = 0
	if math.Abs(s.PricePerGal()-(4+DefaultPremiumSpread)) > 1e-9 {
		t.Errorf("the default spread: %v", s.PricePerGal())
	}
}
