// The model lookup for the Vehicles screen: once a year and a make are typed, NHTSA's vPIC service (a free US government
// service, no key) is asked which models that make sold that year, so the model can be checked and offered. It knows nothing of
// cargo boxes or payloads, so those are always typed. Nothing about you is sent: a plain GET with the make and the year and a
// generic agent name. The result is only a hint; it never fills in or changes a typed value, and a failure is one quiet line.

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// vpicModelsURL is a variable so tests can point it at a fake server: the make and the year go in.
var vpicModelsURL = "https://vpic.nhtsa.dot.gov/api/vehicles/GetModelsForMakeYear/make/%s/modelyear/%d?format=json"

// Specs says which models a make sold in a year; nil in a model turns the lookup off, and tests give it a fake.
type Specs interface {
	Models(ctx context.Context, maker string, year int) ([]string, error)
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
