package main

import (
	"regexp"
	"strings"
	"testing"

	"obdx/units"
)

func withUnit(t *testing.T, u units.Unit) {
	old := units.Primary()
	units.Set(u)
	t.Cleanup(func() { units.Set(old) })
}

// Temperatures show both units with the user's primary unit first, in the dashboard,
// the Limits text, the trip graph legend and the report.
func TestTemperaturesShowFahrenheitFirstByDefault(t *testing.T) {
	withUnit(t, units.F)
	m := runSim(t, "climb", 700)
	tm := &tuiModel{m: m, sp: &Speaker{}, w: 100, h: 40}

	tm.tab = 0
	dash := tm.View()
	if !regexp.MustCompile(`Now\s+\d+ F \(\d+ C\)`).MatchString(dash) {
		t.Errorf("dashboard should read like 'Now 190 F (88 C)':\n%s", dash)
	}
	tm.tab = 1
	trip := tm.View()
	for _, want := range []string{"176 F (80 C) thermostat opens", "212 F (100 C) top of normal", "221 F (105 C) Toyota stop value", "F │"} {
		if !strings.Contains(trip, want) {
			t.Errorf("trip graph lacks %q", want)
		}
	}
	tm.tab = 3
	if lim := tm.View(); !strings.Contains(lim, "167 F (75 C) to 212 F (100 C)") || !strings.Contains(lim, "2/4/6/10 F per min") {
		t.Errorf("limits text not in F first:\n%s", lim)
	}
	rep := m.Report()
	if !regexp.MustCompile(`Initial: \d+ F \(\d+ C\); maximum \d+ F \(\d+ C\)`).MatchString(rep) {
		t.Errorf("report should list both units, F first:\n%s", rep)
	}
}

func TestTemperaturesShowCelsiusFirstWhenConfigured(t *testing.T) {
	withUnit(t, units.C)
	m := runSim(t, "climb", 700)
	tm := &tuiModel{m: m, sp: &Speaker{}, w: 100, h: 40}

	tm.tab = 0
	dash := tm.View()
	if !regexp.MustCompile(`Now\s+\d+ C \(\d+ F\)`).MatchString(dash) {
		t.Errorf("dashboard should read like 'Now 88 C (190 F)':\n%s", dash)
	}
	if strings.Contains(dash, "F/min") || !strings.Contains(dash, "C/min") {
		t.Errorf("rates should be in C/min:\n%s", dash)
	}
	tm.tab = 1
	trip := tm.View()
	for _, want := range []string{"80 C (176 F) thermostat opens", "100 C (212 F) top of normal", "105 C (221 F) Toyota stop value", "C │"} {
		if !strings.Contains(trip, want) {
			t.Errorf("trip graph lacks %q", want)
		}
	}
	if strings.Contains(trip, "F │") {
		t.Errorf("chart axis should be in C:\n%s", trip)
	}
	tm.tab = 3
	if lim := tm.View(); !strings.Contains(lim, "75 C (167 F) to 100 C (212 F)") || !strings.Contains(lim, "1.1/2.2/3.3/5.6 C per min") {
		t.Errorf("limits text not in C first:\n%s", lim)
	}
	if rep := m.Report(); !regexp.MustCompile(`Initial: \d+ C \(\d+ F\)`).MatchString(rep) {
		t.Errorf("report should list C first:\n%s", rep)
	}
}

// The chart's reference lines must sit on the same rows in either unit: only the
// axis labels change.
func TestChartReferenceLinesSameRowsInBothUnits(t *testing.T) {
	rows := func(u units.Unit) []int {
		withUnit(t, u)
		vals := []float64{units.Value(70), units.Value(90), units.Value(95)}
		var idx []int
		for i, l := range chart(vals, 30, 16) {
			if strings.ContainsAny(l, "·=") && strings.Contains(l, "│") {
				idx = append(idx, i)
			}
		}
		return idx
	}
	f, c := rows(units.F), rows(units.C)
	if len(f) == 0 || len(f) != len(c) {
		t.Fatalf("reference rows differ: F=%v C=%v", f, c)
	}
	for i := range f {
		if f[i] != c[i] {
			t.Errorf("reference line moved: F=%v C=%v", f, c)
		}
	}
}
