// Tests for parseWhen and rankByUse.

package main

import (
	"reflect"
	"testing"
	"time"
)

func TestParseWhen(t *testing.T) {
	ref := time.Date(2026, 11, 8, 0, 10, 0, 0, time.UTC) // just after midnight
	d := func(y int, mo time.Month, day, h, m int) time.Time {
		return time.Date(y, mo, day, h, m, 0, 0, time.UTC)
	}
	tests := []struct {
		in   string
		want time.Time
		ok   bool
	}{
		{"12:05 AM", d(2026, 11, 8, 0, 5), true},
		{"11:50 PM", d(2026, 11, 7, 23, 50), true}, // not in the future: last night
		{"11:50pm", d(2026, 11, 7, 23, 50), true},
		{" 9pm ", d(2026, 11, 7, 21, 0), true},
		{"23:50", d(2026, 11, 7, 23, 50), true},
		{"00:05", d(2026, 11, 8, 0, 5), true},
		{"11/6 9:05 am", d(2026, 11, 6, 9, 5), true},
		{"12/25 8:00 AM", d(2025, 12, 25, 8, 0), true}, // later this year would be the future: last year
		{"2026-11-02 09:05", d(2026, 11, 2, 9, 5), true},
		{"", time.Time{}, false},
		{"soon", time.Time{}, false},
		{"25:00", time.Time{}, false},
	}
	for _, tt := range tests {
		got, err := parseWhen(tt.in, ref)
		if (err == nil) != tt.ok || (tt.ok && !got.Equal(tt.want)) {
			t.Errorf("parseWhen(%q) = %v, %v; want %v", tt.in, got, err, tt.want)
		}
	}
}

func TestRankByUse(t *testing.T) {
	got := rankByUse([]string{"Wendys", "chipotle", "Chipotle", " ", "Chipotle", "Aldi", "wendys"})
	want := []string{"Chipotle", "Wendys", "Aldi"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := rankByUse(nil); len(got) != 0 {
		t.Errorf("empty: %v", got)
	}
}

func TestFmtWhenRoundTrips(t *testing.T) {
	ref := time.Date(2026, 11, 8, 15, 0, 0, 0, time.UTC)
	for _, tm := range []time.Time{
		time.Date(2026, 11, 8, 9, 5, 0, 0, time.UTC),
		time.Date(2026, 11, 7, 21, 30, 0, 0, time.UTC),
		time.Date(2025, 12, 31, 23, 59, 0, 0, time.UTC),
	} {
		s := fmtWhen(tm, ref)
		got, err := parseWhen(s, ref)
		if err != nil || !got.Equal(tm) {
			t.Errorf("%v -> %q -> %v, %v", tm, s, got, err)
		}
	}
	if got := fmtWhen(ref.Add(-time.Hour), ref); got != "2:00 PM" {
		t.Errorf("same day = %q", got)
	}
}
