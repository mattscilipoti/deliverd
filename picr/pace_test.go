package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestPaceReportFindsTheFastestAndCountsTheOnesUnderTheFloor(t *testing.T) {
	mk := func(v string, n int, min float64) Route {
		return Route{Vendor: v, Deliveries: n, Duration: time.Duration(float64(n) * min * float64(time.Minute))}
	}
	routes := []Route{mk("A", 10, 5.2), mk("B", 2, 20), mk("", 4, 8), mk("C", 0, 3), {Deliveries: 3}}
	rep := ComputePace(routes, nil, 5)
	if rep.N != 3 || rep.Below != 0 || rep.Fastest[0].Vendor != "A" {
		t.Fatalf("report = %+v", rep)
	}
	var b bytes.Buffer
	reportPace(&b, rep, 5, nil)
	if out := b.String(); !strings.Contains(out, "over 3 saved offers") || strings.Contains(out, "typo") {
		t.Errorf("report:\n%s", out)
	}
	rep = ComputePace(routes, []string{"20261101", "x", "y", "z", "w"}, 6)
	b.Reset()
	reportPace(&b, rep, 6, nil)
	if rep.Below != 1 || !strings.Contains(b.String(), "1 of 3 offers are under it") || !strings.Contains(b.String(), "20261101.json") {
		t.Errorf("a floor of 6 puts the 5.2 offer under it: %+v\n%s", rep, b.String())
	}
	b.Reset()
	reportPace(&b, ComputePace(nil, nil, 5), 5, nil)
	if !strings.Contains(b.String(), "no saved offer") {
		t.Errorf("no offers: %q", b.String())
	}
}
