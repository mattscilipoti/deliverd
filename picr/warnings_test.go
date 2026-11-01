package main

import (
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
	r.Fit, r.HeaviestLb, r.Start, r.End = FitEasy, 20, "A", "B"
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
	for _, want := range []string{"#1 and #2 may be duplicates", "miles, time and deliveries match", "pay $40.00 vs $43.25", "Review."} {
		if !strings.Contains(w, want) {
			t.Errorf("warning %q is missing %q", w, want)
		}
	}
	// An exact duplicate has nothing that differs.
	exact := Duplicates([]Route{dup(40, 12.3, 70*time.Minute, 3), dup(40, 12.3, 70*time.Minute, 3)}, []int{0, 1})[0].Text
	if !strings.Contains(exact, "pay, miles, time and deliveries match") || strings.Contains(exact, " vs ") {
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
		return has2(matched, "time")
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
	s := DefaultSettings()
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
		{"loses money", clean(dup(5, 30, 90*time.Minute, 2)), AlertLoss, true},
		{"makes money", ok, AlertLoss, false},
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
		{"same start and end", func() Route { r := ok; r.Start, r.End = "Sterling, VA", "Sterling Virginia"; return r }(), AlertLoop, true},
		{"different start and end", ok, AlertLoop, false},
		{"no start or end", func() Route { r := ok; r.Start, r.End = "", ""; return r }(), AlertLoop, false},
	}
	for _, c := range cases {
		// Alone, then among three ordinary routes (so the outlier median has company, and nothing else interferes).
		peers := []Route{clean(dup(48, 14, 90*time.Minute, 4)), clean(dup(36, 11, 60*time.Minute, 3)), clean(dup(42, 9, 75*time.Minute, 5))}
		for i := range peers {
			peers[i].End = fmt.Sprint("peer", i)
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
	if len(text) != 1 || !strings.Contains(text[0].Text, "no fit or heaviest item") {
		t.Errorf("warnings = %v", text)
	}
}

func TestSeveralAlertsOnOneRowShowInKindOrder(t *testing.T) {
	r := clean(dup(4, 90, 15*time.Minute, 14)) // 360 mph, loses money, 1 min per delivery
	r.Fit, r.HeaviestLb, r.MultiPickup = FitEasy, 150, true
	r.Start, r.End = "Arlington, VA", "Arlington Virginia"
	ks := kindsOf([]Route{r}, DefaultSettings())[1]
	want := []AlertKind{AlertHeavy, AlertSpeed, AlertLoss, AlertPace, AlertFit, AlertLoop}
	if len(ks) != len(want) {
		t.Fatalf("kinds = %v, want %v", ks, want)
	}
	for i := range want {
		if ks[i] != want[i] {
			t.Errorf("kinds = %v, want %v", ks, want)
		}
	}
	if got := AlertSymbols(ks); got != "☍↯$⇣⧖☈↻" {
		t.Errorf("symbols = %q", got)
	}
}

func TestAlertSymbolsAreDistinctAndTheMoneyOnesAreADollarAndAnArrow(t *testing.T) {
	seen := map[string]AlertKind{}
	for k := AlertKind(0); k < numAlertKinds; k++ {
		sym := k.Symbol()
		if other, dupSym := seen[sym]; dupSym {
			t.Errorf("%v and %v share the symbol %q", k, other, sym)
		}
		seen[sym] = k
		if k.String() == "" {
			t.Errorf("%v has no name", k)
		}
		money := k == AlertLoss || k == AlertOutlier
		if money {
			// A dollar sign and an arrow: two cells.
			if len([]rune(sym)) != 2 || !strings.HasPrefix(sym, "$") || runewidth.StringWidth(sym) != 2 {
				t.Errorf("%v: %q should be a $ and an arrow, two cells", k, sym)
			}
			// The dashed arrows are narrow under East Asian width rules too, unlike plain ↑ and ↓.
			ea := runewidth.NewCondition()
			ea.EastAsianWidth = true
			if ea.StringWidth(sym) != 2 {
				t.Errorf("%v: %q is %d cells under East Asian width rules, want 2", k, sym, ea.StringWidth(sym))
			}
			continue
		}
		// The rest are one cell wide even under East Asian width rules.
		eastAsian := runewidth.NewCondition()
		eastAsian.EastAsianWidth = true
		if lipgloss.Width(sym) != 1 || runewidth.StringWidth(sym) != 1 || eastAsian.StringWidth(sym) != 1 {
			t.Errorf("%v: %q should be one cell wide everywhere", k, sym)
		}
	}
	if AlertLoss.Symbol() != "$⇣" || AlertOutlier.Symbol() != "$⇡" { // dashed arrows
		t.Errorf("losing money should be $⇣ and pay that looks too good $⇡, got %q and %q", AlertLoss.Symbol(), AlertOutlier.Symbol())
	}
}

func TestAlertsColumnIsCappedAtFourCells(t *testing.T) {
	texts := func(bs []Badge) string {
		out := ""
		for _, b := range bs {
			out += b.Text
		}
		return out
	}
	for _, c := range []struct {
		name  string
		route Route
		kinds []AlertKind
		want  string
	}{
		{"nothing", Route{}, nil, ""},
		{"one", Route{}, []AlertKind{AlertDuplicate}, "⧉"},
		{"exactly four cells", Route{HeaviestLb: 60}, []AlertKind{AlertHeavy, AlertDuplicate, AlertSpeed, AlertPace}, "☍⧉↯⧖"},
		{"five cells is cut to three and an ellipsis", Route{HeaviestLb: 60}, []AlertKind{AlertHeavy, AlertDuplicate, AlertSpeed, AlertPace, AlertLoop}, "☍⧉↯…"},
		{"heavy plus lots", Route{HeaviestLb: 120}, []AlertKind{AlertHeavy, AlertDuplicate, AlertSpeed, AlertLoss, AlertPace, AlertFit, AlertLoop}, "☍⧉↯…"},
		{"both money alerts fit exactly", Route{}, []AlertKind{AlertLoss, AlertOutlier}, "$⇣$⇡"},
		{"money plus one", Route{}, []AlertKind{AlertLoss, AlertPace}, "$⇣⧖"},
		{"money plus two", Route{}, []AlertKind{AlertLoss, AlertPace, AlertFit}, "$⇣⧖☈"},
		{"money plus three is cut before it would overflow", Route{}, []AlertKind{AlertLoss, AlertPace, AlertFit, AlertLoop}, "$⇣⧖…"},
		{"heavy, money and one", Route{HeaviestLb: 60}, []AlertKind{AlertHeavy, AlertLoss, AlertPace}, "☍$⇣⧖"},
		{"heavy and both money alerts", Route{HeaviestLb: 60}, []AlertKind{AlertHeavy, AlertLoss, AlertOutlier}, "☍$⇣…"},
		{"a two-cell symbol never straddles the cut", Route{}, []AlertKind{AlertDuplicate, AlertSpeed, AlertLoss, AlertPace}, "⧉↯…"},
		{"a kind is not repeated", Route{}, []AlertKind{AlertFit, AlertFit}, "☈"},
	} {
		got := RowBadges(c.route, c.kinds)
		if texts(got) != c.want {
			t.Errorf("%s: badges %q, want %q", c.name, texts(got), c.want)
		}
		if BadgesWidth(got) > MaxAlertCells {
			t.Errorf("%s: %d cells, over the %d cap", c.name, BadgesWidth(got), MaxAlertCells)
		}
	}
	// The heavy barbell is red only over the limit; the ellipsis is a warning colour.
	if bs := RowBadges(Route{HeaviestLb: 120}, []AlertKind{AlertHeavy}); bs[0].Level != LevelBad {
		t.Error("a 120 lb barbell should be red")
	}
	if bs := RowBadges(Route{HeaviestLb: 60}, []AlertKind{AlertHeavy}); bs[0].Level != LevelReview {
		t.Error("a 60 lb barbell should be yellow")
	}
	if bs := RowBadges(Route{}, []AlertKind{AlertDuplicate, AlertSpeed, AlertPace, AlertFit, AlertLoop}); bs[len(bs)-1].Level != LevelReview || bs[len(bs)-1].Text != "…" {
		t.Errorf("the last cell of a cut row should be a yellow ellipsis: %+v", bs)
	}
}

// The demo set (testdata/alerts-demo.json) has at least one route for every alert

// kind, and some with several. The test keeps it honest as the checks change.

func TestAlertsDemoSet(t *testing.T) {
	routes, err := (Store{Dir: "testdata"}).Load("alerts-demo")
	if err != nil {
		t.Fatal(err)
	}
	s := DefaultSettings()
	order := Ranked(routes, SortNetPerHour, Filter{}, s)
	rows := RowAlerts(Warnings(routes, order, s))

	// The alerts raised on each route, by "start > end". The duplicate pair shares one
	// name, so its two rows' alerts are gathered together.
	got := map[string][]AlertKind{}
	for p, i := range order {
		key := routes[i].Start + " > " + routes[i].End
		got[key] = append(got[key], rows[p+1]...)
	}
	want := map[string][]AlertKind{
		"Odenton, MD > Fort Meade":                  {AlertPace, AlertOutlier},
		"Rockville, MD > Frederick Fairgrounds":     {AlertOutlier, AlertMissing},
		"Hanover, MD > BWI Airport":                 {AlertHeavy, AlertFit},
		"Pasadena, MD > Severna Park":               {AlertHeavy, AlertFit},
		"Sterling, VA > Dulles Airport":             {AlertDuplicate, AlertDuplicate}, // both halves of the pair
		"Sterling, VA > Sterling Virginia":          {AlertLoop},
		"Elkridge, MD > Hunt Valley Warehouse":      {AlertFit}, // 75 deliveries: more than a Prius v holds
		"Frederick, MD > Gaithersburg":              {AlertSpeed, AlertLoss},
		"Arlington, VA > Arlington Virginia":        {AlertHeavy, AlertSpeed, AlertLoss, AlertPace, AlertFit, AlertLoop},
		"Glen Burnie, MD > Annapolis Mall":          nil, // the ordinary routes draw nothing
		"Silver Spring, MD > Rockville Town Center": nil,
		"Bowie, MD > Largo Town Center":             nil,
		"Columbia, MD > Ellicott City":              {AlertHeavy}, // 60 lb: flagged, nothing to review
		"Laurel, MD > College Park":                 nil,
		"Towson, MD > Baltimore Inner Harbor":       nil,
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
		if !seen[k] {
			t.Errorf("the demo set has no %v example", k)
		}
	}
	if most < 4 {
		t.Errorf("the busiest demo route has %d alerts, want several", most)
	}
}

func TestAlertLinesAreInRowOrder(t *testing.T) {
	routes, err := (Store{Dir: "testdata"}).Load("alerts-demo")
	if err != nil {
		t.Fatal(err)
	}
	s := DefaultSettings()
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
		// On the same row, the kind decides.
		if prev.Ranks[0] == cur.Ranks[0] && prev.Kind > cur.Kind {
			t.Errorf("on row %d, %v comes before %v", cur.Ranks[0], prev.Kind, cur.Kind)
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
	for _, w := range ws {
		got = append(got, fmt.Sprintf("%v@%v", w.Kind, w.Ranks))
	}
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
	// Only the heavy flag uses it: the fit contradiction has its own symbol.
	for k := AlertKind(0); k < numAlertKinds; k++ {
		if (k.Symbol() == HeavyMark) != (k == AlertHeavy) {
			t.Errorf("%v has the symbol %q: only the heavy flag should be the barbell", k, k.Symbol())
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
	plain, light, heavy, veryHeavy := Route{}, Route{HeaviestLb: 20}, Route{HeaviestLb: 60}, Route{HeaviestLb: 140}
	for k := AlertKind(0); k < numAlertKinds; k++ {
		for name, r := range map[string]Route{"no weight": plain, "light": light, "heavy": heavy, "very heavy": veryHeavy} {
			want := LevelReview // the default for every kind, including any added later
			if k == AlertLoss || (k == AlertHeavy && r.VeryHeavy()) {
				want = LevelBad // the two exceptions
			}
			if got := LevelFor(k, r); got != want {
				t.Errorf("%v on a %s route: level %v, want %v", k, name, got, want)
			}
		}
	}
	// The reds are exactly these, and badges and warnings both get their colour from it.
	if LevelFor(AlertLoss, plain) != LevelBad || LevelFor(AlertHeavy, heavy) != LevelReview || LevelFor(AlertHeavy, veryHeavy) != LevelBad {
		t.Error("losing money and a heaviest item over the limit are red; a 60 lb item is yellow")
	}
	routes := []Route{clean(dup(5, 30, 90*time.Minute, 2)), veryHeavy}
	routes[1].Pay, routes[1].Miles, routes[1].Duration, routes[1].Deliveries = 48, 14, 90*time.Minute, 4
	s := DefaultSettings()
	for _, w := range Warnings(routes, Ranked(routes, SortNetPerHour, Filter{}, s), s) {
		r := routes[Ranked(routes, SortNetPerHour, Filter{}, s)[w.Ranks[0]-1]]
		if w.Level != LevelFor(w.Kind, r) {
			t.Errorf("the %v warning for row %d has level %v, but LevelFor says %v", w.Kind, w.Ranks[0], w.Level, LevelFor(w.Kind, r))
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
	ws := Warnings(many(75, FitEasy), []int{0}, s)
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
}

func TestRankedDuplicatesOnly(t *testing.T) {
	routes := []Route{
		dup(40, 12.3, 70*time.Minute, 3),
		dup(40.2, 12.3, 70*time.Minute, 3),
		dup(90, 3, 20*time.Minute, 1),
		dup(40, 12.3, 3*time.Hour, 3), // three values match the others, but the time filter hides it
	}
	s := Settings{}
	if got := Ranked(routes, SortNetPerHour, Filter{DuplicatesOnly: true}, s); len(got) != 3 {
		t.Errorf("without a time filter the long route is a third duplicate: %v", got)
	}
	f := Filter{DuplicatesOnly: true, MaxDuration: 2 * time.Hour}
	got := Ranked(routes, SortNetPerHour, f, s)
	if len(got) != 2 || got[0] > 1 || got[1] > 1 {
		t.Errorf("shown = %v, want just the pair, checked after the time filter", got)
	}
	if !f.Active() || !(Filter{DuplicatesOnly: true}).Active() || (Filter{}).Active() {
		t.Error("Active should be true for either filter and false for none")
	}
	if got := f.String(); got != "time under 2h:00m, possible duplicates only" {
		t.Errorf("String = %q", got)
	}
	if got := (Filter{}).String(); got != "none" {
		t.Errorf("String = %q", got)
	}
}
