// Tests for money and odometer parsing and the display formatters.

package main

import "testing"

func TestParseMoney(t *testing.T) {
	tests := []struct {
		in   string
		want int
		ok   bool
	}{
		{"", 0, true},
		{"12", 1200, true},
		{"12.5", 1250, true},
		{"12.50", 1250, true},
		{"$1,200.05", 120005, true},
		{".75", 75, true},
		{"0.07", 7, true},
		{"12.505", 0, false},
		{"-3", 0, false},
		{"abc", 0, false},
		{"1.x", 0, false},
	}
	for _, tt := range tests {
		got, err := parseMoney(tt.in)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("parseMoney(%q) = %d, %v", tt.in, got, err)
		}
	}
}

func TestParseOdometer(t *testing.T) {
	tests := []struct {
		in   string
		want *float64
		ok   bool
	}{
		{"", nil, true},
		{"104,233.5", f(104233.5), true},
		{"0", f(0), true},
		{"-1", nil, false},
		{"x", nil, false},
	}
	for _, tt := range tests {
		got, err := parseOdometer(tt.in)
		if (err == nil) != tt.ok || (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
			t.Errorf("parseOdometer(%q) = %v, %v", tt.in, got, err)
		}
	}
}

func TestFormatters(t *testing.T) {
	if got := fmtMoney(-505); got != "-$5.05" {
		t.Errorf("fmtMoney = %s", got)
	}
	if got := fmtMoney(1250); got != "$12.50" {
		t.Errorf("fmtMoney = %s", got)
	}
	if got := fmtRate(nil, "h"); got != "-" {
		t.Errorf("fmtRate(nil) = %s", got)
	}
	if got := fmtRate(f(-1.5), "mi"); got != "-$1.50/mi" {
		t.Errorf("fmtRate = %s", got)
	}
	if got := fmtDuration(3600*2 + 300); got != "2h 05m" {
		t.Errorf("fmtDuration = %s", got)
	}
	if got := fmtDuration(90); got != "1m" {
		t.Errorf("fmtDuration = %s", got)
	}
	if got := fmtOdometer(f(1000.5)); got != "1000.5" {
		t.Errorf("fmtOdometer = %s", got)
	}
}
