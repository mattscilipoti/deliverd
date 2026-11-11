package main

import (
	"strings"
	"testing"
)

func TestViewsRender(t *testing.T) {
	m := runSim(t, "climb", 700)
	tm := &tuiModel{m: m, sp: &Speaker{}, w: 100, h: 40}
	for tab := 0; tab < 4; tab++ {
		tm.tab = tab
		if v := tm.View(); len(v) < 50 {
			t.Fatalf("tab %d empty", tab)
		}
	}
	tm.tab = 0
	v := tm.View()
	for _, want := range []string{"ENGINE COOLANT", "INVERTER COOLANT", "OBD COMMUNICATION", "UNAVAILABLE"} {
		if !strings.Contains(v, want) {
			t.Errorf("dashboard lacks %q", want)
		}
	}
}
