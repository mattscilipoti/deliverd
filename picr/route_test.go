package main

import (
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestParseDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"1h:30m": 90 * time.Minute, "1h30m": 90 * time.Minute, "1H 30M": 90 * time.Minute,
		"1:30": 90 * time.Minute, "2h": 2 * time.Hour, "45m": 45 * time.Minute,
		"45": 45 * time.Minute, "0h:45m": 45 * time.Minute,
	} {
		got, err := ParseDuration(in)
		if err != nil || got != want {
			t.Errorf("ParseDuration(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "abc", "0", "0h:0m", "h", "1h:xm", "-5m", "1:"} {
		if d, err := ParseDuration(in); err == nil {
			t.Errorf("ParseDuration(%q) = %v, want error", in, d)
		}
	}
}

func TestFormatDurationRoundTrip(t *testing.T) {
	for _, d := range []time.Duration{45 * time.Minute, time.Hour, 95 * time.Minute} {
		got, err := ParseDuration(FormatDuration(d))
		if err != nil || got != d {
			t.Errorf("round trip %v: got %v, %v (%q)", d, got, err, FormatDuration(d))
		}
	}
}

func TestParseMoney(t *testing.T) {
	for in, want := range map[string]float64{"45": 45, "$45.50": 45.5, "1,200": 1200, " $0 ": 0} {
		if got, err := ParseMoney(in); err != nil || got != want {
			t.Errorf("ParseMoney(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "-5", "x", "NaN", "Inf"} {
		if _, err := ParseMoney(in); err == nil {
			t.Errorf("ParseMoney(%q) should fail", in)
		}
	}
}

func TestMetrics(t *testing.T) {
	r := Route{Pay: 60, Miles: 30, Duration: 90 * time.Minute, Deliveries: 4}
	if r.PerHour() != 40 || r.PerMile() != 2 || r.PerDelivery() != 15 {
		t.Errorf("got %v/hr %v/mi %v/del", r.PerHour(), r.PerMile(), r.PerDelivery())
	}
}

func TestRankedTiesKeepEntryOrder(t *testing.T) {
	a := Route{Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 1}
	b := Route{Pay: 50, Miles: 10, Duration: time.Hour, Deliveries: 1}
	got := Ranked([]Route{a, b, a}, SortPerHour)
	if got[0] != 1 || got[1] != 0 || got[2] != 2 {
		t.Errorf("Ranked = %v, want [1 0 2]", got)
	}
}

func TestSortKeysDiffer(t *testing.T) {
	longPay := Route{Pay: 100, Miles: 100, Duration: 5 * time.Hour, Deliveries: 5} // $20/hr
	quick := Route{Pay: 30, Miles: 5, Duration: 30 * time.Minute, Deliveries: 1}   // $60/hr
	routes := []Route{longPay, quick}
	if Ranked(routes, SortPerHour)[0] != 1 || Ranked(routes, SortPay)[0] != 0 {
		t.Error("$/hr should favor the quick route and total pay the long one")
	}
}

func TestLabelAndFlags(t *testing.T) {
	if got := (Route{Start: "A", End: "B"}).Label(3); got != "A → B" {
		t.Errorf("label = %q", got)
	}
	if got := (Route{}).Label(3); got != "Route 3" {
		t.Errorf("label = %q", got)
	}
	got := flags(Route{Fit: FitTight, MultiPickup: true, HeaviestLb: 60})
	if got != "tight, multi-pickup, heavy 60lb" {
		t.Errorf("flags = %q", got)
	}
}

func TestStoreRoundTrip(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "sub", "routes.json")}
	if got, err := s.Load(); err != nil || got != nil {
		t.Fatalf("missing file: %v, %v", got, err)
	}
	want := []Route{{Pay: 45.5, Miles: 12, Duration: 75 * time.Minute, Deliveries: 3, Fit: FitTight, MultiPickup: true, Start: "X", HeaviestLb: 70}}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || len(got) != 1 || got[0] != want[0] {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
	if err := (Store{}).Save(want); err == nil {
		t.Error("saving with no path should fail")
	}
}

func typeInto(m model, s string) model {
	for _, r := range s {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(model)
	}
	return m
}

func press(m model, k tea.KeyType) model {
	next, _ := m.Update(tea.KeyMsg{Type: k})
	return next.(model)
}

func TestFormFlow(t *testing.T) {
	m, err := newModel(Store{Path: filepath.Join(t.TempDir(), "r.json")})
	if err != nil {
		t.Fatal(err)
	}
	m = typeInto(m, "$60")
	m = press(m, tea.KeyEnter)
	m = typeInto(m, "30")
	m = press(m, tea.KeyEnter)
	m = typeInto(m, "1h:30m")
	m = press(m, tea.KeyEnter)
	m = typeInto(m, "4")
	m = press(m, tea.KeyEnter) // on Deliveries: adds
	if m.err != nil || len(m.routes) != 1 {
		t.Fatalf("err=%v routes=%d", m.err, len(m.routes))
	}
	if r := m.routes[0]; r.Pay != 60 || r.PerHour() != 40 {
		t.Errorf("route = %+v", r)
	}
	if m.focus != fPay || m.inputs[fPay].Value() != "" {
		t.Error("form should reset to Pay")
	}
	// Persisted.
	again, _ := newModel(m.store)
	if len(again.routes) != 1 {
		t.Error("route not saved")
	}
}

func TestFormRejectsBadInput(t *testing.T) {
	m, _ := newModel(Store{})
	m = typeInto(m, "10")
	m = press(m, tea.KeyTab)
	m = typeInto(m, "0") // zero miles
	m = press(m, tea.KeyTab)
	m = typeInto(m, "30m")
	m = press(m, tea.KeyTab)
	m = typeInto(m, "2")
	m = press(m, tea.KeyEnter)
	if m.err == nil || len(m.routes) != 0 {
		t.Errorf("zero miles should be rejected: err=%v routes=%d", m.err, len(m.routes))
	}
}
