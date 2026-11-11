// Tests for the hybrid logical clock.

package core

import (
	"testing"
	"time"
)

func TestClockIsMonotonic(t *testing.T) {
	c := NewClock("n1", "")
	now := time.UnixMilli(1_700_000_000_000)
	a := c.Next(now)
	b := c.Next(now)                       // same millisecond
	d := c.Next(now.Add(-time.Hour))       // clock went back
	e := c.Next(now.Add(time.Millisecond)) // time moves on
	if !(a < b && b < d && d < e) {
		t.Errorf("not increasing: %s %s %s %s", a, b, d, e)
	}
}

func TestClockResumesFromLast(t *testing.T) {
	last := NewClock("n1", "").Next(time.UnixMilli(2_000_000_000_000))
	c := NewClock("n1", last)
	if got := c.Next(time.UnixMilli(1_000_000_000_000)); got <= last {
		t.Errorf("%s not above %s", got, last)
	}
}

func TestParseHLC(t *testing.T) {
	tests := []struct {
		in   string
		wall int64
		n    int
		ok   bool
	}{
		{"1700000000000-000a-node", 1700000000000, 10, true},
		{"", 0, 0, false},
		{"junk", 0, 0, false},
	}
	for _, tt := range tests {
		w, n, ok := parseHLC(tt.in)
		if ok != tt.ok || (ok && (w != tt.wall || n != tt.n)) {
			t.Errorf("parseHLC(%q) = %d %d %v", tt.in, w, n, ok)
		}
	}
}
