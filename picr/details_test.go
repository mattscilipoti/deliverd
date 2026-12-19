// Tests for the optional route fields: form order, parsing, round trips and the travel alert.

package main

import (
	"deliverd/common/vehicle"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestTheOptionalFieldsFollowTheDestinationInTheRequestedOrder(t *testing.T) {
	// Items, then Heaviest lb straight after it, then the rest.
	order := []struct {
		field int
		label string
	}{
		{fDestination, "Destination"}, {fItems, "Items"}, {fHeaviest, "Heaviest lb"}, {fTotalLb, "Total lb"},
		{fMaxDim, "Max dim in"}, {fPosted, "Posted"}, {fClosed, "Closed"}, {fFromHome, "From home"}, {fToHome, "To home"},
	}
	for i, o := range order {
		if fieldLabels[o.field] != o.label {
			t.Errorf("field %d is %q, want %q", o.field, fieldLabels[o.field], o.label)
		}
		if i > 0 && o.field != order[i-1].field+1 {
			t.Errorf("%s should come straight after %s", o.label, order[i-1].label)
		}
	}
	if fHeaviest != fItems+1 {
		t.Error("Heaviest lb belongs just after the item count")
	}
	if isRequired(fVendor) || !isRequired(fPay) || !isRequired(fDeliveries) || !isRequired(fFit) || isRequired(fFitConfirmed) {
		t.Error("only pay, miles, time, deliveries, fit (and Posted) are required")
	}
	for i, l := range fieldLabels {
		if l == "" {
			t.Errorf("field %d has no label", i)
		}
	}
}

func fill(m model, values map[int]string) model {
	for i, v := range values {
		m.inputs[i].SetValue(v)
	}
	return m
}

func required() map[int]string {
	return map[int]string{fPay: "60", fMiles: "14", fDuration: "75m", fDeliveries: "4", fFit: "easy"}
}

func TestTheOptionalFieldsAreParsed(t *testing.T) {
	vals := required()
	vals[fItems], vals[fHeaviest], vals[fTotalLb] = "12", "45", "310.5"
	vals[fMaxDim], vals[fFromHome], vals[fToHome] = "52", "8.5 mi 1 05", "12 25m"
	m := fill(newModel(Store{}), vals)
	r, err := m.parseForm()
	if err != nil {
		t.Fatal(err)
	}
	if r.Items != 12 || r.HeaviestLb != 45 || r.TotalLb != 310.5 || r.MaxDimIn != 52 || r.TravelMiles != 8.5 || r.TravelDuration != 65*time.Minute || r.HomeMiles != 12 || r.HomeDuration != 25*time.Minute {
		t.Errorf("route = %+v", r)
	}
	// All of them are optional.
	bare, err := fill(newModel(Store{}), required()).parseForm()
	if err != nil || bare.Items != 0 || bare.HeaviestLb != 0 || bare.TotalLb != 0 || bare.MaxDimIn != 0 || bare.TravelMiles != 0 || bare.TravelDuration != 0 {
		t.Errorf("a route without them: %+v, %v", bare, err)
	}
}

func TestBadOptionalFieldsAreRejectedWithAMessage(t *testing.T) {
	for name, c := range map[string]struct {
		field int
		value string
		want  string
	}{
		"items not a number":            {fItems, "lots", "items"},
		"zero items":                    {fItems, "0", "items"},
		"fractional items":              {fItems, "2.5", "items"},
		"negative total":                {fTotalLb, "-5", "total weight"},
		"max dimension not a number":    {fMaxDim, "long", "max dimension"},
		"negative travel miles":         {fFromHome, "-1", "from home"},
		"travel not miles and a time":   {fFromHome, "soon", "from home"},
		"zero travel time":              {fFromHome, "0m", "from home"},
		"drive home not miles and time": {fToHome, "far away", "to home"},
	} {
		vals := required()
		vals[c.field] = c.value
		_, err := fill(newModel(Store{}), vals).parseForm()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one mentioning %q", name, err, c.want)
		}
	}
}

func TestTheOptionalFieldsRoundTripThroughTheFormAndASavedSet(t *testing.T) {
	want := Route{Pay: 60, Miles: 14, Duration: 75 * time.Minute, Deliveries: 4, Fit: FitTight, Origin: "A, VA", Destination: "B, MD",
		Items: 12, HeaviestLb: 45, TotalLb: 310.5, MaxDimIn: 52, TravelMiles: 8.5, TravelDuration: 65 * time.Minute}
	m := newModel(Store{})
	m.loadForm(want)
	want.FitVehicle = m.settings.Vehicle.FitKey() // a Fit typed now is for the active vehicle
	got, err := m.parseForm()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("form round trip: %+v, %v", got, err)
	}
	// Blank again when a route has none.
	m.loadForm(Route{Fit: FitEasy, Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 1})
	for _, f := range []int{fItems, fHeaviest, fTotalLb, fMaxDim, fFromHome, fToHome} {
		if m.inputs[f].Value() != "" {
			t.Errorf("%s should be blank, is %q", fieldLabels[f], m.inputs[f].Value())
		}
	}

	s := Store{Dir: filepath.Join(t.TempDir(), "sets")}
	if err := s.Save("trip", []Route{want}); err != nil {
		t.Fatal(err)
	}
	if back, err := s.Load("trip"); err != nil || len(back) != 1 || !reflect.DeepEqual(back[0], want) {
		t.Errorf("saved set round trip: %+v, %v", back, err)
	}
}

func travelRoute(miles float64, mins int, tMiles float64, tMins int) Route {
	r := clean(dup(60, miles, time.Duration(mins)*time.Minute, 4))
	r.TravelMiles, r.TravelDuration = tMiles, time.Duration(tMins)*time.Minute
	return r
}

func TestTheTravelAlertIsYellowUnder70AndRedUnder50(t *testing.T) {
	s := Settings{}
	level := func(r Route) (AlertLevel, bool) {
		for _, w := range Warnings([]Route{r}, []int{0}, s) {
			if w.Kind == AlertTravel {
				return w.Level, true
			}
		}
		return 0, false
	}
	for name, c := range map[string]struct {
		r         Route
		raised    bool
		wantLevel AlertLevel
	}{
		"no travel":                       {travelRoute(10, 60, 0, 0), false, 0},
		"keeps 80% of the hour":           {travelRoute(10, 80, 0, 20), false, 0},
		"keeps exactly 70% (not under)":   {travelRoute(10, 70, 0, 30), false, 0},
		"keeps 69% of the hour":           {travelRoute(10, 69, 0, 31), true, LevelReview},
		"keeps 60% of the hour":           {travelRoute(10, 60, 0, 40), true, LevelReview},
		"keeps exactly 50% (not under)":   {travelRoute(10, 60, 0, 60), true, LevelReview},
		"keeps 49% of the hour":           {travelRoute(10, 49, 0, 51), true, LevelBad},
		"distance alone, 64% of the mile": {travelRoute(14, 60, 8, 0), true, LevelReview},
		"distance alone, 41% of the mile": {travelRoute(14, 60, 20, 0), true, LevelBad},
		"time fine, distance bad":         {travelRoute(14, 100, 20, 10), true, LevelBad},
	} {
		got, raised := level(c.r)
		if raised != c.raised || (raised && got != c.wantLevel) {
			t.Errorf("%s: raised %v at level %v, want %v at %v", name, raised, got, c.raised, c.wantLevel)
		}
		if LevelFor(AlertTravel, c.r, Settings{}) != map[bool]AlertLevel{true: LevelBad, false: LevelReview}[c.r.TravelKept() < TravelBadKept] {
			t.Errorf("%s: LevelFor disagrees with the thresholds", name)
		}
	}
	if AlertTravel.Symbol() != "⇢" {
		t.Errorf("symbol = %q", AlertTravel.Symbol())
	}
}

func TestTheTravelLineSaysWhatTheTravelCosts(t *testing.T) {
	w := Warnings([]Route{travelRoute(14, 75, 20, 50)}, []int{0}, Settings{})
	var line string
	for _, x := range w {
		if x.Kind == AlertTravel {
			line = x.Text
		}
	}
	for _, want := range []string{"#1 travel eats the pay.", "1/2 of your time (60%)", "1/2 of your miles (41%)"} {
		if !strings.Contains(line, want) {
			t.Errorf("the line should contain %q: %q", want, line)
		}
	}
	// Only the part that is under the threshold is named.
	only := Warnings([]Route{travelRoute(14, 100, 20, 10)}, []int{0}, Settings{})
	for _, x := range only {
		if x.Kind == AlertTravel && strings.Contains(x.Text, "hourly pay") {
			t.Errorf("the time part keeps 91%% and should not be named: %q", x.Text)
		}
	}
}

func TestTheTravelThresholdsAreVariables(t *testing.T) {
	oldW, oldB := TravelWarnKept, TravelBadKept
	defer func() { TravelWarnKept, TravelBadKept = oldW, oldB }()
	r := travelRoute(10, 80, 0, 20) // keeps 80%
	raised := func() bool {
		for _, w := range Warnings([]Route{r}, []int{0}, Settings{}) {
			if w.Kind == AlertTravel {
				return true
			}
		}
		return false
	}
	if raised() {
		t.Fatal("80% is fine at the default 70%")
	}
	TravelWarnKept = 0.85
	if !raised() {
		t.Error("the warn level is a variable: 80% is under 85%")
	}
	TravelBadKept = 0.9
	if LevelFor(AlertTravel, r, Settings{}) != LevelBad {
		t.Error("the red level is a variable: 80% is under 90%")
	}
}

func TestManyDeliveriesAlert(t *testing.T) {
	has := func(n int) bool {
		return anyRow(kindsOf([]Route{clean(dup(60, 12, 8*time.Hour, n))}, Settings{}), AlertMany)
	}
	for n, want := range map[int]bool{1: false, 8: false, 9: true, 40: true} {
		if has(n) != want {
			t.Errorf("%d deliveries: alert = %v, want %v", n, has(n), want)
		}
	}
	if AlertMany.Symbol() != "⋮" || LevelFor(AlertMany, Route{Deliveries: 20}, Settings{}) != LevelReview {
		t.Error("many deliveries should be a yellow ⋮")
	}
	ws := Warnings([]Route{clean(dup(60, 12, 8*time.Hour, 12))}, []int{0}, Settings{})
	found := false
	for _, w := range ws {
		if w.Kind == AlertMany && strings.Contains(w.Text, "12 deliveries, more than 8") {
			found = true
		}
	}
	if !found {
		t.Errorf("warnings = %+v", ws)
	}
	// It follows the same threshold as the yellow count in the cell.
	old := ManyDeliveries
	defer func() { ManyDeliveries = old }()
	ManyDeliveries = 20
	if has(12) || !has(21) {
		t.Error("the threshold is ManyDeliveries, shared with the yellow count")
	}
}

func TestTheFitContradictionUsesItemsAndTheVehicleTakesWeightAndLength(t *testing.T) {
	prius := Settings{Vehicle: DefaultVehicle()}
	lines := func(r Route, kind AlertKind) []string {
		var out []string
		for _, w := range Warnings([]Route{r}, []int{0}, prius) {
			if w.Kind == kind {
				out = append(out, w.Text)
			}
		}
		return out
	}
	fitLines := func(r Route) []string { return lines(r, AlertFit) }
	noFit := func(r Route) []string { return lines(r, AlertNoFit) }
	base := clean(dup(60, 12, 3*time.Hour, 5))

	// Items: the count given wins over the deliveries.
	r := base
	r.Items = MaxItemsInCar + 1
	if l := fitLines(r); len(l) != 1 || !strings.Contains(l[0], "has 61 items") || !strings.Contains(l[0], "2013 Toyota Prius v") {
		t.Errorf("61 items: %v", l)
	}
	r.Items = MaxItemsInCar
	if l := fitLines(r); len(l) != 0 {
		t.Errorf("60 items fit: %v", l)
	}
	r = base
	r.Deliveries, r.Items = 70, 30 // the explicit count is the one used
	if l := fitLines(r); len(l) != 0 {
		t.Errorf("30 items given, so 70 deliveries do not count: %v", l)
	}
	r = base
	r.Deliveries = 70 // no count given: the deliveries are the lower bound
	if l := fitLines(r); len(l) != 1 || !strings.Contains(l[0], "70 deliveries, so at least that many items") {
		t.Errorf("70 deliveries and no count: %v", l)
	}

	// Total weight: the vehicle's payload less the driver is 740 lb for the Prius v. Over it, the route does not fit.
	cargo := prius.Vehicle.CargoLb()
	if cargo != 740 {
		t.Fatalf("the Prius v carries 915 less the 175 lb driver = 740 lb, got %g", cargo)
	}
	r = base
	r.TotalLb = cargo + 1
	if l := noFit(r); len(l) != 1 || !strings.Contains(l[0], "does not fit") || !strings.Contains(l[0], "741 lb in all") || !strings.Contains(l[0], "740 lb") {
		t.Errorf("741 lb: %v", l)
	}
	if l := fitLines(r); len(l) != 0 {
		t.Errorf("too heavy is a does-not-fit, no longer a contradiction: %v", l)
	}
	r.TotalLb = cargo
	if l := noFit(r); len(l) != 0 {
		t.Errorf("740 lb is within the limit: %v", l)
	}

	// Length: the longest side of the cargo box.
	r = base
	r.MaxDimIn = prius.Vehicle.LongestIn() + 1
	if l := noFit(r); len(l) != 1 || !strings.Contains(l[0], "an item 90 in long") {
		t.Errorf("90 in: %v", l)
	}
	r.MaxDimIn = prius.Vehicle.LongestIn()
	if l := noFit(r); len(l) != 0 {
		t.Errorf("89 in fits with the seats down: %v", l)
	}

	// All three at once: a load over the weight or length cannot fit, so it is a No whatever was typed, and the items
	// contradiction (which only applies to a Fit that is not no) goes: two does-not-fit lines, no contradiction.
	r = base
	r.Items, r.TotalLb, r.MaxDimIn = 70, 800, 100
	if len(fitLines(r)) != 0 || len(noFit(r)) != 2 {
		t.Errorf("want no contradiction and 2 does-not-fit lines (weight, length): %v / %v", fitLines(r), noFit(r))
	}
	got := AlertSymbols(kindsOf([]Route{r}, prius)[1])
	if strings.Count(got, FitMark) != 0 || !strings.Contains(got, AlertNoFit.Symbol()) {
		t.Errorf("the does-not-fit symbol on the row and no fit symbol, got %q", got)
	}
	r.Fit = FitNo
	if len(fitLines(r)) != 0 || len(noFit(r)) != 2 { // the reasons, not only "does not fit in the car"
		t.Errorf("already marked as not fitting: %v / %v", fitLines(r), noFit(r))
	}

	// Another vehicle has other limits: a van with a 120 x 60 x 50 in box and 1500 lb payload takes what the Prius v does not.
	van := Settings{Vehicle: Vehicle{Make: "Ford", Model: "Transit", SeatsDown: vehicle.Cargo{L: 120, W: 60, H: 50}, PayloadLb: 1500}}
	r = base
	r.TotalLb, r.MaxDimIn = 800, 100
	for _, w := range Warnings([]Route{r}, []int{0}, van) {
		if w.Kind == AlertNoFit {
			t.Errorf("the van takes 800 lb and 100 in: %v", w.Text)
		}
	}
	r.TotalLb = 1500
	if ws := Warnings([]Route{r}, []int{0}, van); !strings.Contains(fmt.Sprint(ws), "Ford Transit") {
		t.Errorf("the alert names the vehicle: %v", ws)
	}
}

func TestNotesShowTheOptionalDetails(t *testing.T) {
	r := Route{Items: 12, TotalLb: 310.5, MaxDimIn: 52, TravelMiles: 8.5, TravelDuration: 65 * time.Minute}
	got := flags(r)
	for _, want := range []string{"12 items", "310.5lb total", "longest 52in", "travel 8.5mi 1h:05m"} {
		if !strings.Contains(got, want) {
			t.Errorf("notes %q should contain %q", got, want)
		}
	}
	if got := flags(Route{TravelDuration: 20 * time.Minute}); got != "travel 20m" {
		t.Errorf("travel time alone: %q", got)
	}
	if got := flags(Route{}); got != "" {
		t.Errorf("a plain route has no notes: %q", got)
	}
}

func TestTheFormTakesTheNewFieldsAndAddsTheRoute(t *testing.T) {
	m := newModel(Store{})
	m = fill(m, map[int]string{fPay: "60", fMiles: "14", fDuration: "1h:15m", fDeliveries: "4", fFit: "easy",
		fItems: "9", fHeaviest: "40", fFromHome: "6 20m"})
	m.focus = fFit
	m = press(m, tea.KeyEnter) // past Deliveries, Enter adds the route
	if m.err != nil || len(m.routes) != 1 {
		t.Fatalf("err=%v routes=%d", m.err, len(m.routes))
	}
	if r := m.routes[0]; r.Items != 9 || r.HeaviestLb != 40 || r.TravelMiles != 6 || r.TravelDuration != 20*time.Minute {
		t.Errorf("route = %+v", r)
	}
	// The form is reset, optional fields included.
	for _, f := range []int{fItems, fHeaviest, fTotalLb, fMaxDim, fFromHome, fToHome} {
		if m.inputs[f].Value() != "" {
			t.Errorf("%s should be cleared after adding", fieldLabels[f])
		}
	}
}

// netRoute is a one-hour, ten-mile route netting about netPerHour an hour on the default costs.
func netRoute(netPerHour float64) Route {
	s := routeOnlySettings()
	return Route{Pay: netPerHour + s.Cost(10), Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "A", Destination: "B", Fit: FitEasy, HeaviestLb: 5}
}

func lowNetWarning(r Route, s Settings) (Warning, bool) {
	for _, w := range Warnings([]Route{r}, []int{0}, s) {
		if w.Kind == AlertLowNet {
			return w, true
		}
	}
	return Warning{}, false
}

func TestLowNetPayIsYellowUnder14AndRedUnder10(t *testing.T) {
	s := routeOnlySettings()
	if NetPerHourWarn != 14 || NetPerHourBad != 10 {
		t.Fatalf("thresholds = %v and %v, want 14 and 10", NetPerHourWarn, NetPerHourBad)
	}
	for name, c := range map[string]struct {
		net    float64
		raised bool
		level  AlertLevel
	}{
		"$40 an hour":        {40, false, 0},
		"$14.01 (not under)": {14.01, false, 0},
		"$13.99":             {13.99, true, LevelReview},
		"$12":                {12, true, LevelReview},
		"$10.01":             {10.01, true, LevelReview},
		"$9.99":              {9.99, true, LevelBad},
		"$0":                 {0, true, LevelBad},
		"losing $20 an hour": {-20, true, LevelBad},
	} {
		w, raised := lowNetWarning(netRoute(c.net), s)
		if raised != c.raised || (raised && w.Level != c.level) {
			t.Errorf("%s: raised %v at level %v, want %v at %v", name, raised, w.Level, c.raised, c.level)
		}
	}
	if AlertLowNet.Symbol() != "$" {
		t.Errorf("symbol = %q", AlertLowNet.Symbol())
	}
}

func TestLowNetLineSaysWhetherItLosesMoneyOrJustPaysLittle(t *testing.T) {
	s := routeOnlySettings()
	poor, _ := lowNetWarning(netRoute(12), s)
	if !strings.Contains(poor.Text, "nets only $12.00/hr") || !strings.Contains(poor.Text, "under the $14.00/hr minimum") {
		t.Errorf("a poor route: %q", poor.Text)
	}
	losing, _ := lowNetWarning(netRoute(-20), s)
	if !strings.Contains(losing.Text, "loses money") || !strings.Contains(losing.Text, "-$20.00/hr") {
		t.Errorf("a losing route: %q", losing.Text)
	}
	if strings.Contains(poor.Text, "loses money") {
		t.Errorf("a route that nets something does not lose money: %q", poor.Text)
	}
}

func TestLowNetCountsTheTravelAndFollowsTheCostBasis(t *testing.T) {
	s := routeOnlySettings()
	s.Basis, s.Miles = BasisEstimate, MilesFrom // the route-only default leaves the travel out
	r := netRoute(20)                           // fine on its own
	if _, raised := lowNetWarning(r, s); raised {
		t.Fatal("$20 an hour is fine")
	}
	r.TravelDuration, r.TravelMiles = 50*time.Minute, 30 // 110 minutes and 40 miles in all
	if w, raised := lowNetWarning(r, s); !raised {
		t.Errorf("the travel pulls the net per hour to %.2f, under $14", s.NetPerHour(r))
	} else if w.Level != LevelReview && w.Level != LevelBad {
		t.Errorf("level %v", w.Level)
	}
	// On the IRS basis each mile costs more, so a route that is fine on gas alone is not.
	r = netRoute(0)
	r.Pay = 18 // 10 miles in an hour: nets $17 on gas, but only $10.40 once the IRS rate is charged
	gas, irs := s, s
	gas.Basis, irs.Basis = BasisGas, BasisIRS
	if _, raised := lowNetWarning(r, gas); raised {
		t.Errorf("gas only nets %.2f an hour", gas.NetPerHour(r))
	}
	if _, raised := lowNetWarning(r, irs); !raised {
		t.Errorf("the IRS rate nets %.2f an hour", irs.NetPerHour(r))
	}
}

func TestTheNetPerHourThresholdsAreVariables(t *testing.T) {
	oldW, oldB := NetPerHourWarn, NetPerHourBad
	defer func() { NetPerHourWarn, NetPerHourBad = oldW, oldB }()
	s := routeOnlySettings()
	r := netRoute(20)
	NetPerHourWarn = 25
	w, raised := lowNetWarning(r, s)
	if !raised || w.Level != LevelReview {
		t.Errorf("$20 is under a $25 minimum: %+v, %v", w, raised)
	}
	NetPerHourBad = 22
	if w, _ := lowNetWarning(r, s); w.Level != LevelBad {
		t.Errorf("$20 is under a $22 red line: level %v", w.Level)
	}
}

// routeNetting is a route over the given miles and minutes whose net per hour is netPerHour on the
// default costs, so each of three can be told apart and none is a duplicate of another.
func routeNetting(netPerHour, miles float64, mins int) Route {
	s := routeOnlySettings()
	d := time.Duration(mins) * time.Minute
	return Route{Pay: netPerHour*d.Hours() + s.Cost(miles), Miles: miles, Duration: d, Deliveries: 2, Origin: "A", Destination: "B", Fit: FitEasy, HeaviestLb: 5}
}

func TestTheNetPerHourCellIsColouredWithTheSymbol(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := newModel(Store{})
	m.settings = routeOnlySettings()
	good, poor, bad := routeNetting(40, 10, 60), routeNetting(12, 21, 100), routeNetting(5, 34, 150)
	m.routes = []Route{good, poor, bad} // ranked by net per hour: good, poor, bad
	m.alertsAll = true

	red, yellow, reset := "[1;31m", "[1;33m", "[0m"
	nph := func(r Route) string { return money(m.settings.NetPerHour(r)) }
	rows := tableLines(m.table())[3:6]
	if strings.Contains(rows[0], yellow+nph(good)) || strings.Contains(rows[0], red+nph(good)) {
		t.Errorf("$40 an hour should not be coloured: %q", rows[0])
	}
	if !strings.Contains(rows[1], yellow+nph(poor)+reset) {
		t.Errorf("about $12 an hour: the Net/hr cell should be yellow: %q", rows[1])
	}
	if !strings.Contains(rows[2], red+nph(bad)+reset) {
		t.Errorf("about $5 an hour: the Net/hr cell should be red: %q", rows[2])
	}
	// The symbol in the alerts column has the same colour as the cell.
	if !strings.Contains(rows[1], yellow+"$"+reset) || !strings.Contains(rows[2], red+"$"+reset) {
		t.Errorf("the $ should match the cell:\n%q\n%q", rows[1], rows[2])
	}
	if strings.Contains(rows[0], yellow+"$"+reset) || strings.Contains(rows[0], red+"$"+reset) {
		t.Errorf("the good route has no $: %q", rows[0])
	}

	// The selected row is underlined but keeps its colours: the cell and the symbol stay red.
	m = press(m, tea.KeyEsc)
	m.sel = 2 // the $5 route
	sel := tableLines(m.table())[3+2]
	if !strings.Contains(sel, "\x1b[1;4;31;4m$") && !strings.Contains(sel, "31;4m$") {
		t.Errorf("the selected row's $ should stay red: %q", sel)
	}
	if !strings.Contains(plainText(sel), nph(bad)) || !strings.Contains(sel, "31") {
		t.Errorf("the selected row still shows the cell, in red: %q", sel)
	}
}

func TestHeaviestOverTotalIsFlaggedAsInconsistent(t *testing.T) {
	has := func(heaviest, total float64) (Warning, bool) {
		r := netRoute(40)
		r.HeaviestLb, r.TotalLb = heaviest, total
		for _, w := range Warnings([]Route{r}, []int{0}, routeOnlySettings()) {
			if w.Kind == AlertInconsistent {
				return w, true
			}
		}
		return Warning{}, false
	}
	for name, c := range map[string]struct {
		h, tot float64
		want   bool
	}{
		"60 lb item, 40 lb in all": {60, 40, true},
		"41 lb item, 40 lb in all": {41, 40, true},
		"equal (one item)":         {40, 40, false},
		"20 lb item, 40 lb in all": {20, 40, false},
		"no total given":           {60, 0, false},
		"no heaviest given":        {0, 40, false},
		"neither":                  {0, 0, false},
	} {
		w, got := has(c.h, c.tot)
		if got != c.want {
			t.Errorf("%s: flagged = %v, want %v", name, got, c.want)
		}
		if got && w.Level != LevelBad {
			t.Errorf("%s: this cannot be true, so it should be red: %+v", name, w)
		}
		if got && c.h == 60 && !strings.Contains(w.Text, "heaviest item of 60 lb but only 40 lb in all") {
			t.Errorf("%s: %+v", name, w)
		}
	}
	if AlertInconsistent.Symbol() != HeavyMark {
		t.Errorf("symbol = %q, want the barbell: it is a weight issue", AlertInconsistent.Symbol())
	}
}

func TestTheUnseenCountIsASuperscriptPlusAndDigit(t *testing.T) {
	for n, want := range map[int]string{1: "⁺¹", 2: "⁺²", 5: "⁺⁵", 9: "⁺⁹", 10: "⁺⁺", 25: "⁺⁺"} {
		if got := unseenMark(n); got != want {
			t.Errorf("unseenMark(%d) = %q, want %q", n, got, want)
		}
		if lipgloss.Width(unseenMark(n)) != unseenWidth || unseenWidth != 2 {
			t.Errorf("the count must take %d cells, got %q", unseenWidth, unseenMark(n))
		}
	}
}

func TestACutRowEndsInACountOfWhatIsLeftOutAndNeverAnEllipsis(t *testing.T) {
	all := []AlertKind{AlertHeavy, AlertDuplicate, AlertSpeed, AlertLowNet, AlertPace, AlertMany, AlertFit, AlertLoop}
	r := Route{HeaviestLb: 80}
	for n := 1; n <= len(all); n++ {
		bs := RowBadges(r, all[:n], routeOnlySettings())
		if BadgesWidth(bs) > MaxAlertCells {
			t.Errorf("%d kinds: %d cells, over the cap", n, BadgesWidth(bs))
		}
		var text string
		shown := 0
		for _, b := range bs {
			text += b.Text
			if !b.Dim {
				shown++
			}
		}
		if strings.Contains(text, "…") {
			t.Errorf("%d kinds: no ellipsis any more: %q", n, text)
		}
		last := bs[len(bs)-1]
		if last.Dim {
			// What the count says is exactly how many kinds are not shown.
			if want := unseenMark(n - shown); last.Text != want {
				t.Errorf("%d kinds with %d shown: count %q, want %q", n, shown, last.Text, want)
			}
		} else if shown != n {
			t.Errorf("%d kinds but %d shown and no count", n, shown)
		}
	}
}

func TestTheUnseenCountIsPlainTextInTheSelectedRow(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	routes, err := (Store{Dir: "testdata"}).Load("alerts-demo")
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(Store{})
	m.routes = routes
	row := func() string {
		for _, r := range tableLines(m.table())[3:] {
			if strings.Contains(r, "Arlington") {
				return r
			}
		}
		t.Fatal("no Arlington row")
		return ""
	}
	arlington := row()
	// Arlington has 8 alerts: the two red ones and one yellow are shown, five are left out.
	if !strings.Contains(arlington, "⁺⁵") {
		t.Fatalf("expected a count of 5 left out: %q", arlington)
	}
	// The superscript is the only mark: no gray (like the rank marks) and no yellow or red (an alert).
	for _, colour := range []string{"\x1b[38;5;245m⁺", "\x1b[1;33m⁺", "\x1b[1;31m⁺", "\x1b[1;38;5;178m⁺"} {
		if strings.Contains(arlington, colour) {
			t.Errorf("the count should be plain text, but is coloured %q: %q", colour, arlington)
		}
	}
	// The selected row is underlined, with each cell its own escape; the count is still there and plain.
	m = press(m, tea.KeyEsc)
	m.sel = len(routes) - 1 // the last row is Arlington
	var sel string
	for _, r := range tableLines(m.table())[3:] {
		if p := plainText(r); strings.Contains(p, "Arlington") && unicode.IsDigit([]rune(p)[0]) {
			sel = r
		}
	}
	if !strings.Contains(plainText(sel), "⁺⁵") || strings.Contains(sel, "38;5;245m⁺") || strings.Contains(sel, "33m⁺") || strings.Contains(sel, "31m⁺") {
		t.Errorf("the selected row keeps the count, uncoloured: %q", sel)
	}
}

func TestTheWeightsThatCannotBeTrueAreARedBarbellNextToTheHeavyOne(t *testing.T) {
	s := routeOnlySettings()
	r := netRoute(40)
	r.HeaviestLb, r.TotalLb = 80, 40 // an 80 lb item in a 40 lb load
	var ks []AlertKind
	for _, w := range Warnings([]Route{r}, []int{0}, s) {
		ks = append(ks, w.Kind)
	}
	bs := RowBadges(r, []AlertKind{AlertHeavy, AlertInconsistent}, s)
	if len(bs) != 2 || bs[0].Text != HeavyMark || bs[1].Text != HeavyMark {
		t.Fatalf("badges = %+v, want two barbells", bs)
	}
	// Red first: the impossible weights, then the yellow heavy flag.
	if bs[0].Level != LevelBad {
		t.Errorf("the impossible weights are red and come first, got %v", bs[0].Level)
	}
	if bs[1].Level != LevelReview {
		t.Errorf("the 80 lb heavy flag is yellow and comes second, got %v", bs[1].Level)
	}
	if !contains(ks, AlertHeavy) || !contains(ks, AlertInconsistent) {
		t.Errorf("warnings = %v, want the heavy flag and the inconsistency", ks)
	}

	// In the table: a red barbell then a yellow one, and a red barbell on the line that explains it.
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	m := newModel(Store{})
	m.settings = s
	m.routes = []Route{r}
	m.alertsAll = true
	table := m.table()
	yellow, red, reset := "\x1b[1;33m"+HeavyMark+"\x1b[0m", "\x1b[1;31m"+HeavyMark+"\x1b[0m", ""
	_ = reset
	if row := tableLines(table)[3]; !strings.Contains(row, red+yellow) {
		t.Errorf("the row should show a red barbell then a yellow one: %q", row)
	}
	if !strings.Contains(table, red+" #1 has a heaviest item of 80 lb but only 40 lb in all") {
		t.Errorf("the explaining line should start with a red barbell:\n%s", table)
	}
}

func contains(kinds []AlertKind, k AlertKind) bool {
	for _, x := range kinds {
		if x == k {
			return true
		}
	}
	return false
}

func TestTheColumnAndTheLinesListARowsAlertsInTheSameOrder(t *testing.T) {
	routes, err := (Store{Dir: "testdata"}).Load("alerts-demo")
	if err != nil {
		t.Fatal(err)
	}
	s := routeOnlySettings()
	order := Ranked(routes, SortNetPerHour, Filter{}, s)
	ws := Warnings(routes, order, s)
	kindsByRow := RowAlerts(ws)
	checked := 0
	for rank, kinds := range kindsByRow {
		// The kinds in the order the lines under the table list them for this row.
		var lineOrder []string
		seen := map[AlertKind]bool{}
		for _, w := range ws {
			for _, r := range w.Ranks {
				if r == rank && !seen[w.Kind] {
					seen[w.Kind] = true
					lineOrder = append(lineOrder, w.Kind.Symbol())
				}
			}
		}
		var shown []string
		for _, b := range RowBadges(routes[order[rank-1]], kinds, s) {
			if !b.Dim {
				shown = append(shown, b.Text)
			}
		}
		for i, sym := range shown {
			if sym != lineOrder[i] {
				t.Errorf("row %d: the column shows %v but the lines list %v", rank, shown, lineOrder)
				break
			}
		}
		checked++
	}
	if checked < 8 {
		t.Errorf("only %d rows checked; the demo set should have many with alerts", checked)
	}
}

func TestGoldKeepsItsPlaceWhileRedGoesFirst(t *testing.T) {
	losing := dup(5, 30, 90*time.Minute, 2) // $ is red
	s := routeOnlySettings()
	// Kind order is Duplicate, then low net pay, ... pay far above (gold). Red moves to the front; gold does not.
	bs := RowBadges(losing, []AlertKind{AlertDuplicate, AlertLowNet, AlertSpeed, AlertOutlier}, s)
	var got []string
	var levels []AlertLevel
	for _, b := range bs {
		got = append(got, b.Text)
		levels = append(levels, b.Level)
	}
	if strings.Join(got, "") != "$⧉↯$" {
		t.Fatalf("badges = %v, want the red $ first, then the others in their order", got)
	}
	if levels[0] != LevelBad || levels[1] != LevelReview || levels[2] != LevelReview || levels[3] != LevelCheck {
		t.Errorf("levels = %v, want red, yellow, yellow, gold", levels)
	}
}

func TestGoldIsADifferentColourFromYellowRedAnd(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	gold := LevelCheck.style().Render("x")
	if !strings.Contains(gold, "38;5;178") {
		t.Errorf("the pay-far-above colour should be gold (178): %q", gold)
	}
	for name, other := range map[string]string{
		"yellow": LevelReview.style().Render("x"), "red": LevelBad.style().Render("x"),
	} {
		if gold == other {
			t.Errorf("gold must differ from %s", name)
		}
	}
}

func TestMoneyCellLevelFollowsTheRowsMoneyAlerts(t *testing.T) {
	s := routeOnlySettings()
	poor, losing, rich := netRoute(12), netRoute(-20), netRoute(40)
	tight := func(r Route, confirmed bool) Route {
		r.Fit = FitTight
		if confirmed {
			r.FitConfirmedAt = posted
		}
		return r
	}
	withFit := func(r Route, f Fit, confirmed bool) Route {
		r.Fit = f
		if confirmed {
			r.FitConfirmedAt = posted
		}
		return r
	}
	for name, c := range map[string]struct {
		kinds []AlertKind
		r     Route
		want  AlertLevel
		ok    bool
	}{
		"no money alert":                 {[]AlertKind{AlertDuplicate, AlertSpeed}, rich, 0, false},
		"nothing at all":                 {nil, rich, 0, false},
		"low net pay is yellow":          {[]AlertKind{AlertLowNet}, poor, LevelReview, true},
		"losing money is red":            {[]AlertKind{AlertLowNet}, losing, LevelBad, true},
		"pay far above is gold":          {[]AlertKind{AlertOutlier}, rich, LevelCheck, true},
		"red wins over gold":             {[]AlertKind{AlertOutlier, AlertLowNet}, losing, LevelBad, true},
		"yellow low net before gold":     {[]AlertKind{AlertLowNet, AlertOutlier}, poor, LevelReview, true},
		"other alerts do not colour it":  {[]AlertKind{AlertTravel, AlertDeviation, AlertOutlier}, rich, LevelCheck, true},
		"a tight fit is yellow":          {[]AlertKind{AlertTight}, tight(rich, false), LevelReview, true},
		"a confirmed tight fit is plain": {[]AlertKind{AlertTight}, tight(rich, true), 0, false},
		"a money alert wins over tight":  {[]AlertKind{AlertOutlier, AlertTight}, tight(rich, false), LevelCheck, true},
		"a blank fit is plain":           {nil, withFit(rich, FitUnknown, false), 0, false},
		"a ? fit is magenta":             {[]AlertKind{AlertFitUnsure}, withFit(rich, FitUnsure, false), LevelUnsure, true},
		"a confirmed ? fit is plain":     {nil, withFit(rich, FitUnsure, true), 0, false},
		"an easy fit is plain":           {nil, withFit(rich, FitEasy, false), 0, false},
		"red wins over tight":            {[]AlertKind{AlertLowNet, AlertTight}, tight(losing, false), LevelBad, true},
	} {
		got, ok := MoneyCellLevel(c.kinds, c.r, s)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("%s: level %v, ok %v; want %v, %v", name, got, ok, c.want, c.ok)
		}
	}
}

func TestTheNetPerHourCellHasTheColourOfTheMoneySymbolForBothAlerts(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	routes, err := (Store{Dir: "testdata"}).Load("alerts-demo")
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(Store{})
	m.routes = routes
	order := m.ranked()
	rowKinds := RowAlerts(Warnings(m.routes, order, m.settings))
	rows := tableLines(m.table())[3:]
	checked := map[AlertLevel]int{}
	for p, i := range order {
		r := m.routes[i]
		lv, ok := MoneyCellLevel(rowKinds[p+1], r, m.settings)
		cellText := money(m.settings.NetPerHour(r))
		want := lv.style().Render(cellText)
		if ok && !strings.Contains(rows[p], want) {
			t.Errorf("row %d: the Net/hr cell should be drawn %q like its alert: %q", p+1, want, rows[p])
		}
		if !ok && r.ForVehicle(m.settings.Vehicle).Fit != FitNo && (strings.Contains(rows[p], LevelReview.style().Render(cellText)) || strings.Contains(rows[p], LevelBad.style().Render(cellText)) || strings.Contains(rows[p], LevelCheck.style().Render(cellText))) {
			t.Errorf("row %d has no money alert, so its Net/hr cell should be plain: %q", p+1, rows[p])
		}
		if ok {
			checked[lv]++
		}
	}
	// The demo has all three: yellow and red low net pay, and gold pay far above the others.
	for _, lv := range []AlertLevel{LevelReview, LevelBad, LevelCheck} {
		if checked[lv] == 0 {
			t.Errorf("the demo set has no row whose Net/hr cell is level %v", lv)
		}
	}
}

func TestTheGoldNetPerHourCellStaysGoldInTheSelectedRow(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	routes, _ := (Store{Dir: "testdata"}).Load("alerts-demo")
	m := newModel(Store{})
	m.settings = routeOnlySettings()
	m.routes = routes
	m = press(m, tea.KeyEsc) // the first row: Fort Meade, whose pay is far above the others
	row := tableLines(m.table())[3]
	if !strings.Contains(plainText(row), "$133.29") || !strings.Contains(row, "38;5;178") {
		t.Errorf("the selected row keeps its Net/hr text and the gold: %q", row)
	}
}

func TestVendorIsSavedWithTheRoute(t *testing.T) {
	m := newModel(Store{})
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "Omaha Steaks"})
	if m.inputs[fVendor].Value() != "Omaha Steaks" {
		t.Fatalf("the form shows %q", m.inputs[fVendor].Value())
	}
	m.inputs[fVendor].SetValue("  Walmart ")
	m.submit()
	if len(m.routes) != 1 || m.routes[0].Vendor != "Walmart" {
		t.Errorf("routes = %+v (err %v)", m.routes, m.err)
	}
	m.inputs[fVendor].SetValue("")
	m.inputs[fPay].SetValue("40")
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.submit()
	if m.routes[1].Vendor != "" {
		t.Errorf("vendor is optional: %+v", m.routes[1])
	}
}

func TestANewFormStartsWithTheLastRoutesVendorAndSuggestsItsOriginAndTypingReplacesTheVendor(t *testing.T) {
	m := newModel(Store{})
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Bowie", Vendor: "Walmart"})
	m.submit()
	if m.inputs[fOrigin].Value() != "" || m.originSuggest != "Bowie, MD" || m.inputs[fVendor].Value() != "Walmart" {
		t.Fatalf("the new form has origin %q (suggesting %q), vendor %q", m.inputs[fOrigin].Value(), m.originSuggest, m.inputs[fVendor].Value())
	}
	if m.inputs[fPay].Value() != "" || m.inputs[fDestination].Value() != "" {
		t.Error("only the vendor carries over, and the origin is suggested")
	}
	// Typing in a started field replaces it.
	m.focus = fVendor
	m.inputs[fVendor].Focus()
	m = typeInto(m, "CVS")
	if got := m.inputs[fVendor].Value(); got != "CVS" {
		t.Errorf("typed over the vendor: %q", got)
	}
	m = typeInto(m, "x") // now an ordinary field
	if got := m.inputs[fVendor].Value(); got != "CVSx" {
		t.Errorf("only the first key replaces: %q", got)
	}
	// Editing a route starts from what is there, with no suggestion.
	m.loadForm(Route{Fit: FitEasy, Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 1, Origin: "Largo"})
	m.focus = fOrigin
	m.inputs[fOrigin].Focus()
	m = typeInto(m, "z")
	if got := m.inputs[fOrigin].Value(); got != "Largoz" || m.originSuggest != "" {
		t.Errorf("editing keeps the route's own origin: %q", got)
	}
}

func TestCarrierAndVendorAreFirstInTheFormButANewFormStartsOnVendor(t *testing.T) {
	if fCarrier != 0 || fBidOffered != 1 || fBidAccepted != 2 || fBidDenied != 3 || fVendor != 4 || fPay != 5 {
		t.Errorf("Carrier %d, Vendor %d, flags %d %d %d, Pay %d", fCarrier, fVendor, fBidOffered, fBidAccepted, fBidDenied, fPay)
	}
	if fieldLabels[fCarrier] != "Carrier" || !strings.Contains(fieldHints[fCarrier], "Roadie") ||
		fieldLabels[fVendor] != "Vendor" || !strings.Contains(fieldHints[fVendor], "Walmart") || !strings.Contains(fieldHints[fOrigin], "city") {
		t.Errorf("labels and hints follow the fields: %q %q", fieldLabels[fCarrier], fieldHints[fCarrier])
	}
	m := newModel(Store{})
	if m.focus != fVendor {
		t.Errorf("a new form starts on %d, not Vendor", m.focus)
	}
	m = press(m, tea.KeyTab)
	m = typeInto(m, "40")
	if m.inputs[fPay].Value() != "40" || m.inputs[fVendor].Value() != "" || m.inputs[fCarrier].Value() != "" {
		t.Errorf("typing goes to Pay: %q", m.inputs[fPay].Value())
	}
	for _, want := range []int{fVendor, fBidDenied, fBidAccepted, fBidOffered, fCarrier} { // the flags sit between Carrier and Vendor
		m = press(m, tea.KeyShiftTab)
		if m.focus != want {
			t.Errorf("up from Pay: at %d, want %d", m.focus, want)
		}
	}
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.submit()
	if m.focus != fVendor {
		t.Errorf("after adding, the form starts on Vendor again: %d", m.focus)
	}
}
