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
