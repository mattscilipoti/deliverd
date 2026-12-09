// Tests for the trouble-code history: first and last seen, present now, and
// the misfire tag.
package dtc

import (
	"testing"
	"time"

	"obdx/store"
)

var t0 = time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)

func at(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }

func TestIsMisfire(t *testing.T) {
	for c, want := range map[string]bool{"P0300": true, "P0304": true, "P0305": false, "P0401": false, "P030": false, "B0300": false} {
		if IsMisfire(c) != want {
			t.Errorf("%s: want %v", c, want)
		}
	}
}

func TestBuildHistory(t *testing.T) {
	counts := map[string][]store.Reading{
		"dtc_pending": {{Time: at(0)}, {Time: at(1), Value: 1}, {Time: at(2), Value: 1}, {Time: at(3)}},
		"dtc_stored":  {{Time: at(0)}, {Time: at(1)}, {Time: at(2), Value: 1}},
	}
	details := map[string][]store.Detail{
		"dtc_pending": {{Time: at(1), Text: "P0301"}, {Time: at(2), Text: "P0301"}},
		"dtc_stored":  {{Time: at(2), Text: "P0301"}},
	}
	h := Build(counts, details)
	if h.Reads["dtc_pending"] != 4 || h.Reads["dtc_permanent"] != 0 {
		t.Errorf("reads = %v", h.Reads)
	}
	if len(h.Codes) != 2 {
		t.Fatalf("codes = %+v", h.Codes)
	}
	var pend, stored Code
	for _, c := range h.Codes {
		if c.List == "dtc_pending" {
			pend = c
		} else {
			stored = c
		}
	}
	if !pend.FirstSeen.Equal(at(1)) || !pend.LastSeen.Equal(at(2)) || pend.Readings != 2 || pend.Present {
		t.Errorf("pending = %+v (cleared at hour 3, so not present)", pend)
	}
	if !stored.Present {
		t.Errorf("stored = %+v (latest reading still lists it)", stored)
	}
}

func TestNoReadsIsNotClean(t *testing.T) {
	h := Build(nil, nil)
	if len(h.Codes) != 0 || h.Reads["dtc_stored"] != 0 {
		t.Fatalf("%+v", h)
	}
}
