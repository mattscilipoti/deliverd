// Tests for the net-pay breakdown and how the main screen fits the terminal.

package main

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestTheBreakdownAddsUpOnEveryBasis(t *testing.T) {
	r := Route{Pay: 20, Miles: 10, Duration: time.Hour, Deliveries: 2, TravelMiles: 5, TravelDuration: 20 * time.Minute}
	for _, basis := range []CostBasis{BasisEstimate, BasisIRS, BasisGas} {
		s := DefaultSettings()
		s.Basis = basis
		lines := breakdownLines(r, s)
		if len(lines) != breakdownRows {
			t.Errorf("%v: %d lines, want a constant %d", basis, len(lines), breakdownRows)
		}
		all := strings.Join(lines, "\n")
		for _, want := range []string{
			"From $20.00/hr paid to " + money(s.NetPerHour(r)) + "/hr net",
			"10.0 mi route + 5.0 mi travel = 15.0 mi", // the travel is in the miles
			"1h:00m route + 20m travel = 1h:20m",      // and in the time
			money(s.Net(r)),
			money(s.Cost(15)),
		} {
			if !strings.Contains(all, want) {
				t.Errorf("%v: the breakdown should contain %q:\n%s", basis, want, all)
			}
		}
	}
}

func TestTheBreakdownFollowsTheHighlightAndTheTypedRoute(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{
		{Pay: 90, Miles: 10, Duration: time.Hour, Deliveries: 2},
		{Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2},
	}
	m.enterCommandMode()
	if v := m.View(); !strings.Contains(v, breakdownTitle) || !strings.Contains(v, "b shows it") || strings.Contains(v, "From $") {
		t.Errorf("the breakdown starts collapsed to its title:\n%s", v)
	}
	m.hideBreakdown = false
	if v := m.View(); !strings.Contains(v, breakdownTitle) || !strings.Contains(v, "From $90.00/hr") {
		t.Errorf("the best route's breakdown should be shown:\n%s", v)
	}
	m = press(m, tea.KeyDown)
	if v := m.View(); !strings.Contains(v, "From $30.00/hr") || strings.Contains(v, "From $90.00/hr") {
		t.Errorf("the breakdown should follow the highlight")
	}
	// In the form it shows what is typed so far, once it is a route.
	f := newModel(Store{})
	if v := f.View(); strings.Contains(v, "From $") {
		t.Errorf("an empty form has no breakdown")
	}
	f.hideBreakdown = false
	f.loadForm(Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2})
	if v := f.View(); !strings.Contains(v, "From $40.00/hr") {
		t.Errorf("a complete form should show its breakdown:\n%s", v)
	}
}

func TestTheMainScreenFitsTheTerminalAndKeepsTheHighlightInView(t *testing.T) {
	routes, err := (Store{Dir: "testdata"}).Load("alerts-demo")
	if err != nil {
		t.Fatal(err)
	}
	for _, height := range []int{24, 30, 40, 60} {
		m := newModel(Store{})
		m.routes = routes
		next, _ := m.Update(tea.WindowSizeMsg{Width: 130, Height: height})
		m = next.(model)
		m.enterCommandMode()
		for sel := 0; sel < len(routes); sel++ {
			m.sel = sel
			v := m.View()
			if lines := strings.Count(v, "\n") + 1; lines > height {
				t.Fatalf("height %d, row %d: the screen is %d lines", height, sel+1, lines)
			}
			// The highlighted row is the one whose rank block is reversed: find its rank number.
			rank := regexp.MustCompile(fmt.Sprintf(`^%d[ *] `, sel+1))
			found := false
			for _, l := range strings.Split(plainText(v), "\n") {
				if rank.MatchString(l) {
					found = true
				}
			}
			if !found {
				t.Errorf("height %d: row %d is not on the screen:\n%s", height, sel+1, plainText(v))
			}
		}
	}
}

func TestTheBreakdownStartsCollapsedAndBTogglesIt(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{{Pay: 90, Miles: 10, Duration: time.Hour, Deliveries: 2}}
	m.enterCommandMode()
	v := m.View()
	if strings.Contains(v, "From $90.00/hr") || !strings.Contains(v, breakdownTitle) || !strings.Contains(v, "b shows it") {
		t.Fatalf("it starts collapsed: only the title and how to bring it back:\n%s", v)
	}
	m = typeInto(m, "b")
	if v := m.View(); !strings.Contains(v, "From $90.00/hr") || !strings.Contains(v, "b hides it") {
		t.Errorf("b shows it:\n%s", v)
	}
	m = typeInto(m, "b")
	if strings.Contains(m.View(), "From $90.00/hr") {
		t.Error("b again collapses it")
	}
}
