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

// A full counter carries into the wall time, so stamps keep their width and their order.
func TestClockCarriesFullCounter(t *testing.T) {
	c := NewClock("n", "1700000000000-fffe-n")
	now := time.UnixMilli(1700000000000)
	a := c.Next(now) // counter ffff
	b := c.Next(now) // carries
	d := c.Next(now)
	if a != "1700000000000-ffff-n" || b != "1700000000001-0000-n" || d != "1700000000001-0001-n" {
		t.Fatalf("got %s %s %s", a, b, d)
	}
	if !(a < b && b < d) {
		t.Fatalf("not ordered: %s %s %s", a, b, d)
	}
}

func TestClockCarriesAfterObserve(t *testing.T) {
	c := NewClock("n", "")
	c.Observe("1700000000000-ffff-n")
	if got := c.Next(time.UnixMilli(1700000000000)); got != "1700000000001-0000-n" {
		t.Fatalf("got %s", got)
	}
}
