// Tests for travel in net pay and alerts, and for saved sets that carry the optional details.

package main

import (
	tea "github.com/charmbracelet/bubbletea"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNetIncludesTheTravel(t *testing.T) {
	s := Settings{MPG: 10, GasPerGal: 3, Basis: BasisGas} // $0.30 a mile
	r := Route{Pay: 60, Miles: 14, Duration: 75 * time.Minute, Deliveries: 4}
	if got := s.Net(r); math.Abs(got-(60-14*0.30)) > 1e-9 {
		t.Errorf("without travel Net = %v", got)
	}
	r.TravelMiles, r.TravelDuration = 20, 50*time.Minute
	if got := s.Net(r); math.Abs(got-(60-34*0.30)) > 1e-9 { // 34 miles driven in all
		t.Errorf("Net = %v, want pay less 34 miles of cost = %v", got, 60-34*0.30)
	}
	if got, want := s.NetPerHour(r), (60-34*0.30)/(125.0/60); math.Abs(got-want) > 1e-9 { // 125 minutes in all
		t.Errorf("NetPerHour = %v, want %v", got, want)
	}
	// The route's own columns are not changed by travel.
	if r.PerHour() != 60/(75.0/60) || r.PerMile() != 60.0/14 {
		t.Errorf("$/hr and $/mile should stay the route's own: %v %v", r.PerHour(), r.PerMile())
	}
	// Every basis counts the extra miles; the table says so.
	for _, b := range []CostBasis{BasisIRS, BasisGas, BasisEstimate} {
		s := routeOnlySettings()
		s.Basis, s.Miles = b, MilesFrom
		with, without := s.Net(r), s.Net(Route{Pay: 60, Miles: 14, Duration: 75 * time.Minute, Deliveries: 4})
		if with >= without {
			t.Errorf("%v: travel should lower the net (%v vs %v)", b, with, without)
		}
		if !strings.Contains(s.Describe(), "travel included") {
			t.Errorf("%v: the description should say travel is included: %q", b, s.Describe())
		}
	}
}

func TestTravelKept(t *testing.T) {
	for name, c := range map[string]struct {
		r    Route
		want float64
	}{
		"no travel":         {Route{Miles: 10, Duration: time.Hour}, 1},
		"time only":         {Route{Miles: 10, Duration: 60 * time.Minute, TravelDuration: 40 * time.Minute}, 0.6},
		"distance only":     {Route{Miles: 14, Duration: time.Hour, TravelMiles: 20}, 14.0 / 34},
		"the lower of both": {Route{Miles: 14, Duration: 75 * time.Minute, TravelMiles: 20, TravelDuration: 50 * time.Minute}, 14.0 / 34},
		"time is lower":     {Route{Miles: 20, Duration: 60 * time.Minute, TravelMiles: 2, TravelDuration: 60 * time.Minute}, 0.5},
	} {
		if got := c.r.TravelKept(); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: kept %v, want %v", name, got, c.want)
		}
	}
}

func TestSavedSetsWithBadOptionalValuesAreRejected(t *testing.T) {
	good := Route{Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 1}
	for name, r := range map[string]Route{
		"negative items":        {Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 1, Items: -1},
		"negative total weight": {Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 1, TotalLb: -1},
		"negative travel":       {Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 1, TravelMiles: -2},
		"negative travel time":  {Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 1, TravelDuration: -time.Minute},
	} {
		s := Store{Dir: t.TempDir()}
		// Save does not validate, so the file can hold bad values: Load must refuse them.
		if err := s.Save("x", []Route{good, r}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Load("x"); err == nil {
			t.Errorf("%s should be rejected on load", name)
		}
	}
}

func TestTheOptionalDetailsSurviveSavingAndOldSetsStillLoad(t *testing.T) {
	want := Route{Pay: 60, Miles: 14, Duration: 75 * time.Minute, Deliveries: 4, Fit: FitTight, Origin: "A", Destination: "B",
		Items: 12, HeaviestLb: 45, TotalLb: 310.5, MaxDimIn: 52, TravelMiles: 8.5, TravelDuration: 65 * time.Minute}
	s := Store{Dir: filepath.Join(t.TempDir(), "sets")}
	if err := s.Save("trip", []Route{want}); err != nil {
		t.Fatal(err)
	}
	if back, err := s.Load("trip"); err != nil || len(back) != 1 || back[0] != want {
		t.Errorf("round trip: %+v, %v", back, err)
	}
	// A route saved before these fields existed has none of them, and loads as it was.
	old := Route{Pay: 40, Miles: 9, Duration: time.Hour, Deliveries: 2}
	if err := s.Save("old", []Route{old}); err != nil {
		t.Fatal(err)
	}
	back, err := s.Load("old")
	if err != nil || back[0] != old || back[0].TotalMiles() != 9 || back[0].TotalDuration() != time.Hour || back[0].TravelKept() != 1 {
		t.Errorf("a route without details: %+v, %v", back, err)
	}
	// Without travel, net pay is what it was.
	set := routeOnlySettings()
	if set.Net(old) != old.Pay-set.Cost(old.Miles) || set.NetPerHour(old) != set.Net(old)/old.Duration.Hours() {
		t.Error("with no travel Net and Net/hr are unchanged")
	}
	if got := old.ItemCount(); got != 2 {
		t.Errorf("ItemCount with no count given is the deliveries, got %d", got)
	}
	old.Items = 7
	if got := old.ItemCount(); got != 7 {
		t.Errorf("ItemCount with a count given is that count, got %d", got)
	}
}

func TestSetsWithTheOldStartAndEndKeysLoadAndAreSavedWithTheNewOnes(t *testing.T) {
	dir := t.TempDir()
	old := `{"name":"old","routes":[
	  {"pay":40,"miles":20,"duration":3600000000000,"deliveries":2,"start":"Bowie, MD","end":"Reston, VA"},
	  {"pay":40,"miles":20,"duration":3600000000000,"deliveries":2,"start":"Old, MD","origin":"New, MD","destination":"Dest, MD","end":"Older, MD"}]}`
	if err := os.WriteFile(filepath.Join(dir, "old.json"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	st := Store{Dir: dir}
	routes, err := st.Load("old")
	if err != nil {
		t.Fatal(err)
	}
	if routes[0].Origin != "Bowie, MD" || routes[0].Destination != "Reston, VA" {
		t.Errorf("old keys: %+v", routes[0])
	}
	if routes[1].Origin != "New, MD" || routes[1].Destination != "Dest, MD" {
		t.Errorf("the new keys should win over the old ones: %+v", routes[1])
	}
	if err := st.Save("old", routes); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "old.json"))
	for _, want := range []string{`"origin": "Bowie, MD"`, `"destination": "Reston, VA"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("saved file is missing %s:\n%s", want, data)
		}
	}
	for _, gone := range []string{`"start"`, `"end"`} {
		if strings.Contains(string(data), gone) {
			t.Errorf("saved file still has %s:\n%s", gone, data)
		}
	}
	if again, err := st.Load("old"); err != nil || again[0] != routes[0] {
		t.Errorf("reload = %+v, %v", again, err)
	}
}

func TestTheTravelAlertFollowsTheScopeAndOnRouteOnlyUsesTheLongestLegAndSaysItIsNotInTheNet(t *testing.T) {
	r := Route{Pay: 1213, Miles: 13, Duration: 34 * time.Minute, Deliveries: 1, Fit: FitEasy, PostedAt: time.Now(),
		TravelMiles: 13.9, TravelDuration: 26 * time.Minute, HomeMiles: 13.7, HomeDuration: 28 * time.Minute}
	text := func(s Settings) string {
		for _, w := range Warnings([]Route{r}, []int{0}, s) {
			if w.Kind == AlertTravel {
				return w.Text
			}
		}
		return ""
	}
	s := DefaultSettings()
	s.Miles = MilesRoute
	if got := text(s); !strings.Contains(got, "(57%)") || !strings.Contains(got, "from home is the longest leg, and it is not in your net") {
		t.Errorf("route only: the longer leg in miles is from home (13.9 mi against 13.7): %q", got)
	}
	s.Miles = MilesFrom
	if got := text(s); !strings.Contains(got, "(57%)") || !strings.Contains(got, "from home is in your net") {
		t.Errorf("route + from home: %q", got)
	}
	s.Miles = MilesTo
	if got := text(s); !strings.Contains(got, "(55%)") || !strings.Contains(got, "to home is in your net") {
		t.Errorf("route + to home: %q", got)
	}
}

func TestAltVFiltersByTheHighlightedVendorAndAgainShowsAll(t *testing.T) {
	m := newModel(Store{})
	mk := func(vendor string) Route {
		return Route{Pay: 5000, Miles: 20, Duration: time.Hour, Deliveries: 2, Fit: FitEasy, Vendor: vendor, PostedAt: time.Now()}
	}
	m.routes = []Route{mk("Home Depot"), mk("Lowe's"), mk("The Home Depot")}
	m.enterCommandMode()
	if len(m.ranked()) != 3 {
		t.Fatal("three routes")
	}
	next, _ := m.updateCommand(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("v"), Alt: true})
	m = next.(model)
	if got := m.ranked(); len(got) != 2 || m.filter.Vendor == "" || !strings.Contains(m.filter.String(), "vendor") {
		t.Errorf("only the Home Depot routes (the same brand): %v, %q", got, m.filter)
	}
	next, _ = m.updateCommand(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("v"), Alt: true})
	m = next.(model)
	if len(m.ranked()) != 3 || m.filter.Vendor != "" {
		t.Error("again shows all")
	}
}

func TestTheTravelAlertSaysTheFractionsToTheNearestQuarterWithThePercents(t *testing.T) {
	r := Route{Pay: 1213, Miles: 13, Duration: 34 * time.Minute, Deliveries: 1, TravelMiles: 13.9, TravelDuration: 26 * time.Minute}
	got := travelText(r, DefaultSettings())
	want := "travel eats the pay. You are paid for about 1/2 of your time (57%) and 1/2 of your miles (48%). The drive from home is the longest leg, and it is not in your net (route only)."
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if quarters(0.31) != "1/4" || quarters(0.8) != "3/4" || quarters(0.05) != "0" {
		t.Error("quarters")
	}
}
