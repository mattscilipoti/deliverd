package tripphone

import (
	"math"
	"testing"
	"time"
)

func TestParseCommand(t *testing.T) {
	for in, want := range map[string]string{"Skip": "skip", "okay.": "skip", "That's fine": "skip", "Save it": "save", "Done": "save",
		"cancel": "cancel", "never mind": "cancel", "clear": "clear", "No": "clear", "CVS": "", "Save a lot": "", "2:05": ""} {
		if got := ParseCommand(in); got != want {
			t.Errorf("ParseCommand(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseTimeOfDay(t *testing.T) {
	for in, want := range map[string]string{"2:05": "02:05", "14:30": "14:30", "205": "02:05", "two oh five": "02:05", "five thirty pm": "17:30",
		"5:30 p.m.": "17:30", "twelve fifteen": "12:15", "12 am": "00:00", "ten": "10:00", "noon": "12:00", "now": "now",
		"1405": "14:05", "25:00": "", "banana": "", "9 99": ""} {
		if got := ParseTimeOfDay(in); got != want {
			t.Errorf("ParseTimeOfDay(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseOdometer(t *testing.T) {
	for in, want := range map[string]float64{"262,335": 262335, "262335": 262335, "two six two three three five": 262335,
		"262335 point 5": 262335.5, "262 335": 262335, "twenty six two": 262} {
		if got := ParseOdometer(in); got != want {
			t.Errorf("ParseOdometer(%q) = %v, want %v", in, got, want)
		}
	}
	if !math.IsNaN(ParseOdometer("hello")) {
		t.Error("words gave a number")
	}
}

func TestParseMoney(t *testing.T) {
	for in, want := range map[string]int64{"$7.50": 750, "7.5": 750, "seven fifty": 750, "twelve dollars and fifty cents": 1250,
		"fifty cents": 50, "12": 1200, "twelve dollars": 1200, "$12": 1200, "nothing here": -1} {
		if got := ParseMoney(in); got != want {
			t.Errorf("ParseMoney(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestMatchChoice(t *testing.T) {
	reasons := `["customer","no-show","unavailable","closed","address","other"]`
	for in, want := range map[string]string{"no show": "no-show", "the customer canceled": "customer", "Closed": "closed", "mumble": ""} {
		if got := MatchChoice(in, reasons); got != want {
			t.Errorf("MatchChoice(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMatchVendor(t *testing.T) {
	a := open(t)
	a.LogAt("pickup", "", "CVS", nan, nan, nan, time.Now().UnixMilli())
	for in, want := range map[string]string{"cvs": "CVS", "Cvs.": "CVS", "omaha steaks": "Omaha Steaks", "": ""} {
		if got := a.MatchVendor(in); got != want {
			t.Errorf("MatchVendor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseSkip(t *testing.T) {
	for in, want := range map[string]bool{"skip": true, "Skip it": true, "skipped": true, "okay next": true, "use the default": true,
		"that's fine": true, "looks good": true, "keep it": true, "Accept.": true, "sure": true,
		"two oh five": false, "262,335": false, "seven fifty": false, "toll": false, "": false,
		"this is a long sentence about something else okay": false} {
		if got := ParseSkip(in); got != want {
			t.Errorf("ParseSkip(%q) = %v, want %v", in, got, want)
		}
	}
}
