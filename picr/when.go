package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	// timeLayouts are the clock times ParseWhen reads.
	timeLayouts = []string{"3:04pm", "3:04 pm", "3pm", "3 pm", "15:04"}
	// dateLayouts are the dates it reads in front of a clock time; a date with no year is this year's.
	dateLayouts = []string{"2006-01-02", "1/2/2006", "1/2"}
)

// monthDay matches a month name and a day followed by a clock time: "nov 3 15:45".
var monthDay = regexp.MustCompile(`^([a-z]{3}) (\d{1,2}) (.+)$`)

// ParseWhen reads a moment typed as a clock time ("3:45pm", "15:45") or as a date
// and a clock time ("2026-11-02 3:45pm", "11/2 15:45"). A clock time alone is on
// the date of base, which is when the route was posted, so "just now" is one
// keystroke and so is "a few minutes after I saw it".
func ParseWhen(s string, base time.Time) (time.Time, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if f := strings.Fields(s); len(f) > 1 && isZoneName(f[len(f)-1]) {
		s = strings.Join(f[:len(f)-1], " ") // the zone shown after a time (EST) is the local one
	}
	if s == "" {
		return time.Time{}, fmt.Errorf("enter a time like 3:45pm or 15:45, or a date and time like 2026-11-02 3:45pm")
	}
	loc := base.Location()
	clock := func(text string) (h, m int, ok bool) {
		for _, l := range timeLayouts {
			if t, err := time.Parse(l, text); err == nil {
				return t.Hour(), t.Minute(), true
			}
		}
		return 0, 0, false
	}
	if h, m, ok := clock(s); ok {
		return time.Date(base.Year(), base.Month(), base.Day(), h, m, 0, 0, loc), nil
	}
	// "Nov 3 15:45": a month name and day, which is how a time on another day is shown.
	if m := monthDay.FindStringSubmatch(s); m != nil {
		if h, mi, ok := clock(strings.TrimSpace(m[3])); ok {
			if d, err := time.Parse("Jan 2", strings.ToUpper(m[1][:1])+m[1][1:]+" "+m[2]); err == nil {
				return time.Date(base.Year(), d.Month(), d.Day(), h, mi, 0, 0, loc), nil
			}
		}
	}
	if i := strings.Index(s, " "); i > 0 {
		datePart, timePart := s[:i], strings.TrimSpace(s[i+1:])
		if h, m, ok := clock(timePart); ok {
			for _, l := range dateLayouts {
				if d, err := time.Parse(l, datePart); err == nil {
					year := d.Year()
					if l == "1/2" {
						year = base.Year()
					}
					return time.Date(year, d.Month(), d.Day(), h, m, 0, 0, loc), nil
				}
			}
		}
	}
	return time.Time{}, fmt.Errorf("%q isn't a time: try 3:45pm or 15:45, or a date and time like 2026-11-02 3:45pm", s)
}

// isZoneName is true for a zone abbreviation as shown after a time: EST, EDT, UTC.
func isZoneName(s string) bool {
	if len(s) < 2 || len(s) > 5 || s == "am" || s == "pm" {
		return false
	}
	return strings.Trim(s, "abcdefghijklmnopqrstuvwxyz") == ""
}

// FormatWhen is a moment as a clock time, with the date in front when it is not on the same day as ref.
func FormatWhen(t, ref time.Time) string {
	if !ref.IsZero() && t.In(ref.Location()).YearDay() == ref.YearDay() && t.Year() == ref.Year() {
		return t.Format(clockLayout())
	}
	if ref.IsZero() || t.Year() == ref.Year() {
		return t.Format("Jan 2 " + clockLayout())
	}
	return t.Format("2006-01-02 " + clockLayout())
}

// whenInput is a moment as the Posted and Closed fields show it, in local time with the zone
// ("2026-11-02 2:10pm EST"), and ParseWhen reads it; blank for none.
func whenInput(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 " + clockLayout() + " MST")
}

// DefaultFit is the fit an empty Fit field suggests, gray, while it has the cursor: Tab takes it (ghost.go). Clear it for no suggestion.
const DefaultFit = "easy"
