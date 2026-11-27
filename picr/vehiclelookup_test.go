package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"deliverd/common/vehicle"

	tea "github.com/charmbracelet/bubbletea"
)

type fakeSpecs struct {
	models map[string][]string
	mpg    map[string]float64
	fuel   map[string]string
	err    error
	calls  []string
}

func (f *fakeSpecs) EPAMPG(_ context.Context, maker, model string, year int, powertrain string) (float64, string, error) {
	f.calls = append(f.calls, "epa:"+epaKey(maker, model, year, powertrain))
	return f.mpg[epaKey(maker, model, year, powertrain)], f.fuel[epaKey(maker, model, year, powertrain)], f.err
}

func (f *fakeSpecs) Models(_ context.Context, make string, year int) ([]string, error) {
	f.calls = append(f.calls, modelsKey(make, year))
	return f.models[modelsKey(make, year)], f.err
}

// run feeds a command's message back to the model, as Bubble Tea would.
func runCmd(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	if cmd == nil {
		return m
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			m = runCmd(t, m, c)
		}
		return m
	}
	_, isModels := msg.(modelsMsg)
	_, isEPA := msg.(epaMsg)
	if !isModels && !isEPA {
		return m
	}
	next, _ := m.Update(msg)
	return next.(model)
}

func keyAndRun(t *testing.T, m model, k tea.KeyMsg) model {
	t.Helper()
	next, cmd := m.Update(k)
	return runCmd(t, next.(model), cmd)
}

func TestTheModelIsCheckedAgainstNHTSAOnceYearAndMakeAreTyped(t *testing.T) {
	m := vehiclesModel(t)
	fake := &fakeSpecs{models: map[string][]string{"toyota|2013": {"Corolla", "Prius", "Prius C", "Prius V"}}}
	m.specs = fake
	m = typeInto(m, "a")
	m = typeInto(m, "2013")
	m = keyAndRun(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if len(fake.calls) != 0 {
		t.Fatalf("no make yet, so no lookup: %v", fake.calls)
	}
	m = typeInto(m, "Toyota")
	m = keyAndRun(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if len(fake.calls) != 1 || fake.calls[0] != "toyota|2013" {
		t.Fatalf("lookups: %v", fake.calls)
	}
	if hint, warn := m.modelHint(); warn || !strings.Contains(hint, "NHTSA lists for 2013 Toyota: Corolla, Prius, Prius C, Prius V") {
		t.Errorf("with no model typed, the list: %q", hint)
	}
	m = typeInto(m, "prius v") // case does not matter, and nothing typed is changed
	if hint, warn := m.modelHint(); warn || hint != "NHTSA lists Prius V for 2013 Toyota" {
		t.Errorf("a match: %q", hint)
	}
	if got := m.vehView.inputs[vfModel].Value(); got != "prius v" {
		t.Errorf("the lookup never changes what was typed: %q", got)
	}
	m.vehView.inputs[vfModel].SetValue("Pri")
	if hint, _ := m.modelHint(); !strings.Contains(hint, "Prius, Prius C, Prius V") {
		t.Errorf("a partial: the models containing it: %q", hint)
	}
	m.vehView.inputs[vfModel].SetValue("Priuss")
	if hint, warn := m.modelHint(); !warn || !strings.Contains(hint, "not in NHTSA's list for 2013 Toyota") {
		t.Errorf("a typo is flagged: %q", hint)
	}
	if !strings.Contains(plainText(m.View()), "not in NHTSA's list") {
		t.Error("the screen shows it")
	}
	// A kept answer is not asked for again, and the typo does not stop a save.
	m.vehView.focus = vfYear
	m = keyAndRun(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if models := 0; true {
		for _, c := range fake.calls {
			if !strings.HasPrefix(c, "epa:") {
				models++
			}
		}
		if models != 1 {
			t.Errorf("asked again: %v", fake.calls)
		}
	}
	m.vehView.inputs[vfMPG].SetValue("40") // the lookup found no rating for the typo: mpg is required
	m = press(m, tea.KeyCtrlS)
	if m.vehView.editing || len(m.vehicles) != 2 {
		t.Errorf("a model NHTSA does not list can still be saved: %q", m.vehView.err)
	}
}

func TestAFailedLookupIsOneQuietLine(t *testing.T) {
	m := vehiclesModel(t)
	m.specs = &fakeSpecs{err: errors.New("no network")}
	m = typeInto(m, "a")
	m = typeInto(m, "2013")
	m = keyAndRun(t, m, tea.KeyMsg{Type: tea.KeyTab})
	m = typeInto(m, "Toyota")
	m = keyAndRun(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if hint, _ := m.modelHint(); !strings.Contains(hint, "lookup failed") || !strings.Contains(hint, "type the model yourself") {
		t.Errorf("hint: %q", hint)
	}
}

func TestNoLookupWhenItIsOff(t *testing.T) {
	m := vehiclesModel(t) // specs is nil, as in every test that does not give one
	m = typeInto(m, "a")
	m = typeInto(m, "2013")
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	_ = next
	if cmd != nil {
		if _, ok := cmd().(modelsMsg); ok {
			t.Error("nothing is asked of NHTSA with the lookup off")
		}
	}
}

func TestVPICReadsTheModelsOfAMakeAndYear(t *testing.T) {
	var path, agent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, agent = r.URL.EscapedPath(), r.Header.Get("User-Agent")
		w.Write([]byte(`{"Count":4,"Results":[{"Make_Name":"TOYOTA","Model_Name":"Prius V"},{"Make_Name":"TOYOTA","Model_Name":"Corolla"},{"Make_Name":"TOYOTA","Model_Name":"corolla"},{"Make_Name":"TOYOTA","Model_Name":" "}]}`))
	}))
	defer srv.Close()
	old := vpicModelsURL
	defer func() { vpicModelsURL = old }()
	vpicModelsURL = srv.URL + "/make/%s/modelyear/%d"
	models, err := VPIC{}.Models(context.Background(), "Land Rover", 2013)
	if err != nil || strings.Join(models, ",") != "Corolla,Prius V" {
		t.Errorf("models %v, %v", models, err)
	}
	if path != "/make/Land%20Rover/modelyear/2013" || agent != "picr-vehicle-lookup" {
		t.Errorf("the request sends only the make and the year, with a generic agent: %q %q", path, agent)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", 500) }))
	defer bad.Close()
	vpicModelsURL = bad.URL + "/%s/%d"
	if _, err := (VPIC{}).Models(context.Background(), "Ford", 2020); err == nil {
		t.Error("a 500 is an error")
	}
}

func TestTheEPAMpgIsLookedUpFilledInAndMpgIsRequiredWhenNoneIsFound(t *testing.T) {
	fake := &fakeSpecs{mpg: map[string]float64{epaKey("Mazda", "Miata", 2016, ""): 26}}
	m := vehiclesModel(t)
	m.specs = fake
	m = typeInto(m, "a")
	for _, f := range []string{"2016", "Mazda", "Miata"} {
		m = typeInto(m, f)
		m = keyAndRun(t, m, tea.KeyMsg{Type: tea.KeyTab})
	}
	if got := m.vehView.inputs[vfEPA].Value(); got != "26" || !strings.Contains(m.vehView.epaNote, "26 mpg") {
		t.Fatalf("the EPA rating fills its field: %q, %q", got, m.vehView.epaNote)
	}
	m.vehView.inputs[vfHeight].SetValue("40")
	m = press(m, tea.KeyCtrlS)
	if m.vehView.editing || m.vehicles[1].MPG != 0 || m.vehicles[1].EPAMPG != 26 {
		t.Fatalf("saved with the EPA rating and no mpg of its own: %+v, %q", m.vehicles[1], m.vehView.err)
	}
	m = press(m, tea.KeyDown)
	m = press(m, tea.KeyEnter)
	if m.settings.MPG != 26 {
		t.Errorf("the EPA rating is used until you type your own: %v", m.settings.MPG)
	}
	// No rating found and none typed: mpg is required.
	m = typeInto(m, "a")
	for _, f := range []string{"2001", "Nope", "Thing"} {
		m = typeInto(m, f)
		m = keyAndRun(t, m, tea.KeyMsg{Type: tea.KeyTab})
	}
	m.vehView.inputs[vfHeight].SetValue("40")
	m = press(m, tea.KeyCtrlS)
	if !m.vehView.editing || !strings.Contains(m.vehView.err, "mpg is required") || !strings.Contains(m.vehView.epaNote, "no rating") {
		t.Errorf("mpg is required: %q / %q", m.vehView.err, m.vehView.epaNote)
	}
}

func TestMatchFuelModelsFindsTheMiataAndTrimLevels(t *testing.T) {
	listed := []string{"2", "3 4-Door", "CX-5 2WD", "CX-5 4WD", "MX-5"}
	if got := matchFuelModels(listed, "Miata"); len(got) != 1 || got[0] != "MX-5" {
		t.Errorf("Miata is the MX-5: %v", got)
	}
	if got := matchFuelModels(listed, "MX-5 Miata"); len(got) != 1 || got[0] != "MX-5" {
		t.Errorf("MX-5 Miata: %v", got)
	}
	if got := matchFuelModels(listed, "CX-5"); len(got) != 2 {
		t.Errorf("both trims: %v", got)
	}
	if got := matchFuelModels([]string{"Prius", "Prius c", "Prius v"}, "Prius v"); len(got) != 1 || got[0] != "Prius v" {
		t.Errorf("Prius v is not Prius: %v", got)
	}
	if got := matchFuelModels(listed, "Prius"); len(got) != 0 {
		t.Errorf("none: %v", got)
	}
}

func TestEPAMpgOverFueleconomyGovTakesTheMedianOfTheVariants(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/menu/model"):
			fmt.Fprint(w, `{"menuItem":[{"text":"MX-5","value":"MX-5"},{"text":"6","value":"6"}]}`)
		case strings.HasSuffix(r.URL.Path, "/menu/options") && r.URL.Query().Get("model") == "6":
			fmt.Fprint(w, `{"menuItem":{"text":"Only","value":"2"}}`) // one choice comes as an object
		case strings.HasSuffix(r.URL.Path, "/menu/options"):
			fmt.Fprint(w, `{"menuItem":[{"text":"Auto","value":"1"},{"text":"Man","value":"2"},{"text":"Other","value":"3"}]}`)
		case strings.HasSuffix(r.URL.Path, "/vehicle/1"):
			fmt.Fprint(w, `{"comb08":"25","fuelType1":"Premium Gasoline"}`)
		case strings.HasSuffix(r.URL.Path, "/vehicle/2"):
			fmt.Fprint(w, `{"comb08":"26","fuelType1":"Premium Gasoline"}`)
		case strings.HasSuffix(r.URL.Path, "/vehicle/3"):
			fmt.Fprint(w, `{"comb08":"30","fuelType1":"Regular Gasoline"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := fuelEconomyURL
	fuelEconomyURL = srv.URL + "/ws/rest"
	defer func() { fuelEconomyURL = old }()
	got, fuel, err := VPIC{}.EPAMPG(context.Background(), "Mazda", "Miata", 2016, "")
	if err != nil || got != 26 || fuel != FuelPremium {
		t.Errorf("median of 25, 26 and 30: %v, %v", got, err)
	}
	if got, _, err := (VPIC{}).EPAMPG(context.Background(), "Mazda", "Prius", 2016, ""); err != nil || got != 0 {
		t.Errorf("no such model: %v, %v", got, err)
	}
}

func TestAMenuWithOneChoiceComesAsAnObject(t *testing.T) {
	var m menuItems
	if err := json.Unmarshal([]byte(`{"text":"Only","value":"7"}`), &m); err != nil || len(m) != 1 || m[0].Value != "7" {
		t.Errorf("%v %v", m, err)
	}
	if err := json.Unmarshal([]byte(`[{"text":"A","value":"1"},{"text":"B","value":"2"}]`), &m); err != nil || len(m) != 2 {
		t.Errorf("%v %v", m, err)
	}
}

func TestTheFuelFieldSuggestsTheEPAGradeElseTheModelsAndTabTakesIt(t *testing.T) {
	fake := &fakeSpecs{mpg: map[string]float64{epaKey("Mazda", "Miata", 2012, ""): 24}, fuel: map[string]string{epaKey("Mazda", "Miata", 2012, ""): FuelPremium}}
	m := vehiclesModel(t)
	m.specs = fake
	m = typeInto(m, "a")
	for _, f := range []string{"2012", "Mazda", "Miata"} {
		m = typeInto(m, f)
		m = keyAndRun(t, m, tea.KeyMsg{Type: tea.KeyTab})
	}
	if g, src := m.fuelSuggestion(); g != FuelPremium || src != "fueleconomy.gov" {
		t.Fatalf("the EPA's grade: %q from %q", g, src)
	}
	m.vehView.focus = vfFuel
	m.vehView.inputs[vfFuel].Focus()
	if v := plainText(m.View()); !strings.Contains(v, "premium") || !strings.Contains(v, TabCue+" fueleconomy.gov") {
		t.Errorf("the suggestion shows with its source:\n%s", v)
	}
	m = press(m, tea.KeyTab)
	if m.vehView.inputs[vfFuel].Value() != FuelPremium || m.vehView.focus != vfFuel {
		t.Errorf("Tab takes it and stays: %q at %d", m.vehView.inputs[vfFuel].Value(), m.vehView.focus)
	}
	m = press(m, tea.KeyTab)
	if m.vehView.focus == vfFuel {
		t.Error("a second Tab moves on")
	}
	// Nothing from the EPA: by model.
	m2 := vehiclesModel(t)
	m2 = typeInto(m2, "a")
	m2.vehView.inputs[vfMake].SetValue("Ford")
	m2.vehView.inputs[vfModel].SetValue("Transit")
	if g, src := m2.fuelSuggestion(); g != FuelRegular || src != "by model" {
		t.Errorf("by model: %q from %q", g, src)
	}
}

func TestTypingTheFirstLetterOfTheFuelSuggestsTheGradeAndTabTakesIt(t *testing.T) {
	m := vehiclesModel(t)
	m = typeInto(m, "a")
	m.vehView.inputs[vfFuel].Focus()
	m.vehView.focus = vfFuel
	m = typeInto(m, "r")
	if s := m.vehView.inputs[vfFuel].CurrentSuggestion(); s != FuelRegular {
		t.Fatalf("r suggests %q", s)
	}
	m = press(m, tea.KeyTab)
	if m.vehView.inputs[vfFuel].Value() != FuelRegular || m.vehView.focus != vfFuel {
		t.Errorf("Tab fills it and stays: %q at %d", m.vehView.inputs[vfFuel].Value(), m.vehView.focus)
	}
	m = press(m, tea.KeyTab)
	if m.vehView.focus == vfFuel {
		t.Error("a second Tab moves on")
	}
}

// A Camry-like model sold as a gas car, a hybrid and a plug-in: without the powertrain the median mixes them; with it each is its own.
func fakeCamryServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/menu/model"):
			fmt.Fprint(w, `{"menuItem":[{"text":"Camry","value":"Camry"}]}`)
		case strings.HasSuffix(r.URL.Path, "/menu/options"):
			fmt.Fprint(w, `{"menuItem":[{"text":"gas","value":"1"},{"text":"gas ffv","value":"2"},{"text":"hybrid","value":"3"},{"text":"phev","value":"4"},{"text":"diesel","value":"5"}]}`)
		case strings.HasSuffix(r.URL.Path, "/vehicle/1"):
			fmt.Fprint(w, `{"comb08":"28","fuelType1":"Regular Gasoline","atvType":""}`)
		case strings.HasSuffix(r.URL.Path, "/vehicle/2"):
			fmt.Fprint(w, `{"comb08":"26","fuelType1":"Regular Gasoline","atvType":"FFV"}`)
		case strings.HasSuffix(r.URL.Path, "/vehicle/3"):
			fmt.Fprint(w, `{"comb08":"52","fuelType1":"Regular Gasoline","atvType":"Hybrid"}`)
		case strings.HasSuffix(r.URL.Path, "/vehicle/4"):
			fmt.Fprint(w, `{"comb08":"40","fuelType1":"Regular Gasoline","atvType":"Plug-in Hybrid"}`)
		case strings.HasSuffix(r.URL.Path, "/vehicle/5"):
			fmt.Fprint(w, `{"comb08":"35","fuelType1":"Diesel","atvType":"Diesel"}`)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestThePowertrainPicksWhichEPARatingsCount(t *testing.T) {
	srv := fakeCamryServer()
	defer srv.Close()
	old := fuelEconomyURL
	fuelEconomyURL = srv.URL + "/ws/rest"
	defer func() { fuelEconomyURL = old }()
	for power, want := range map[string]float64{"": 35, "gas": 28, "hybrid": 52, "plug-in": 40} { // any: the median of all five
		got, _, err := VPIC{}.EPAMPG(context.Background(), "Toyota", "Camry", 2020, power)
		if err != nil || got != want {
			t.Errorf("%q: %v (want %v), %v", power, got, want, err)
		}
	}
	if got, _, _ := (VPIC{}).EPAMPG(context.Background(), "Toyota", "Camry", 2020, "gas"); got == 35 {
		t.Error("a diesel and a hybrid are not counted as gas")
	}
}

func TestChangingThePowertrainReplacesTheRatingTheLookupFilledButNotOneYouTyped(t *testing.T) {
	fake := &fakeSpecs{mpg: map[string]float64{epaKey("Toyota", "Camry", 2020, ""): 35, epaKey("Toyota", "Camry", 2020, "hybrid"): 52}}
	m := vehiclesModel(t)
	m.specs = fake
	m = typeInto(m, "a")
	for _, f := range []string{"2020", "Toyota", "Camry"} {
		m = typeInto(m, f)
		m = keyAndRun(t, m, tea.KeyMsg{Type: tea.KeyTab})
	}
	if got := m.vehView.inputs[vfEPA].Value(); got != "35" {
		t.Fatalf("any powertrain: %q", got)
	}
	m = typeInto(m, "hybrid") // now on the powertrain field
	m = keyAndRun(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if got := m.vehView.inputs[vfEPA].Value(); got != "52" || !strings.Contains(m.vehView.epaNote, "hybrid rating") {
		t.Errorf("the filled rating follows the powertrain: %q, %q", got, m.vehView.epaNote)
	}
	m.vehView.inputs[vfEPA].SetValue("48") // typed by you
	m.vehView.inputs[vfPowertrain].SetValue("")
	m.fillEPA(epaResult{mpg: 35})
	if got := m.vehView.inputs[vfEPA].Value(); got != "48" {
		t.Errorf("a typed rating is never changed: %q", got)
	}
}

func TestSavingAnEditKeepsWhatTheFormDoesNotShow(t *testing.T) {
	m := vehiclesModel(t)
	old := DefaultVehicle()
	old.VIN, old.OdometerMi = "JTDZN3EU4D0000000", 123456
	in := vehicleInputs(old, UnitsUS)
	got, err := m.vehicleFromInputs(in, true, old)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != old.ID || got.SeatsUp != old.SeatsUp || got.ListedUpFt3 != 34.3 || got.PayloadNote == "" || got.VIN != old.VIN || got.Powertrain != "hybrid" || !got.SeatsDown.Estimated {
		t.Errorf("fields were lost on save: %+v", got)
	}
}

func TestTheListedVolumesAreEditedKeptAndCheckedAgainstTheBox(t *testing.T) {
	m := vehiclesModel(t)
	rav4 := Vehicle{Year: 2020, Make: "Toyota", Model: "RAV4", SeatsDown: vehicle.Cargo{L: 70, W: 45, H: 38}, PayloadLb: 1000}
	in := vehicleInputs(rav4, UnitsUS)
	in[vfMPG].SetValue("30")
	in[vfListedUp].SetValue("37.5")
	in[vfListedDown].SetValue("69.8")
	in[vfListedNote].SetValue("Toyota, 2020 RAV4, 2026-11-27")
	got, err := m.vehicleFromInputs(in, false, rav4)
	if err != nil || got.ListedUpFt3 != 37.5 || got.ListedDownFt3 != 69.8 || got.ListedNote == "" {
		t.Fatalf("%+v, %v", got, err)
	}
	m.vehView.inputs = in
	if h := m.volumeHint(); h != "" { // 70x45x38 in is 69.3 ft³, within 5% of the listed 69.8
		t.Errorf("a box close to the listed volume is not flagged: %q", h)
	}
	in[vfDepth].SetValue("20") // a box far from 69.8 ft³
	m.vehView.inputs = in
	if h := m.volumeHint(); !strings.Contains(h, "check the box") {
		t.Errorf("a box far from the listed volume is flagged: %q", h)
	}
	in[vfDepth].SetValue("38")
	in[vfHeight].SetValue("70")
	in[vfWidth].SetValue("45")
	in[vfListedDown].SetValue("69.3") // 70*45*38/1728 = 69.27
	m.vehView.inputs = in
	if h := m.volumeHint(); h != "" {
		t.Errorf("a box that agrees is not flagged: %q", h)
	}
	in[vfListedUp].SetValue("lots")
	if _, err := m.vehicleFromInputs(in, false, rav4); err == nil {
		t.Error("a volume must be a number")
	}
}
