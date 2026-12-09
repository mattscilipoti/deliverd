package vehicle

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNoFileIsTheDefaultVehicle(t *testing.T) {
	list, err := Load(filepath.Join(t.TempDir(), FileName))
	if err != nil || len(list) != 1 || list[0].Model != "Prius v" || !list[0].Active {
		t.Fatalf("got %+v, %v", list, err)
	}
}

func TestSaveThenLoadKeepsEverythingAndGivesIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", FileName)
	van := Vehicle{Make: "Ford", Model: "Transit", SeatsDown: Cargo{L: 120, W: 60, H: 50}, PayloadLb: 1500, VIN: "X"}
	if err := Save(path, []Vehicle{Default(), van}); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got[1].ID == "" || got[1].SeatsDown.L != 120 || got[1].VIN != "X" || got[0].SeatsUp.L != 38 {
		t.Errorf("lost fields: %+v", got)
	}
}

func TestOldPicrFileReadsAsTheSeatsDownBox(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	old := `{"vehicles":[{"make":"Ford","model":"Transit","cargoH":100,"cargoW":60,"cargoD":48,"payloadLb":1500,"active":true}]}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got[0].SeatsDown != (Cargo{L: 100, W: 60, H: 48}) || got[0].LongestIn() != 100 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestInvalidFileIsAnErrorAndFallsBackToDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	os.WriteFile(path, []byte(`{"vehicles":[{"make":"Ford","cargoH":-3}]}`), 0o644)
	got, err := Load(path)
	if err == nil || len(got) != 1 || got[0].Model != "Prius v" {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestExactlyOneActive(t *testing.T) {
	got := Normalise([]Vehicle{{Make: "A", Active: true}, {Make: "B", Active: true}, {Make: "C"}})
	n := 0
	for _, v := range got {
		if v.Active {
			n++
		}
	}
	if n != 1 || !got[0].Active || Current(got).Make != "A" {
		t.Errorf("%+v", got)
	}
}

func TestFitKeyIgnoresBoxOrderAndCargoWeightIsPayloadLessDriver(t *testing.T) {
	a := Vehicle{SeatsDown: Cargo{L: 89, W: 42, H: 31}, PayloadLb: 915}
	b := Vehicle{SeatsDown: Cargo{L: 31, W: 89, H: 42}, PayloadLb: 915, Name: "other"}
	if a.FitKey() != b.FitKey() || a.CargoLb() != 740 {
		t.Errorf("%s %s %v", a.FitKey(), b.FitKey(), a.CargoLb())
	}
}

func TestDefaultMatchesWhatPicrAndLoadcheckBothHeld(t *testing.T) {
	d := Default()
	if d.PayloadLb != 915 || d.Driver() != 175 || d.SeatsDown.Longest() != 89 || d.SeatsUp.L != 38 || d.ListedDownFt3 != 67.3 {
		t.Errorf("%+v", d)
	}
}

func TestPowertrainIsParsedAndValidated(t *testing.T) {
	for in, want := range map[string]string{"": "", " Gas ": PowertrainGas, "HEV": PowertrainHybrid, "PHEV": PowertrainPlugIn, "plug-in hybrid": PowertrainPlugIn} {
		if got, ok := ParsePowertrain(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	if _, ok := ParsePowertrain("diesel"); ok {
		t.Error("diesel is not one of the three")
	}
	if err := (Vehicle{Make: "Ford", Powertrain: "steam"}).Validate(); err == nil {
		t.Error("an unknown powertrain is refused")
	}
	if Default().Powertrain != PowertrainHybrid {
		t.Error("the Prius v is a hybrid")
	}
}
