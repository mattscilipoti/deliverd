package main

import (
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
