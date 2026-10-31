package main

import (
	"os"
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
		"5 39": 339 * time.Minute, "5 39m": 339 * time.Minute, "5h 39": 339 * time.Minute, "  2   05 ": 125 * time.Minute,
	} {
		got, err := ParseDuration(in)
		if err != nil || got != want {
			t.Errorf("ParseDuration(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "abc", "0", "0h:0m", "h", "1h:xm", "-5m", "1:", "1 2 3", "a 5", "0 0"} {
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
	got := Ranked([]Route{a, b, a}, SortPerHour, Filter{})
	if got[0] != 1 || got[1] != 0 || got[2] != 2 {
		t.Errorf("Ranked = %v, want [1 0 2]", got)
	}
}

func TestSortKeysDiffer(t *testing.T) {
	longPay := Route{Pay: 100, Miles: 100, Duration: 5 * time.Hour, Deliveries: 5} // $20/hr
	quick := Route{Pay: 30, Miles: 5, Duration: 30 * time.Minute, Deliveries: 1}   // $60/hr
	routes := []Route{longPay, quick}
	if Ranked(routes, SortPerHour, Filter{})[0] != 1 || Ranked(routes, SortPay, Filter{})[0] != 0 {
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

func TestParseFit(t *testing.T) {
	for in, want := range map[string]Fit{"": FitUnknown, "e": FitEasy, "E": FitEasy, "easy": FitEasy, "t": FitTight, "Tight": FitTight, "n": FitNo, "No": FitNo} {
		if got, err := ParseFit(in); err != nil || got != want {
			t.Errorf("ParseFit(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := ParseFit("x"); err == nil {
		t.Error("ParseFit(x) should fail")
	}
}

func TestStoreRoundTrip(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "sub")}
	if names, err := s.List(); err != nil || names != nil {
		t.Fatalf("missing dir: %v, %v", names, err)
	}
	want := []Route{{Pay: 45.5, Miles: 12, Duration: 75 * time.Minute, Deliveries: 3, Fit: FitTight, MultiPickup: true, Start: "X", HeaviestLb: 70}}
	if err := s.Save("friday", want); err != nil {
		t.Fatal(err)
	}
	if err := s.Save("monday", want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load("friday")
	if err != nil || len(got) != 1 || got[0] != want[0] {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
	if names, _ := s.List(); len(names) != 2 || names[0] != "friday" || names[1] != "monday" {
		t.Errorf("List = %v", names)
	}
	if !s.Exists("friday") || s.Exists("nope") {
		t.Error("Exists is wrong")
	}
	if err := (Store{}).Save("x", want); err == nil {
		// An empty Dir would write into the working directory.
		os.Remove("x.json")
		t.Error("saving with no dir should fail")
	}
}

func TestStoreRejectsBadFiles(t *testing.T) {
	dir := t.TempDir()
	s := Store{Dir: dir}
	os.WriteFile(filepath.Join(dir, "junk.json"), []byte("{"), 0o644)
	os.WriteFile(filepath.Join(dir, "zero.json"), []byte(`{"routes":[{"pay":5,"miles":0,"duration":1,"deliveries":1}]}`), 0o644)
	for _, n := range []string{"junk", "zero", "missing"} {
		if _, err := s.Load(n); err == nil {
			t.Errorf("Load(%q) should fail", n)
		}
	}
	for _, n := range []string{"", ".x", "a/b", "a:b"} {
		if _, err := ValidateName(n); err == nil {
			t.Errorf("ValidateName(%q) should fail", n)
		}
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
	m := newModel(Store{Dir: t.TempDir()})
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
	if !m.dirty() {
		t.Error("a new route should make the set dirty")
	}
}

func TestSaveOpenFlow(t *testing.T) {
	dir := t.TempDir()
	m := newModel(Store{Dir: dir})
	m.routes = []Route{{Pay: 60, Miles: 30, Duration: 90 * time.Minute, Deliveries: 4}}
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "w") // no name yet: asks
	if m.mode != modeSave {
		t.Fatalf("mode = %v, want save", m.mode)
	}
	m = typeInto(m, "fri")
	m = press(m, tea.KeyEnter)
	if m.err != nil || m.setName != "fri" || m.dirty() || !m.store.Exists("fri") {
		t.Fatalf("err=%v name=%q dirty=%v", m.err, m.setName, m.dirty())
	}
	// A fresh session opens it.
	m2 := newModel(Store{Dir: dir})
	m2 = press(m2, tea.KeyEsc)
	m2 = typeInto(m2, "o")
	m2 = press(m2, tea.KeyEnter)
	if m2.err != nil || len(m2.routes) != 1 || m2.setName != "fri" || m2.dirty() {
		t.Fatalf("open: err=%v routes=%d name=%q", m2.err, len(m2.routes), m2.setName)
	}
	// Opening over unsaved routes asks first.
	m2.routes = append(m2.routes, m2.routes[0])
	m2 = typeInto(m2, "o")
	m2 = press(m2, tea.KeyEnter)
	if m2.mode != modeConfirm {
		t.Fatalf("mode = %v, want confirm", m2.mode)
	}
	m2 = typeInto(m2, "n")
	if len(m2.routes) != 2 {
		t.Error("declining should keep the routes")
	}
}

func TestHelpKey(t *testing.T) {
	m := newModel(Store{})
	m = typeInto(m, "?") // empty field
	if m.mode != modeHelp {
		t.Fatalf("mode = %v, want help", m.mode)
	}
	m = typeInto(m, "x")
	if m.mode != modeForm {
		t.Errorf("mode = %v, want form after a key", m.mode)
	}
	m = typeInto(m, "5?") // not empty: text
	if m.mode != modeForm || m.inputs[fPay].Value() != "5?" {
		t.Errorf("? in a filled field should be text, got %q", m.inputs[fPay].Value())
	}
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "?")
	if m.mode != modeHelp {
		t.Error("? in command mode should open help")
	}
}

func TestQuitAsksWhenUnsaved(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{{Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 1}}
	m = press(m, tea.KeyEsc)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if next.(model).mode != modeConfirm || cmd != nil {
		t.Error("q with unsaved routes should ask first")
	}
}

func TestFormRejectsBadInput(t *testing.T) {
	m := newModel(Store{})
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

func TestNoFitRanksLast(t *testing.T) {
	great := Route{Pay: 200, Miles: 10, Duration: time.Hour, Deliveries: 1, Fit: FitNo}
	ok := Route{Pay: 20, Miles: 10, Duration: time.Hour, Deliveries: 1}
	got := Ranked([]Route{great, ok}, SortPerHour, Filter{})
	if got[0] != 1 || got[1] != 0 {
		t.Errorf("Ranked = %v, want the route that fits first", got)
	}
}

func TestFilter(t *testing.T) {
	short := Route{Pay: 10, Miles: 1, Duration: 45 * time.Minute, Deliveries: 1}
	exact := Route{Pay: 10, Miles: 1, Duration: time.Hour, Deliveries: 1}
	long := Route{Pay: 10, Miles: 1, Duration: 2 * time.Hour, Deliveries: 1}
	routes := []Route{long, short, exact}
	f := Filter{MaxDuration: time.Hour}
	if got := Ranked(routes, SortPerHour, f); len(got) != 1 || got[0] != 1 {
		t.Errorf("under 1h = %v, want only the 45m route (strictly less)", got)
	}
	if got := Ranked(routes, SortPerHour, Filter{}); len(got) != 3 {
		t.Errorf("no filter = %v, want all", got)
	}
}

func TestFilterFlow(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{
		{Pay: 10, Miles: 1, Duration: 45 * time.Minute, Deliveries: 1},
		{Pay: 10, Miles: 1, Duration: 3 * time.Hour, Deliveries: 1},
	}
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "f")
	if m.mode != modeFilter {
		t.Fatalf("mode = %v, want filter", m.mode)
	}
	m = typeInto(m, "1 30")
	m = press(m, tea.KeyEnter)
	if m.err != nil || m.mode != modeCommand || m.filter.MaxDuration != 90*time.Minute {
		t.Fatalf("err=%v mode=%v filter=%+v", m.err, m.mode, m.filter)
	}
	if len(Ranked(m.routes, m.sort, m.filter)) != 1 {
		t.Error("filter should hide the 3h route")
	}
	// Bad input keeps the prompt open and the old filter.
	m = typeInto(m, "f")
	m = typeInto(m, "x")
	m = press(m, tea.KeyEnter)
	if m.err == nil || m.mode != modeFilter || m.filter.MaxDuration != 90*time.Minute {
		t.Errorf("bad input: err=%v mode=%v", m.err, m.mode)
	}
	// Blank clears.
	m.filterInput.SetValue("")
	m = press(m, tea.KeyEnter)
	if m.filter.Active() {
		t.Error("blank should clear the filter")
	}
}

func TestTieToleranceShorterWins(t *testing.T) {
	// $40.00/hr over 2h vs $39.90/hr over 1h: within $0.25, so the 1h route wins.
	slowRich := Route{Pay: 80, Miles: 10, Duration: 2 * time.Hour, Deliveries: 1}
	quick := Route{Pay: 39.9, Miles: 10, Duration: time.Hour, Deliveries: 1}
	routes := []Route{slowRich, quick}
	order := Ranked(routes, SortPerHour, Filter{})
	if order[0] != 1 {
		t.Fatalf("order = %v, want the shorter route first", order)
	}
	if aff := TiebreakAffected(routes, order, SortPerHour); !aff[0] || !aff[1] {
		t.Errorf("affected = %v, want both marked", aff)
	}
}

func TestTieToleranceBoundary(t *testing.T) {
	long := Route{Pay: 40.25, Miles: 10, Duration: time.Hour, Deliveries: 1}      // $40.25/hr
	short := Route{Pay: 20, Miles: 10, Duration: 30 * time.Minute, Deliveries: 1} // $40/hr
	// Exactly $0.25 apart counts as a tie.
	routes := []Route{long, short}
	if order := Ranked(routes, SortPerHour, Filter{}); order[0] != 1 {
		t.Errorf("exactly at the tolerance: order = %v, want shorter first", order)
	}
	// Beyond it, value wins again and nothing is marked.
	long.Pay = 41
	routes = []Route{long, short}
	order := Ranked(routes, SortPerHour, Filter{})
	if order[0] != 0 || len(TiebreakAffected(routes, order, SortPerHour)) != 0 {
		t.Errorf("beyond the tolerance: order = %v", order)
	}
}

func TestTiebreakNotMarkedWhenOrderUnchanged(t *testing.T) {
	// The shorter route also pays more per hour, so the rule changed nothing.
	a := Route{Pay: 40, Miles: 10, Duration: 30 * time.Minute, Deliveries: 1} // $80/hr
	b := Route{Pay: 79.9, Miles: 10, Duration: time.Hour, Deliveries: 1}      // $79.90/hr
	routes := []Route{a, b}
	order := Ranked(routes, SortPerHour, Filter{})
	if aff := TiebreakAffected(routes, order, SortPerHour); len(aff) != 0 {
		t.Errorf("affected = %v, want none", aff)
	}
}

func TestTiebreakAppliesToEverySortKey(t *testing.T) {
	slow := Route{Pay: 30, Miles: 10, Duration: 3 * time.Hour, Deliveries: 1}
	fast := Route{Pay: 29.9, Miles: 10, Duration: time.Hour, Deliveries: 1}
	if order := Ranked([]Route{slow, fast}, SortPay, Filter{}); order[0] != 1 {
		t.Errorf("total pay within $0.25: order = %v, want shorter first", order)
	}
}

func TestVeryHeavyIsRed(t *testing.T) {
	for lb, red := range map[float64]bool{49: false, 50: false, 100: false, 100.5: true, 150: true} {
		r := Route{HeaviestLb: lb}
		if r.VeryHeavy() != red {
			t.Errorf("%v lb: VeryHeavy = %v, want %v", lb, r.VeryHeavy(), red)
		}
	}
	old := RedHeavyLb
	defer func() { RedHeavyLb = old }()
	RedHeavyLb = 60
	if !(Route{HeaviestLb: 70}).VeryHeavy() {
		t.Error("the threshold variable should be honored")
	}
}

func TestNotesAndIndicators(t *testing.T) {
	r := Route{MultiPickup: true, HeaviestLb: 120}
	var redNotes int
	for _, n := range notes(r) {
		if n.red {
			redNotes++
			if n.text != "heavy 120lb" {
				t.Errorf("red note = %q", n.text)
			}
		}
	}
	if redNotes != 1 {
		t.Errorf("red notes = %d, want 1", redNotes)
	}
	mi, hi := indicators(r)
	if mi.text != "M" || mi.red || hi.text != "H" || !hi.red {
		t.Errorf("indicators = %+v %+v", mi, hi)
	}
	mi, hi = indicators(Route{HeaviestLb: 60})
	if mi.text != " " || hi.text != "H" || hi.red {
		t.Errorf("60 lb, no pickups: %+v %+v", mi, hi)
	}
	mi, hi = indicators(Route{HeaviestLb: 20})
	if mi.text != " " || hi.text != " " {
		t.Errorf("light route: %+v %+v", mi, hi)
	}
}

func TestNewSortKeys(t *testing.T) {
	a := Route{Pay: 10, Miles: 30, Duration: 3 * time.Hour, Deliveries: 5}
	b := Route{Pay: 10, Miles: 10, Duration: 2 * time.Hour, Deliveries: 9}
	c := Route{Pay: 10, Miles: 20, Duration: time.Hour, Deliveries: 1}
	routes := []Route{a, b, c}
	for k, want := range map[SortKey][]int{
		SortMiles:      {1, 2, 0},
		SortDuration:   {2, 1, 0},
		SortDeliveries: {2, 0, 1},
	} {
		got := Ranked(routes, k, Filter{})
		if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
			t.Errorf("%v: Ranked = %v, want %v", k, got, want)
		}
		if len(TiebreakAffected(routes, got, k)) != 0 {
			t.Errorf("%v: the $ tiebreak should not apply", k)
		}
	}
	if numSortKeys != 7 || SortDeliveries.String() == "" {
		t.Error("expected seven sort keys, miles/duration/deliveries last")
	}
}

func TestNonMoneySortIgnoresTolerance(t *testing.T) {
	// 10.0 and 10.1 miles are within 0.25 numerically, but that is dollars only.
	a := Route{Pay: 10, Miles: 10.1, Duration: time.Hour, Deliveries: 1}
	b := Route{Pay: 10, Miles: 10, Duration: 2 * time.Hour, Deliveries: 1}
	if got := Ranked([]Route{a, b}, SortMiles, Filter{}); got[0] != 1 {
		t.Errorf("Ranked = %v, want fewest miles first", got)
	}
}
