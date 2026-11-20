package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

type fakeSpecs struct {
	models map[string][]string
	err    error
	calls  []string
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
	if _, ok := msg.(modelsMsg); !ok {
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
	if len(fake.calls) != 1 {
		t.Errorf("asked again: %v", fake.calls)
	}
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
