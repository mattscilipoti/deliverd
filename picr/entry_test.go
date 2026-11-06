package main

import (
	"strings"
	"testing"
	"time"

	"github.com/mattn/go-runewidth"
)

func TestRoutesAreNumberedInTheOrderTheyAreEntered(t *testing.T) {
	m := newModel(Store{})
	add := func(pay float64) {
		m.loadForm(Route{Fit: FitEasy, Pay: pay, Miles: 10, Duration: time.Hour, Deliveries: 2})
		m.submit()
	}
	add(40)
	add(50)
	add(60)
	if m.routes[0].Entry != 1 || m.routes[1].Entry != 2 || m.routes[2].Entry != 3 {
		t.Fatalf("entries = %d %d %d", m.routes[0].Entry, m.routes[1].Entry, m.routes[2].Entry)
	}
	m.routes = append(m.routes[:1], m.routes[2:]...) // delete route 2
	add(70)
	if got := m.routes[2].Entry; got != 4 {
		t.Errorf("a number is not reused: %d", got)
	}
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fPay].SetValue("41")
	m.submit()
	if m.routes[0].Entry != 1 || m.routes[0].Pay != 41 {
		t.Errorf("an edit keeps its number: %+v", m.routes[0])
	}
}

func TestPastedRoutesGetTheNextNumberInTheOpenSet(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Entry: 7}, {Pay: 50, Miles: 10, Duration: time.Hour, Deliveries: 2, Entry: 3}}
	m.clipboard = []Route{{Pay: 99, Miles: 10, Duration: time.Hour, Deliveries: 2, Entry: 41}}
	m.paste()
	if got := m.routes[2].Entry; got != 8 {
		t.Errorf("pasted entry = %d, want 8", got)
	}
}

func TestSetsFromBeforeTheNumbersAreNumberedInStoredOrderWithoutCountingAsAnEdit(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := s.Save("old", []Route{{Pay: 10, Miles: 5, Duration: time.Hour, Deliveries: 1}, {Pay: 20, Miles: 5, Duration: time.Hour, Deliveries: 1, Entry: 5}, {Pay: 30, Miles: 5, Duration: time.Hour, Deliveries: 1}}); err != nil {
		t.Fatal(err)
	}
	m := newModel(s)
	if err := m.openSet("old"); err != nil {
		t.Fatal(err)
	}
	if m.routes[0].Entry != 6 || m.routes[1].Entry != 5 || m.routes[2].Entry != 7 {
		t.Errorf("entries = %d %d %d", m.routes[0].Entry, m.routes[1].Entry, m.routes[2].Entry)
	}
	if m.unsaved() {
		t.Error("numbering is not something you did")
	}
}

func TestTheEntryColumnStartsOneCellWideAndGrowsWithTheNumbers(t *testing.T) {
	m := newModel(Store{})
	m.settings = Settings{}
	for i := 1; i <= 9; i++ {
		m.routes = append(m.routes, Route{Pay: float64(40 + i), Miles: 10, Duration: time.Hour, Deliveries: 2, Entry: i})
	}
	cell := func(line, mark string) int { // the cell the mark starts at
		return runewidth.StringWidth(line[:strings.Index(line, mark)])
	}
	head := func() string { return tableLines(m.table())[2] }
	rowOf := func(pay string) string {
		for _, l := range tableLines(m.table())[3:] {
			if strings.Contains(l, pay) {
				return l
			}
		}
		return ""
	}
	// The route text, a gap, then the entry cell: one cell wide, under its heading.
	nine := rowOf("$49.00")
	if want := cell(nine, "Route 9") + len("Route 9") + routeGap; cell(head(), EntryHeader) != want || !strings.Contains(nine, "Route 9 9 ") {
		t.Errorf("one cell wide, under its heading (cell %d):\n%s\n%s", want, head(), nine)
	}
	m.routes = append(m.routes, Route{Pay: 99, Miles: 10, Duration: time.Hour, Deliveries: 2, Entry: 10})
	ten := rowOf("$99.00")
	if want := cell(ten, "Route 10") + len("Route 10") + routeGap + 1; cell(head(), EntryHeader) != want {
		t.Errorf("two digits make it two cells wide, the heading over the last (cell %d):\n%s", want, head())
	}
	if !strings.Contains(ten, "Route 10 10 ") || !strings.Contains(rowOf("$49.00"), "Route 9   9 ") {
		t.Errorf("numbers are right-aligned:\n%s\n%s", ten, rowOf("$49.00"))
	}
}
