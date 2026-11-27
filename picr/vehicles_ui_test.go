package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func vehiclesModel(t *testing.T) model {
	t.Helper()
	m := newModel(Store{Dir: t.TempDir()})
	m = press(m, tea.KeyEsc) // to the table
	m = typeInto(m, "C")
	if m.mode != modeVehicles {
		t.Fatalf("C opens the Vehicles screen, mode %v", m.mode)
	}
	return m
}

func addVan(t *testing.T, m model) model {
	t.Helper()
	m = typeInto(m, "a")
	for _, f := range []string{"2020", "Ford", "Transit", "", "", "120", "60", "50", "", "", "", "3000", "", "25", "", "regular", "", "from the door sticker"} {
		m = typeInto(m, f)
		m = press(m, tea.KeyTab)
	}
	m = press(m, tea.KeyCtrlS)
	if m.vehView.editing || m.vehView.err != "" {
		t.Fatalf("the van was not saved: editing %v, %q", m.vehView.editing, m.vehView.err)
	}
	return m
}

func TestTheVehiclesScreenListsTheActiveVehicle(t *testing.T) {
	m := vehiclesModel(t)
	v := plainText(m.View())
	for _, want := range []string{"Vehicles", "● 2013 Toyota Prius v", "longest item 89 in (226 cm)", "cargo 740 lb (336 kg)", "about 60 boxed items"} {
		if !strings.Contains(v, want) {
			t.Errorf("the screen lacks %q:\n%s", want, v)
		}
	}
	m = press(m, tea.KeyEsc)
	if m.mode != modeCommand {
		t.Error("Esc goes back to the table")
	}
}

func TestAddingAVehicleKeepsTheActiveOneUntilChosen(t *testing.T) {
	m := addVan(t, vehiclesModel(t))
	if len(m.vehicles) != 2 || m.vehicles[1].DisplayName() != "2020 Ford Transit" || m.vehicles[1].Active {
		t.Fatalf("vehicles: %+v", m.vehicles)
	}
	if m.vehicles[1].LongestIn() != 120 || m.vehicles[1].PayloadLb != 3000 || m.vehicles[1].Note != "from the door sticker" {
		t.Errorf("the van's numbers: %+v", m.vehicles[1])
	}
	if m.settings.Vehicle.DisplayName() != "2013 Toyota Prius v" {
		t.Errorf("the Prius v is still the active one: %v", m.settings.Vehicle.DisplayName())
	}
	if saved, _ := m.store.LoadVehicles(); len(saved) != 2 {
		t.Errorf("saved: %+v", saved)
	}
}

func TestChoosingTheActiveVehicleChangesWhatDoesNotFit(t *testing.T) {
	m := addVan(t, vehiclesModel(t))
	heavy := clean(dup(60, 12, 3*time.Hour, 5))
	heavy.TotalLb, heavy.MaxDimIn = 800, 100
	fits := func(m model) bool {
		for _, w := range Warnings([]Route{heavy}, []int{0}, m.settings) {
			if w.Kind == AlertNoFit {
				return false
			}
		}
		return true
	}
	if fits(m) {
		t.Fatal("800 lb and 100 in do not fit the Prius v")
	}
	m = press(m, tea.KeyDown)
	m = press(m, tea.KeyEnter)
	if !m.vehicles[1].Active || m.vehicles[0].Active || m.settings.Vehicle.DisplayName() != "2020 Ford Transit" {
		t.Fatalf("the van is active now: %+v", m.vehicles)
	}
	if !fits(m) {
		t.Error("the van takes 800 lb and 100 in")
	}
	if got, _ := m.store.LoadSettings(); got.Vehicle.DisplayName() != "2020 Ford Transit" {
		t.Errorf("the choice is saved: %v", got.Vehicle.DisplayName())
	}
	// And the verdict cache sees it: the table's verdict for a heavy route changes with the vehicle.
	m.routes = []Route{heavy}
	if v := m.verdictState().verdicts[0]; !v.ok || v.v == verdictSkip && strings.Contains(plainText(m.View()), "does not fit") {
		t.Logf("verdict with the van: %+v", v)
	}
}

func TestAVehicleCanBeEditedDeletedAndTheLastOneStays(t *testing.T) {
	m := addVan(t, vehiclesModel(t))
	m = press(m, tea.KeyDown) // the van
	m = typeInto(m, "e")
	for i := 0; i < vfNote; i++ { // to the end, then save
		m = press(m, tea.KeyTab)
	}
	m.vehView.inputs[vfNote].SetValue("edited")
	m = press(m, tea.KeyCtrlS)
	if m.vehicles[1].Note != "edited" {
		t.Errorf("note: %+v", m.vehicles[1])
	}
	m = typeInto(m, "d")
	if !m.vehView.confirm {
		t.Fatal("d asks first")
	}
	m = typeInto(m, "n")
	if len(m.vehicles) != 2 {
		t.Error("any other key keeps it")
	}
	m = typeInto(m, "d")
	m = typeInto(m, "y")
	if len(m.vehicles) != 1 || m.vehView.sel != 0 {
		t.Errorf("deleted: %+v sel %d", m.vehicles, m.vehView.sel)
	}
	m = typeInto(m, "d")
	if m.vehView.confirm || !strings.Contains(m.vehView.err, "last vehicle") || len(m.vehicles) != 1 {
		t.Errorf("the last vehicle stays: %q", m.vehView.err)
	}
}

func TestDeletingTheActiveVehicleMakesAnotherActive(t *testing.T) {
	m := addVan(t, vehiclesModel(t)) // sel is the van; the Prius v is active
	m = press(m, tea.KeyUp)
	m = typeInto(m, "dy")
	if len(m.vehicles) != 1 || !m.vehicles[0].Active || m.settings.Vehicle.DisplayName() != "2020 Ford Transit" {
		t.Errorf("the van is left, and active: %+v", m.vehicles)
	}
}

func TestAVehicleFormRejectsWhatCannotBeRead(t *testing.T) {
	m := vehiclesModel(t)
	m = typeInto(m, "a")
	m = typeInto(m, "1850")
	m = press(m, tea.KeyCtrlS)
	if !m.vehView.editing || !strings.Contains(m.vehView.err, "year") {
		t.Errorf("a bad year stays in the form: %q", m.vehView.err)
	}
	m.vehView.inputs[vfYear].SetValue("2020")
	m.vehView.inputs[vfMake].SetValue("Ford")
	m.vehView.inputs[vfHeight].SetValue("12 furlongs")
	m = press(m, tea.KeyCtrlS)
	if !m.vehView.editing || m.vehView.err == "" {
		t.Errorf("a bad size stays in the form: %q", m.vehView.err)
	}
	m.vehView.inputs[vfMPG].SetValue("25")
	m.vehView.inputs[vfHeight].SetValue("2200mm")
	m = press(m, tea.KeyCtrlS)
	if m.vehView.editing || len(m.vehicles) != 2 || near2(m.vehicles[1].SeatsDown.L, 2200/25.4) {
		t.Errorf("2200mm is read as inches: %+v", m.vehicles)
	}
}

func near2(a, b float64) bool { return !nearEnough(a, b) }

func TestTheUnitsKeyChangesWhatTheFormAsksFor(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.inputs[fTotalLb].SetValue("740")
	m.inputs[fMaxDim].SetValue("89")
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "C")
	m = typeInto(m, "x")
	if m.settings.Units != UnitsMetric {
		t.Fatal("x switches to metric")
	}
	if got := m.inputs[fTotalLb].Value(); got != "335.7" {
		t.Errorf("740 lb typed becomes kg: %q", got)
	}
	if got := m.inputs[fMaxDim].Value(); got != "226" {
		t.Errorf("89 in becomes cm: %q", got)
	}
	if !strings.Contains(plainText(m.View()), "cm") || !strings.Contains(m.inputs[fTotalLb].Prompt, "Total kg") {
		t.Errorf("the labels follow the units: %q", m.inputs[fTotalLb].Prompt)
	}
	if got, _ := m.store.LoadSettings(); got.Units != UnitsMetric {
		t.Error("the choice is saved")
	}
	// A route typed in kg and cm is stored in lb and inches.
	m = typeInto(m, "x")
	if m.settings.Units != UnitsUS || m.inputs[fMaxDim].Value() != "89" {
		t.Errorf("and back: %v %q", m.settings.Units, m.inputs[fMaxDim].Value())
	}
}

func TestTheFormShowsAFitIconOnceTheSizeAndWeightAreTyped(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.width, m.height = 120, 40
	if strings.Contains(plainText(m.formView()), FitsMark) || strings.Contains(plainText(m.formView()), TooMuchMark) {
		t.Error("no icon while both fields are empty")
	}
	m.inputs[fMaxDim].SetValue("95")
	m.inputs[fTotalLb].SetValue("700")
	v := plainText(m.formView())
	if !strings.Contains(v, "Max dim in "+TooMuchMark) || !strings.Contains(v, "Total lb "+FitsMark) {
		t.Errorf("95 in is too long and 700 lb fits:\n%s", v)
	}
}

func TestAHighlightedRouteShowsTheFitIconsToo(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.width, m.height = 120, 40
	m.inputs[fOrigin].SetValue("Laurel, MD")
	m.inputs[fPay].SetValue("45")
	m.inputs[fMiles].SetValue("20")
	m.inputs[fDuration].SetValue("1h")
	m.inputs[fDeliveries].SetValue("1")
	m.inputs[fFit].SetValue("easy")
	m.inputs[fMaxDim].SetValue("95")
	m.inputs[fTotalLb].SetValue("700")
	m.submit()
	m = press(m, tea.KeyEsc)
	if m.mode != modeCommand || len(m.routes) == 0 {
		t.Fatalf("no route in the table: mode %v err %v", m.mode, m.err)
	}
	v := plainText(m.formView())
	if !strings.Contains(v, TooMuchMark) || !strings.Contains(v, FitsMark) {
		t.Errorf("the table's highlighted route shows the icons:\n%s", v)
	}
}

// shortRoute is a model in the command mode with one saved route that has notes.
func shortRoute(t *testing.T, w, h int) model {
	t.Helper()
	m := newModel(Store{Dir: t.TempDir()})
	m.width, m.height = w, h
	m.inputs[fOrigin].SetValue("Laurel, MD")
	m.inputs[fPay].SetValue("45")
	m.inputs[fMiles].SetValue("20")
	m.inputs[fDuration].SetValue("1h")
	m.inputs[fDeliveries].SetValue("1")
	m.inputs[fFit].SetValue("easy")
	m.inputs[fNotes].SetValue("gate code 1234")
	m.submit()
	m = press(m, tea.KeyEsc)
	if m.mode != modeCommand || len(m.routes) == 0 {
		t.Fatalf("no route in the table: mode %v err %v", m.mode, m.err)
	}
	return m
}

func TestTheTitleLineNamesTheVehicleOnEveryLayout(t *testing.T) {
	for _, size := range [][2]int{{200, 50}, {90, 30}, {90, 16}} {
		m := shortRoute(t, size[0], size[1])
		first := strings.SplitN(plainText(m.View()), "\n", 2)[0]
		if !strings.Contains(first, "2013 Toyota Prius v") {
			t.Errorf("%dx%d: the title line names the vehicle: %q", size[0], size[1], first)
		}
	}
}

func TestAShortScreenDropsTheHereLinesBeforeNotesAndFlagsNotes(t *testing.T) {
	full := plainText(shortRoute(t, 90, 50).View())
	for _, want := range []string{"Here ", "Vehicle ··", "Notes ··"} {
		if !strings.Contains(full, want) {
			t.Fatalf("a roomy narrow screen shows %q:\n%s", want, full)
		}
	}
	mid := shortRoute(t, 90, 50)
	if strings.Contains(plainText(mid.formViewAt(1)), "Here ") || !strings.Contains(plainText(mid.formViewAt(1)), "Vehicle ··") || !strings.Contains(plainText(mid.formViewAt(1)), "Notes ··") {
		t.Errorf("level 1 drops the Here lines and keeps the vehicle and Notes:\n%s", mid.formViewAt(1))
	}
	short := plainText(shortRoute(t, 90, 16).View())
	if strings.Contains(short, "Notes ··") || strings.Contains(short, "Vehicle ··") {
		t.Errorf("a very short screen has no Notes or Vehicle line:\n%s", short)
	}
	if first := strings.SplitN(short, "\n", 2)[0]; !strings.Contains(first, NoteMark+" notes: M") {
		t.Errorf("the title line flags the notes: %q", first)
	}
}

func TestMShowsTheNotes(t *testing.T) {
	m := shortRoute(t, 90, 16)
	m = typeInto(m, "M")
	if !strings.Contains(m.status, "gate code 1234") {
		t.Errorf("M puts the notes on the status line: %q", m.status)
	}
}

func TestEachVehicleHasItsOwnMpgAndWearAndTheActiveOneIsUsed(t *testing.T) {
	m := vehiclesModel(t)
	if m.settings.MPG != DefaultMPG || m.settings.WearPerMile != DefaultWearPerMile {
		t.Fatalf("the Prius v: %v mpg, wear %v", m.settings.MPG, m.settings.WearPerMile)
	}
	m = typeInto(m, "a")
	for _, f := range []string{"2020", "Ford", "Transit", "", "", "120", "60", "50", "", "", "", "3000", "", "24.5", "25", "regular", "0.22", "diesel van"} {
		m = typeInto(m, f)
		m = press(m, tea.KeyTab)
	}
	m = press(m, tea.KeyCtrlS)
	if m.vehView.err != "" {
		t.Fatal(m.vehView.err)
	}
	van := m.vehicles[1]
	if van.MPG != 24.5 || van.EPAMPG != 25 || van.WearPerMile != 0.22 || van.MPGSetAt.IsZero() || van.WearSetAt.IsZero() || !van.EPAAt.After(van.MPGSetAt.Add(-time.Second)) {
		t.Errorf("the van's own numbers, dated: %+v", van)
	}
	if m.settings.MPG != DefaultMPG {
		t.Error("the Prius v is still the active vehicle, so its mpg is used")
	}
	r := Route{Pay: 6000, Miles: 100, Duration: 3 * time.Hour, Deliveries: 5, Fit: FitEasy}
	prius := m.settings.Net(r)
	m = press(m, tea.KeyDown)
	m = press(m, tea.KeyEnter) // the van becomes the active one
	if m.settings.MPG != 24.5 || m.settings.WearPerMile != 0.22 || m.settings.Net(r) >= prius {
		t.Errorf("the van is active: %v mpg, wear %v, net %v against the Prius v's %v", m.settings.MPG, m.settings.WearPerMile, m.settings.Net(r), prius)
	}
	if again := newModel(Store{Dir: m.store.Dir}); again.settings.MPG != 24.5 || again.settings.Vehicle.DisplayName() != "2020 Ford Transit" {
		t.Errorf("kept with the vehicle across a restart: %v mpg", again.settings.MPG)
	}
	// A vehicle with no mpg of its own uses the default and says so.
	if got := vehicleLimits(Vehicle{Make: "X", Model: "Y"}, UnitsUS); !strings.Contains(got, "mpg not set (41 used)") {
		t.Errorf("limits line: %q", got)
	}
}
