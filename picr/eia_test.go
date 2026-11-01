// Tests for the EIA gas price client (against a fake server), the state-to-region map, and the
// weekly refresh, the p key and the manual-price rule in the TUI.

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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
	nm, _ = m.Update(cmd())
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
	for i := 0; i < 7; i++ {
		m = press(m, tea.KeyEnter)
	}
	if m.err != nil || m.settings.GasPerGal != 3.99 || !m.settings.GasManual || m.settings.GasRef != 3.5 || m.settings.GasSource == "" {
		t.Errorf("err=%v settings=%+v; want a manual price with the EIA price kept", m.err, m.settings)
	}
	// Typing the EIA's own price again goes back to following it.
	m = typeInto(m, "g")
	m.costInputs[1].SetValue("3.5")
	for i := 0; i < 7; i++ {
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

func TestTheCostsScreenComparesAnOverrideWithTheNumberItReplaced(t *testing.T) {
	m := gasModel(t, &fakeGas{})
	m.settings.GasRef, m.settings.GasPerGal = 4.25, 4.25
	m.mode = modeCommand
	m = typeInto(m, "g")
	if strings.Contains(m.View(), "yours") {
		t.Errorf("a note with nothing overridden:\n%s", m.View())
	}
	m.costInputs[1].SetValue("4.55")
	m.costInputs[3].SetValue("0.15")
	m.costInputs[0].SetValue("45")
	v := plainText(m.View())
	for _, want := range []string{"EIA $4.25: yours +$0.30 (+7.1%)", "default $0.180: yours -$0.030 (-16.7%)", "default 41 mpg: yours +4 mpg (+9.8%)"} {
		if !strings.Contains(v, want) {
			t.Errorf("costs screen is missing %q:\n%s", want, v)
		}
	}
	m.costInputs[1].SetValue("abc")
	if strings.Contains(plainText(m.View()), "EIA $4.25") {
		t.Error("a note for a price that isn't a number")
	}
	m.settings.GasRef = 0
	m.costInputs[1].SetValue("4.59")
	if v := plainText(m.View()); !strings.Contains(v, "default $4.09: yours +$0.50 (+12.2%)") {
		t.Errorf("without an EIA price the default is the reference:\n%s", v)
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
