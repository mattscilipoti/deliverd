package main

import (
	"fmt"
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
	m.loadForm(Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.submit()
	if len(m.routes) != 1 || !m.routes[0].Created.Equal(posted) {
		t.Fatalf("routes = %+v", m.routes)
	}
	m.routes[0].GoneAt = posted.Add(time.Hour)
	m.now = func() time.Time { return posted.Add(48 * time.Hour) }
	m.editing = 0
	m.loadForm(Route{Pay: 45, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.submit()
	if r := m.routes[0]; r.Pay != 45 || !r.Created.Equal(posted) || !r.GoneAt.Equal(posted.Add(time.Hour)) {
		t.Errorf("an edit should keep when it was posted and when it went: %+v", r)
	}
}

func TestTheTimesSurviveSavingAndOpening(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Created: posted, GoneAt: posted.Add(time.Hour)},
		{Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2}}
	if err := m.saveTo("x"); err != nil {
		t.Fatal(err)
	}
	got, err := m.store.Load("x")
	if err != nil || !got[0].Created.Equal(posted) || !got[0].GoneAt.Equal(posted.Add(time.Hour)) || !got[1].Created.IsZero() || got[1].Gone() {
		t.Errorf("loaded %+v, %v", got, err)
	}
}

func goneModel() model {
	m := newModel(Store{})
	m.settings = DefaultSettings()
	m.now = func() time.Time { return posted.Add(95 * time.Minute) }
	m.routes = []Route{
		{Pay: 90, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Bowie, MD", Created: posted},
		{Pay: 60, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Largo, MD", Created: posted},
		{Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Laurel, MD", Created: posted},
	}
	m.enterCommandMode()
	return m
}

func TestUMarksTheHighlightedRouteGoneAtANamedTimeAndItSinksToTheBottom(t *testing.T) {
	m := goneModel()
	m = typeInto(m, "u")
	if m.mode != modeGone || m.goneInput.Value() != "3:45pm" {
		t.Fatalf("u should ask when, offering now: mode %v, %q", m.mode, m.goneInput.Value())
	}
	// Enter accepts now; a typed time replaces it.
	m.goneInput.SetValue("2:30pm")
	m = press(m, tea.KeyEnter)
	if m.mode != modeCommand || !m.routes[0].Gone() || !m.routes[0].GoneAt.Equal(posted.Add(20*time.Minute)) {
		t.Fatalf("mode %v, route %+v, err %v", m.mode, m.routes[0], m.err)
	}
	order := Ranked(m.routes, m.sort, m.filter, m.settings)
	if order[len(order)-1] != 0 {
		t.Errorf("the gone route should be last: %v", order)
	}
	if m.sel != len(order)-1 {
		t.Errorf("the highlight should follow it down: %d", m.sel)
	}
	if !strings.Contains(m.table(), "gone 2:30pm") {
		t.Errorf("its notes should say when:\n%s", m.table())
	}
	// u again brings it back to the top.
	m = typeInto(m, "u")
	if m.routes[0].Gone() || Ranked(m.routes, m.sort, m.filter, m.settings)[0] != 0 {
		t.Errorf("u on a gone route makes it available again: %+v", m.routes[0])
	}
}

func TestGoneRejectsATimeBeforeThePostingAndBadText(t *testing.T) {
	m := goneModel()
	m = typeInto(m, "u")
	m.goneInput.SetValue("1:00pm")
	m = press(m, tea.KeyEnter)
	if m.mode != modeGone || m.err == nil || !strings.Contains(m.err.Error(), "before the route was posted") {
		t.Errorf("mode %v, err %v", m.mode, m.err)
	}
	m.goneInput.SetValue("whenever")
	m = press(m, tea.KeyEnter)
	if m.mode != modeGone || m.err == nil {
		t.Errorf("bad text should stay in the prompt: %v", m.err)
	}
	if m = press(m, tea.KeyEsc); m.mode != modeCommand || m.routes[0].Gone() {
		t.Error("Esc cancels without marking")
	}
}

func TestAGoneRouteIsLeftOutOfTheTopThreeAndTheTypicalValues(t *testing.T) {
	m := goneModel()
	m.routes[0].GoneAt = posted.Add(time.Hour) // the $90 one
	top := TopBy(m.routes, SortPay, Filter{}, m.settings)
	if _, ok := top[0]; ok || len(top) != 2 {
		t.Errorf("a gone route earns no rank: %v", top)
	}
	row := tableTop(m.table())[2]
	if !strings.Contains(row, "$45") { // the median of $60 and $30, not of all three
		t.Errorf("the typical values should skip the gone route: %q", row)
	}
}

func TestAGoneRowIsDimExceptItsAlertsAndNetPerHour(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := goneModel()
	m.routes[0].GoneAt = posted.Add(time.Hour)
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
		t.Errorf("the gone row should be faint and an available one not:\n%q\n%q", row, other)
	}
	if !strings.Contains(row, "\x1b[1;31m$") {
		t.Errorf("its alert keeps its colour: %q", row)
	}
	nph := money(m.settings.NetPerHour(m.routes[0]))
	if !strings.Contains(row, "\x1b[1;31m"+nph) { // red like its alert, not faint
		t.Errorf("its Net/hr %s should keep its colour: %q", nph, row)
	}
}

func TestTheBreakdownSaysWhenItWasPostedAndGone(t *testing.T) {
	r := Route{Pay: 20, Miles: 10, Duration: time.Hour, Deliveries: 1, Created: posted, GoneAt: posted.Add(95 * time.Minute)}
	if h := breakdownLines(r, DefaultSettings())[0]; !strings.Contains(h, "posted Nov 2 2:10pm") || !strings.Contains(h, "gone 3:45pm") {
		t.Errorf("headline = %q", h)
	}
}

func TestPostedIsAFormFieldJustAfterDeliveries(t *testing.T) {
	if fPosted != fDeliveries+1 {
		t.Fatalf("Posted is field %d, Deliveries %d", fPosted, fDeliveries)
	}
	if fieldLabels[fPosted] != "Posted" || fPosted < fieldRequired {
		t.Errorf("Posted is optional and labelled %q", fieldLabels[fPosted])
	}
	m := newModel(Store{})
	if v := plainText(m.formView()); strings.Index(v, "Deliveries") > strings.Index(v, "Posted") || strings.Index(v, "Posted") > strings.Index(v, "Fit") {
		t.Errorf("Posted should sit between Deliveries and Fit:\n%s", v)
	}
	// Tab from Deliveries lands on it.
	m = m.withFocus(fDeliveries)
	if m = press(m, tea.KeyTab); m.focus != fPosted {
		t.Errorf("focus = %d", m.focus)
	}
}

func (m model) withFocus(i int) model { m.setFocus(i); return m }

func TestThePostedFieldShowsAndChangesWhenARouteWasAdded(t *testing.T) {
	m := newModel(Store{})
	m.now = func() time.Time { return posted.Add(5 * time.Hour) }
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Created: posted.Add(30 * time.Second)}}
	m.enterCommandMode()
	if v := plainText(m.formView()); !strings.Contains(v, "2026-11-02 2:10pm") {
		t.Errorf("the highlighted route's posted time should show:\n%s", v)
	}
	// Edit: leaving it alone keeps the exact time, seconds and all; a new one replaces it.
	m.editing = 0
	m.loadForm(m.routes[0])
	m.submit()
	if !m.routes[0].Created.Equal(posted.Add(30 * time.Second)) {
		t.Errorf("an unchanged Posted should keep the exact time: %v", m.routes[0].Created)
	}
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fPosted].SetValue("1:45pm") // the day of "now"
	m.submit()
	if want := time.Date(2026, 11, 2, 13, 45, 0, 0, time.Local); !m.routes[0].Created.Equal(want) {
		t.Errorf("Created = %v, want %v", m.routes[0].Created, want)
	}
	// A new route: typed, else now.
	m.loadForm(Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.inputs[fPosted].SetValue("11/1 9am")
	m.submit()
	m.loadForm(Route{Pay: 41, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.submit()
	if got := m.routes[1].Created; !got.Equal(time.Date(2026, 11, 1, 9, 0, 0, 0, time.Local)) {
		t.Errorf("typed Posted = %v", got)
	}
	if got := m.routes[2].Created; !got.Equal(m.now()) {
		t.Errorf("blank Posted should be now: %v", got)
	}
	m.loadForm(Route{Pay: 42, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.inputs[fPosted].SetValue("lunchtime")
	m.submit()
	if m.err == nil || !strings.Contains(m.err.Error(), "posted:") || len(m.routes) != 3 {
		t.Errorf("a bad time should be refused and named: %v", m.err)
	}
}

func TestFitStartsAsEasyForANewRouteAndCanBeCleared(t *testing.T) {
	m := newModel(Store{})
	if m.inputs[fFit].Value() != "easy" {
		t.Errorf("a new form's fit = %q", m.inputs[fFit].Value())
	}
	m.loadForm(Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.inputs[fFit].SetValue("tight")
	m.submit()
	if m.inputs[fFit].Value() != "easy" {
		t.Errorf("after adding, the form starts over with easy: %q", m.inputs[fFit].Value())
	}
	m.loadForm(Route{Pay: 41, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.inputs[fFit].SetValue("")
	m.submit()
	if m.routes[0].Fit != FitTight || m.routes[1].Fit != FitUnknown {
		t.Errorf("fits = %v, %v", m.routes[0].Fit, m.routes[1].Fit)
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
	if m.inputs[fPosted].Value() != "" || !strings.Contains(plainText(m.formView()), "3:45pm or 11/2 3pm") {
		t.Fatalf("before Pay is saved, Posted is blank with the formats as a hint:\n%s", plainText(m.formView()))
	}
	m = typeInto(m, "$57")
	clock = clock.Add(3 * time.Minute)
	m = press(m, tea.KeyEnter) // leaving Pay
	if got := m.inputs[fPosted].Value(); got != "2026-11-02 2:13pm" {
		t.Errorf("Posted = %q, want the time Pay was saved", got)
	}
	// Going on, or back to Pay and away again, leaves a set time alone.
	clock = clock.Add(time.Hour)
	m = press(m, tea.KeyShiftTab)
	m = press(m, tea.KeyTab)
	if got := m.inputs[fPosted].Value(); got != "2026-11-02 2:13pm" {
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

func TestPayIsAReversedBlockExceptInAGoneRow(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)

	m := goneModel()
	m.routes[2].GoneAt = posted.Add(time.Hour) // the $30 one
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
		t.Errorf("a gone route's Pay stays dim, not reversed: %q", rows[2])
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
		{Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "A, MD", Created: at(9)},
		{Pay: 50, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "B, MD", Created: at(15)},
		{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "C, MD"}, // no time
		{Pay: 60, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "D, MD", Created: at(12)},
	}
	m.sort = SortPosted
	order := Ranked(m.routes, m.sort, m.filter, m.settings)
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
