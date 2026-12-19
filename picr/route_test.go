// Tests for parsing, metrics, ranking, settings, the costs screen, saved sets and general TUI
// behaviour.

package main

import (
	"encoding/json"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
	"github.com/muesli/termenv"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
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

func TestABareOneTwoOrThreeInTheDurationFieldIsHours(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"1": time.Hour, "2": 2 * time.Hour, " 3 ": 3 * time.Hour,
		"4": 4 * time.Minute, "9": 9 * time.Minute, "18": 18 * time.Minute, "45": 45 * time.Minute, // the rest stay minutes
		"2m": 2 * time.Minute, "2h": 2 * time.Hour, "1:30": 90 * time.Minute, "02": 2 * time.Minute, // spelled out: as written
	} {
		got, err := ParseRouteDuration(in)
		if err != nil || got != want {
			t.Errorf("ParseRouteDuration(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := ParseRouteDuration("0"); err == nil {
		t.Error("0 is a duration")
	}
	// Leaving the field shows what it was read as, and the other places that read a time are as before.
	m := newModel(Store{})
	m.inputs[fDuration].SetValue("2")
	m.normalizeField(fDuration)
	if got := m.inputs[fDuration].Value(); got != "2h:00m" {
		t.Errorf("the field shows %q", got)
	}
	if d, _ := ParseDuration("2"); d != 2*time.Minute {
		t.Errorf("ParseDuration changed: %v", d)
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
	got := Ranked([]Route{a, b, a}, SortPerHour, Filter{}, Settings{})
	if got[0] != 1 || got[1] != 0 || got[2] != 2 {
		t.Errorf("Ranked = %v, want [1 0 2]", got)
	}
}

func TestSortKeysDiffer(t *testing.T) {
	longPay := Route{Pay: 100, Miles: 100, Duration: 5 * time.Hour, Deliveries: 5} // $20/hr
	quick := Route{Pay: 30, Miles: 5, Duration: 30 * time.Minute, Deliveries: 1}   // $60/hr
	routes := []Route{longPay, quick}
	if Ranked(routes, SortPerHour, Filter{}, Settings{})[0] != 1 || Ranked(routes, SortPay, Filter{}, Settings{})[0] != 0 {
		t.Error("$/hr should favor the quick route and total pay the long one")
	}
}

func TestFlags(t *testing.T) {
	got := flags(Route{Fit: FitTight, MultiPickup: true, HeaviestLb: 80}) // the fit is an alert, not a note
	if got != "multi-pickup, heavy 80lb" {
		t.Errorf("flags = %q", got)
	}
}

func TestParseFit(t *testing.T) {
	for in, want := range map[string]Fit{"": FitUnknown, "e": FitEasy, "E": FitEasy, "easy": FitEasy, "t": FitTight, "Tight": FitTight, "n": FitNo, "No": FitNo, "?": FitUnsure, "n/a": FitUnsure, "u": FitUnsure, "Unsure": FitUnsure} {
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
	want := []Route{{Pay: 45.5, Miles: 12, Duration: 75 * time.Minute, Deliveries: 3, Fit: FitTight, MultiPickup: true, Origin: "X", HeaviestLb: 70}}
	if err := s.Save("friday", want); err != nil {
		t.Fatal(err)
	}
	if err := s.Save("monday", want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load("friday")
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], want[0]) {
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
	m.setFocus(fPay)
	m = typeInto(m, "$60")
	m = press(m, tea.KeyEnter)
	m = typeInto(m, "30")
	m = press(m, tea.KeyEnter)
	m = typeInto(m, "1h:30m")
	m = press(m, tea.KeyEnter)
	m = typeInto(m, "4")
	m = press(m, tea.KeyEnter) // on Deliveries: on to Fit
	m = press(m, tea.KeyTab)   // the gray easy
	m = press(m, tea.KeyEnter) // on Fit, the last required field: adds
	if m.err != nil || len(m.routes) != 1 {
		t.Fatalf("err=%v routes=%d", m.err, len(m.routes))
	}
	if r := m.routes[0]; r.Pay != 60 || r.PerHour() != 40 {
		t.Errorf("route = %+v", r)
	}
	if m.focus != fVendor || m.inputs[fPay].Value() != "" {
		t.Error("form should reset to Vendor")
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
	m.setFocus(fPay)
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
	if next.(model).mode != modeConfirm {
		t.Error("q with unsaved routes should ask first")
	}
	if cmd != nil { // only the pencil's blink clock, never a quit
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Error("q with unsaved routes must not quit")
		}
	}
}

func TestFormRejectsBadInput(t *testing.T) {
	m := newModel(Store{})
	m.setFocus(fPay)
	m = typeInto(m, "10")
	m = press(m, tea.KeyTab)
	m = typeInto(m, "0") // zero miles
	m = press(m, tea.KeyTab)
	m = typeInto(m, "30m")
	m = press(m, tea.KeyTab)
	m = typeInto(m, "2")
	m = press(m, tea.KeyEnter)
	m = press(m, tea.KeyEnter) // past Fit
	if m.err == nil || len(m.routes) != 0 {
		t.Errorf("zero miles should be rejected: err=%v routes=%d", m.err, len(m.routes))
	}
}

func TestNoFitRanksLast(t *testing.T) {
	great := Route{Pay: 200, Miles: 10, Duration: time.Hour, Deliveries: 1, Fit: FitNo}
	ok := Route{Pay: 20, Miles: 10, Duration: time.Hour, Deliveries: 1}
	got := Ranked([]Route{great, ok}, SortPerHour, Filter{}, Settings{})
	if got[0] != 1 || got[1] != 0 {
		t.Errorf("Ranked = %v, want the route that fits first", got)
	}
}

func TestFilter(t *testing.T) {
	recentClock(t)                                                                                                // now is 1h after `posted`
	fresh := Route{Pay: 10, Miles: 1, Duration: time.Hour, Deliveries: 1, PostedAt: posted.Add(30 * time.Minute)} // 30m old
	exact := Route{Pay: 10, Miles: 1, Duration: time.Hour, Deliveries: 1, PostedAt: posted}                       // 1h old, on the line
	old := Route{Pay: 10, Miles: 1, Duration: time.Hour, Deliveries: 1, PostedAt: posted.Add(-time.Minute)}       // just over 1h old
	unknown := Route{Pay: 10, Miles: 1, Duration: time.Hour, Deliveries: 1}                                       // no posted time
	routes := []Route{old, fresh, exact, unknown}
	f := Filter{PostedWithin: time.Hour}
	if got := Ranked(routes, SortPerHour, f, Settings{}); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("last 1h = %v, want the 30m and the 1h-old route (on the line counts), not the older or the unknown", got)
	}
	if got := Ranked(routes, SortPerHour, Filter{}, Settings{}); len(got) != 4 {
		t.Errorf("no filter = %v, want all", got)
	}
}

func TestFilterFlow(t *testing.T) {
	m := newModel(Store{})
	recent, stale := recentClock(t)
	m.routes = []Route{
		{Pay: 10, Miles: 1, Duration: 45 * time.Minute, Deliveries: 1, PostedAt: recent},
		{Pay: 10, Miles: 1, Duration: 3 * time.Hour, Deliveries: 1, PostedAt: stale},
	}
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "f")
	if m.mode != modeFilter {
		t.Fatalf("mode = %v, want filter", m.mode)
	}
	m = typeInto(m, "1 30")
	m = press(m, tea.KeyEnter)
	if m.err != nil || m.mode != modeCommand || m.filter.PostedWithin != 90*time.Minute {
		t.Fatalf("err=%v mode=%v filter=%+v", m.err, m.mode, m.filter)
	}
	if len(m.ranked()) != 1 {
		t.Error("filter should hide the route posted 4h ago")
	}
	// Bad input keeps the prompt open and the old filter.
	m = typeInto(m, "f")
	m = typeInto(m, "x")
	m = press(m, tea.KeyEnter)
	if m.err == nil || m.mode != modeFilter || m.filter.PostedWithin != 90*time.Minute {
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
	order := Ranked(routes, SortPerHour, Filter{}, Settings{})
	if order[0] != 1 {
		t.Fatalf("order = %v, want the shorter route first", order)
	}
	if aff := TiebreakAffected(routes, order, SortPerHour, Settings{}); !aff[0] || !aff[1] {
		t.Errorf("affected = %v, want both marked", aff)
	}
}

func TestTieToleranceBoundary(t *testing.T) {
	long := Route{Pay: 40.25, Miles: 10, Duration: time.Hour, Deliveries: 1}      // $40.25/hr
	short := Route{Pay: 20, Miles: 10, Duration: 30 * time.Minute, Deliveries: 1} // $40/hr
	// Exactly $0.25 apart counts as a tie.
	routes := []Route{long, short}
	if order := Ranked(routes, SortPerHour, Filter{}, Settings{}); order[0] != 1 {
		t.Errorf("exactly at the tolerance: order = %v, want shorter first", order)
	}
	// Beyond it, value wins again and nothing is marked.
	long.Pay = 41
	routes = []Route{long, short}
	order := Ranked(routes, SortPerHour, Filter{}, Settings{})
	if order[0] != 0 || len(TiebreakAffected(routes, order, SortPerHour, Settings{})) != 0 {
		t.Errorf("beyond the tolerance: order = %v", order)
	}
}

func TestTiebreakNotMarkedWhenOrderUnchanged(t *testing.T) {
	// The shorter route also pays more per hour, so the rule changed nothing.
	a := Route{Pay: 40, Miles: 10, Duration: 30 * time.Minute, Deliveries: 1} // $80/hr
	b := Route{Pay: 79.9, Miles: 10, Duration: time.Hour, Deliveries: 1}      // $79.90/hr
	routes := []Route{a, b}
	order := Ranked(routes, SortPerHour, Filter{}, Settings{})
	if aff := TiebreakAffected(routes, order, SortPerHour, Settings{}); len(aff) != 0 {
		t.Errorf("affected = %v, want none", aff)
	}
}

func TestTiebreakAppliesToEverySortKey(t *testing.T) {
	slow := Route{Pay: 30, Miles: 10, Duration: 3 * time.Hour, Deliveries: 1}
	fast := Route{Pay: 29.9, Miles: 10, Duration: time.Hour, Deliveries: 1}
	if order := Ranked([]Route{slow, fast}, SortPay, Filter{}, Settings{}); order[0] != 1 {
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

func TestNotes(t *testing.T) {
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
		got := Ranked(routes, k, Filter{}, Settings{})
		if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
			t.Errorf("%v: Ranked = %v, want %v", k, got, want)
		}
		if len(TiebreakAffected(routes, got, k, Settings{})) != 0 {
			t.Errorf("%v: the $ tiebreak should not apply", k)
		}
	}
	if numSortKeys != 11 || SortDeliveries.String() == "" || SortVerdict.String() != "verdict" {
		t.Error("expected eleven sort keys, the verdict first")
	}
}

func TestNonMoneySortIgnoresTolerance(t *testing.T) {
	// 10.0 and 10.1 miles are within 0.25 numerically, but that is dollars only.
	a := Route{Pay: 10, Miles: 10.1, Duration: time.Hour, Deliveries: 1}
	b := Route{Pay: 10, Miles: 10, Duration: 2 * time.Hour, Deliveries: 1}
	if got := Ranked([]Route{a, b}, SortMiles, Filter{}, Settings{}); got[0] != 1 {
		t.Errorf("Ranked = %v, want fewest miles first", got)
	}
}

func TestNetPay(t *testing.T) {
	r := Route{Pay: 50, Miles: 42, Duration: 2 * time.Hour, Deliveries: 1}
	gas := Settings{MPG: 42, GasPerGal: 4, IRSPerMile: 0.76, Basis: BasisGas}
	if got := gas.Net(r); got != 46 { // 42 mi / 42 mpg * $4 = $4
		t.Errorf("gas net = %v, want 46", got)
	}
	irs := gas
	irs.Basis = BasisIRS
	if got := irs.Net(r); math.Abs(got-(50-42*0.76)) > 1e-9 { // $31.92 cost
		t.Errorf("IRS net = %v", got)
	}
	if got := irs.NetPerHour(r); math.Abs(got-(50-31.92)/2) > 1e-9 {
		t.Errorf("IRS net/hr = %v", got)
	}
	if got := (Settings{}).Net(r); got != 50 {
		t.Errorf("no costs: net = %v, want pay", got)
	}
}

func TestNetCanGoNegative(t *testing.T) {
	r := Route{Pay: 10, Miles: 30, Duration: time.Hour, Deliveries: 1}
	s := routeOnlySettings()
	s.Basis = BasisIRS
	if s.Net(r) >= 0 {
		t.Fatalf("net = %v, want negative", s.Net(r))
	}
	if got := money(s.Net(r)); got[0] != '-' || got[1] != '$' {
		t.Errorf("money = %q, want -$x.xx", got)
	}
}

func TestNetSortsChangeTheOrder(t *testing.T) {
	// Pays more but drives far enough that the cost flips the order.
	far := Route{Pay: 60, Miles: 80, Duration: 2 * time.Hour, Deliveries: 1}  // $30/hr gross
	near := Route{Pay: 40, Miles: 10, Duration: 2 * time.Hour, Deliveries: 1} // $20/hr gross
	routes := []Route{far, near}
	s := Settings{MPG: 40, GasPerGal: 4, IRSPerMile: 0.76}
	if Ranked(routes, SortPerHour, Filter{}, s)[0] != 0 {
		t.Fatal("gross $/hr should favor the far route")
	}
	if Ranked(routes, SortNetPerHour, Filter{}, s)[0] != 1 || Ranked(routes, SortNet, Filter{}, s)[0] != 1 {
		t.Error("net sorts should favor the near route")
	}
}

func TestSettingsStore(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	got, err := s.LoadSettings()
	if err != nil || got != DefaultSettings() {
		t.Fatalf("missing file: %+v, %v", got, err)
	}
	want := Settings{MPG: 38, GasPerGal: 3.5, IRSPerMile: 0.7, HomeState: "VA", Timezone: "America/Chicago", TimeFormat: "24-hour", Basis: BasisGas, Miles: MilesFrom}
	if err := s.SaveSettings(want); err != nil {
		t.Fatal(err)
	}
	want.UseVehicle(DefaultVehicle()) // not in the settings file: the active vehicle of .vehicles.json (or the default one) and its mpg and wear
	if err := s.SaveSettings(want); err != nil {
		t.Fatal(err)
	}
	if got, err := s.LoadSettings(); err != nil || got != want {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
	// The settings file must not show up as a saved set.
	if names, _ := s.List(); len(names) != 0 {
		t.Errorf("List = %v, want none", names)
	}
	os.WriteFile(filepath.Join(s.Dir, settingsFile), []byte(`{"mpg":0}`), 0o644)
	if got, err := s.LoadSettings(); err == nil || got != DefaultSettings() {
		t.Errorf("bad file: %+v, %v; want defaults and an error", got, err)
	}
}

func TestCostsScreen(t *testing.T) {
	dir := t.TempDir()
	m := newModel(Store{Dir: dir})
	if m.settings != DefaultSettings() {
		t.Fatalf("settings = %+v, want defaults", m.settings)
	}
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "g")
	if m.mode != modeCosts || m.costInputs[0].Value() != "41" {
		t.Fatalf("mode=%v mpg=%q", m.mode, m.costInputs[0].Value())
	}
	m.costInputs[0].SetValue("50")
	m = press(m, tea.KeyEnter)
	m = press(m, tea.KeyEnter)
	m.costInputs[2].SetValue("0.7")
	m = press(m, tea.KeyEnter)
	m.costInputs[3].SetValue("0.15")
	for m.costFocus != len(m.costInputs)-1 {
		m = press(m, tea.KeyEnter)
	}
	m = press(m, tea.KeyEnter) // past the secrets: saves
	if m.err != nil || m.mode != modeCommand || m.settings.MPG != 50 || m.settings.IRSPerMile != 0.7 || m.settings.WearPerMile != 0.15 {
		t.Fatalf("err=%v mode=%v settings=%+v", m.err, m.mode, m.settings)
	}
	if again := newModel(Store{Dir: dir}); again.settings.MPG != 50 {
		t.Error("costs were not saved")
	}
	// Bad input stays on the screen.
	m = typeInto(m, "g")
	m.costInputs[0].SetValue("0")
	for i := 0; i < len(m.costInputs); i++ {
		m = press(m, tea.KeyEnter)
	}
	if m.err == nil || m.mode != modeCosts {
		t.Errorf("zero mpg: err=%v mode=%v", m.err, m.mode)
	}
}

func TestBasisToggleOrder(t *testing.T) {
	dir := t.TempDir()
	m := newModel(Store{Dir: dir})
	if m.settings.Basis != BasisAfterTax {
		t.Fatalf("default basis = %v, want the one with tax", m.settings.Basis)
	}
	m = press(m, tea.KeyEsc)
	for _, want := range []CostBasis{BasisEstimate, BasisIRS, BasisGas, BasisAfterTax} {
		m = typeInto(m, "x")
		if m.settings.Basis != want {
			t.Fatalf("x gave %v, want %v", m.settings.Basis, want)
		}
	}
	m = typeInto(m, "x") // vehicle
	m = typeInto(m, "x") // IRS
	m = typeInto(m, "x") // gas only
	if again := newModel(Store{Dir: dir}); again.settings.Basis != BasisGas {
		t.Error("basis was not saved")
	}
}

func TestEstimateCost(t *testing.T) {
	s := Settings{MPG: 40, GasPerGal: 4, WearPerMile: 0.12, Basis: BasisEstimate}
	r := Route{Pay: 50, Miles: 100, Duration: 2 * time.Hour, Deliveries: 1}
	// 100 mi: $10 gas + $12 wear.
	if got := s.Net(r); math.Abs(got-28) > 1e-9 {
		t.Errorf("net = %v, want 28", got)
	}
	if d := DefaultSettings(); d.Basis != DefaultBasis || d.WearPerMile != DefaultWearPerMile {
		t.Errorf("defaults = %+v", d)
	}
}

func TestOldSettingsFileGetsTheEstimate(t *testing.T) {
	dir := t.TempDir()
	// Written before the estimate basis existed: no wearPerMile, basis IRS.
	os.WriteFile(filepath.Join(dir, settingsFile),
		[]byte(`{"mpg":40,"gasPerGal":3,"irsPerMile":0.7,"basis":0,"updatedAt":"2026-10-31T00:00:00Z"}`), 0o644)
	got, err := (Store{Dir: dir}).LoadSettings()
	if err != nil || got.Basis != BasisEstimate || got.WearPerMile != DefaultWearPerMile || got.MPG != 40 {
		t.Errorf("got %+v, %v", got, err)
	}
	// A file that has the field keeps its basis, even a zero wear.
	dir = t.TempDir()
	os.WriteFile(filepath.Join(dir, settingsFile),
		[]byte(`{"mpg":40,"gasPerGal":3,"irsPerMile":0.7,"wearPerMile":0,"basis":0,"updatedAt":"2026-10-31T00:00:00Z"}`), 0o644)
	got, _ = (Store{Dir: dir}).LoadSettings()
	if got.Basis != BasisIRS || got.WearPerMile != 0 {
		t.Errorf("got %+v, want basis and wear kept", got)
	}
}

func TestDefaultSortIsNetPerHour(t *testing.T) {
	if m := newModel(Store{}); m.sort != SortNetPerHour {
		t.Errorf("sort = %v, want net $/hr", m.sort)
	}
}

func TestStaleWarning(t *testing.T) {
	updated := time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC)
	s := Settings{UpdatedAt: updated}
	for _, c := range []struct {
		now   time.Time
		stale bool
	}{
		{updated.AddDate(0, 0, 30), false},
		{updated.AddDate(0, 3, 0), false}, // exactly three months is still fine
		{updated.AddDate(0, 3, 1), true},
		{updated.AddDate(1, 0, 0), true},
	} {
		if got := s.StaleWarning(c.now) != ""; got != c.stale {
			t.Errorf("now %v: stale = %v, want %v", c.now.Format("2006-01-02"), got, c.stale)
		}
	}
	if (Settings{}).StaleWarning(updated) == "" {
		t.Error("costs with no date should warn")
	}
	old := CostsStaleMonths
	defer func() { CostsStaleMonths = old }()
	CostsStaleMonths = 1
	if s.StaleWarning(updated.AddDate(0, 2, 0)) == "" {
		t.Error("the months variable should be honored")
	}
}

func TestStaleWarningShownAndClearedBySaving(t *testing.T) {
	dir := t.TempDir()
	old := Settings{MPG: 42, GasPerGal: 3, IRSPerMile: 0.7, UpdatedAt: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)}
	if err := (Store{Dir: dir}).SaveSettings(old); err != nil {
		t.Fatal(err)
	}
	m := newModel(Store{Dir: dir})
	m.now = func() time.Time { return time.Date(2026, time.October, 31, 0, 0, 0, 0, time.UTC) }
	if !strings.Contains(m.View(), "Costs last updated 2026-01-01") {
		t.Fatalf("expected a stale warning in:\n%s", m.View())
	}
	// Toggling the basis is not an update of the numbers.
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "x")
	if !m.settings.UpdatedAt.Equal(old.UpdatedAt) {
		t.Error("x should not change the costs date")
	}
	// Saving the costs screen is.
	m = typeInto(m, "g")
	for i := 0; i < len(m.costInputs); i++ {
		m = press(m, tea.KeyEnter)
	}
	if m.err != nil || strings.Contains(m.View(), "Costs last updated") {
		t.Errorf("err=%v; the warning should clear after saving:\n%s", m.err, m.View())
	}
	if again := newModel(Store{Dir: dir}); again.settings.UpdatedAt.Year() != 2026 || again.settings.UpdatedAt.Month() != time.October {
		t.Errorf("saved date = %v", again.settings.UpdatedAt)
	}
}

func TestFreshDefaultsDoNotWarn(t *testing.T) {
	m := newModel(Store{})
	m.now = func() time.Time { return DefaultsUpdated.AddDate(0, 1, 0) }
	if strings.Contains(m.View(), "⚠") {
		t.Error("defaults a month old should not warn")
	}
	m.now = func() time.Time { return DefaultsUpdated.AddDate(0, 4, 0) }
	if !strings.Contains(m.View(), "⚠") {
		t.Error("defaults four months old should warn")
	}
}

func TestNetPerHourColumnComesBeforePay(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{{Pay: 60, Miles: 30, Duration: time.Hour, Deliveries: 1}}
	header := tableLines(m.table())[2]
	if strings.Index(header, "Net/hr") > strings.Index(header, "Pay") || strings.Count(header, "Net/hr") != 1 {
		t.Errorf("header = %q, want Net/hr once, before Pay", header)
	}
}

func TestCostsScreenShowsSources(t *testing.T) {
	m := newModel(Store{})
	m.beginCosts()
	// Each cost shows its own detail when it is the one you are on, and only then.
	all := ""
	for field := 0; field <= 3; field++ {
		m.costFocus = field
		all += strings.ToLower(plainText(m.costsView()))
		if own := strings.ToLower(plainText(m.costDetail(field))); !strings.Contains(own, "costs.md") {
			t.Errorf("field %d detail has no pointer to COSTS.md: %q", field, own)
		}
	}
	for _, want := range []string{"gasprices.aaa.com", "irs.gov", "repairpal", "costs.md", "unverified", "not measured", "fueleconomy.gov", "midpoint"} {
		if !strings.Contains(all, want) {
			t.Errorf("no cost's detail mentions %q", want)
		}
	}
	m.costFocus = 0
	if v := strings.ToLower(plainText(m.costsView())); strings.Contains(v, "repairpal") || strings.Contains(v, "gasprices.aaa.com") {
		t.Error("the mpg screen shows the wear and gas details too")
	}
}

func TestDescribeAgainstIRS(t *testing.T) {
	s := routeOnlySettings()
	for _, b := range []CostBasis{BasisEstimate, BasisGas} {
		s.Basis = b
		if d := s.Describe(); !strings.Contains(d, "(against IRS $0.760/mi)") {
			t.Errorf("%v: %q should end with the IRS comparison", b, d)
		}
	}
	// On the IRS basis the rate is already the cost, so it isn't repeated.
	s.Basis = BasisIRS
	if d := s.Describe(); strings.Contains(d, "against") {
		t.Errorf("IRS basis: %q should not compare the rate with itself", d)
	}
}

func TestHeaderColumnsAndSortArrow(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{{Pay: 60, Miles: 30, Duration: time.Hour, Deliveries: 1}}
	header := func() string { return tableLines(m.table())[2] }

	h := header()
	order := []string{"Net/hr", "Rte/hr", "$/hr", "Net Pay", "Pay ", "Miles", "Dur", "Del", "$/mi", "$/del"}
	last := -1
	for _, c := range order {
		i := strings.Index(h, c)
		if i <= last {
			t.Fatalf("column %q is out of order in %q", c, h)
		}
		last = i
	}
	if !strings.Contains(h, "Net/hr▼") || strings.Count(h, "▼")+strings.Count(h, "▲") != 1 {
		t.Errorf("default sort should mark only Net/hr: %q", h)
	}
	// Rows line up under their headers whichever column is marked.
	m.sort = SortMiles
	if h = header(); !strings.Contains(h, "Miles▲") || strings.Contains(h, "▼") {
		t.Errorf("miles sort should show an up arrow only on Miles: %q", h)
	}
}

func TestSortCycleFollowsColumns(t *testing.T) {
	m := newModel(Store{})
	m = press(m, tea.KeyEsc)
	want := []SortKey{SortNetPerHour, SortPerHour, SortNet, SortPay, SortPosted, SortMiles, SortDuration,
		SortDeliveries, SortPerMile, SortPerDelivery, SortVerdict, SortNetPerHour} // the verdict is the first sort, so the cycle ends on it
	if m.sort != want[0] {
		t.Fatalf("starts on %v", m.sort)
	}
	for _, k := range want[1:] {
		m = typeInto(m, "s")
		if m.sort != k {
			t.Fatalf("s gave %v, want %v", m.sort, k)
		}
	}
}

func TestNetPerHourFollowedByPerHour(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{{Pay: 60, Miles: 30, Duration: 2 * time.Hour, Deliveries: 1}}
	rows := tableLines(m.table())
	fields := strings.Fields(rows[3])
	// # Route(2 words) ... use the dollar columns: net/hr, no-travel net/hr, $/hr, pay.
	var dollars []string
	for _, f := range fields {
		if strings.HasPrefix(f, "$") || strings.HasPrefix(f, "-$") {
			dollars = append(dollars, strings.TrimRight(f, "¹²³⁴⁵⁶⁷⁸⁹"))
		}
	}
	if len(dollars) < 5 || dollars[0] != money(m.settings.NetPerHour(m.routes[0])) || dollars[1] != "$26" || dollars[2] != "$30" || dollars[4] != "$60.00" || dollars[6] != "$60" {
		t.Errorf("dollar columns = %v, want net/hr, no-travel, $/hr, net pay, pay in full, $/mi, $/del rounded", dollars)
	}
}

func TestShiftSGoesBack(t *testing.T) {
	m := newModel(Store{})
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "S") // from net $/hr (the tests' default): back to the verdict, the first key
	if m.sort != SortVerdict {
		t.Fatalf("S from net $/hr gave %v, want the verdict", m.sort)
	}
	m = typeInto(m, "S") // before the first key: wraps to the last
	if m.sort != SortPerDelivery {
		t.Fatalf("S from the verdict gave %v, want the last key", m.sort)
	}
	m = typeInto(m, "s") // forward to the verdict
	m = typeInto(m, "s") // and past it
	if m.sort != SortNetPerHour {
		t.Errorf("s after S gave %v, want net $/hr", m.sort)
	}
	m = typeInto(m, "s")
	m = typeInto(m, "s")
	m = typeInto(m, "S")
	if m.sort != SortPerHour {
		t.Errorf("s s S gave %v, want $/hr", m.sort)
	}
}

// rankMarks maps each row's label to the superscript after its Net/hr value (the first dollar column).
func rankMarks(table string) map[string]string {
	label := regexp.MustCompile(`Route \d+`)
	mark := regexp.MustCompile(`^[^$]*?-?\$\d+\.\d\d([¹²³⁴⁵⁶⁷⁸⁹]?)`)
	out := map[string]string{}
	for _, l := range tableLines(table)[3:] {
		if lab := label.FindString(l); lab != "" {
			// The first dollar value after the label is the Net/hr column.
			if m := mark.FindStringSubmatch(l); m != nil && m[1] != "" {
				out[lab] = m[1]
			}
		}
	}
	return out
}

func TestTopRoutesMarkedWhateverTheSort(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{} // no costs, so net = pay
	hour := time.Hour
	m.routes = []Route{
		{Pay: 10, Miles: 1, Duration: hour, Deliveries: 1},             // Route 1
		{Pay: 50, Miles: 9, Duration: hour, Deliveries: 1},             // Route 2: best
		{Pay: 40, Miles: 8, Duration: hour, Deliveries: 1},             // Route 3
		{Pay: 30, Miles: 7, Duration: hour, Deliveries: 1},             // Route 4
		{Pay: 20, Miles: 2, Duration: hour, Deliveries: 1},             // Route 5
		{Pay: 99, Miles: 3, Duration: hour, Deliveries: 1, Fit: FitNo}, // never ranked
	}
	for _, k := range []SortKey{SortNetPerHour, SortMiles, SortPerDelivery} {
		m.sort = k
		got := TopByNetPerHour(m.routes, m.filter, m.settings)
		if len(got) != 3 || got[1] != 1 || got[2] != 2 || got[3] != 3 {
			t.Fatalf("sort %v: top = %v, want routes 1, 2, 3 ranked 1, 2, 3", k, got)
		}
		marks := rankMarks(m.table())
		if len(marks) != 3 || marks["Route 2"] != "¹" || marks["Route 3"] != "²" || marks["Route 4"] != "³" {
			t.Errorf("sort %v: marks = %v\n%s", k, marks, m.table())
		}
	}
}

func TestTopRoutesMarkedRespectsFilterAndCount(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	recent, stale := recentClock(t)
	m.routes = []Route{
		{Pay: 90, Miles: 1, Duration: 3 * time.Hour, Deliveries: 1, PostedAt: stale}, // $30/hr, hidden by the filter
		{Pay: 20, Miles: 1, Duration: time.Hour, Deliveries: 1, PostedAt: recent},    // $20/hr
		{Pay: 10, Miles: 1, Duration: time.Hour, Deliveries: 1, PostedAt: recent},    // $10/hr
	}
	m.filter = Filter{PostedWithin: 2 * time.Hour}
	if top := TopByNetPerHour(m.routes, m.filter, m.settings); len(top) != 2 || top[0] != 0 || top[1] != 1 || top[2] != 2 {
		t.Errorf("top = %v, want only the two visible routes", top)
	}
	old := TopRoutesMarked
	defer func() { TopRoutesMarked = old }()
	TopRoutesMarked = 1
	if top := TopByNetPerHour(m.routes, m.filter, m.settings); len(top) != 1 || top[1] != 1 {
		t.Errorf("top = %v, want just route 1", top)
	}
}

func TestSuperscript(t *testing.T) {
	for n, want := range map[int]string{1: "¹", 2: "²", 3: "³", 9: "⁹", 0: " ", 10: " ", -1: " "} {
		if got := Superscript(n); got != want {
			t.Errorf("Superscript(%d) = %q, want %q", n, got, want)
		}
	}
	old := TopRoutesMarked
	defer func() { TopRoutesMarked = old }()
	TopRoutesMarked = 50
	var routes []Route
	for i := 0; i < 12; i++ {
		routes = append(routes, Route{Pay: float64(10 + i), Miles: 1, Duration: time.Hour, Deliveries: 1})
	}
	if got := TopByNetPerHour(routes, Filter{}, Settings{}); len(got) != 9 {
		t.Errorf("ranked %d routes, want the cap of 9", len(got))
	}
}

func countSuperscripts(s string) int {
	n := 0
	for _, r := range s {
		if strings.ContainsRune("¹²³⁴⁵⁶⁷⁸⁹", r) {
			n++
		}
	}
	return n
}

func TestEveryColumnRanksItsOwnTopThree(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	h := time.Hour
	m.routes = []Route{
		{Pay: 10, Miles: 50, Duration: 5 * h, Deliveries: 9},             // Route 1: worst everywhere
		{Pay: 80, Miles: 40, Duration: 4 * h, Deliveries: 8},             // Route 2
		{Pay: 70, Miles: 3, Duration: 3 * h, Deliveries: 7},              // Route 3: fewest miles
		{Pay: 60, Miles: 30, Duration: 2 * h, Deliveries: 6},             // Route 4
		{Pay: 50, Miles: 20, Duration: h, Deliveries: 1},                 // Route 5: shortest, fewest deliveries
		{Pay: 999, Miles: 1, Duration: h / 4, Deliveries: 1, Fit: FitNo}, // never ranked
	}
	table := m.table()
	want := 0
	for k := SortKey(0); k < numSortKeys; k++ {
		if k == SortVerdict {
			continue // no column of its own: the advice column shows it
		}
		top := TopBy(m.routes, k, m.filter, m.settings)
		want += len(top)
		if top[5] != 0 {
			t.Errorf("%v: the route that doesn't fit was ranked", k)
		}
	}
	if got := countSuperscripts(table); got != want || want != 9*3 {
		t.Errorf("%d superscripts, want %d (3 columns x 9):\n%s", got, want, table)
	}
	row := func(label string) string {
		for _, l := range strings.Split(table, "\n") {
			if strings.Contains(l, label+" ") {
				return l
			}
		}
		t.Fatalf("no row for %s", label)
		return ""
	}
	// Route 3 has the fewest miles, Route 5 the shortest time and fewest deliveries.
	if !strings.Contains(row("Route 3"), "3¹") {
		t.Errorf("Route 3 should rank 1st by miles: %q", row("Route 3"))
	}
	if r5 := row("Route 5"); !strings.Contains(r5, "1h:00m¹") || !strings.Contains(r5, "1¹") {
		t.Errorf("Route 5 should rank 1st by time and by deliveries: %q", r5)
	}
	if strings.ContainsAny(row("Route 6"), "¹²³") {
		t.Errorf("a route that doesn't fit has marks: %q", row("Route 6"))
	}
	if strings.ContainsAny(row("Route 1"), "¹²³") {
		t.Errorf("the worst route in every column has marks: %q", row("Route 1"))
	}
}

func TestSortedColumnHeaderStillHasItsArrow(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{{Pay: 60, Miles: 30, Duration: time.Hour, Deliveries: 1}}
	m.sort = SortPerDelivery
	if h := tableLines(m.table())[2]; !strings.Contains(h, "$/del▼") || strings.Count(h, "▼")+strings.Count(h, "▲") != 1 {
		t.Errorf("header = %q", h)
	}
}

func TestSelectedRowKeepsGrayRanksAndReversesItsRankNumber(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{
		{Pay: 50, Miles: 5, Duration: time.Hour, Deliveries: 1},
		{Pay: 40, Miles: 9, Duration: 2 * time.Hour, Deliveries: 2},
	}
	const gray = "38;5;245"
	if !strings.Contains(m.table(), gray) {
		t.Fatal("ranks should be gray when no row is selected")
	}
	m = press(m, tea.KeyEsc) // command mode selects row 0
	rows := tableLines(m.table())
	var selected, other string
	for _, l := range rows {
		switch {
		case strings.Contains(plainText(l), "Route 1"):
			selected = l
		case strings.Contains(plainText(l), "Route 2"):
			other = l
		}
	}
	if selected == "" || other == "" {
		t.Fatalf("rows not found:\n%s", m.table())
	}
	if !strings.Contains(selected, gray) {
		t.Errorf("the selected row keeps its gray ranks: %q", selected)
	}
	if !strings.HasPrefix(selected, "\x1b[7m1") {
		t.Errorf("the selected row's rank number should be a reversed block: %q", selected)
	}
	if !strings.Contains(selected, "\x1b[4") || strings.Contains(other, "\x1b[4") {
		t.Errorf("only the selected row is underlined:\n%q\n%q", selected, other)
	}
	if !strings.Contains(other, gray) {
		t.Errorf("other rows keep gray ranks: %q", other)
	}
	if !strings.Contains(selected, "¹") {
		t.Errorf("the selected row should still show its ranks: %q", selected)
	}
}

func TestEmptyRankCellsAreNotStyled(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := newModel(Store{})
	m.settings = Settings{}
	// Five routes so the last has no rank in some columns.
	for i := 0; i < 8; i++ {
		m.routes = append(m.routes, Route{Pay: float64(10 * (i + 1)), Miles: float64(i + 1), Duration: time.Hour, Deliveries: 1})
	}
	// Count gray runs: each must hold a superscript, never a bare space.
	table := m.table()
	for _, seg := range strings.Split(table, "\x1b[38;5;245m")[1:] {
		body, _, _ := strings.Cut(seg, "\x1b[0m")
		if strings.TrimSpace(body) == "" {
			t.Fatalf("a gray run holds only spaces: %q", body)
		}
	}
}

func TestPickupColumnSitsBetweenRouteAndTheAlertsAndThereIsNoFitLetter(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{
		{Pay: 50, Miles: 5, Duration: time.Hour, Deliveries: 1, Fit: FitEasy},
		{Pay: 40, Miles: 9, Duration: time.Hour, Deliveries: 1, Fit: FitTight, MultiPickup: true},
		{Pay: 30, Miles: 9, Duration: time.Hour, Deliveries: 1},
		{Pay: 99, Miles: 9, Duration: time.Hour, Deliveries: 1, Fit: FitNo},
	}
	rows := tableLines(m.table())
	col := rankWidth(4) + len("Route 1") + routeGap + 2 // the rank column, the Route column ("Route N" is the longest here), the gap, the entry column and its space
	if got := []rune(rows[2])[col]; got != []rune(MultiPickupMark)[0] || strings.Contains(rows[2], "F") {
		t.Fatalf("header = %q: want %s at %d and no F", rows[2], MultiPickupMark, col)
	}
	// Rows are ranked: easy, tight (and multi-pickup), unknown, then does-not-fit last.
	for i, want := range []bool{false, true, false, false} {
		if got := []rune(rows[3+i])[col] == []rune(MultiPickupMark)[0]; got != want {
			t.Errorf("row %d: pickup mark = %v, want %v: %q", i+1, got, want, rows[3+i])
		}
	}
	if !strings.Contains(rows[6], "$99") {
		t.Errorf("the route that does not fit ranks last: %q", rows[6])
	}
}

func TestTightAndNoFitAreAlertsDrawnInTheirColours(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{
		{Pay: 50, Miles: 5, Duration: time.Hour, Deliveries: 1, Fit: FitTight},
		{Pay: 40, Miles: 9, Duration: time.Hour, Deliveries: 1, Fit: FitNo},
	}
	var r1, r2 string
	for _, l := range tableLines(m.table()) {
		if strings.Contains(l, "Route 1") {
			r1 = l
		}
		if strings.Contains(l, "Route 2") {
			r2 = l
		}
	}
	if !strings.Contains(r1, "\x1b[1;33m"+AlertTight.Symbol()) || !strings.Contains(r2, "\x1b[1;31m"+AlertNoFit.Symbol()) {
		t.Fatalf("tight should be a yellow alert and does-not-fit a red one:\n%q\n%q", r1, r2)
	}
}

func TestMultiPickupMarkIsOneCellAndAligned(t *testing.T) {
	if lipgloss.Width(MultiPickupMark) != 1 || MultiPickupMark != "⇶" {
		t.Fatalf("MultiPickupMark = %q (%d cells), want ⇶ in one cell", MultiPickupMark, lipgloss.Width(MultiPickupMark))
	}
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{
		{Pay: 50, Miles: 5, Duration: time.Hour, Deliveries: 1},
		{Pay: 40, Miles: 9, Duration: time.Hour, Deliveries: 1, MultiPickup: true},
	}
	rows := tableLines(m.table())
	head := strings.TrimSuffix(rows[2], "Notes")
	multi, _, _ := strings.Cut(rows[4], "multi-pickup")
	if !strings.Contains(multi, MultiPickupMark) || lipgloss.Width(multi) != lipgloss.Width(head) {
		t.Errorf("multi-pickup row is %d cells, header %d:\n%s\n%s", lipgloss.Width(multi), lipgloss.Width(head), rows[2], rows[4])
	}
}

func TestRouteModesFitTheirWidthAndAlign(t *testing.T) {
	cases := []Route{
		{Origin: "Bethesda Metro Center Garage", Destination: "Dulles International Airport"},
		{Origin: "A", Destination: "B"},
		{Origin: "Only a start that is quite long indeed"},
		{Destination: "Only an end that is quite long indeed"},
		{},
		{Origin: "東京駅の北口", Destination: "羽田空港第三ターミナル"}, // double-width characters
	}
	for rm := routeMode(0); rm < numRouteModes; rm++ {
		m := newModel(Store{})
		m.settings = Settings{}
		m.routeMode = rm
		for i, c := range cases {
			c.Pay, c.Miles, c.Duration, c.Deliveries = float64(10+i), 5, time.Hour, 1
			m.routes = append(m.routes, c)
			if w := segmentsWidth(routeSegments(c, i+1, rm, "MD")); w > rm.Width() {
				t.Errorf("%v: case %d is %d cells, over the %d-cell column", rm, i, w, rm.Width())
			}
		}
		rows := tableLines(m.table())
		head := lipgloss.Width(strings.TrimSuffix(rows[2], "Notes"))
		for _, row := range rows[3 : 3+len(cases)] {
			if w := lipgloss.Width(row); w != head {
				t.Errorf("%v: row is %d cells, header %d:\n%s\n%s", rm, w, head, rows[2], row)
			}
		}
	}
}

func TestStartLabel(t *testing.T) {
	for _, c := range []struct{ start, home, want string }{
		{"Glen Burnie, MD", "MD", "GB→"},
		{"Sterling, VA", "MD", "S,VA→"},
		{"Sterling VA", "MD", "S,VA→"},
		{"Glen Burnie, MD", "VA", "GB,MD→"},
		{"glen burnie, md", "MD", "GB→"},
		{"Glen Burnie MD", "MD", "GB→"},
		{"Washington, DC", "MD", "W,DC→"},
		{"Home", "MD", "H→"},
		{"Silver Spring", "MD", "SS→"},
		{"Winston-Salem, NC", "MD", "WS,NC→"},
		{"Bethesda Metro Center Garage", "MD", "BMCG→"},
		{"Bethesda Metro Center Garage, VA", "MD", "BMCG,VA→"},
		{"A B C D E F G H, VA", "MD", "ABCD,VA→"}, // initials are cut to keep it within 8 cells
		{"Mount Rainier, Maryland", "MD", "MR→"},  // full state names become their codes
		{"Sterling, Virginia", "MD", "S,VA→"},
		{"Fort Meade, D.C.", "MD", "FM,DC→"},
		{"  ", "MD", "?→"},
	} {
		got := OriginLabel(c.start, c.home)
		if got != c.want {
			t.Errorf("OriginLabel(%q, %q) = %q, want %q", c.start, c.home, got, c.want)
		}
		if runewidth.StringWidth(got) > maxOriginCells {
			t.Errorf("%q is %d cells, over %d", got, runewidth.StringWidth(got), maxOriginCells)
		}
	}
}

func TestNormalizeAndSplitState(t *testing.T) {
	for in, want := range map[string]string{
		"MD": "MD", "md": "MD", " Maryland ": "MD", "west virginia": "WV", "D.C.": "DC",
		"District of Columbia": "DC", "NEW YORK": "NY",
	} {
		if got, ok := NormalizeState(in); !ok || got != want {
			t.Errorf("NormalizeState(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "XX", "Narnia", "M", "Mary land"} {
		if got, ok := NormalizeState(in); ok {
			t.Errorf("NormalizeState(%q) = %q, want not a state", in, got)
		}
	}
	for in, want := range map[string][2]string{
		"Sterling, VA":                    {"Sterling", "VA"},
		"Sterling VA":                     {"Sterling", "VA"},
		"Sterling Virginia":               {"Sterling", "VA"},
		"Charleston West Virginia":        {"Charleston", "WV"},
		"Washington District of Columbia": {"Washington", "DC"},
		"Washington, DC":                  {"Washington", "DC"},
		"Virginia Beach":                  {"Virginia Beach", ""}, // a state name needs a place before it
		"Washington":                      {"Washington", ""},
		"New York":                        {"New York", ""},
		"Home HQ":                         {"Home HQ", ""}, // HQ isn't a state
		"Go in":                           {"Go in", ""},   // lower case two letters stay words without a comma
		"Burnie, Narnia":                  {"Burnie, Narnia", ""},
	} {
		if p, st := splitState(in); p != want[0] || st != want[1] {
			t.Errorf("splitState(%q) = (%q, %q), want %v", in, p, st, want)
		}
	}
}

func TestHomeStateSettingAndCostsScreen(t *testing.T) {
	dir := t.TempDir()
	m := newModel(Store{Dir: dir})
	if m.settings.HomeState != "MD" {
		t.Fatalf("default home state = %q", m.settings.HomeState)
	}
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "g")
	if m.costInputs[4].Value() != "MD" {
		t.Fatalf("home state input = %q", m.costInputs[4].Value())
	}
	m.costInputs[4].SetValue("Virginia")
	for i := 0; i < len(m.costInputs); i++ {
		m = press(m, tea.KeyEnter)
	}
	if m.err != nil || m.settings.HomeState != "VA" {
		t.Fatalf("err=%v home state=%q, want VA", m.err, m.settings.HomeState)
	}
	if again := newModel(Store{Dir: dir}); again.settings.HomeState != "VA" {
		t.Errorf("not saved: %q", again.settings.HomeState)
	}
	// Not a state: stays on the screen.
	m = typeInto(m, "g")
	m.costInputs[4].SetValue("Narnia")
	for i := 0; i < len(m.costInputs); i++ {
		m = press(m, tea.KeyEnter)
	}
	if m.err == nil || m.mode != modeCosts || m.settings.HomeState != "VA" {
		t.Errorf("Narnia: err=%v mode=%v home=%q", m.err, m.mode, m.settings.HomeState)
	}
	// Ctrl+R restores the default, home state included.
	m = press(m, tea.KeyCtrlR)
	if m.costInputs[4].Value() != "MD" {
		t.Errorf("Ctrl+R left home state %q", m.costInputs[4].Value())
	}
}

func TestOldSettingsFileGetsTheDefaultHomeState(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, settingsFile),
		[]byte(`{"mpg":40,"gasPerGal":3,"irsPerMile":0.7,"wearPerMile":0.1,"basis":0,"updatedAt":"2026-10-31T00:00:00Z"}`), 0o644)
	if got, err := (Store{Dir: dir}).LoadSettings(); err != nil || got.HomeState != "MD" {
		t.Errorf("got %+v, %v", got, err)
	}
	os.WriteFile(filepath.Join(dir, settingsFile),
		[]byte(`{"mpg":40,"gasPerGal":3,"irsPerMile":0.7,"wearPerMile":0.1,"homeState":"Maryland","updatedAt":"2026-10-31T00:00:00Z"}`), 0o644)
	if _, err := (Store{Dir: dir}).LoadSettings(); err == nil {
		t.Error("a home state that isn't a two-letter code should be rejected")
	}
}

func TestInitialsLayoutIsTheDefault(t *testing.T) {
	if m := newModel(Store{}); m.routeMode != routeInitials {
		t.Errorf("default layout = %v, want initials", m.routeMode)
	}
	segs := routeSegments(Route{Origin: "Sterling, VA", Destination: "Fort George G. Meade, MD"}, 1, routeInitials, "MD")
	if len(segs) != 2 || segs[0].text != "S,VA→" || !segs[0].dim || segs[1].text != "FortGeorgeG.Meade" || segs[1].dim {
		t.Fatalf("segments = %+v: want S,VA→ then FortGeorgeG.Meade (no spaces, no home state, punctuation kept)", segs)
	}
}

func TestInitialsLayoutRules(t *testing.T) {
	seg := func(r Route, rm routeMode, home string) []segment { return routeSegments(r, 1, rm, home) }

	// The home state is dropped at either end; any other state is a two-letter code.
	got := seg(Route{Origin: "Glen Burnie, Maryland", Destination: "Rockville, Virginia"}, routeInitials, "MD")
	if got[0].text != "GB→" || got[1].text != "Rockville,VA" {
		t.Errorf("home MD: %+v", got)
	}
	if got := seg(Route{Origin: "Glen Burnie, MD", Destination: "Rockville, MD"}, routeInitials, "VA"); got[0].text != "GB,MD→" || got[1].text != "Rockville,MD" {
		t.Errorf("home VA: %+v", got)
	}
	if got := seg(Route{Origin: "Glen Burnie, MD", Destination: "Rockville, MD"}, routeInitials, ""); got[0].text != "GB,MD→" || got[1].text != "Rockville,MD" {
		t.Errorf("no home state shows every state: %+v", got)
	}
	// No spaces anywhere in the places, and nothing between the arrow and the destination.
	for _, sg := range seg(Route{Origin: "Mount Rainier", Destination: "Dulles International Airport"}, routeInitials, "MD") {
		if strings.Contains(sg.text, " ") {
			t.Errorf("segment %q has a space", sg.text)
		}
	}
	// A long destination is clipped, never the start, and the row fits the column.
	long := seg(Route{Origin: "Sterling, VA", Destination: "Dulles International Airport, Virginia"}, routeInitials, "MD")
	if long[0].text != "S,VA→" || !strings.HasSuffix(long[1].text, "…VA") || segmentsWidth(long) > routeInitials.Width() {
		t.Errorf("long: %+v (%d cells)", long, segmentsWidth(long))
	}
	// A route with one end, or neither.
	if got := seg(Route{Origin: "Sterling, VA"}, routeInitials, "MD"); len(got) != 1 || got[0].text != "S,VA→" || !got[0].dim {
		t.Errorf("start only: %+v", got)
	}
	if got := seg(Route{Destination: "Fort Meade, Maryland"}, routeInitials, "MD"); len(got) != 1 || got[0].text != "→FortMeade" {
		t.Errorf("end only: %+v", got)
	}
	if got := seg(Route{}, routeInitials, "MD"); got[0].text != "Route 1" {
		t.Errorf("neither: %+v", got)
	}
}

func TestSpacelessLayoutKeepsTheWholeStart(t *testing.T) {
	segs := routeSegments(Route{Origin: "Sterling, VA", Destination: "Fort George G. Meade, MD"}, 1, routeSpaceless, "MD")
	if len(segs) != 2 || segs[0].text != "Sterling,VA→" || !segs[0].dim || segs[1].text != "FortGeorgeG.Meade" || segs[1].dim {
		t.Fatalf("segments = %+v", segs)
	}
	if segmentsWidth(segs) > routeSpaceless.Width() {
		t.Errorf("%d cells, over the %d-cell column", segmentsWidth(segs), routeSpaceless.Width())
	}
	// Same rules as the initials layout for the home state.
	if got := routeSegments(Route{Origin: "Glen Burnie, MD", Destination: "Bowie, Maryland"}, 1, routeSpaceless, "MD"); got[0].text != "GlenBurnie→" || got[1].text != "Bowie" {
		t.Errorf("home MD: %+v", got)
	}
	if got := routeSegments(Route{Origin: "Glen Burnie, MD", Destination: "Bowie, Maryland"}, 1, routeSpaceless, "VA"); got[0].text != "GlenBurnie,MD→" || got[1].text != "Bowie,MD" {
		t.Errorf("home VA: %+v", got)
	}
	long := routeSegments(Route{Origin: "Home", Destination: "A Very Long Destination Name Indeed, Virginia"}, 1, routeSpaceless, "MD")
	if long[0].text != "Home→" || segmentsWidth(long) > routeSpaceless.Width() || !strings.HasSuffix(long[1].text, "…VA") {
		t.Errorf("long: %+v", long)
	}
}

func TestStartIsFaintAndDestinationIsNot(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{
		{Pay: 90, Miles: 5, Duration: time.Hour, Deliveries: 1, Origin: "Sterling, VA", Destination: "Dulles"},
		{Pay: 40, Miles: 9, Duration: time.Hour, Deliveries: 1, Origin: "Sterling, VA", Destination: "Dulles"}, // not the top row, so no bold green
	}
	for _, rm := range []routeMode{routeInitials, routeSpaceless} {
		m.routeMode = rm
		second := tableLines(m.table())[4]
		if !strings.Contains(second, "\x1b[2m") {
			t.Errorf("%v: the start should be faint: %q", rm, second)
		}
		if strings.Contains(second, "\x1b[2mDulles") {
			t.Errorf("%v: the destination must not be faint: %q", rm, second)
		}
	}
}

func TestRKeyCyclesBetweenTheTwoLayouts(t *testing.T) {
	m := newModel(Store{})
	m = press(m, tea.KeyEsc)
	m = typeInto(m, "r")
	if m.routeMode != routeSpaceless || !strings.Contains(m.status, "no spaces") {
		t.Errorf("mode %v, status %q", m.routeMode, m.status)
	}
	m = typeInto(m, "r")
	if m.routeMode != routeInitials {
		t.Errorf("r again should return to initials, got %v", m.routeMode)
	}
}

func TestClippedDestinationKeepsItsState(t *testing.T) {
	const in = "Dulles International Airport, Virginia"
	// It fits: the comma, no ellipsis.
	if got := compactClipped(in, "MD", 30); got != "DullesInternationalAirport,VA" {
		t.Errorf("fits: %q", got)
	}
	// It doesn't: the city is cut and the ellipsis takes the comma's place.
	for w := 6; w < 29; w++ {
		got := compactClipped(in, "MD", w)
		if runewidth.StringWidth(got) != w {
			t.Errorf("w=%d: %q is %d cells, want it to use them all", w, got, runewidth.StringWidth(got))
		}
		if !strings.HasSuffix(got, "…VA") || !strings.HasPrefix(got, "Dulles"[:min(w-3, 6)]) {
			t.Errorf("w=%d: %q should be a cut city, then …VA", w, got)
		}
	}
	if got := compactClipped(in, "MD", 23); got != "DullesInternationalA…VA" {
		t.Errorf("w=23: %q", got)
	}
	// No state to keep (it is the home state, or there is none): a plain trailing ellipsis.
	if got := compactClipped("Dulles International Airport, Maryland", "MD", 12); got != "DullesInter…" {
		t.Errorf("home state: %q", got)
	}
	if got := compactClipped("Dulles International Airport", "MD", 12); got != "DullesInter…" {
		t.Errorf("no state: %q", got)
	}
	// Too narrow to keep a city and the state: fall back to a plain clip.
	if got := compactClipped(in, "MD", 3); runewidth.StringWidth(got) > 3 {
		t.Errorf("w=3: %q", got)
	}
}

func TestRouteColumnIsAsWideAsTheLongestRouteShown(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{
		{Pay: 50, Miles: 5, Duration: time.Hour, Deliveries: 1, Origin: "Sterling, VA", Destination: "Fort Meade", MultiPickup: true},
		{Pay: 40, Miles: 5, Duration: time.Hour, Deliveries: 1, Origin: "Bowie", Destination: "Largo", MultiPickup: true},
	}
	longest := segmentsWidth(routeSegments(m.routes[0], 1, routeInitials, "MD")) // "S,VA→FortMeade"
	fitCol := rankWidth(2) + longest + routeGap + 2                              // and the one-cell entry column with its space
	rows := tableLines(m.table())
	pick := []rune(MultiPickupMark)[0]
	if got := []rune(rows[2])[fitCol]; got != pick {
		t.Errorf("%s should be at %d, %q: %q", MultiPickupMark, fitCol, string(got), rows[2])
	}
	for i := range 2 {
		if got := []rune(rows[3+i])[fitCol]; got != pick {
			t.Errorf("row %d: %q at %d, want %s: %q", i+1, string(got), fitCol, MultiPickupMark, rows[3+i])
		}
	}
	// The longest row has exactly routeGap spaces, then the (blank) entry cell and its space, before the pickup mark.
	longRow := []rune(rows[3])
	before := routeGap + 2
	if string(longRow[fitCol-before:fitCol]) != strings.Repeat(" ", before) || longRow[fitCol-before-1] == ' ' {
		t.Errorf("gap after the longest route: %q", string(longRow[:fitCol+1]))
	}
	// Short routes alone: the column shrinks further, but not below the "Route" header (with the
	// typical-values row off, since its label is wider).
	m.routes = []Route{{Pay: 50, Miles: 5, Duration: time.Hour, Deliveries: 1, Origin: "A", Destination: "B", MultiPickup: true}}
	m.norm = normOff
	rows = tableTop(m.table())
	if got := []rune(rows[2])[rankWidth(1)+len("Route")+routeGap+2]; got != []rune(MultiPickupMark)[0] {
		t.Errorf("with short routes the pickup column should follow the Route header: %q", rows[2])
	}
	// With the typical-values row on, its label ("median") is wider than the heading, so the
	// Route column is at least that wide.
	m.norm = normMedian
	lines := tableTop(m.table())
	if got := []rune(lines[3])[rankWidth(1)+len("median")+routeGap+2]; got != []rune(MultiPickupMark)[0] {
		t.Errorf("with the row on, the pickup column should follow the label's width: %q", lines[3])
	}
}

func TestManyDeliveriesThreshold(t *testing.T) {
	for n, want := range map[int]bool{1: false, 8: false, 9: true, 20: true} {
		if got := (Route{Deliveries: n}).Many(); got != want {
			t.Errorf("%d deliveries: Many = %v, want %v", n, got, want)
		}
	}
	old := ManyDeliveries
	defer func() { ManyDeliveries = old }()
	ManyDeliveries = 3
	if !(Route{Deliveries: 4}).Many() || (Route{Deliveries: 3}).Many() {
		t.Error("the threshold variable should be honored")
	}
}

func TestManyDeliveriesAreYellowExceptWhenSelected(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{
		{Pay: 90, Miles: 5, Duration: time.Hour, Deliveries: 9, Origin: "A", Destination: "B"}, // top row
		{Pay: 40, Miles: 9, Duration: time.Hour, Deliveries: 8, Origin: "A", Destination: "B"},
		{Pay: 30, Miles: 9, Duration: time.Hour, Deliveries: 12, Origin: "A", Destination: "B"},
	}
	// The yellow digit(s) of the Del column, padded to the column, then a reset.
	yellow := func(row, digits string) bool { return strings.Contains(row, "\x1b[1;33m"+digits+"\x1b[0m") }
	rows := tableLines(m.table())
	if !yellow(rows[3], "9") || !yellow(rows[5], "12") {
		t.Errorf("9 and 12 deliveries should be yellow:\n%q\n%q", rows[3], rows[5])
	}
	if yellow(rows[4], "8") {
		t.Errorf("8 deliveries (not over the threshold) must not be yellow: %q", rows[4])
	}
	// The selected row can't be coloured (reversed it is a block): no yellow there.
	m = press(m, tea.KeyEsc) // selects row 1
	rows = tableLines(m.table())
	if yellow(rows[3], "9") {
		t.Errorf("the selected row must not use the yellow: %q", rows[3])
	}
	if !yellow(rows[5], "12") {
		t.Errorf("other rows keep it: %q", rows[5])
	}
}

func TestDeliveryColumnStillAlignsWithItsHeader(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = []Route{
		{Pay: 50, Miles: 5, Duration: time.Hour, Deliveries: 12, Origin: "A", Destination: "B"},
		{Pay: 40, Miles: 9, Duration: time.Hour, Deliveries: 3, Origin: "A", Destination: "B"},
	}
	rows := tableLines(m.table())
	head := lipgloss.Width(strings.TrimSuffix(rows[2], "Notes"))
	for _, row := range rows[3:5] {
		if w := lipgloss.Width(row); w != head {
			t.Errorf("row is %d cells, header %d:\n%s\n%s", w, head, rows[2], row)
		}
	}
}

func TestAVendorStandsWhereAMissingDestinationWould(t *testing.T) {
	text := func(r Route) string {
		out := ""
		for _, s := range routeSegments(r, 1, routeInitials, "MD") {
			out += s.text
		}
		return out
	}
	for _, c := range []struct {
		r    Route
		want string
	}{
		{Route{Vendor: "Omaha Steaks"}, "→Omaha Steaks"},
		{Route{Origin: "Glen Burnie, MD", Vendor: "CVS"}, "GB→CVS"},
		{Route{Origin: "Glen Burnie, MD", Destination: "Bowie, MD", Vendor: "CVS"}, "GB→Bowie·CVS"},
		{Route{Destination: "Bowie, MD", Vendor: "Omaha Steaks Outlet Store"}, "→Bowie·Omaha Steak…"},
		{Route{}, "Route 1"},
	} {
		if got := text(c.r); got != c.want {
			t.Errorf("%+v is %q, want %q", c.r, got, c.want)
		}
	}
}

func TestRoutesWithTheSameTextAreNumbered(t *testing.T) {
	walmart := Route{Vendor: "Walmart"}
	routes := []Route{walmart, {Vendor: "CVS"}, walmart, {}, {}, walmart}
	got := duplicateNumbers(routes, routeInitials, "MD")
	for i, want := range []int{1, 0, 2, 0, 0, 3} { // two empty routes are "Route 4" and "Route 5" already
		if got[i] != want {
			t.Errorf("route %d is numbered %d, want %d (all %v)", i+1, got[i], want, got)
		}
	}
	var out string
	for _, s := range routeSegmentsN(walmart, 3, routeInitials, "MD", 2) {
		out += s.text
	}
	if out != "→Walmart #2" {
		t.Errorf("numbered text = %q", out)
	}
	long := Route{Vendor: "A Very Long Vendor Name Indeed Inc"}
	if w := segmentsWidth(routeSegmentsN(long, 1, routeInitials, "MD", 12)); w > routeInitials.Width() {
		t.Errorf("number pushed the text to %d cells", w)
	}
}

func TestTheTableNumbersDuplicateRoutes(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{
		{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "Walmart"},
		{Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "Walmart"},
	}
	v := plainText(m.table())
	if !strings.Contains(v, "→Walmart #1") || !strings.Contains(v, "→Walmart #2") {
		t.Errorf("table:\n%s", v)
	}
}

func TestTheVendorAfterTheDestinationNeverCrowdsItOut(t *testing.T) {
	long := Route{Origin: "Sterling, VA", Destination: "A Very Long Destination Name Indeed, Virginia", Vendor: "Walmart"}
	segs := routeSegments(long, 1, routeInitials, "MD")
	if len(segs) != 2 {
		t.Errorf("a destination that fills the column leaves no room for the vendor: %+v", segs)
	}
	for _, rm := range []routeMode{routeInitials, routeSpaceless} {
		r := Route{Origin: "Glen Burnie, MD", Destination: "Bowie, MD", Vendor: "A Very Long Vendor Name Indeed"}
		got := routeSegmentsN(r, 1, rm, "MD", 3)
		if w := segmentsWidth(got); w > rm.Width() {
			t.Errorf("%v: %d cells", rm, w)
		}
		vendor, number := got[len(got)-2], got[len(got)-1] // the number is its own piece, so a mark on the vendor stops before it
		if !strings.HasPrefix(vendor.text, "·") || !vendor.dim || !vendor.vendor || number.text != " #3" || number.vendor {
			t.Errorf("%v: vendor segment = %+v, number %+v", rm, vendor, number)
		}
	}
}

func TestRoutesThatDoNotFitRankBelowTheClosedOnes(t *testing.T) {
	open := Route{Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2}
	closed := Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, ClosedAt: time.Now()}
	noFit := Route{Pay: 90, Miles: 10, Duration: time.Hour, Deliveries: 2, Fit: FitNo}
	noFitClosed := Route{Pay: 95, Miles: 10, Duration: time.Hour, Deliveries: 2, Fit: FitNo, ClosedAt: time.Now()}
	routes := []Route{noFit, closed, noFitClosed, open}
	got := Ranked(routes, SortPay, Filter{}, Settings{})
	if len(got) != 4 || got[0] != 3 || got[1] != 1 || got[2] != 2 || got[3] != 0 {
		t.Errorf("order = %v, want [3 1 2 0]: open, closed, then the two that do not fit (best pay first)", got)
	}
}

func TestSetsWithTimeKeysLoadAsDurationsAndAreSavedAsDurations(t *testing.T) {
	dir := t.TempDir()
	old := `{"name":"old","routes":[
	  {"pay":40,"miles":20,"time":3600000000000,"deliveries":2,"travelTime":600000000000},
	  {"pay":40,"miles":20,"duration":5400000000000,"time":60000000000,"deliveries":2,"travelDuration":300000000000,"travelTime":900000000000}]}`
	if err := os.WriteFile(filepath.Join(dir, "old.json"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	st := Store{Dir: dir}
	routes, err := st.Load("old")
	if err != nil {
		t.Fatal(err)
	}
	if routes[0].Duration != time.Hour || routes[0].TravelDuration != 10*time.Minute {
		t.Errorf("old names: %+v", routes[0])
	}
	if routes[1].Duration != 90*time.Minute || routes[1].TravelDuration != 5*time.Minute {
		t.Errorf("the new names win over the old ones: %+v", routes[1])
	}
	if err := st.Save("old", routes); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "old.json"))
	for _, want := range []string{`"duration"`, `"travelDuration"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("saved file is missing %s:\n%s", want, data)
		}
	}
	for _, gone := range []string{`"time"`, `"travelTime"`} {
		if strings.Contains(string(data), gone) {
			t.Errorf("saved file still has %s:\n%s", gone, data)
		}
	}
}

func TestTheRouteOnlyBasisChargesGasAndWearOnTheRouteAndIgnoresTheTravel(t *testing.T) {
	route := Settings{MPG: 40, GasPerGal: 4, WearPerMile: 0.12, Basis: BasisRoute}
	estimate := route
	estimate.Basis, estimate.Miles = BasisEstimate, MilesFrom
	r := Route{Pay: 50, Miles: 100, Duration: 2 * time.Hour, Deliveries: 1, TravelMiles: 50, TravelDuration: time.Hour}
	// 100 mi: $10 gas + $12 wear = $22, over the route's 2 hours.
	if got := route.Net(r); math.Abs(got-28) > 1e-9 {
		t.Errorf("net = %v, want 28 with the 50 mi of travel left out", got)
	}
	if got := route.NetPerHour(r); math.Abs(got-14) > 1e-9 {
		t.Errorf("net/hr = %v, want 28 over 2h, the travel time left out too", got)
	}
	// The estimate counts the 150 miles and 3 hours.
	if got := estimate.Net(r); math.Abs(got-(50-33)) > 1e-9 || math.Abs(estimate.NetPerHour(r)-(17.0/3)) > 1e-9 {
		t.Errorf("estimate net %v, net/hr %v", got, estimate.NetPerHour(r))
	}
	if route.Cost(10) != estimate.Cost(10) {
		t.Error("the same gas and wear per mile")
	}
	if route.BasisName() != "Vehicle · route only" || !strings.Contains(route.Describe(), "travel not counted") {
		t.Errorf("%q / %q", route.BasisName(), route.Describe())
	}
	lines := strings.Join(breakdownLines(r, route), "\n")
	if !strings.Contains(lines, "100.0 mi route (travel of 50.0 mi not counted)") || !strings.Contains(lines, "2h:00m route (travel of 1h:00m not counted)") || strings.Contains(lines, "150.0 mi") {
		t.Errorf("the breakdown says what is left out:\n%s", lines)
	}
	if (Settings{MPG: 40, Basis: BasisAfterTax + 1}).Validate() == nil || (Settings{MPG: 40, Basis: BasisAfterTax}).Validate() != nil {
		t.Error("the after-tax basis is valid and the one after it is not")
	}
}

func TestTheSortNameInTheTitleUsesTheCheckColourOnlyWhenTheRankingIsNotTheDefault(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(profile)
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{{Pay: 20, Miles: 10, Duration: time.Hour, Deliveries: 1}, {Pay: 30, Miles: 40, Duration: 2 * time.Hour, Deliveries: 1}}
	m = press(m, tea.KeyEsc)
	gold := func() string { return sortNameStyle.Render(m.sort.String()) }
	if v := m.View(); strings.Contains(v, gold()) {
		t.Errorf("the default ranking's name is in the check colour")
	} else if !strings.Contains(v, "48;5;130") { // the header arrow: gold text in the reversed band
		t.Errorf("the header arrow is not gold")
	}
	m = typeInto(m, "s") // the next column
	if v := m.View(); !strings.Contains(v, gold()) {
		t.Errorf("the name of %s is not in the check colour", m.sort)
	}
	if v := m.View(); !strings.Contains(v, "38;5;220") || !strings.Contains(plainText(v), "ranked by "+m.sort.String()) {
		t.Errorf("title or arrow colour missing:\n%s", plainText(v))
	}
	m = typeInto(m, "S")
	if v := m.View(); strings.Contains(v, gold()) {
		t.Errorf("the name is still in the check colour after going back to the default")
	}
}

func TestParsePayReadsWholeNumbersAboveTheCeilingAsCents(t *testing.T) {
	for _, c := range []struct {
		in    string
		want  float64
		cents bool
	}{
		{"2995", 29.95, true}, {"4550", 45.50, true}, {"1250", 12.50, true}, {"700", 7, true}, {"50000", 500, true},
		{"45", 45, false}, {"190", 190, false}, {"500", 500, false}, // the ceiling itself is dollars
		{"45.50", 45.50, false}, {"$2995", 2995, false}, {"2995.00", 2995, false}, {"1,200", 1200, false}, // dollars said so
		{"300", 300, false}, // above the highest seen, but not above the ceiling
		{"510", 5.10, true}, // just above the ceiling, and $5.10 is above the floor: cents
	} {
		got, cents, err := ParsePay(c.in)
		if err != nil || math.Abs(got-c.want) > 1e-9 || cents != c.cents {
			t.Errorf("ParsePay(%q) = %v, %v, %v; want %v, %v", c.in, got, cents, err, c.want, c.cents)
		}
	}
	if _, _, err := ParsePay("abc"); err == nil {
		t.Error("abc was a pay")
	}
	// At or below the ceiling it is dollars: 499 is $499, not $4.99.
	if got, cents, _ := ParsePay("499"); cents || got != 499 {
		t.Errorf("499 gave %v %v", got, cents)
	}
}

func TestPayUnusualUsesTheOffersSeen(t *testing.T) {
	if PayUnusual(74.39) != "" || PayUnusual(7.48) != "" || PayUnusual(190.5) != "" {
		t.Error("a pay in the seen range is unusual")
	}
	hi, lo := PayUnusual(2995), PayUnusual(2)
	if !strings.Contains(hi, "$2995.00 is far above") || !strings.Contains(hi, "$7.48 to $190.50, median $74.39") {
		t.Errorf("high: %q", hi)
	}
	if !strings.Contains(lo, "$2.00 is below") {
		t.Errorf("low: %q", lo)
	}
}

func TestPayFieldReadsCentsWhenYouLeaveItAndWhenYouAddTheRoute(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	if h := fieldHints[fPay]; !strings.Contains(h, "45.50") || !strings.Contains(h, "4550") {
		t.Errorf("the Pay hint has no samples: %q", h)
	}
	m.inputs[fPay].SetValue("2995")
	m.normalizeField(fPay)
	if note := m.payNote(); m.inputs[fPay].Value() != "29.95" || !strings.Contains(note, "read 2995 as $29.95 (cents)") || !strings.Contains(m.formFeedback(), "read 2995 as $29.95") {
		t.Errorf("leaving Pay: %q, note %q", m.inputs[fPay].Value(), note)
	}
	m.inputs[fPay].SetValue("45") // retyped: the cents note goes
	if note := m.payNote(); note != "" {
		t.Errorf("a retyped pay still has a note: %q", note)
	}
	m.inputs[fPay].SetValue("2995.00")
	m.normalizeField(fPay)
	if note := m.payNote(); m.inputs[fPay].Value() != "2995" || !strings.Contains(note, "far above the offers seen") || strings.Contains(note, "as cents") {
		t.Errorf("dollars with a point: %q, note %q", m.inputs[fPay].Value(), note)
	}
	// 111119 is read as cents, $1111.19, and that is still far above anything seen: the note says both, and
	// nothing blocks the route.
	m.inputs[fPay].SetValue("111119")
	m.normalizeField(fPay)
	if note := m.payNote(); m.inputs[fPay].Value() != "1111.19" || !strings.Contains(note, "$1111.19 (read 111119 as cents) is far above") || m.err != nil {
		t.Errorf("111119: %q, note %q, err %v", m.inputs[fPay].Value(), note, m.err)
	}
	// Adding without leaving the field: parseForm reads it the same way.
	m = newModel(Store{Dir: t.TempDir()})
	for f, v := range map[int]string{fPay: "4550", fMiles: "30", fDuration: "1h", fDeliveries: "2", fFit: "easy", fPosted: "11/16 9:00"} {
		m.inputs[f].SetValue(v)
	}
	r, err := m.parseForm()
	if err != nil || math.Abs(r.Pay-45.50) > 1e-9 {
		t.Errorf("parseForm: pay %v err %v", r.Pay, err)
	}
	// Editing a route whose saved pay is a whole number above the ceiling keeps it in dollars.
	m.routes = []Route{{Pay: 600, Miles: 10, Duration: time.Hour, Deliveries: 1}}
	m.editing = 0
	m.inputs[fPay].SetValue("600")
	if r, err := m.parseForm(); err != nil || r.Pay != 600 {
		t.Errorf("editing: pay %v err %v", r.Pay, err)
	}
}

func TestAPayOverTheCeilingIsAnAlertInTheTable(t *testing.T) {
	s := routeOnlySettings()
	routes := []Route{{Pay: 1111.19, Miles: 30, Duration: time.Hour, Deliveries: 1, PostedAt: time.Now()}}
	var found string
	for _, w := range Warnings(routes, []int{0}, s) {
		if w.Kind == AlertOutlier {
			found = w.Text
		}
	}
	if !strings.Contains(found, "$1111.19 is over $500.00, 5.8x the highest pay seen so far ($190.50)") {
		t.Errorf("outlier alert: %q", found)
	}
	routes[0].Pay = 100
	for _, w := range Warnings(routes, []int{0}, s) {
		if w.Kind == AlertOutlier {
			t.Errorf("a normal pay has an outlier alert: %q", w.Text)
		}
	}
}

func TestTheHighlightStaysOnTheSameRouteWhenTheSortOrTheBasisReordersTheTable(t *testing.T) {
	m := newModel(Store{})
	m.settings = routeOnlySettings()
	// $/hr falls and pay rises down this list: A is first on net/hr and last on pay.
	m.routes = []Route{
		{Pay: 30, Miles: 10, Duration: 30 * time.Minute, Deliveries: 1, Vendor: "A"},
		{Pay: 60, Miles: 10, Duration: 2 * time.Hour, Deliveries: 1, Vendor: "B"},
		{Pay: 120, Miles: 10, Duration: 6 * time.Hour, Deliveries: 1, Vendor: "C"},
	}
	m = press(m, tea.KeyEsc)
	shown := func(m model) string {
		r, _ := m.shownRoute()
		return r.Vendor
	}
	if shown(m) != "A" || m.sel != 0 {
		t.Fatalf("starts on %s at row %d", shown(m), m.sel)
	}
	moved := false
	for i := 0; i < int(numSortKeys); i++ {
		m = typeInto(m, "s")
		if shown(m) != "A" {
			t.Fatalf("after s (sorted by %v) the highlight is on %s at row %d, not on A", m.sort, shown(m), m.sel)
		}
		moved = moved || m.sel != 0
	}
	if !moved {
		t.Error("no sort moved route A off the first row, so this test proved nothing")
	}
	for i := 0; i < int(numSortKeys); i++ {
		m = typeInto(m, "S")
		if shown(m) != "A" {
			t.Fatalf("after S the highlight is on %s, not on A", shown(m))
		}
	}
	// Moving the highlight by hand still works, and the next change keeps that route.
	m = typeInto(m, "j")
	want := shown(m)
	m = typeInto(m, "s")
	if shown(m) != want {
		t.Errorf("after j then s the highlight is on %s, want %s", shown(m), want)
	}
	// The basis and the miles reorder the table too.
	for _, key := range []string{"x", "x", "m", "m", "x"} {
		m = typeInto(m, key)
		if shown(m) != want {
			t.Errorf("after %s the highlight is on %s, want %s", key, shown(m), want)
		}
	}
}

func TestAFitIsSavedAsItsWordAndEitherFormIsRead(t *testing.T) {
	for fit, word := range map[Fit]string{FitEasy: "easy", FitTight: "tight", FitNo: "no", FitUnsure: "unsure"} {
		data, err := json.Marshal(Route{Fit: fit})
		if err != nil || !strings.Contains(string(data), `"fit":"`+word+`"`) {
			t.Errorf("%v saved as %s, %v", fit, data, err)
		}
		var back Route
		if err := json.Unmarshal(data, &back); err != nil || back.Fit != fit {
			t.Errorf("%s read back as %v, %v", word, back.Fit, err)
		}
	}
	if data, _ := json.Marshal(Route{}); strings.Contains(string(data), `"fit"`) {
		t.Errorf("no fit is not saved: %s", data)
	}
	for in, want := range map[string]Fit{`{"fit":1}`: FitEasy, `{"fit":4}`: FitUnsure, `{"fit":"?"}`: FitUnsure, `{"fit":"n/a"}`: FitUnsure} {
		var r Route
		if err := json.Unmarshal([]byte(in), &r); err != nil || r.Fit != want {
			t.Errorf("%s: %v, %v", in, r.Fit, err)
		}
	}
	var r Route
	if err := json.Unmarshal([]byte(`{"fit":9}`), &r); err == nil {
		t.Error("a number that is no fit is refused")
	}
	if got := fitSuggestions[len(fitSuggestions)-1]; got != "unsure" {
		t.Errorf("the Fit field offers unsure: %q", got)
	}
}
