// Tests for the EIA gas price client (against a fake server), the state-to-region map, and the
// weekly refresh, the p key and the manual-price rule in the TUI.

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const eiaReply = `{"response":{"total":3,"data":[
 {"period":"2026-10-26","duoarea":"R1Y","area-name":"PADD 1B","product":"EPMM","product-name":"Midgrade Gasoline","value":"3.612"},
 {"period":"2026-10-26","duoarea":"R1Y","area-name":"PADD 1B","product":"EPMR","product-name":"Regular Gasoline","value":"3.149"},
 {"period":"2026-10-19","duoarea":"R1Y","area-name":"PADD 1B","product":"EPMR","product-name":"Regular Gasoline","value":"3.2"}]}}`

func fakeEIA(t *testing.T, hits *[]string) *EIA {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits = append(*hits, r.URL.Query().Get("facets[duoarea][]"))
		if r.URL.Query().Get("api_key") != "sekrit" {
			http.Error(w, "bad key", http.StatusForbidden)
			return
		}
		if r.URL.Query().Get("facets[duoarea][]") == "R1X" { // no data for this region: fall back to national
			fmt.Fprint(w, `{"response":{"data":[]}}`)
			return
		}
		fmt.Fprint(w, eiaReply)
	}))
	t.Cleanup(srv.Close)
	return &EIA{Client: srv.Client(), URL: srv.URL, Key: "sekrit"}
}

func TestEIAFetchesTheNewestRegularPriceForTheStatesRegion(t *testing.T) {
	var hits []string
	p, err := fakeEIA(t, &hits).Fetch(context.Background(), "MD")
	if err != nil || p.Dollars != 3.15 || p.Period != "2026-10-26" || p.Area != "PADD 1B" {
		t.Fatalf("price = %+v, %v; want $3.15 for PADD 1B, week of 2026-10-26", p, err)
	}
	if len(hits) != 1 || hits[0] != "R1Y" {
		t.Errorf("asked for areas %v, want [R1Y] (Maryland is PADD 1B)", hits)
	}
}

func TestEIAFallsBackToTheNationalPrice(t *testing.T) {
	var hits []string
	if _, err := fakeEIA(t, &hits).Fetch(context.Background(), "ME"); err != nil || len(hits) != 2 || hits[1] != "NUS" {
		t.Errorf("err=%v hits=%v; want R1X then NUS", err, hits)
	}
}

func TestEIAKeyIsNeverShownInAnError(t *testing.T) {
	e := &EIA{Client: &http.Client{Timeout: time.Second}, URL: "http://127.0.0.1:1/", Key: "sekrit"}
	_, err := e.Fetch(context.Background(), "MD")
	if err == nil || strings.Contains(err.Error(), "sekrit") {
		t.Errorf("err = %v; want a failure with the key scrubbed", err)
	}
	if _, err := (&EIA{}).Fetch(context.Background(), "MD"); err == nil || !strings.Contains(err.Error(), eiaKeyEnv) {
		t.Errorf("err = %v; want the way to get a key", err)
	}
	var hits []string
	bad := fakeEIA(t, &hits)
	bad.Key = "wrong"
	if _, err := bad.Fetch(context.Background(), "MD"); err == nil || strings.Contains(err.Error(), "wrong") {
		t.Errorf("err = %v", err)
	}
}

func TestEveryStateHasARegion(t *testing.T) {
	for _, code := range stateNames {
		if eiaArea(code) == "NUS" {
			t.Errorf("%s fell through to the national price", code)
		}
	}
}

type fakeGas struct {
	key   bool
	price GasPrice
	err   error
	calls int
}

func (f *fakeGas) HasKey() bool { return f.key }
func (f *fakeGas) Fetch(context.Context, string) (GasPrice, error) {
	f.calls++
	return f.price, f.err
}

func gasModel(t *testing.T, g *fakeGas) model {
	m := newModel(Store{Dir: t.TempDir()})
	m.gas = g
	m.now = func() time.Time { return time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC) }
	return m
}

func TestAutoGasRunsOnlyWithAKeyAndAStalePrice(t *testing.T) {
	g := &fakeGas{key: true, price: GasPrice{Dollars: 3.15, Area: "PADD 1B", Period: "2026-10-26"}}
	m := gasModel(t, g)
	if m.autoGas() == nil {
		t.Fatal("no refresh for a price that was never fetched")
	}
	m.settings.GasFetched = m.now().Add(-2 * 24 * time.Hour)
	if m.autoGas() != nil {
		t.Error("refreshed a price fetched two days ago")
	}
	m.settings.GasFetched = m.now().Add(-8 * 24 * time.Hour)
	if m.autoGas() == nil {
		t.Error("did not refresh a price fetched eight days ago")
	}
	m.settings.GasManual, m.settings.GasPerGal = true, 4.55
	if m.autoGas() == nil {
		t.Error("did not refresh the comparison price for a price you typed")
	}
	m.applyGas(gasMsg{price: g.price, auto: true})
	if m.settings.GasPerGal != 4.55 || m.settings.GasRef != 3.15 || !m.settings.GasManual {
		t.Errorf("settings = %+v; the weekly refresh should update only the reference", m.settings)
	}
	g.key, m.settings.GasManual = false, false
	if m.autoGas() != nil {
		t.Error("refreshed without a key")
	}
}

func TestThePKeyFetchesAndSavesTheGasPrice(t *testing.T) {
	g := &fakeGas{key: true, price: GasPrice{Dollars: 3.15, Area: "PADD 1B", Period: "2026-10-26"}}
	m := gasModel(t, g)
	m.settings.GasManual = true // an explicit p wins over a typed price
	m.mode = modeCommand
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	m = nm.(model)
	nm, _ = m.Update(gasMsgFrom(cmd))
	m = nm.(model)
	s := m.settings
	if s.GasPerGal != 3.15 || s.GasManual || !strings.Contains(s.GasSource, "PADD 1B") || s.GasFetched.IsZero() {
		t.Fatalf("settings = %+v", s)
	}
	if !strings.Contains(m.status, "$3.15") || !strings.Contains(m.status, InfoMark) {
		t.Errorf("status = %q", m.status)
	}
	if again := newModel(Store{Dir: m.store.Dir}); again.settings.GasPerGal != 3.15 || again.settings.GasSource == "" {
		t.Errorf("not saved: %+v", again.settings)
	}
}

func TestAFailedWeeklyRefreshIsQuietButPSaysWhy(t *testing.T) {
	g := &fakeGas{key: true, err: errors.New("EIA answered 500")}
	m := gasModel(t, g)
	m.applyGas(gasMsg{err: g.err, auto: true})
	if m.status != "" {
		t.Errorf("status = %q; a failed weekly refresh should be silent", m.status)
	}
	m.applyGas(gasMsg{err: g.err})
	if !strings.Contains(m.status, "EIA answered 500") {
		t.Errorf("status = %q", m.status)
	}
}

func TestTypingAGasPriceOnTheCostsScreenKeepsTheEIAPriceBesideIt(t *testing.T) {
	m := gasModel(t, &fakeGas{key: true})
	m.settings.GasSource, m.settings.GasFetched, m.settings.GasRef = "EIA National, week of 2026-10-26", m.now(), 3.5
	m.settings.GasPerGal = 3.5
	m.mode = modeCommand
	m = typeInto(m, "g")
	m.costInputs[1].SetValue("3.99")
	for i := 0; i < len(m.costInputs); i++ {
		m = press(m, tea.KeyEnter)
	}
	if m.err != nil || m.settings.GasPerGal != 3.99 || !m.settings.GasManual || m.settings.GasRef != 3.5 || m.settings.GasSource == "" {
		t.Errorf("err=%v settings=%+v; want a manual price with the EIA price kept", m.err, m.settings)
	}
	// Typing the EIA's own price again goes back to following it.
	m = typeInto(m, "g")
	m.costInputs[1].SetValue("3.5")
	for i := 0; i < len(m.costInputs); i++ {
		m = press(m, tea.KeyEnter)
	}
	if m.settings.GasManual {
		t.Error("a price equal to the EIA's should follow the EIA again")
	}
}

func TestTitleAreaKeepsPaddUpperCase(t *testing.T) {
	for in, want := range map[string]string{
		"PADD 1B": "PADD 1B", "CENTRAL ATLANTIC (PADD 1B)": "Central Atlantic (PADD 1B)", "U.S.": "U.S.", "NEW ENGLAND": "New England",
	} {
		if got := titleArea(in); got != want {
			t.Errorf("titleArea(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEachCostHasOneLineWithItsSourceDateAndDifference(t *testing.T) {
	m := gasModel(t, &fakeGas{})
	m.mode = modeCommand
	m = typeInto(m, "g")
	v := plainText(m.View())
	for _, want := range []string{
		"User 26-10-31, EPA 41 26-11-01, Δ 0 (0%)", // mpg: yours is manual even when the same as the EPA's
		"AAA $4.09 26-10-31, Δ 0 (0%)",
		"IRS $0.760 26-10-31, Δ 0 (0%)",
		"Est. $0.180 26-10-31, Δ 0 (0%)",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("costs screen is missing %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "yours") {
		t.Error("the old wording is still on the screen")
	}
	// The supporting detail is for the cost you are on (periodic_test.go checks each one).
	if !strings.Contains(v, "fueleconomy.gov") {
		t.Errorf("the mpg detail is missing:\n%s", v)
	}
}

func TestOverridingACostShowsTodaysDateAndTheDifference(t *testing.T) {
	m := gasModel(t, &fakeGas{})
	m.settings.GasRef, m.settings.GasPerGal, m.settings.GasFetched = 4.25, 4.25, m.now()
	m.mode = modeCommand
	m = typeInto(m, "g")
	m.costInputs[0].SetValue("45")
	m.costInputs[1].SetValue("4.55")
	m.costInputs[3].SetValue("0.15")
	v := plainText(m.View())
	for _, want := range []string{
		"User 26-11-02, EPA 41 26-11-01, Δ +4 (+9.8%)",
		"User 26-11-02, EIA $4.25 26-11-02, Δ +$0.30 (+7.1%)",
		"User 26-11-02, Est. $0.180 26-10-31, Δ -$0.030 (-16.7%)",
		"IRS $0.760 26-10-31, Δ 0 (0%)", // untouched: no User part
	} {
		if !strings.Contains(v, want) {
			t.Errorf("costs screen is missing %q:\n%s", want, v)
		}
	}
	m.costInputs[1].SetValue("abc")
	if strings.Contains(plainText(m.View()), "Δ +$") {
		t.Error("a difference for a price that isn't a number")
	}
	m.settings.GasRef = 0
	m.costInputs[1].SetValue("4.59")
	if v := plainText(m.View()); !strings.Contains(v, "User 26-11-02, AAA $4.09 26-10-31, Δ +$0.50 (+12.2%)") {
		t.Errorf("without an EIA price the default is the reference:\n%s", v)
	}
}

func TestTheDateOfAUserCostIsKeptWhenSavedAndClearedWhenChangedBack(t *testing.T) {
	m := gasModel(t, &fakeGas{})
	m.mode = modeCommand
	m = typeInto(m, "g")
	m.costInputs[3].SetValue("0.15")
	for i := 0; i < len(m.costInputs); i++ {
		m = press(m, tea.KeyEnter)
	}
	if !m.settings.WearSetAt.Equal(m.now()) {
		t.Fatalf("WearSetAt = %v, want %v", m.settings.WearSetAt, m.now())
	}
	later := m.now().Add(48 * time.Hour)
	m.now = func() time.Time { return later }
	m = typeInto(m, "g")
	if v := plainText(m.View()); !strings.Contains(v, "User 26-11-02, Est.") {
		t.Errorf("a saved manual cost should keep the date it was set:\n%s", v)
	}
	m.costInputs[3].SetValue("0.18")
	for i := 0; i < len(m.costInputs); i++ {
		m = press(m, tea.KeyEnter)
	}
	if !m.settings.WearSetAt.IsZero() {
		t.Errorf("WearSetAt = %v; changed back to the estimate, so not manual", m.settings.WearSetAt)
	}
	if again := newModel(Store{Dir: m.store.Dir}); !again.settings.WearSetAt.IsZero() || again.settings.WearPerMile != 0.18 {
		t.Errorf("not saved: %+v", again.settings)
	}
}

func TestSettingsSavedBeforeTheReferenceWasKeptTreatTheirPriceAsTheEIAs(t *testing.T) {
	dir := t.TempDir()
	st := Store{Dir: dir}
	set := DefaultSettings()
	set.GasPerGal, set.GasSource = 4.25, "EIA PADD 1B, week of 2026-10-26"
	if err := st.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.LoadSettings(); got.GasRef != 4.25 {
		t.Errorf("GasRef = %v, want 4.25", got.GasRef)
	}
}

func TestGasSaysWhereItCameFromWhenItIsNotOverridden(t *testing.T) {
	m := gasModel(t, &fakeGas{})
	m.mode = modeCommand
	m = typeInto(m, "g")
	if v := plainText(m.View()); !strings.Contains(v, "AAA $4.09") || strings.Contains(strings.Join(strings.Fields(v), " "), "Source: "+eiaCredit) {
		t.Errorf("default gas should name AAA and not the EIA:\n%s", v)
	}
	m.settings.GasRef, m.settings.GasPerGal, m.settings.GasSource, m.settings.GasFetched = 4.25, 4.25, "EIA PADD 1B, week of 2026-10-26", m.now()
	m = typeInto(press(m, tea.KeyEsc), "g")
	m = press(m, tea.KeyTab) // gas: its detail shows the EIA credit
	v := plainText(m.View())
	if !strings.Contains(v, "EIA $4.25 26-11-02, Δ 0 (0%)") || strings.Contains(v, "User 26-11-02, EIA") {
		t.Errorf("fetched gas has no EIA line, or calls itself manual:\n%s", v)
	}
	flat := strings.Join(strings.Fields(v), " ") // the hint wraps its lines
	if !strings.Contains(flat, "Fetched: EIA PADD 1B, week of 2026-10-26, retrieved 2026-11-02.") || !strings.Contains(flat, "Source: "+eiaCredit) {
		t.Errorf("fetched gas has no attribution below:\n%s", v)
	}
}

func TestBlankHomeStateIsTakenFromTheCity(t *testing.T) {
	m := gasModel(t, &fakeGas{})
	m.mode = modeCommand
	m = typeInto(m, "g")
	m.costInputs[4].SetValue("")
	m.costInputs[5].SetValue("Sterling, VA")
	for i := 0; i < len(m.costInputs); i++ {
		m = press(m, tea.KeyEnter)
	}
	if m.err != nil || m.settings.HomeState != "VA" || m.settings.HomeCity != "Sterling, VA" {
		t.Fatalf("err=%v settings=%+v; want the state VA from the city", m.err, m.settings)
	}
	if !strings.Contains(m.status, "Home state set to VA from the city") {
		t.Errorf("status = %q", m.status)
	}
	// A state that is filled in is left alone, and a city with no state leaves it blank.
	m = typeInto(m, "g")
	m.costInputs[4].SetValue("MD")
	m.costInputs[5].SetValue("Sterling, VA")
	for i := 0; i < len(m.costInputs); i++ {
		m = press(m, tea.KeyEnter)
	}
	if m.settings.HomeState != "MD" {
		t.Errorf("home state = %q, want the typed MD kept", m.settings.HomeState)
	}
	m = typeInto(m, "g")
	m.costInputs[4].SetValue("")
	m.costInputs[5].SetValue("Sterling")
	for i := 0; i < len(m.costInputs); i++ {
		m = press(m, tea.KeyEnter)
	}
	if m.settings.HomeState != "" || m.settings.HomeCity != "Sterling" {
		t.Errorf("settings = %+v; no state to take from the city", m.settings)
	}
}

func TestTheHomeFieldsSayWhatTheyAreUsedFor(t *testing.T) {
	m := gasModel(t, &fakeGas{})
	m.mode = modeCommand
	m = typeInto(m, "g")
	v := plainText(m.View())
	for _, want := range homePurposes {
		if !strings.Contains(v, want) {
			t.Errorf("costs screen is missing %q:\n%s", want, v)
		}
	}
}

func TestDatesOfHandSetCostsSurviveSettingsSavedWithoutThemAndTheOldMpgAndWearMoveToTheVehicle(t *testing.T) {
	st := Store{Dir: t.TempDir()}
	saved := time.Date(2026, 11, 1, 12, 56, 0, 0, time.UTC)
	// A settings file from before the mpg and wear were the vehicle's, with a wear that is not the default.
	os.WriteFile(filepath.Join(st.Dir, settingsFile), []byte(`{"mpg":41,"gasPerGal":3.9,"gasRef":4.25,"gasManual":true,"irsPerMile":0.76,"wearPerMile":0.15,"basis":0,"updatedAt":"2026-11-01T12:56:00Z"}`), 0o644)
	got, err := st.LoadSettings()
	if err != nil || !got.GasSetAt.Equal(saved) || !got.WearSetAt.Equal(saved) || !got.MPGSetAt.IsZero() {
		t.Errorf("err=%v gas=%v wear=%v mpg=%v; want the save date for the two changed costs", err, got.GasSetAt, got.WearSetAt, got.MPGSetAt)
	}
	list, _ := st.LoadVehicles()
	if v := ActiveVehicle(list); v.WearPerMile != 0.15 || !v.WearSetAt.Equal(saved) || got.WearPerMile != 0.15 {
		t.Errorf("the wear moved to the active vehicle: %+v", v)
	}
	if data, _ := os.ReadFile(filepath.Join(st.Dir, settingsFile)); strings.Contains(string(data), "wearPerMile") || !strings.Contains(string(data), "vehicleCosts") {
		t.Errorf("the settings file no longer has them: %s", data)
	}
	if again, _ := st.LoadSettings(); again.WearPerMile != 0.15 || again.Basis != BasisIRS {
		t.Errorf("and loading again keeps them: %+v", again)
	}
}

// commandMessages runs a command, and each command of a batch inside it, and returns what they
// produced. The screen's own commands (the unread mark's blink) can come in the batch too.
func commandMessages(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range msg {
			out = append(out, commandMessages(c)...)
		}
		return out
	case flashMsg:
		return nil
	default:
		return []tea.Msg{msg}
	}
}

// gasMsgFrom is the gas message among what a command produced, or nil.
func gasMsgFrom(cmd tea.Cmd) tea.Msg {
	for _, msg := range commandMessages(cmd) {
		if _, ok := msg.(gasMsg); ok {
			return msg
		}
	}
	return nil
}

func TestEIAFetchesThePremiumPriceOfTheSameWeekAndTheSpreadIsKept(t *testing.T) {
	reply := `{"response":{"data":[
 {"period":"2026-10-26","area-name":"PADD 1B","product":"EPMP","product-name":"Premium Gasoline","value":"4.049"},
 {"period":"2026-10-26","area-name":"PADD 1B","product":"EPMR","product-name":"Regular Gasoline","value":"3.149"},
 {"period":"2026-10-19","area-name":"PADD 1B","product":"EPMP","product-name":"Premium Gasoline","value":"9.9"}]}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, reply) }))
	defer srv.Close()
	e := &EIA{Client: srv.Client(), URL: srv.URL, Key: "k"}
	p, err := e.Fetch(context.Background(), "MD")
	if err != nil || p.Dollars != 3.15 || p.Premium != 4.05 || p.Period != "2026-10-26" {
		t.Fatalf("%+v, %v", p, err)
	}
	m := newModel(Store{})
	m.applyGas(gasMsg{price: p})
	if m.settings.PremiumSpread != 0.9 {
		t.Errorf("spread %v", m.settings.PremiumSpread)
	}
	// No premium in the answer: the spread is left as it was.
	m.applyGas(gasMsg{price: GasPrice{Dollars: 3.2, Area: "X", Period: "2026-11-02"}})
	if m.settings.PremiumSpread != 0.9 {
		t.Errorf("kept: %v", m.settings.PremiumSpread)
	}
}
