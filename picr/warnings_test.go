// Tests for duplicate detection and for each alert firing and staying quiet.

package main

import (
	"deliverd/common/vehicle"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

// warningLines counts the warnings listed under the table: lines that start with an alert

// symbol (or the summary's triangle), not the symbols on the rows.

// duplicateLines counts the possible-duplicate warnings listed under the table.

// clean gives a route its fit and heaviest item so it draws no "missing info" alert.

func clean(r Route) Route {
	r.Fit, r.HeaviestLb, r.Origin, r.Destination = FitEasy, 20, "A", "B"
	return r
}

func dup(pay, miles float64, d time.Duration, n int) Route {
	return Route{Pay: pay, Miles: miles, Duration: d, Deliveries: n}
}

func TestDuplicatesNeedThreeMatchingValues(t *testing.T) {
	base := dup(40, 12.3, 70*time.Minute, 3)
	for name, other := range map[string]Route{
		"identical":               dup(40, 12.3, 70*time.Minute, 3),
		"pay drifted a little":    dup(40.40, 12.3, 70*time.Minute, 3),
		"pay changed a lot":       dup(43, 12.3, 70*time.Minute, 3), // 3 of 4 still match
		"time differs":            dup(40, 12.3, 90*time.Minute, 3),
		"miles differ":            dup(40, 15, 70*time.Minute, 3),
		"deliveries differ":       dup(40, 12.3, 70*time.Minute, 4),
		"time rounds to a minute": dup(40, 12.3, 70*time.Minute+20*time.Second, 3),
	} {
		got := Duplicates([]Route{base, other}, []int{0, 1})
		if len(got) != 1 {
			t.Errorf("%s: %d warnings, want 1", name, len(got))
		}
	}
	for name, other := range map[string]Route{
		"only two match":    dup(40, 12.3, 90*time.Minute, 5),
		"only pay and time": dup(40, 20, 70*time.Minute, 9),
		"nothing matches":   dup(10, 3, 20*time.Minute, 1),
	} {
		if got := Duplicates([]Route{base, other}, []int{0, 1}); len(got) != 0 {
			t.Errorf("%s: warned %v", name, got)
		}
	}
}

func TestDuplicateWarningSaysWhatMatchesAndWhatDiffers(t *testing.T) {
	got := Duplicates([]Route{dup(40, 12.3, 70*time.Minute, 3), dup(43.25, 12.3, 70*time.Minute, 3)}, []int{0, 1})
	if len(got) != 1 {
		t.Fatalf("warnings = %v", got)
	}
	w := got[0].Text
	for _, want := range []string{"#1 and #2 may be duplicates", "miles, duration and deliveries match", "pay $40.00 vs $43.25", "Review."} {
		if !strings.Contains(w, want) {
			t.Errorf("warning %q is missing %q", w, want)
		}
	}
	// An exact duplicate has nothing that differs.
	exact := Duplicates([]Route{dup(40, 12.3, 70*time.Minute, 3), dup(40, 12.3, 70*time.Minute, 3)}, []int{0, 1})[0].Text
	if !strings.Contains(exact, "pay, miles, duration and deliveries match") || strings.Contains(exact, " vs ") {
		t.Errorf("exact: %q", exact)
	}
}

func TestDuplicatesUseTheDisplayedPositions(t *testing.T) {
	routes := []Route{
		dup(10, 3, 20*time.Minute, 1),    // 0: ranks last
		dup(90, 12.3, 70*time.Minute, 3), // 1
		dup(90.2, 12.3, 70*time.Minute, 3),
	}
	order := Ranked(routes, SortPerHour, Filter{}, Settings{})
	got := Duplicates(routes, order)
	if len(got) != 1 || got[0].Ranks[0] != 1 || got[0].Ranks[1] != 2 {
		t.Errorf("warnings = %+v, want the two at the top, #1 and #2", got)
	}
}

func TestDuplicateThresholdsAreVariables(t *testing.T) {
	oldM, oldP := DuplicateMatches, DuplicatePayTolerance
	defer func() { DuplicateMatches, DuplicatePayTolerance = oldM, oldP }()
	a, b := dup(40, 12.3, 70*time.Minute, 3), dup(43, 12.3, 70*time.Minute, 3)
	DuplicateMatches = 4
	if got := Duplicates([]Route{a, b}, []int{0, 1}); len(got) != 0 {
		t.Errorf("needing all four: %v", got)
	}
	DuplicatePayTolerance = 5
	if got := Duplicates([]Route{a, b}, []int{0, 1}); len(got) != 1 {
		t.Errorf("with a $5 pay tolerance all four match: %v", got)
	}
}

// kindsOf runs the checks over routes (ranked by net $/hr, as the table does)

// and returns every alert kind raised, keyed by the displayed position.

func kindsOf(routes []Route, s Settings) map[int][]AlertKind {
	return RowAlerts(Warnings(routes, Ranked(routes, SortNetPerHour, Filter{}, s), s))
}

func has(kinds []AlertKind, want AlertKind) bool {
	for _, k := range kinds {
		if k == want {
			return true
		}
	}
	return false
}

func anyRow(m map[int][]AlertKind, want AlertKind) bool {
	for _, ks := range m {
		if has(ks, want) {
			return true
		}
	}
	return false
}

func TestDuplicateTimeTolerance(t *testing.T) {
	base := dup(40, 12.3, 70*time.Minute, 3)
	timeMatches := func(other time.Duration) bool {
		matched, _ := duplicateFields(base, dup(40, 12.3, other, 3))
		return has2(matched, "duration")
	}
	for other, want := range map[time.Duration]bool{
		70 * time.Minute: true, 73 * time.Minute: true, 65 * time.Minute: true, // within the 5-minute delta, either way
		76 * time.Minute: false, 60 * time.Minute: false,
	} {
		if got := timeMatches(other); got != want {
			t.Errorf("%v against 70m: time matches = %v, want %v", other, got, want)
		}
	}

	// The delta is what makes this pair a duplicate: pay differs, so only miles, time and
	// deliveries can be the three matches, and the times are three minutes apart.
	drifted := dup(41, 12.3, 73*time.Minute, 3)
	if got := Duplicates([]Route{base, drifted}, []int{0, 1}); len(got) != 1 {
		t.Errorf("miles, time (within the delta) and deliveries match: %v", got)
	}
	old := DuplicateTimeTolerance
	defer func() { DuplicateTimeTolerance = old }()
	DuplicateTimeTolerance = 0
	if got := Duplicates([]Route{base, drifted}, []int{0, 1}); len(got) != 0 {
		t.Errorf("with no delta the three-minute difference does not match, leaving two: %v", got)
	}
}

func has2(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestEachCheckFiresAndStaysQuietOtherwise(t *testing.T) {
	s := routeOnlySettings()
	ok := clean(dup(48, 14, 90*time.Minute, 4))
	cases := []struct {
		name   string
		route  Route
		kind   AlertKind
		expect bool
	}{
		{"too fast", clean(dup(48, 60, 20*time.Minute, 2)), AlertSpeed, true},
		{"too slow", clean(dup(48, 2, 3*time.Hour, 2)), AlertSpeed, true},
		{"plausible speed", ok, AlertSpeed, false},
		{"loses money", clean(dup(5, 30, 90*time.Minute, 2)), AlertLowNet, true},
		{"makes money", ok, AlertLowNet, false},
		{"12 deliveries in 30 minutes", clean(dup(48, 14, 30*time.Minute, 12)), AlertPace, true},
		{"3 deliveries in 30 minutes", clean(dup(48, 9, 30*time.Minute, 3)), AlertPace, false},
		{"easy fit, 150 lb", func() Route { r := clean(dup(48, 14, 90*time.Minute, 4)); r.HeaviestLb = 150; return r }(), AlertFit, true},
		{"multi-pickup, 130 lb", func() Route {
			r := clean(dup(48, 14, 90*time.Minute, 4))
			r.Fit, r.MultiPickup, r.HeaviestLb = FitTight, true, 130
			return r
		}(), AlertFit, true},
		{"tight fit, 150 lb", func() Route {
			r := clean(dup(48, 14, 90*time.Minute, 4))
			r.Fit, r.HeaviestLb = FitTight, 150
			return r
		}(), AlertFit, false},
		{"easy fit, 80 lb", func() Route { r := clean(dup(48, 14, 90*time.Minute, 4)); r.HeaviestLb = 80; return r }(), AlertFit, false},
		{"same origin and destination", func() Route { r := ok; r.Origin, r.Destination = "Sterling, VA", "Sterling Virginia"; return r }(), AlertLoop, true},
		{"different origin and destination", ok, AlertLoop, false},
		{"no start or end", func() Route { r := ok; r.Origin, r.Destination = "", ""; return r }(), AlertLoop, false},
	}
	for _, c := range cases {
		// Alone, then among three ordinary routes (so the outlier median has company, and nothing else interferes).
		peers := []Route{clean(dup(48, 14, 90*time.Minute, 4)), clean(dup(36, 11, 60*time.Minute, 3)), clean(dup(42, 9, 75*time.Minute, 5))}
		for i := range peers {
			peers[i].Destination = fmt.Sprint("peer", i)
		}
		got := anyRow(kindsOf(append([]Route{c.route}, peers...), s), c.kind)
		if got != c.expect {
			t.Errorf("%s: %v alert = %v, want %v", c.name, c.kind, got, c.expect)
		}
	}
}

func TestOutlierNeedsEnoughRoutesAndIsOneSided(t *testing.T) {
	s := Settings{}
	normal := func(pay float64) Route { return clean(dup(pay, 10, time.Hour, 3)) }
	routes := []Route{normal(40), normal(42), normal(38), normal(200)} // $200/hr vs a $40 median
	if got := kindsOf(routes, s); !anyRow(got, AlertOutlier) {
		t.Error("200 against a median of 40 should be flagged")
	}
	if got := kindsOf(routes[:3], s); anyRow(got, AlertOutlier) {
		t.Error("three routes are too few for a median")
	}
	// Pay far below the others is just a poor route, not a probable typo.
	if got := kindsOf([]Route{normal(40), normal(42), normal(38), normal(2)}, s); anyRow(got, AlertOutlier) {
		t.Error("low pay should not be flagged as an outlier")
	}
	old := OutlierFactor
	defer func() { OutlierFactor = old }()
	OutlierFactor = 10
	if got := kindsOf(routes, s); anyRow(got, AlertOutlier) {
		t.Error("the factor is a variable: 5x is not 10x")
	}
}

func TestMissingInfoOnlyOnTopRoutes(t *testing.T) {
	s := Settings{}
	bare := func(pay float64) Route { return dup(pay, 10, time.Hour, 3) }
	routes := []Route{clean(bare(50)), bare(40), clean(bare(30)), clean(bare(20)), bare(10)}
	// Ranked by net $/hr: 50, 40, 30 are the top three, so only the 40 route (bare) is a top route without info.
	got := kindsOf(routes, s)
	missing := 0
	for pos, ks := range got {
		if has(ks, AlertMissing) {
			missing++
			if pos != 2 {
				t.Errorf("missing-info alert on row %d, want row 2", pos)
			}
		}
	}
	if missing != 1 {
		t.Errorf("%d rows flagged, want 1 (the $10 route is bare but not a top route)", missing)
	}
	// A route that doesn't fit is never a top route.
	r := bare(500)
	r.Fit = FitNo
	if anyRow(kindsOf([]Route{r, clean(bare(40))}, s), AlertMissing) {
		t.Error("a does-not-fit route should not draw the missing-info alert")
	}
	// What is missing is named.
	text := Warnings([]Route{bare(50)}, []int{0}, s)
	if len(text) != 2 || !strings.Contains(text[0].Text, "no fit or heaviest item") || text[1].Kind != AlertRequired { // and a blank fit is missing required info
		t.Errorf("warnings = %v", text)
	}
}

func TestSeveralAlertsOnOneRowShowInKindOrder(t *testing.T) {
	r := clean(dup(4, 90, 15*time.Minute, 14)) // 360 mph, loses money, 1 min per delivery
	r.Fit, r.HeaviestLb, r.MultiPickup = FitEasy, 150, true
	r.Origin, r.Destination = "Arlington, VA", "Arlington Virginia"
	ks := kindsOf([]Route{r}, routeOnlySettings())[1]
	want := []AlertKind{AlertHeavy, AlertSpeed, AlertLowNet, AlertPace, AlertMany, AlertFit, AlertLoop}
	if len(ks) != len(want) {
		t.Fatalf("kinds = %v, want %v", ks, want)
	}
	for i := range want {
		if ks[i] != want[i] {
			t.Errorf("kinds = %v, want %v", ks, want)
		}
	}
	if got := AlertSymbols(ks); got != "☍↯$⧖⋮☈↻" {
		t.Errorf("symbols = %q", got)
	}
}

func TestAlertSymbolsAreOneCellAndOnlyTheTwoPairsShareOne(t *testing.T) {
	weight := func(k AlertKind) bool { return k == AlertHeavy || k == AlertInconsistent }
	money := func(k AlertKind) bool { return k == AlertLowNet || k == AlertOutlier }
	bid := func(k AlertKind) bool { return k == AlertBidOffered || k == AlertBidAccepted || k == AlertBidDenied }
	unsure := func(k AlertKind) bool { return k == AlertTight || k == AlertFitUnsure } // the ⊟, yellow or green or magenta // one flag, told apart by colour
	seen := map[string]AlertKind{}
	for k := AlertKind(0); k < numAlertKinds; k++ {
		sym := k.Symbol()
		// The weight alerts share the barbell and the money alerts share the $, told apart by colour;
		// every other kind has a symbol of its own.
		if other, dupSym := seen[sym]; dupSym && !(weight(k) && weight(other)) && !(money(k) && money(other)) && !(bid(k) && bid(other)) && !(unsure(k) && unsure(other)) {
			t.Errorf("%v and %v share the symbol %q", k, other, sym)
		}
		seen[sym] = k
		if k.String() == "" {
			t.Errorf("%v has no name", k)
		}
		// All one cell wide, even under East Asian width rules.
		eastAsian := runewidth.NewCondition()
		eastAsian.EastAsianWidth = true
		if lipgloss.Width(sym) != 1 || runewidth.StringWidth(sym) != 1 || eastAsian.StringWidth(sym) != 1 {
			t.Errorf("%v: %q should be one cell wide everywhere", k, sym)
		}
	}
	if AlertLowNet.Symbol() != "$" || AlertOutlier.Symbol() != "$" {
		t.Errorf("both money alerts are a plain $, got %q and %q", AlertLowNet.Symbol(), AlertOutlier.Symbol())
	}
	// What tells them apart is the colour, and it is never the same: low net pay is yellow or red,
	// pay far above the others is gold.
	s := routeOnlySettings()
	for name, r := range map[string]Route{"plain": {}, "poor": dup(70, 40, 5*time.Hour, 3), "losing": dup(5, 30, 90*time.Minute, 2)} {
		if LevelFor(AlertOutlier, r, s) != LevelCheck || LevelFor(AlertLowNet, r, s) == LevelCheck {
			t.Errorf("%s: pay far above should be gold, low net pay never", name)
		}
	}
}

func TestAlertsColumnIsCappedAtFiveCells(t *testing.T) {
	if MaxAlertCells != 5 {
		t.Fatalf("MaxAlertCells = %d, want 5", MaxAlertCells)
	}
	texts := func(bs []Badge) string {
		out := ""
		for _, b := range bs {
			out += b.Text
		}
		return out
	}
	ds := routeOnlySettings()
	losing := dup(5, 30, 90*time.Minute, 2) // nets far under $10 an hour: $ is red
	for _, c := range []struct {
		name  string
		route Route
		kinds []AlertKind
		s     Settings
		want  string
	}{
		{"nothing", Route{}, nil, Settings{}, ""},
		{"one", Route{}, []AlertKind{AlertDuplicate}, Settings{}, "⧉"},
		{"four cells", Route{HeaviestLb: 80}, []AlertKind{AlertHeavy, AlertDuplicate, AlertSpeed, AlertPace}, Settings{}, "☍⧉↯⧖"},
		{"five cells fit exactly", Route{HeaviestLb: 80}, []AlertKind{AlertHeavy, AlertDuplicate, AlertSpeed, AlertPace, AlertLoop}, Settings{}, "☍⧉↯⧖↻"},
		{"six cells: three symbols and a count of the 3 left out", Route{HeaviestLb: 80}, []AlertKind{AlertHeavy, AlertDuplicate, AlertSpeed, AlertPace, AlertMany, AlertLoop}, Settings{}, "☍⧉↯⁺³"},
		{"heavy plus lots: 4 left out", Route{HeaviestLb: 120}, []AlertKind{AlertHeavy, AlertDuplicate, AlertSpeed, AlertLowNet, AlertPace, AlertFit, AlertLoop}, Settings{}, "☍⧉↯⁺⁴"},
		{"both money alerts fit", Route{}, []AlertKind{AlertLowNet, AlertOutlier}, Settings{}, "$$"},
		{"money plus one", Route{}, []AlertKind{AlertLowNet, AlertPace}, Settings{}, "$⧖"},
		{"money plus three fits in five", Route{}, []AlertKind{AlertLowNet, AlertPace, AlertFit, AlertLoop}, Settings{}, "$⧖☈↻"},
		{"money plus four still fits in five", Route{}, []AlertKind{AlertLowNet, AlertPace, AlertFit, AlertLoop, AlertMany}, Settings{}, "$⧖☈↻⋮"},
		{"money plus five is cut to three symbols and a count", Route{}, []AlertKind{AlertLowNet, AlertPace, AlertFit, AlertLoop, AlertMany, AlertDuplicate}, Settings{}, "$⧖☈⁺³"},
		{"heavy, both money alerts fit in five", Route{HeaviestLb: 80}, []AlertKind{AlertHeavy, AlertLowNet, AlertOutlier}, Settings{}, "☍$$"},
		{"the money $ is one cell like the rest", Route{}, []AlertKind{AlertDuplicate, AlertSpeed, AlertLowNet, AlertPace, AlertLoop}, Settings{}, "⧉↯$⧖↻"},
		{"a kind is not repeated", Route{}, []AlertKind{AlertFit, AlertFit}, Settings{}, "☈"},
		// Red goes first, so a red alert is shown however far down the kind order it is.
		{"red first, then the kind order", losing, []AlertKind{AlertDuplicate, AlertSpeed, AlertLowNet, AlertPace, AlertFit}, ds, "$⧉↯⧖☈"},
		{"red first even when the row is cut", losing, []AlertKind{AlertDuplicate, AlertSpeed, AlertPace, AlertMany, AlertFit, AlertLowNet}, ds, "$⧉↯⁺³"},
	} {
		got := RowBadges(c.route, c.kinds, c.s)
		if texts(got) != c.want {
			t.Errorf("%s: badges %q, want %q", c.name, texts(got), c.want)
		}
		if BadgesWidth(got) > MaxAlertCells {
			t.Errorf("%s: %d cells, over the %d cap", c.name, BadgesWidth(got), MaxAlertCells)
		}
	}
	// The heavy barbell is red only over the limit and goes first when it is.
	if bs := RowBadges(Route{HeaviestLb: 120}, []AlertKind{AlertHeavy}, Settings{}); bs[0].Level != LevelBad {
		t.Error("a 120 lb barbell should be red")
	}
	if bs := RowBadges(Route{HeaviestLb: 80}, []AlertKind{AlertHeavy}, Settings{}); bs[0].Level != LevelReview {
		t.Error("an 80 lb barbell should be yellow")
	}
	// The count is not an alert: it is gray (Dim), and counts the alerts left out.
	if bs := RowBadges(Route{}, []AlertKind{AlertDuplicate, AlertSpeed, AlertPace, AlertMany, AlertFit, AlertLoop}, Settings{}); !bs[len(bs)-1].Dim || bs[len(bs)-1].Text != "⁺³" {
		t.Errorf("the last badge of a cut row should be a gray count of the 3 left out: %+v", bs)
	}
	if bs := RowBadges(Route{}, []AlertKind{AlertDuplicate, AlertSpeed, AlertPace}, Settings{}); bs[len(bs)-1].Dim {
		t.Errorf("a row that fits has no count: %+v", bs)
	}
}

func TestARedAlertIsAlwaysShownWhateverElseIsCut(t *testing.T) {
	s := routeOnlySettings()
	losing := dup(5, 30, 90*time.Minute, 2)
	// Every other kind, in every position: a red $ is still the first thing shown.
	for _, others := range [][]AlertKind{
		{AlertDuplicate, AlertSpeed, AlertPace, AlertMany, AlertFit, AlertOutlier, AlertDeviation, AlertTravel, AlertLoop, AlertMissing},
		{AlertMissing, AlertLoop, AlertTravel, AlertDeviation, AlertOutlier, AlertFit, AlertMany, AlertPace, AlertSpeed, AlertDuplicate},
	} {
		for pos := 0; pos <= len(others); pos++ {
			kinds := append(append(append([]AlertKind{}, others[:pos]...), AlertLowNet), others[pos:]...)
			bs := RowBadges(losing, kinds, s)
			if bs[0].Text != "$" || bs[0].Level != LevelBad {
				t.Errorf("$ at position %d of %d: badges start with %+v", pos, len(kinds), bs[0])
			}
			if BadgesWidth(bs) > MaxAlertCells {
				t.Errorf("%d cells, over the cap", BadgesWidth(bs))
			}
		}
	}
}

func TestAlertsDemoSet(t *testing.T) {
	routes, err := (Store{Dir: "testdata"}).Load("alerts-demo")
	if err != nil {
		t.Fatal(err)
	}
	s := routeOnlySettings()
	order := Ranked(routes, SortNetPerHour, Filter{}, s)
	rows := RowAlerts(Warnings(routes, order, s))

	// The alerts raised on each route, by "origin > destination". The duplicate pair shares one
	// name, so its two rows' alerts are gathered together.
	got := map[string][]AlertKind{}
	for p, i := range order {
		key := routes[i].Origin + " > " + routes[i].Destination
		got[key] = append(got[key], rows[p+1]...)
	}
	want := map[string][]AlertKind{
		"Odenton, MD > Fort Meade":                  {AlertPace, AlertMany, AlertOutlier, AlertDeviation},
		"Rockville, MD > Frederick Fairgrounds":     {AlertOutlier, AlertMissing, AlertFitUnsure}, // no fit entered: magenta ⊟; and its pay is far off, which is $'s job and not ⇅'s
		"Hanover, MD > BWI Airport":                 {AlertHeavy, AlertFit},
		"Pasadena, MD > Severna Park":               {AlertHeavy, AlertFit, AlertTight},
		"Sterling, VA > Dulles Airport":             {AlertDuplicate, AlertDuplicate}, // both halves of the pair
		"Sterling, VA > Sterling Virginia":          {AlertLoop},
		"Elkridge, MD > Hunt Valley Warehouse":      {AlertMany, AlertFit, AlertDeviation}, // 75 deliveries: a lot of stops, more than a Prius v holds, and far from the rest
		"Frederick, MD > Gaithersburg":              {AlertSpeed, AlertLowNet, AlertDeviation},
		"Arlington, VA > Arlington Virginia":        {AlertHeavy, AlertSpeed, AlertLowNet, AlertPace, AlertMany, AlertFit, AlertDeviation, AlertLoop},
		"Bowie, MD > Camp Springs":                  nil,                                      // travel keeps 41% of the pay per mile, but route only calculates no travel: no alert (below, with the drive from home on)
		"Laurel, MD > Savage Mill":                  nil,                                      // 64%: the same
		"Waldorf, MD > Charlotte Hall":              {AlertLowNet, AlertDeviation},            // about $13.50 an hour: under the $14 minimum, over the $10 red line; and 2.5 hours is long
		"Severn, MD > Glen Burnie Mall":             {AlertHeavy, AlertInconsistent},          // an 80 lb item but 40 lb in all
		"Annapolis, MD > Wholesale Club":            {AlertHeavy, AlertDeviation, AlertNoFit}, // 70 items, 800 lb (over 740) and a 100 in item (over 89): cannot fit the Prius v, so its Fit is No and the fit contradictions go; and 3 hours is far from the typical route
		"Glen Burnie, MD > Annapolis Mall":          nil,                                      // the ordinary routes draw nothing
		"Silver Spring, MD > Rockville Town Center": {AlertTight, AlertBidAccepted},           // and a bid accepted, marked by hand
		"Bowie, MD > Largo Town Center":             nil,
		"Columbia, MD > Ellicott City":              {AlertHeavy, AlertTight, AlertBidOffered}, // a bid offered; 80 lb: flagged, nothing to review
		"Laurel, MD > College Park":                 {AlertSpeed, AlertNoFit},                  // marked not to fit; and one delivery under 10 mph
		"Towson, MD > Baltimore Inner Harbor":       {AlertTight, AlertBidDenied},              // a bid denied, marked by hand
	}
	if len(got) != len(want) {
		t.Errorf("%d distinct demo routes, expected %d", len(got), len(want))
	}
	for key, kinds := range want {
		if fmt.Sprint(got[key]) != fmt.Sprint(kinds) {
			t.Errorf("%s: alerts %v, want %v", key, got[key], kinds)
		}
	}

	// Every kind appears, and some route has several.
	seen := map[AlertKind]bool{}
	most := 0
	for _, ks := range rows {
		most = max(most, len(ks))
		for _, k := range ks {
			seen[k] = true
		}
	}
	for k := AlertKind(0); k < numAlertKinds; k++ {
		if !seen[k] && k != AlertRequired && k != AlertTravel { // the demo's routes get posted times, and so an example, when its dates are worked out; travel needs the drive from home or Here on (below)
			t.Errorf("the demo set has no %v example", k)
		}
	}
	if most < 4 {
		t.Errorf("the busiest demo route has %d alerts, want several", most)
	}
	// With the drive from home counted, the two routes with a long drive get the travel alert (red, then yellow).
	from := s
	from.Miles = MilesFrom
	orderFrom := Ranked(routes, SortNetPerHour, Filter{}, from)
	rowsFrom := RowAlerts(Warnings(routes, orderFrom, from))
	travel := map[string]bool{}
	for p, i := range orderFrom {
		for _, k := range rowsFrom[p+1] {
			if k == AlertTravel {
				travel[routes[i].Origin+" > "+routes[i].Destination] = true
			}
		}
	}
	if !travel["Bowie, MD > Camp Springs"] || !travel["Laurel, MD > Savage Mill"] {
		t.Errorf("the travel alerts with the drive from home on: %v", travel)
	}
}

func TestAlertLinesAreInRowOrder(t *testing.T) {
	routes, err := (Store{Dir: "testdata"}).Load("alerts-demo")
	if err != nil {
		t.Fatal(err)
	}
	s := routeOnlySettings()
	order := Ranked(routes, SortNetPerHour, Filter{}, s)
	ws := Warnings(routes, order, s)
	if len(ws) < 10 {
		t.Fatalf("expected a lot of warnings in the demo set, got %d", len(ws))
	}
	for i := 1; i < len(ws); i++ {
		prev, cur := ws[i-1], ws[i]
		if prev.Ranks[0] > cur.Ranks[0] {
			t.Errorf("line %d (row %d) comes after line %d (row %d):\n%s\n%s", i+1, cur.Ranks[0], i, prev.Ranks[0], prev.Text, cur.Text)
		}
		// On the same row the red ones come first, and the kind decides after that.
		if prev.Ranks[0] == cur.Ranks[0] {
			prevRed, curRed := prev.Level == LevelBad, cur.Level == LevelBad
			if !prevRed && curRed {
				t.Errorf("on row %d, the %v line comes before the red %v one", cur.Ranks[0], prev.Kind, cur.Kind)
			}
			if prevRed == curRed && prev.Kind > cur.Kind { // gold keeps its place with the yellow ones
				t.Errorf("on row %d, %v comes before %v", cur.Ranks[0], prev.Kind, cur.Kind)
			}
		}
	}
}

func TestADuplicatePairSortsByItsLowerRow(t *testing.T) {
	// Row 1: a speed typo. Rows 2 and 3: a duplicate pair. Row 4: another speed typo.
	routes := []Route{
		clean(dup(60, 80, 45*time.Minute, 3)),   // 107 mph, and the best $/hr ($80), so row 1
		clean(dup(60, 12.3, 70*time.Minute, 3)), // the pair ($51/hr): rows 2 and 3
		clean(dup(60.2, 12.3, 70*time.Minute, 3)),
		clean(dup(10, 90, 20*time.Minute, 3)), // 270 mph, and the lowest $/hr ($30), so row 4
	}
	s := Settings{}
	order := Ranked(routes, SortNetPerHour, Filter{}, s)
	ws := Warnings(routes, order, s)
	var got []string
	var kept []Warning
	for _, w := range ws {
		if w.Kind == AlertDeviation { // these four routes also differ a lot; this test is about the other lines
			continue
		}
		kept = append(kept, w)
		got = append(got, fmt.Sprintf("%v@%v", w.Kind, w.Ranks))
	}
	ws = kept
	// Kind order would put the duplicate first; row order puts it between the two speed lines.
	if len(ws) != 3 || ws[0].Kind != AlertSpeed || ws[1].Kind != AlertDuplicate || ws[2].Kind != AlertSpeed {
		t.Fatalf("warnings = %v, want speed, then the duplicate pair, then speed", got)
	}
	if ws[1].Ranks[0] != 2 || ws[1].Ranks[1] != 3 {
		t.Errorf("duplicate pair rows = %v", ws[1].Ranks)
	}
}

func TestHeavyIsABarbellOneCellWide(t *testing.T) {
	if HeavyMark != "\u260d" {
		t.Fatalf("HeavyMark = %q, want U+260D", HeavyMark)
	}
	ea := runewidth.NewCondition()
	ea.EastAsianWidth = true
	if lipgloss.Width(HeavyMark) != 1 || ea.StringWidth(HeavyMark) != 1 {
		t.Errorf("the barbell should be one cell wide everywhere")
	}
	if AlertHeavy.Symbol() != HeavyMark {
		t.Errorf("the heavy flag should be the barbell, got %q", AlertHeavy.Symbol())
	}
	// The weight alerts use it: the heavy flag, and the weights that cannot be true. Nothing else does.
	for k := AlertKind(0); k < numAlertKinds; k++ {
		if want := k == AlertHeavy || k == AlertInconsistent; (k.Symbol() == HeavyMark) != want {
			t.Errorf("%v has the symbol %q: only the two weight alerts should be the barbell", k, k.Symbol())
		}
	}
	if AlertFit.Symbol() != "\u2608" {
		t.Errorf("the fit contradiction should be U+2608, got %q", AlertFit.Symbol())
	}
	if lipgloss.Width(AlertFit.Symbol()) != 1 || ea.StringWidth(AlertFit.Symbol()) != 1 {
		t.Errorf("the fit contradiction should be one cell wide everywhere")
	}
}

func TestLevelForIsYellowUnlessThereIsAReasonToBeRed(t *testing.T) {
	s := routeOnlySettings()
	s.Miles = MilesFrom                      // so the travel alert has a drive to measure
	pays := func(netPerHour float64) Route { // a one-hour, ten-mile route netting about this much an hour
		r := Route{Miles: 10, Duration: time.Hour, Deliveries: 2}
		r.Pay = netPerHour + s.Cost(10)
		return r
	}
	routes := map[string]Route{
		"plain": pays(40), "light": func() Route { r := pays(40); r.HeaviestLb = 20; return r }(),
		"heavy": func() Route { r := pays(40); r.HeaviestLb = 80; return r }(), "very heavy": func() Route { r := pays(40); r.HeaviestLb = 140; return r }(),
		"poor ($12/hr)": pays(12), "bad ($5/hr)": pays(5), "losing": pays(-20),
		"travel fine":   func() Route { r := pays(40); r.TravelDuration = 10 * time.Minute; return r }(),
		"travel yellow": func() Route { r := pays(40); r.TravelDuration = 40 * time.Minute; return r }(),
		"travel red":    func() Route { r := pays(40); r.TravelDuration = 70 * time.Minute; return r }(),
	}
	for k := AlertKind(0); k < numAlertKinds; k++ {
		for name, r := range routes {
			want := LevelReview // the default for every kind, including any added later
			switch {
			case k == AlertLowNet && s.NetPerHour(r) < NetPerHourBad:
				want = LevelBad
			case k == AlertHeavy && r.VeryHeavy():
				want = LevelBad
			case k == AlertTravel && r.TravelKept() < TravelBadKept:
				want = LevelBad
			case k == AlertInconsistent:
				want = LevelBad // details that cannot be true
			case k == AlertNoFit:
				want = LevelBad // it will not go in the car
			case k == AlertBidOffered:
				want = LevelOffered
			case k == AlertBidAccepted:
				want = LevelAccepted
			case k == AlertBidDenied:
				want = LevelDenied
			case k == AlertFitUnsure:
				want = LevelUnsure
			case k == AlertOutlier:
				want = LevelCheck // pay that looks too good: gold
			}
			if got := LevelFor(k, r, s); got != want {
				t.Errorf("%v on a %s route: level %v, want %v", k, name, got, want)
			}
		}
	}
	// The red cases, spelled out: under $10 an hour (so losing money too), a heaviest item over
	// 100 lb, and travel that leaves under half the pay. A $12 hour and an 80 lb item are yellow.
	for name, c := range map[string]struct {
		k    AlertKind
		r    string
		want AlertLevel
	}{
		"losing money is red":                 {AlertLowNet, "losing", LevelBad},
		"$5 an hour is red":                   {AlertLowNet, "bad ($5/hr)", LevelBad},
		"$12 an hour is yellow":               {AlertLowNet, "poor ($12/hr)", LevelReview},
		"a 140 lb item is red":                {AlertHeavy, "very heavy", LevelBad},
		"an 80 lb item is yellow":             {AlertHeavy, "heavy", LevelReview},
		"travel under half is red":            {AlertTravel, "travel red", LevelBad},
		"travel under 70% is yellow":          {AlertTravel, "travel yellow", LevelReview},
		"weights that cannot be true are red": {AlertInconsistent, "plain", LevelBad},
		"pay far above the others is gold":    {AlertOutlier, "plain", LevelCheck},
	} {
		if got := LevelFor(c.k, routes[c.r], s); got != c.want {
			t.Errorf("%s: level %v, want %v", name, got, c.want)
		}
	}
	// A warning carries the same level LevelFor gives.
	list := []Route{routes["losing"], routes["very heavy"], routes["travel red"], routes["plain"], routes["plain"], routes["plain"]}
	order := Ranked(list, SortNetPerHour, Filter{}, s)
	for _, w := range Warnings(list, order, s) {
		r := list[order[w.Ranks[0]-1]]
		if w.Kind != AlertDuplicate && w.Level != LevelFor(w.Kind, r, s) {
			t.Errorf("the %v warning for row %d has level %v, but LevelFor says %v", w.Kind, w.Ranks[0], w.Level, LevelFor(w.Kind, r, s))
		}
	}
}

func TestTooManyItemsIsAFitContradiction(t *testing.T) {
	s := Settings{}
	many := func(n int, fit Fit) []Route {
		r := clean(dup(200, 40, 6*time.Hour, n))
		r.Fit = fit
		return []Route{r}
	}
	has := func(routes []Route) bool { return anyRow(kindsOf(routes, s), AlertFit) }
	for _, c := range []struct {
		name string
		n    int
		fit  Fit
		want bool
	}{
		{"at the limit", MaxItemsInCar, FitEasy, false},
		{"one over", MaxItemsInCar + 1, FitEasy, true},
		{"one over, tight", MaxItemsInCar + 1, FitTight, true},
		{"one over, fit not given", MaxItemsInCar + 1, FitUnknown, true},
		{"over, but already marked as not fitting", MaxItemsInCar + 20, FitNo, false},
		{"a normal route", 6, FitEasy, false},
	} {
		if got := has(many(c.n, c.fit)); got != c.want {
			t.Errorf("%s: fit contradiction = %v, want %v", c.name, got, c.want)
		}
	}
	// The line says what and why.
	var ws []Warning
	for _, w := range Warnings(many(75, FitEasy), []int{0}, s) {
		if w.Kind == AlertFit { // 75 deliveries also raises the many-deliveries alert
			ws = append(ws, w)
		}
	}
	if len(ws) != 1 || ws[0].Kind != AlertFit || !strings.Contains(ws[0].Text, "75 deliveries") || !strings.Contains(ws[0].Text, fmt.Sprint(MaxItemsInCar)) {
		t.Errorf("warnings = %+v", ws)
	}
	old := MaxItemsInCar
	defer func() { MaxItemsInCar = old }()
	MaxItemsInCar = 80
	if has(many(75, FitEasy)) {
		t.Error("the limit is a variable: 75 is under 80")
	}
	MaxItemsInCar = 30
	if !has(many(40, FitEasy)) {
		t.Error("the limit is a variable: 40 is over 30")
	}
	MaxItemsInCar = old
	s.Vehicle = Vehicle{Make: "Ford", Model: "Transit", SeatsDown: vehicle.Cargo{L: 100, W: 60, H: 48}} // a box about 2.5 times the Prius v's
	if has(many(75, FitEasy)) || !has(many(MaxItemsInCar*3, FitEasy)) {
		t.Errorf("the limit scales with the box: %d items for this van", MaxItems(s.Vehicle))
	}
}

func TestRankedDuplicatesOnly(t *testing.T) {
	recent, stale := recentClock(t)
	routes := []Route{
		dup(40, 12.3, 70*time.Minute, 3),
		dup(40.2, 12.3, 70*time.Minute, 3),
		dup(90, 3, 20*time.Minute, 1),
		dup(40, 12.3, 3*time.Hour, 3), // three values match the others, but the posted filter hides it
	}
	routes[0].PostedAt, routes[1].PostedAt, routes[2].PostedAt, routes[3].PostedAt = recent, recent, recent, stale
	s := Settings{}
	if got := Ranked(routes, SortNetPerHour, Filter{DuplicatesOnly: true}, s); len(got) != 3 {
		t.Errorf("without a time filter the long route is a third duplicate: %v", got)
	}
	f := Filter{DuplicatesOnly: true, PostedWithin: 2 * time.Hour}
	got := Ranked(routes, SortNetPerHour, f, s)
	if len(got) != 2 || got[0] > 1 || got[1] > 1 {
		t.Errorf("shown = %v, want just the pair, checked after the time filter", got)
	}
	if !f.Active() || !(Filter{DuplicatesOnly: true}).Active() || (Filter{}).Active() {
		t.Error("Active should be true for either filter and false for none")
	}
	if got := f.String(); got != "posted in the last 2h:00m, possible duplicates only" {
		t.Errorf("String = %q", got)
	}
	if got := (Filter{}).String(); got != "none" {
		t.Errorf("String = %q", got)
	}
}

func TestOutsideTheNormAlert(t *testing.T) {
	s := Settings{}
	routes := devRoutes() // miles 10-12.5, then 400 and 0.5; everything else alike
	order := Ranked(routes, SortNetPerHour, Filter{}, s)
	var devs []Warning
	for _, w := range Warnings(routes, order, s) {
		if w.Kind == AlertDeviation {
			devs = append(devs, w)
		}
	}
	if len(devs) != 2 {
		t.Fatalf("want the 400-mile and the 0.5-mile routes, got %+v", devs)
	}
	typical := fmt.Sprintf("(typical %.0f;", 11.25) // the median of the eight mileages
	for i, want := range []string{"Miles 400 " + typical, "Miles 0 " + typical} {
		w := devs[i]
		if w.Level != LevelReview {
			t.Errorf("the alert should be yellow like the rest, got level %v", w.Level)
		}
		if !strings.Contains(w.Text, "is outside the norm: "+want) || !strings.Contains(w.Text, "net $") {
			t.Errorf("line %d should be exactly the one column, with its typical value: %q (want %q)", i, w.Text, want)
		}
	}
	if AlertDeviation.Symbol() != "⇅" {
		t.Errorf("symbol = %q, want ⇅", AlertDeviation.Symbol())
	}
}

func TestOutsideTheNormLeavesTheMoneyColumnsToTheDollarAlerts(t *testing.T) {
	s := Settings{}
	// Pay all over the place, everything else alike: ⇅ says nothing, because money has its own symbols.
	var routes []Route
	for _, pay := range []float64{40, 42, 44, 46, 48, 50, 900, 1} {
		routes = append(routes, Route{Pay: pay, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "A", Destination: "B", Fit: FitEasy, HeaviestLb: 5})
	}
	kinds := kindsOf(routes, s)
	if anyRow(kinds, AlertDeviation) {
		t.Error("a pay far from the rest is for $ and $, not ⇅")
	}
	if !anyRow(kinds, AlertOutlier) {
		t.Error("the $900 route should still get the pay-far-above alert")
	}
	if !anyRow(kinds, AlertLowNet) {
		t.Error("the $1 route should get the low-net alert")
	}
	// And the columns named are only miles, time and deliveries.
	var names []string
	for _, c := range tableColumns(s) {
		if !c.money {
			names = append(names, c.name)
		}
	}
	if strings.Join(names, ",") != "Miles,Dur,Del" {
		t.Errorf("non-money columns = %v", names)
	}
}

func TestOutsideTheNormNeedsEnoughRoutesAndSomeSpread(t *testing.T) {
	s := Settings{}
	has := func(routes []Route) bool { return anyRow(kindsOf(routes, s), AlertDeviation) }
	if has(devRoutes()[:3]) {
		t.Error("three routes are too few to say what is normal")
	}
	var alike []Route
	for i := 0; i < 8; i++ {
		alike = append(alike, clean(dup(40, 10, time.Hour, 2)))
	}
	if has(alike) {
		t.Error("routes that are all alike have nothing outside the norm")
	}
	if !has(devRoutes()) {
		t.Fatal("expected the $900 route to be outside the norm")
	}
	old, oldMin := DeviationFence, DeviationMinRoutes
	defer func() { DeviationFence, DeviationMinRoutes = old, oldMin }()
	DeviationFence = 1e9
	if has(devRoutes()) {
		t.Error("the fence is a variable: a huge one flags nothing")
	}
	DeviationFence = old
	DeviationMinRoutes = 20
	if has(devRoutes()) {
		t.Error("the minimum is a variable: 8 routes are too few if 20 are needed")
	}
}

func TestOutsideTheNormNamesTheMostExtremeColumnsFirst(t *testing.T) {
	s := Settings{}
	var routes []Route
	for i := 0; i < 6; i++ { // peers: about 10-14 miles and 60-70 minutes
		routes = append(routes, clean(dup(40+float64(i), 10+float64(i)*0.8, time.Duration(60+i*2)*time.Minute, 3)))
	}
	routes = append(routes, clean(dup(42, 180, 95*time.Minute, 3))) // miles hugely off, time a little off
	var line string
	for _, w := range Warnings(routes, Ranked(routes, SortNetPerHour, Filter{}, s), s) {
		if w.Kind == AlertDeviation {
			line = w.Text
		}
	}
	mi, ti := strings.Index(line, "Miles"), strings.Index(line, "Dur")
	if mi < 0 || ti < 0 || mi > ti {
		t.Errorf("Miles (the more extreme) should come before Time: %q", line)
	}
	if strings.Contains(line, "Net ") || strings.Contains(line, "Pay") || !strings.Contains(line, "net $") {
		t.Errorf("no money columns in this line, only the net $/hr at the typical value: %q", line)
	}
}

func TestOutsideTheNormIsAlertsColumnMaterial(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	m.routes = devRoutes()
	m.alertsAll = true // these sample routes are also duplicates of each other, which would fill the capped list
	table := m.table()
	if !strings.Contains(table, "\n⇅ #7 is outside the norm") {
		t.Errorf("the line under the table should start with ⇅:\n%s", table)
	}
	// The alert doesn't depend on the typical-values row: hiding it leaves the alert.
	m.norm = normOff
	if !strings.Contains(m.table(), "\n⇅ #7 is outside the norm") {
		t.Error("hiding the typical-values row must not hide the alert")
	}
	// And a bare mark in the cells is gone: the columns hold only values.
	if strings.Contains(m.table(), "ꜛ") || strings.Contains(m.table(), "ꜜ") {
		t.Errorf("the superscript arrows are replaced by the alert:\n%s", m.table())
	}
}

func TestSpeedAndPaceAlertsSayWhatTheNetPerHourWouldBeWithinTheNorm(t *testing.T) {
	s := DefaultSettings()
	r := Route{Pay: 3000, Miles: 17, Duration: 3*time.Hour + 32*time.Minute, Deliveries: 1, Fit: FitEasy, PostedAt: time.Now()}
	var speed string
	for _, w := range Warnings([]Route{r}, []int{0}, s) {
		if w.Kind == AlertSpeed {
			speed = w.Text
		}
	}
	if !strings.Contains(speed, "At 10 mph (1h:42m) it would be net $") || !strings.Contains(speed, "/hr if so, now $") {
		t.Errorf("17 mi in 3h32m: %q", speed)
	}
	r = Route{Pay: 3000, Miles: 10, Duration: 10 * time.Minute, Deliveries: 20, Fit: FitEasy, PostedAt: time.Now()}
	var pace string
	for _, w := range Warnings([]Route{r}, []int{0}, s) {
		if w.Kind == AlertPace {
			pace = w.Text
		}
	}
	if !strings.Contains(pace, "At 5 min each (1h:40m) it would be net $") {
		t.Errorf("20 deliveries in 10 min: %q", pace)
	}
}

func TestAFewStopsRouteIsHeldToTenMphAndABusyOneToFive(t *testing.T) {
	s := DefaultSettings()
	speed := func(deliveries int) bool {
		r := Route{Pay: 3000, Miles: 8, Duration: time.Hour, Deliveries: deliveries, Fit: FitEasy, PostedAt: time.Now()} // 8 mph
		for _, w := range Warnings([]Route{r}, []int{0}, s) {
			if w.Kind == AlertSpeed {
				return true
			}
		}
		return false
	}
	if !speed(1) || !speed(2) || speed(3) {
		t.Errorf("8 mph: flagged for 1 and 2 deliveries, not for 3: %v %v %v", speed(1), speed(2), speed(3))
	}
}
