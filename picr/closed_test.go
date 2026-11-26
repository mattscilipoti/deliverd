package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

var posted = time.Date(2026, time.November, 2, 14, 10, 0, 0, time.Local)

func TestParseWhenTakesAClockTimeOnTheRoutesDateOrADateAndTime(t *testing.T) {
	at := func(y int, mo time.Month, d, h, mi int) time.Time {
		return time.Date(y, mo, d, h, mi, 0, 0, time.Local)
	}
	for in, want := range map[string]time.Time{
		"3:45pm":            at(2026, 11, 2, 15, 45),
		"3:45 PM":           at(2026, 11, 2, 15, 45),
		"15:45":             at(2026, 11, 2, 15, 45),
		"4pm":               at(2026, 11, 2, 16, 0),
		"2026-11-03 9:05am": at(2026, 11, 3, 9, 5),
		"11/3 9:05am":       at(2026, 11, 3, 9, 5),
		"11/3 21:05":        at(2026, 11, 3, 21, 5),
	} {
		got, err := ParseWhen(in, posted)
		if err != nil || !got.Equal(want) {
			t.Errorf("ParseWhen(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "soon", "25:99", "3:45pm tomorrow", "11/40 3pm"} {
		if got, err := ParseWhen(bad, posted); err == nil {
			t.Errorf("ParseWhen(%q) = %v, want an error", bad, got)
		}
	}
}

func TestFormatWhenLeavesOutTheDateOnTheSameDay(t *testing.T) {
	same := posted.Add(95 * time.Minute)
	if got := FormatWhen(same, posted); got != "3:45pm" {
		t.Errorf("same day = %q", got)
	}
	if got := FormatWhen(posted.Add(24*time.Hour), posted); got != "Nov 3 2:10pm" {
		t.Errorf("next day = %q", got)
	}
	if got := FormatWhen(posted, time.Time{}); got != "Nov 2 2:10pm" {
		t.Errorf("no reference = %q", got)
	}
}

func TestARouteGetsItsDateTimeWhenAddedAndKeepsItWhenEdited(t *testing.T) {
	m := newModel(Store{})
	m.now = func() time.Time { return posted }
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.submit()
	if len(m.routes) != 1 || !m.routes[0].PostedAt.Equal(posted) {
		t.Fatalf("routes = %+v", m.routes)
	}
	m.routes[0].ClosedAt = posted.Add(time.Hour)
	m.now = func() time.Time { return posted.Add(48 * time.Hour) }
	m.editing = 0
	m.loadForm(Route{Fit: FitEasy, Pay: 45, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted, ClosedAt: posted.Add(time.Hour)})
	m.submit()
	if r := m.routes[0]; r.Pay != 45 || !r.PostedAt.Equal(posted) || !r.ClosedAt.Equal(posted.Add(time.Hour)) {
		t.Errorf("an edit should keep when it was posted and when it went: %+v", r)
	}
}

func TestTheTimesSurviveSavingAndOpening(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted, ClosedAt: posted.Add(time.Hour)},
		{Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2}}
	if err := m.saveTo("x"); err != nil {
		t.Fatal(err)
	}
	got, err := m.store.Load("x")
	if err != nil || !got[0].PostedAt.Equal(posted) || !got[0].ClosedAt.Equal(posted.Add(time.Hour)) || !got[1].PostedAt.IsZero() || got[1].Closed() {
		t.Errorf("loaded %+v, %v", got, err)
	}
}

func closedModel() model {
	m := newModel(Store{})
	m.settings = DefaultSettings()
	m.now = func() time.Time { return posted.Add(95 * time.Minute) }
	m.routes = []Route{
		{Pay: 90, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Bowie, MD", PostedAt: posted},
		{Pay: 60, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Largo, MD", PostedAt: posted},
		{Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Laurel, MD", PostedAt: posted},
	}
	m.enterCommandMode()
	return m
}

func TestUMarksTheHighlightedRouteClosedAtANamedTimeAndItSinksToTheBottom(t *testing.T) {
	m := closedModel()
	m = typeInto(m, "u")
	if m.mode != modeClose || m.closeInput.Value() != "3:45pm" {
		t.Fatalf("u should ask when, offering now: mode %v, %q", m.mode, m.closeInput.Value())
	}
	// Enter accepts now; a typed time replaces it.
	m.closeInput.SetValue("2:30pm")
	m = press(m, tea.KeyEnter)
	if m.mode != modeCommand || !m.routes[0].Closed() || !m.routes[0].ClosedAt.Equal(posted.Add(20*time.Minute)) {
		t.Fatalf("mode %v, route %+v, err %v", m.mode, m.routes[0], m.err)
	}
	order := m.ranked()
	if order[len(order)-1] != 0 {
		t.Errorf("the closed route should be last: %v", order)
	}
	if m.sel != len(order)-1 {
		t.Errorf("the highlight should follow it down: %d", m.sel)
	}
	if !strings.Contains(m.table(), "closed 2:30pm") {
		t.Errorf("its notes should say when:\n%s", m.table())
	}
	// u again brings it back to the top.
	m = typeInto(m, "u")
	if m.routes[0].Closed() || m.ranked()[0] != 0 {
		t.Errorf("u on a closed route reopens it: %+v", m.routes[0])
	}
}

func TestClosingRejectsATimeBeforeThePostingAndBadText(t *testing.T) {
	m := closedModel()
	m = typeInto(m, "u")
	m.closeInput.SetValue("1:00pm")
	m = press(m, tea.KeyEnter)
	if m.mode != modeClose || m.err == nil || !strings.Contains(m.err.Error(), "before the route was posted") {
		t.Errorf("mode %v, err %v", m.mode, m.err)
	}
	m.closeInput.SetValue("whenever")
	m = press(m, tea.KeyEnter)
	if m.mode != modeClose || m.err == nil {
		t.Errorf("bad text should stay in the prompt: %v", m.err)
	}
	if m = press(m, tea.KeyEsc); m.mode != modeCommand || m.routes[0].Closed() {
		t.Error("Esc cancels without marking")
	}
}

func TestAClosedRouteIsLeftOutOfTheTopThreeAndTheTypicalValues(t *testing.T) {
	m := closedModel()
	m.routes[0].ClosedAt = posted.Add(time.Hour) // the $90 one
	top := TopBy(m.routes, SortPay, Filter{}, m.settings)
	if _, ok := top[0]; ok || len(top) != 2 {
		t.Errorf("a closed route earns no rank: %v", top)
	}
	row := tableTop(m.table())[2]
	if !strings.Contains(row, "$45") { // the median of $60 and $30, not of all three
		t.Errorf("the typical values should skip the closed route: %q", row)
	}
}

func TestAClosedRowIsDimExceptItsAlertsAndNetPerHour(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := closedModel()
	m.routes[0].ClosedAt = posted.Add(time.Hour)
	m.routes[0].Pay = 4 // loses money, so it has a red $ alert and a red Net/hr
	m.enterCommandMode()
	m.sel = 0 // the highlight is elsewhere
	var row, other string
	for _, l := range tableLines(m.table()) {
		switch p := plainText(l); {
		case strings.Contains(p, "B→"):
			row = l
		case strings.Contains(p, "L→") && other == "":
			other = l
		}
	}
	if row == "" || other == "" {
		t.Fatalf("rows not found:\n%s", m.table())
	}
	const faint = "\x1b[2m"
	if !strings.HasPrefix(row, faint) || strings.HasPrefix(other, faint) {
		t.Errorf("the closed row should be faint and an available one not:\n%q\n%q", row, other)
	}
	if !strings.Contains(row, "\x1b[1;31m$") {
		t.Errorf("its alert keeps its colour: %q", row)
	}
	nph := money(m.settings.NetPerHour(m.routes[0]))
	if !strings.Contains(row, "\x1b[1;31m"+nph) { // red like its alert, not faint
		t.Errorf("its Net/hr %s should keep its colour: %q", nph, row)
	}
}

func TestTheBreakdownSaysWhenItWasPostedAndClosed(t *testing.T) {
	r := Route{Pay: 20, Miles: 10, Duration: time.Hour, Deliveries: 1, PostedAt: posted, ClosedAt: posted.Add(95 * time.Minute)}
	if h := breakdownLines(r, DefaultSettings())[0]; !strings.Contains(h, "posted Nov 2 2:10pm") || !strings.Contains(h, "closed 3:45pm") {
		t.Errorf("headline = %q", h)
	}
}

func TestPostedIsAFormFieldJustAfterFitOnANarrowFormAndTopOfTheThirdColumnOnAWideOne(t *testing.T) {
	if fFit != fDeliveries+1 || fPosted != fMaxDim+1 || fClosed != fPosted+1 || fFromHome != fClosed+1 {
		t.Fatalf("Fit is field %d, Posted %d, Closed %d, Max dim %d, Deliveries %d", fFit, fPosted, fClosed, fMaxDim, fDeliveries)
	}
	narrow, wide := formOrder(false), formOrder(true)
	at := func(o []int, f int) int {
		for i, x := range o {
			if x == f {
				return i
			}
		}
		return -1
	}
	if at(narrow, fPosted) != at(narrow, fFitConfirmed)+1 || at(wide, fPosted) != at(wide, fMaxDim)+1 {
		t.Errorf("Tab order: Posted follows the Fit on a narrow form (%v) and Max dim on a wide one (%v)", narrow, wide)
	}
	if fieldLabels[fPosted] != "Posted" || isRequired(fPosted) == false {
		t.Errorf("Posted is optional and labelled %q", fieldLabels[fPosted])
	}
	m := newModel(Store{})
	if v := plainText(m.formView()); strings.Index(v, "Fit") > strings.Index(v, "Posted") || strings.Index(v, "Deliveries") > strings.Index(v, "Fit") {
		t.Errorf("Fit should sit between Deliveries and Posted:\n%s", v)
	}
	// Tab from the fit's confirmation lands on it (on a narrow form).
	m = m.withFocus(fFitConfirmed)
	if m = press(m, tea.KeyTab); m.focus != fPosted {
		t.Errorf("focus = %d", m.focus)
	}
}

func (m model) withFocus(i int) model { m.setFocus(i); return m }

func TestThePostedFieldShowsAndChangesWhenARouteWasAdded(t *testing.T) {
	m := newModel(Store{})
	m.now = func() time.Time { return posted.Add(5 * time.Hour) }
	m.routes = []Route{{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted.Add(30 * time.Second)}}
	m.enterCommandMode()
	if v := plainText(m.formView()); !strings.Contains(v, "2026-11-02 2:10pm") {
		t.Errorf("the highlighted route's posted time should show:\n%s", v)
	}
	// Edit: leaving it alone keeps the exact time, seconds and all; a new one replaces it.
	m.editing = 0
	m.loadForm(m.routes[0])
	m.submit()
	if !m.routes[0].PostedAt.Equal(posted.Add(30 * time.Second)) {
		t.Errorf("an unchanged Posted should keep the exact time: %v", m.routes[0].PostedAt)
	}
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fPosted].SetValue("1:45pm") // the day of "now"
	m.submit()
	if want := time.Date(2026, 11, 2, 13, 45, 0, 0, time.Local); !m.routes[0].PostedAt.Equal(want) {
		t.Errorf("PostedAt = %v, want %v", m.routes[0].PostedAt, want)
	}
	// A new route: typed, else now.
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.inputs[fPosted].SetValue("11/1 9am")
	m.submit()
	m.loadForm(Route{Fit: FitEasy, Pay: 41, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.submit()
	if got := m.routes[1].PostedAt; !got.Equal(time.Date(2026, 11, 1, 9, 0, 0, 0, time.Local)) {
		t.Errorf("typed Posted = %v", got)
	}
	if got := m.routes[2].PostedAt; !got.Equal(m.now()) {
		t.Errorf("blank Posted should be now: %v", got)
	}
	m.loadForm(Route{Fit: FitEasy, Pay: 42, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.inputs[fPosted].SetValue("lunchtime")
	m.submit()
	if m.err == nil || !strings.Contains(m.err.Error(), "posted:") || len(m.routes) != 3 {
		t.Errorf("a bad time should be refused and named: %v", m.err)
	}
}

func TestFitSuggestsEasyInGrayForANewRouteAndIsRequired(t *testing.T) {
	m := newModel(Store{})
	if m.inputs[fFit].Value() != "" {
		t.Errorf("a new form's fit = %q: it is suggested, not filled in", m.inputs[fFit].Value())
	}
	m.setFocus(fFit)
	if m.ghostFor(fFit) != "easy" || !strings.Contains(plainText(m.formView()), "Fit˚ ········easy") {
		t.Errorf("the empty Fit with the cursor does not suggest easy: %q\n%s", m.ghostFor(fFit), plainText(m.formView()))
	}
	if m.ghostFor(fVendor) != "" {
		t.Error("another field has a suggestion")
	}
	m = press(m, tea.KeyTab) // takes it
	if m.inputs[fFit].Value() != "easy" || m.focus != fFit {
		t.Errorf("Tab on an empty Fit: %q, focus %d", m.inputs[fFit].Value(), m.focus)
	}
	// Any other key types over it: the suggestion was never text.
	m = newModel(Store{})
	m.setFocus(fFit)
	m = typeInto(m, "t")
	if got := m.inputs[fFit].Value(); got != "t" {
		t.Errorf("typing t gave %q", got)
	}
	if m.ghostFor(fFit) != "" {
		t.Error("a field with a value still suggests")
	}
	m = newModel(Store{})
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.inputs[fFit].SetValue("tight")
	m.submit()
	if m.inputs[fFit].Value() != "" {
		t.Errorf("after adding, the form starts over with Fit empty: %q", m.inputs[fFit].Value())
	}
	m.loadForm(Route{Fit: FitEasy, Pay: 41, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.inputs[fFit].SetValue("")
	m.submit()
	if len(m.routes) != 1 || m.routes[0].Fit != FitTight || m.err == nil || !strings.Contains(m.err.Error(), "fit is required") {
		t.Errorf("a blank fit is refused: %d routes, err %v", len(m.routes), m.err)
	}
	m.inputs[fFit].SetValue("?")
	m.submit()
	if len(m.routes) != 2 || m.routes[1].Fit != FitUnchecked {
		t.Errorf("? is the unknown fit: %+v (err %v)", m.routes, m.err)
	}
	m.loadForm(Route{Pay: 43, Miles: 10, Duration: time.Hour, Deliveries: 2, Fit: FitUnknown})
	if m.inputs[fFit].Value() != "" {
		t.Error("editing a route with no fit shouldn't invent one")
	}
}

func TestPostedIsFilledInWhenTheFirstFieldIsLeft(t *testing.T) {
	clock := posted
	m := newModel(Store{})
	m.now = func() time.Time { return clock }
	m.setFocus(fPay)
	if m.inputs[fPosted].Value() != "" || !strings.Contains(plainText(m.formView()), "15:45, 11/2 3:45pm") {
		t.Fatalf("before Pay is saved, Posted is blank with the formats as a hint:\n%s", plainText(m.formView()))
	}
	m = typeInto(m, "$57")
	clock = clock.Add(3 * time.Minute)
	m = press(m, tea.KeyEnter) // leaving Pay
	if got := m.inputs[fPosted].Value(); got != "2026-11-02 2:13pm UTC" {
		t.Errorf("Posted = %q, want the time Pay was saved", got)
	}
	// Going on, or back to Pay and away again, leaves a set time alone.
	clock = clock.Add(time.Hour)
	m = press(m, tea.KeyShiftTab)
	m = press(m, tea.KeyTab)
	if got := m.inputs[fPosted].Value(); got != "2026-11-02 2:13pm UTC" {
		t.Errorf("Posted changed to %q", got)
	}
	// So does a time that was typed before leaving, and an edit never stamps.
	n := newModel(Store{})
	n.now = func() time.Time { return clock }
	n.inputs[fPosted].SetValue("1:00pm")
	n = n.withFocus(fMiles)
	if n.inputs[fPosted].Value() != "1:00pm" {
		t.Error("a typed time must stay")
	}
	e := newModel(Store{})
	e.now = func() time.Time { return clock }
	e.editing = 0
	e = e.withFocus(fMiles)
	if e.inputs[fPosted].Value() != "" {
		t.Error("editing a route must not stamp Posted")
	}
}

func TestPayIsAReversedBlockExceptInAClosedRow(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := closedModel()
	m.routes[2].ClosedAt = posted.Add(time.Hour) // the $30 one
	m.sel = 0
	var rows []string
	for _, l := range tableLines(m.table()) {
		if strings.Contains(plainText(l), "→") {
			rows = append(rows, l)
		}
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d", len(rows))
	}
	if !strings.Contains(rows[1], "\x1b[7m$60.00") {
		t.Errorf("Pay should be a reversed block: %q", rows[1])
	}
	if strings.Contains(rows[2], "\x1b[7m$30.00") {
		t.Errorf("a closed route's Pay stays dim, not reversed: %q", rows[2])
	}
}

func TestPostedIsAColumnAfterPayAndASortNewestFirst(t *testing.T) {
	cols := tableColumns(DefaultSettings())
	var names []string
	for _, c := range cols {
		names = append(names, c.name)
	}
	pay, posted := -1, -1
	for i, n := range names {
		if n == "Pay" {
			pay = i
		}
		if n == "Posted" {
			posted = i
		}
	}
	if posted != pay+1 {
		t.Errorf("Posted should follow Pay: %v", names)
	}

	m := newModel(Store{})
	m.settings = DefaultSettings()
	at := func(h int) time.Time { return time.Date(2026, 11, 2, h, 5, 0, 0, time.Local) }
	m.routes = []Route{
		{Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "A, MD", PostedAt: at(9)},
		{Pay: 50, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "B, MD", PostedAt: at(15)},
		{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "C, MD"}, // no time
		{Pay: 60, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "D, MD", PostedAt: at(12)},
	}
	m.sort = SortPosted
	order := m.ranked()
	if got := fmt.Sprint(order); got != "[1 3 0 2]" {
		t.Errorf("newest first, unknown last: %v", order)
	}
	top := TopBy(m.routes, SortPosted, m.filter, m.settings)
	if top[1] != 1 || top[3] != 2 || top[0] != 3 || len(top) != 3 {
		t.Errorf("the three newest are ranked, the unknown one is not: %v", top)
	}
	table := plainText(m.table())
	for _, want := range []string{"Posted▼", "11/2 3:05p", "11/2 12:05p", "11/2 9:05a"} {
		if !strings.Contains(table, want) {
			t.Errorf("the table should contain %q:\n%s", want, table)
		}
	}
	// The median skips the route with no time, and no alert compares times.
	if row := tableTop(m.table())[2]; !strings.Contains(plainText(row), "11/2 12:05p") {
		t.Errorf("median row = %q", plainText(row))
	}
	for _, w := range Warnings(m.routes, order, m.settings) {
		if strings.Contains(w.Text, "Posted") {
			t.Errorf("an alert about the time: %q", w.Text)
		}
	}
}

func TestAMissingPostedTimeIsAnAlert(t *testing.T) {
	RequirePosted = true
	defer func() { RequirePosted = false }()
	s := DefaultSettings()
	bare := Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "A, MD", Destination: "B, MD", Fit: FitEasy, HeaviestLb: 5}
	posted := bare
	posted.PostedAt = time.Date(2026, 11, 2, 14, 10, 0, 0, time.Local)
	if got := bare.Missing(); len(got) != 1 || got[0] != "Posted" {
		t.Fatalf("Missing = %v", got)
	}
	if len(posted.Missing()) != 0 {
		t.Errorf("a route with a posted time misses nothing: %v", posted.Missing())
	}
	has := func(r Route) (Warning, bool) {
		for _, w := range Warnings([]Route{r}, []int{0}, s) {
			if w.Kind == AlertRequired {
				return w, true
			}
		}
		return Warning{}, false
	}
	w, ok := has(bare)
	if !ok || !strings.Contains(w.Text, "missing required info: Posted.") || w.Kind.Symbol() != "∅" {
		t.Errorf("warning = %+v, %v", w, ok)
	}
	if _, ok := has(posted); ok {
		t.Error("no alert when the posted time is there")
	}
	m := newModel(Store{})
	m.settings = s
	m.routes = []Route{bare}
	if tbl := plainText(m.table()); !strings.Contains(tbl, "∅") || !strings.Contains(tbl, "#1 is missing required info: Posted.") {
		t.Errorf("the table should show the symbol and the line:\n%s", tbl)
	}
}

func TestARouteClosesAtTheEndOfTheDayItWasPostedUnlessReopened(t *testing.T) {
	posted := time.Date(2026, 11, 2, 9, 30, 0, 0, time.Local)
	r := Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted}
	if r.AutoClose(time.Date(2026, 11, 2, 23, 59, 59, 0, time.Local)) {
		t.Error("the day isn't over at 23:59:59 itself")
	}
	if !r.AutoClose(time.Date(2026, 11, 3, 0, 0, 1, 0, time.Local)) || !r.ClosedAt.Equal(time.Date(2026, 11, 2, 23, 59, 59, 0, time.Local)) {
		t.Fatalf("it should close at 23:59:59 on the day it was posted: %v", r.ClosedAt)
	}
	if !r.AutoClosed() || r.AutoClose(time.Date(2026, 11, 9, 0, 0, 0, 0, time.Local)) {
		t.Error("it closes once")
	}
	// One you closed yourself stays at your time; one with no posted time has no day to end.
	mine := Route{PostedAt: posted, ClosedAt: posted.Add(time.Hour)}
	if mine.AutoClose(time.Date(2026, 11, 9, 0, 0, 0, 0, time.Local)) || mine.AutoClosed() || !mine.ClosedAt.Equal(posted.Add(time.Hour)) {
		t.Errorf("your time stands: %+v", mine)
	}
	if (&Route{}).AutoClose(time.Now()) {
		t.Error("no posted time, no auto-close")
	}
	// Reopening stops it for good.
	re := Route{PostedAt: posted, Reopened: true}
	if re.AutoClose(time.Date(2026, 11, 9, 0, 0, 0, 0, time.Local)) {
		t.Error("a reopened route stays open")
	}
}

func TestOpeningASetAutoClosesEarlierDaysWithoutCountingItAsAnEditAndUReopens(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	day := func(d int) time.Time { return time.Date(2026, 11, d, 12, 0, 0, 0, time.Local) }
	if err := m.store.Save("261101x", []Route{
		{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "A, MD", PostedAt: day(1)},
		{Pay: 50, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "B, MD", PostedAt: day(3)},
	}); err != nil {
		t.Fatal(err)
	}
	m.now = func() time.Time { return day(3).Add(time.Hour) }
	if err := m.openSet("261101x"); err != nil {
		t.Fatal(err)
	}
	if !m.routes[0].Closed() || m.routes[1].Closed() || m.dirty() {
		t.Fatalf("closed %v/%v, dirty %v", m.routes[0].Closed(), m.routes[1].Closed(), m.dirty())
	}
	if !strings.Contains(m.status, "1 route auto-closed") || !strings.Contains(m.table(), "auto-closed") {
		t.Errorf("status %q", m.status)
	}
	// The closing is written the next time the set is saved, as UTC, and read back as local time.
	if err := m.saveTo("261101x"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(m.store.path("261101x"))
	if !strings.Contains(string(data), `"closedAt"`) || !strings.Contains(string(data), "Z\"") || strings.Contains(string(data), `"goneAt"`) {
		t.Errorf("saved:\n%s", data)
	}
	got, _ := m.store.Load("261101x")
	if !got[0].ClosedAt.Equal(endOfDay(day(1))) || got[0].ClosedAt.Location() != time.Local || !got[0].PostedAt.Equal(day(1)) {
		t.Errorf("loaded %+v", got[0])
	}
	// u reopens it, and it stays open when the set is opened again.
	m.enterCommandMode()
	m.sel = 1 // the closed one is last in the table
	m = typeInto(m, "u")
	if m.routes[0].Closed() || !m.routes[0].Reopened {
		t.Fatalf("u should reopen it: %+v", m.routes)
	}
	if err := m.saveTo("261101x"); err != nil {
		t.Fatal(err)
	}
	m.openSet("261101x")
	for _, r := range m.routes {
		if r.Closed() {
			t.Errorf("a reopened route must not close again: %+v", r)
		}
	}
}

func TestTheFormShowsAndEditsWhenARouteClosed(t *testing.T) {
	m := newModel(Store{})
	m.now = func() time.Time { return posted.Add(time.Hour) }
	if fieldLabels[fClosed] != "Closed" || fClosed != fPosted+1 || isRequired(fClosed) {
		t.Fatalf("Closed is field %d labelled %q", fClosed, fieldLabels[fClosed])
	}
	m.routes = []Route{{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted, ClosedAt: posted.Add(30 * time.Minute)}}
	m.loadForm(m.routes[0])
	if got := m.inputs[fClosed].Value(); got != "2026-11-02 2:40pm UTC" {
		t.Errorf("Closed shows %q", got)
	}
	m.editing = 0
	m.inputs[fClosed].SetValue("3:00pm")
	m.submit()
	if got := m.routes[0].ClosedAt; !got.Equal(posted.Add(50 * time.Minute)) {
		t.Errorf("typed closed time = %v", got)
	}
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fClosed].SetValue("")
	m.submit()
	if r := m.routes[0]; r.Closed() || !r.Reopened {
		t.Errorf("clearing Closed reopens the route for good: %+v", r)
	}
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fClosed].SetValue("1:00pm")
	m.submit()
	if m.err == nil || !strings.Contains(m.err.Error(), "before the route was posted") {
		t.Errorf("closed before posted: %v", m.err)
	}
}

func TestCtrlXInTheFormClosesNowAddsAndSaves(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.now = func() time.Time { return posted }
	m.setName = "today"
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.mode = modeForm
	m.closeNowAndSave()
	if len(m.routes) != 1 || !m.routes[0].ClosedAt.Equal(posted) || m.err != nil {
		t.Fatalf("routes = %+v, err = %v", m.routes, m.err)
	}
	got, err := m.store.Load("today")
	if err != nil || len(got) != 1 || !got[0].ClosedAt.Equal(posted) {
		t.Errorf("saved = %+v, %v", got, err)
	}
	if m.unsaved() {
		t.Error("saved, so nothing is unsaved")
	}
}

func TestCtrlXInCommandModeClosesTheHighlightedRouteNowAndSaves(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.now = func() time.Time { return posted.Add(time.Hour) }
	m.setName = "today"
	m.routes = []Route{{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted}}
	m.enterCommandMode()
	m = press(m, tea.KeyCtrlX)
	if !m.routes[0].ClosedAt.Equal(posted.Add(time.Hour)) {
		t.Fatalf("ClosedAt = %v (err %v)", m.routes[0].ClosedAt, m.err)
	}
	got, _ := m.store.Load("today")
	if len(got) != 1 || !got[0].Closed() {
		t.Errorf("saved = %+v", got)
	}
}

func TestTimesShowInTheSettingsZoneWithItsName(t *testing.T) {
	old := time.Local
	t.Cleanup(func() { time.Local = old })
	if err := ApplyTimezone("America/New_York"); err != nil {
		t.Fatal(err)
	}
	utc := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC) // 7pm the evening before in New York
	if got := whenInput(utc); got != "2026-11-01 7:00pm EST" {
		t.Errorf("whenInput = %q", got)
	}
	if got := endOfDay(utc); got.Hour() != 23 || got.Day() != 1 {
		t.Errorf("the day ends at the end of the local day: %v", got)
	}
	back, err := ParseWhen(whenInput(utc), utc.Local())
	if err != nil || !back.Equal(utc) {
		t.Errorf("the shown time reads back: %v, %v", back, err)
	}
	if _, err := ParseWhen("3:45pm EST", utc.Local()); err != nil {
		t.Errorf("a zone after the time is allowed: %v", err)
	}
	if _, err := ParseWhen("3:45 pm", utc.Local()); err != nil {
		t.Errorf("pm is not a zone: %v", err)
	}
	if err := ApplyTimezone("Mars/Base"); err == nil {
		t.Error("an unknown zone is an error")
	}
	if (Settings{MPG: 40, Timezone: "Mars/Base"}).Validate() == nil {
		t.Error("an unknown zone is invalid")
	}
}

func TestPostedLeavesTheDateOffForTodayAndTheColumnShrinksToFit(t *testing.T) {
	was := Clock24
	Clock24 = false
	defer func() { Clock24 = was }()
	now := time.Date(2026, 11, 18, 15, 0, 0, 0, time.Local)
	today, yesterday := time.Date(2026, 11, 18, 9, 5, 0, 0, time.Local), time.Date(2026, 11, 17, 21, 40, 0, 0, time.Local)
	for _, c := range []struct {
		at   time.Time
		want string
	}{{today, "9:05a"}, {yesterday, "11/17 9:40p"}, {time.Time{}, ""}} {
		if got := postedTextOn(postedNum(Route{PostedAt: c.at}), now); got != c.want {
			t.Errorf("%v: %q, want %q", c.at, got, c.want)
		}
	}
	m := newModel(Store{})
	m.now = func() time.Time { return now }
	m.routes = []Route{
		{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 1, PostedAt: today},
		{Pay: 50, Miles: 10, Duration: time.Hour, Deliveries: 1, PostedAt: today.Add(time.Hour)},
	}
	m = press(m, tea.KeyEsc)
	header := func(m model) string {
		for _, l := range strings.Split(plainText(m.table()), "\n") {
			if strings.Contains(l, "Net/hr") && strings.Contains(l, "Route") {
				return l
			}
		}
		return ""
	}
	allToday := header(m)
	if v := plainText(m.table()); !strings.Contains(v, "9:05a") || strings.Contains(v, "11/18 9:05a") {
		t.Errorf("a route posted today shows a date:\n%s", v)
	}
	m.routes[1].PostedAt = yesterday
	if v := plainText(m.table()); !strings.Contains(v, "11/17 9:40p") || !strings.Contains(v, "9:05a") {
		t.Errorf("another day's route shows no date, or today's does:\n%s", v)
	}
	if mixed := header(m); lipgloss.Width(allToday) >= lipgloss.Width(mixed) {
		t.Errorf("the column did not shrink when every route is from today: %d vs %d cells", lipgloss.Width(allToday), lipgloss.Width(mixed))
	}
}

func TestTabGoesFromMaxDimToPostedAndClosedOnAWideFormAndFromFitOnANarrowOne(t *testing.T) {
	m := newModel(Store{})
	m.width = 2*formCellWidth + hereColWidth
	if !m.hereColumn() {
		t.Fatal("wide enough for the third column")
	}
	for _, c := range []struct{ from, want int }{{fMaxDim, fPosted}, {fPosted, fClosed}, {fClosed, fHere}, {fFitConfirmed, fPickups}, {fPickups, fOrigin}} {
		if got := m.stepField(c.from, 1); got != c.want {
			t.Errorf("wide: after %s comes %s, want %s", fieldLabels[c.from], fieldLabels[got], fieldLabels[c.want])
		}
	}
	m.width = 100
	if m.hereColumn() {
		t.Fatal("narrow")
	}
	for _, c := range []struct{ from, want int }{{fFitConfirmed, fPosted}, {fPosted, fClosed}, {fClosed, fPickups}, {fMaxDim, fHere}} {
		if got := m.stepField(c.from, 1); got != c.want {
			t.Errorf("narrow: after %s comes %s, want %s", fieldLabels[c.from], fieldLabels[got], fieldLabels[c.want])
		}
	}
}
