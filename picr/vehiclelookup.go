// The model lookup for the Vehicles screen: once a year and a make are typed, NHTSA's vPIC service (a free US government
// service, no key) is asked which models that make sold that year, so the model can be checked and offered. It knows nothing of
// cargo boxes or payloads, so those are always typed. Nothing about you is sent: a plain GET with the make and the year and a
// generic agent name. The result is only a hint; it never fills in or changes a typed value, and a failure is one quiet line.
// The powertrain (gas, hybrid, plug-in) cannot narrow NHTSA's models; it picks which fueleconomy.gov ratings the EPA mpg uses.

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"deliverd/common/vehicle"
	tea "github.com/charmbracelet/bubbletea"
)

// vpicModelsURL is a variable so tests can point it at a fake server: the make and the year go in.
var vpicModelsURL = "https://vpic.nhtsa.dot.gov/api/vehicles/GetModelsForMakeYear/make/%s/modelyear/%d?format=json"

// fuelEconomyURL is the base of fueleconomy.gov's free web service (EPA and DOE; no key), a variable so tests can fake it.
var fuelEconomyURL = "https://www.fueleconomy.gov/ws/rest"

// Specs says which models a make sold in a year, and the EPA's combined mpg for a year, make, model and powertrain; nil in a
// model turns the lookup off, and tests give it a fake. EPAMPG is 0 with no error when the service has no such vehicle; fuel is
// the grade the EPA lists for it, "regular" or "premium", or "" when it has none of those. powertrain ("gas", "hybrid",
// "plug-in", or "" for any) keeps only the ratings of that kind: NHTSA's model list has no powertrain (a Camry is a Camry), but
// fueleconomy.gov rates each kind apart, and a median over a gas and a hybrid Camry is neither.
type Specs interface {
	Models(ctx context.Context, maker string, year int) ([]string, error)
	EPAMPG(ctx context.Context, maker, model string, year int, powertrain string) (mpg float64, fuel string, err error)
}

// VPIC is Specs over NHTSA's vPIC service.
type VPIC struct{ Client *http.Client }

func (v VPIC) Models(ctx context.Context, maker string, year int) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf(vpicModelsURL, url.PathEscape(maker), year), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "picr-vehicle-lookup")
	c := v.Client
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("NHTSA answered %d", resp.StatusCode)
	}
	var out struct {
		Results []struct {
			Model string `json:"Model_Name"`
		} `json:"Results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 5<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("NHTSA's answer was not understood: %w", err)
	}
	seen, models := map[string]bool{}, []string{}
	for _, r := range out.Results {
		if name := strings.TrimSpace(r.Model); name != "" && !seen[strings.ToLower(name)] {
			seen[strings.ToLower(name)] = true
			models = append(models, name)
		}
	}
	sort.Strings(models)
	return models, nil
}

// getJSON fetches a fueleconomy.gov address as JSON into out.
func (v VPIC) getJSON(ctx context.Context, addr string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "picr-vehicle-lookup")
	req.Header.Set("Accept", "application/json")
	c := v.Client
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fueleconomy.gov answered %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 5<<20)).Decode(out); err != nil {
		return fmt.Errorf("fueleconomy.gov's answer was not understood: %w", err)
	}
	return nil
}

// menuItems is fueleconomy.gov's list of choices, which it sends as an array, or as a lone object when there is just one.
type menuItems []struct {
	Text  string `json:"text"`
	Value string `json:"value"`
}

func (m *menuItems) UnmarshalJSON(data []byte) error {
	type item = struct {
		Text  string `json:"text"`
		Value string `json:"value"`
	}
	var many []item
	if err := json.Unmarshal(data, &many); err == nil {
		*m = many
		return nil
	}
	var one item
	if err := json.Unmarshal(data, &one); err != nil {
		return err
	}
	*m = menuItems{one}
	return nil
}

// EPAMPG is the EPA's combined mpg for the year, make and model from fueleconomy.gov: the models it lists for that make and
// year that match the typed one (MX-5 for Miata), each one's variants, and the median of their combined ratings, to a tenth.
// With a powertrain only the variants of that kind count (see atvMatches). Nothing about you is sent: the year, the make and the
// model. 0 and no error when nothing matches.
func (v VPIC) EPAMPG(ctx context.Context, maker, model string, year int, powertrain string) (float64, string, error) {
	var menu struct {
		Items menuItems `json:"menuItem"`
	}
	q := url.Values{"year": {strconv.Itoa(year)}, "make": {maker}}
	if err := v.getJSON(ctx, fuelEconomyURL+"/vehicle/menu/model?"+q.Encode(), &menu); err != nil {
		return 0, "", err
	}
	var listed []string
	for _, it := range menu.Items {
		listed = append(listed, it.Text)
	}
	var ratings []float64
	var premium, regular int // the variants that take each grade
	for _, name := range matchFuelModels(listed, model) {
		var opts struct {
			Items menuItems `json:"menuItem"`
		}
		oq := url.Values{"year": {strconv.Itoa(year)}, "make": {maker}, "model": {name}}
		if err := v.getJSON(ctx, fuelEconomyURL+"/vehicle/menu/options?"+oq.Encode(), &opts); err != nil {
			return 0, "", err
		}
		for _, o := range opts.Items {
			if len(ratings) >= 12 {
				break
			}
			var car struct {
				Comb string `json:"comb08"`
				Fuel string `json:"fuelType1"`
				ATV  string `json:"atvType"` // "Hybrid", "Plug-in Hybrid", "Diesel", "EV", "FFV"…; blank for a plain gas engine
			}
			if err := v.getJSON(ctx, fuelEconomyURL+"/vehicle/"+url.PathEscape(o.Value), &car); err != nil {
				return 0, "", err
			}
			if !atvMatches(car.ATV, car.Fuel, powertrain) {
				continue
			}
			if mpg, err := strconv.ParseFloat(strings.TrimSpace(car.Comb), 64); err == nil && mpg > 0 {
				ratings = append(ratings, mpg)
				switch low := strings.ToLower(car.Fuel); {
				case strings.Contains(low, "premium"):
					premium++
				case strings.Contains(low, "regular"):
					regular++
				}
			}
		}
	}
	if len(ratings) == 0 {
		return 0, "", nil
	}
	fuel := ""
	switch {
	case premium > 0 && premium >= regular:
		fuel = FuelPremium
	case regular > 0:
		fuel = FuelRegular
	}
	sort.Float64s(ratings)
	return math.Round(ratings[len(ratings)/2]*10) / 10, fuel, nil
}

// atvMatches is whether a fueleconomy.gov variant (its atvType and fuelType1) is of the powertrain: "hybrid" and "plug-in" match
// atvType "Hybrid" and "Plug-in Hybrid"; "gas" is a plain gasoline engine (no atvType, or a flex-fuel one), not a diesel, an
// electric or any hybrid; "" matches everything. For a plug-in the rating is the EPA's combined mpg on gasoline alone.
func atvMatches(atv, fuel, powertrain string) bool {
	atv, fuel = strings.ToLower(strings.TrimSpace(atv)), strings.ToLower(fuel)
	switch powertrain {
	case vehicle.PowertrainHybrid:
		return atv == "hybrid"
	case vehicle.PowertrainPlugIn:
		return atv == "plug-in hybrid"
	case vehicle.PowertrainGas:
		return (atv == "" || strings.HasPrefix(atv, "ffv")) && strings.Contains(fuel, "gasoline")
	}
	return true
}

// matchFuelModels are the models fueleconomy.gov lists that the typed one means: the same, one that contains it ("CX-5" for
// "CX-5 2WD" or "CX-5 4WD"), or one the typed text contains ("MX-5" in "MX-5 Miata"); "Miata" is the MX-5.
func matchFuelModels(listed []string, typed string) []string {
	typed = strings.ToLower(strings.TrimSpace(typed))
	if typed == "" {
		return nil
	}
	alias := ""
	if strings.Contains(typed, "miata") {
		alias = "mx-5"
	}
	pass := func(match func(low string) bool) []string {
		var out []string
		for _, name := range listed {
			if match(strings.ToLower(name)) {
				out = append(out, name)
			}
		}
		return out
	}
	// The nearest meaning first: the same, then ones that contain it (trim levels), and only then ones it contains (so "Prius v"
	// is not "Prius").
	for _, match := range []func(string) bool{
		func(low string) bool { return low == typed },
		func(low string) bool { return strings.Contains(low, typed) },
		func(low string) bool { return alias != "" && strings.Contains(low, alias) },
		func(low string) bool { return len(low) >= 3 && strings.Contains(typed, low) },
	} {
		if out := pass(match); len(out) > 0 {
			return out
		}
	}
	return nil
}

// modelsKey names a lookup: the make (any case) and the year.
func modelsKey(maker string, year int) string {
	return strings.ToLower(strings.TrimSpace(maker)) + "|" + strconv.Itoa(year)
}

// modelsMsg is a finished lookup.
type modelsMsg struct {
	key    string
	models []string
	err    error
}

func modelsCmd(s Specs, maker string, year int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), travelTimeout)
		defer cancel()
		models, err := s.Models(ctx, maker, year)
		return modelsMsg{key: modelsKey(maker, year), models: models, err: err}
	}
}

// lookupModels is the command that asks for the models of the form's year and make, or nil when it is off, they are not
// both typed, or the answer is already kept.
func (m *model) lookupModels() tea.Cmd {
	v := &m.vehView
	if m.specs == nil || len(v.inputs) != numVehicleFields {
		return nil
	}
	year, err := strconv.Atoi(strings.TrimSpace(v.inputs[vfYear].Value()))
	maker := strings.TrimSpace(v.inputs[vfMake].Value())
	if err != nil || year < 1900 || year > 2100 || maker == "" {
		return nil
	}
	if _, ok := m.modelCache[modelsKey(maker, year)]; ok {
		return nil
	}
	v.lookupErr = ""
	return modelsCmd(m.specs, maker, year)
}

// applyModels files a finished lookup.
func (m *model) applyModels(msg modelsMsg) {
	if msg.err != nil {
		m.vehView.lookupErr = "NHTSA lookup failed (" + msg.err.Error() + "): type the model yourself"
		return
	}
	if m.modelCache == nil {
		m.modelCache = map[string][]string{}
	}
	m.modelCache[msg.key] = msg.models
}

// epaKey names an EPA lookup: the make, the model (any case), the year and the powertrain.
func epaKey(maker, model string, year int, powertrain string) string {
	return strings.ToLower(strings.TrimSpace(maker)) + "|" + strings.ToLower(strings.TrimSpace(model)) + "|" + strconv.Itoa(year) + "|" + powertrain
}

// epaMsg is a finished EPA mpg lookup.
type epaMsg struct {
	key  string
	mpg  float64
	fuel string
	err  error
}

// epaResult is what a finished lookup kept.
type epaResult struct {
	mpg  float64
	fuel string
}

func epaCmd(s Specs, maker, model string, year int, powertrain string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*travelTimeout) // a few requests: the models, then each variant
		defer cancel()
		mpg, fuel, err := s.EPAMPG(ctx, maker, model, year, powertrain)
		return epaMsg{key: epaKey(maker, model, year, powertrain), mpg: mpg, fuel: fuel, err: err}
	}
}

// lookupEPA is the command that asks for the EPA mpg of the form's year, make and model, or nil when it is off, they are not all
// typed, or the answer is already kept (an answer already kept is filed again, in case the EPA field was cleared).
func (m *model) lookupEPA() tea.Cmd {
	v := &m.vehView
	if m.specs == nil || len(v.inputs) != numVehicleFields {
		return nil
	}
	year, err := strconv.Atoi(strings.TrimSpace(v.inputs[vfYear].Value()))
	maker, model := strings.TrimSpace(v.inputs[vfMake].Value()), strings.TrimSpace(v.inputs[vfModel].Value())
	if err != nil || year < 1900 || year > 2100 || maker == "" || model == "" {
		return nil
	}
	power, _ := vehicle.ParsePowertrain(v.inputs[vfPowertrain].Value()) // an unreadable one is refused on save; look up as "any"
	key := epaKey(maker, model, year, power)
	if r, ok := m.epaCache[key]; ok {
		m.fillEPA(r)
		return nil
	}
	v.epaNote = ""
	return epaCmd(m.specs, maker, model, year, power)
}

// fillEPA puts a found rating in the EPA field when it is empty (a typed value is never changed) and says so.
func (m *model) fillEPA(r epaResult) {
	v, mpg := &m.vehView, r.mpg
	v.epaFuel = r.fuel
	power, _ := vehicle.ParsePowertrain(v.inputs[vfPowertrain].Value())
	kind := ""
	if power != "" {
		kind = power + " "
	}
	if mpg <= 0 {
		v.epaNote = "fueleconomy.gov has no " + kind + "rating for this year, make and model: type your own mpg"
		return
	}
	if len(v.inputs) == numVehicleFields {
		// Filled when empty, or when it still holds what an earlier lookup put there (the powertrain was changed); a value you
		// typed is never changed.
		if cur := strings.TrimSpace(v.inputs[vfEPA].Value()); cur == "" || cur == v.epaFilled {
			v.inputs[vfEPA].SetValue(trimNum(mpg, 1))
			v.epaFilled = trimNum(mpg, 1)
		}
	}
	v.epaNote = fmt.Sprintf("fueleconomy.gov's combined %srating: %s mpg (used as the mpg until you type your own average)", kind, trimNum(mpg, 1))
}

// applyEPA files a finished EPA lookup.
func (m *model) applyEPA(msg epaMsg) {
	if msg.err != nil {
		m.vehView.epaNote = "fueleconomy.gov lookup failed (" + msg.err.Error() + "): type your own mpg"
		return
	}
	if m.epaCache == nil {
		m.epaCache = map[string]epaResult{}
	}
	r := epaResult{msg.mpg, msg.fuel}
	m.epaCache[msg.key] = r
	m.fillEPA(r)
}

// modelHint is the line under the vehicle form about the model: what NHTSA lists for the typed year and make, matched against
// the typed model. warn is true for a model that is not in the list. Empty when there is nothing to say.
func (m model) modelHint() (text string, warn bool) {
	v := m.vehView
	if v.lookupErr != "" {
		return v.lookupErr, true
	}
	year, err := strconv.Atoi(strings.TrimSpace(v.inputs[vfYear].Value()))
	maker := strings.TrimSpace(v.inputs[vfMake].Value())
	if err != nil || maker == "" {
		return "", false
	}
	models, ok := m.modelCache[modelsKey(maker, year)]
	if !ok {
		return "", false
	}
	where := fmt.Sprintf("%d %s", year, maker)
	if len(models) == 0 {
		return "NHTSA lists no " + where + " models: check the make and the year", true
	}
	typed := strings.ToLower(strings.TrimSpace(v.inputs[vfModel].Value()))
	var near []string
	for _, name := range models {
		switch low := strings.ToLower(name); {
		case typed != "" && low == typed:
			return "NHTSA lists " + name + " for " + where, false
		case typed != "" && strings.Contains(low, typed):
			near = append(near, name)
		}
	}
	list := func(names []string) string {
		if len(names) > 8 {
			names = append(names[:8:8], "…")
		}
		return strings.Join(names, ", ")
	}
	switch {
	case typed == "":
		return "NHTSA lists for " + where + ": " + list(models), false
	case len(near) > 0:
		return "NHTSA lists for " + where + ": " + list(near), false
	}
	return "not in NHTSA's list for " + where + " (" + list(models) + "): check the spelling, or keep it if you are sure", true
}
