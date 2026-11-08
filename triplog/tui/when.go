// When: parses the entry form's time field ("3:45 PM", "15:45", "6/2 9:05am", "2026-11-02 09:05")
// into an instant, formats the default, and ranks vendor names for suggestions.

package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// whenLayouts are tried in order. Layouts with no date mean "today, or yesterday if that would be
// in the future"; layouts with a month and day but no year mean this year, or last year likewise.
var (
	timeOnlyLayouts = []string{"3:04 PM", "3:04PM", "3 PM", "3PM", "15:04"}
	monthDayLayouts = []string{"1/2 3:04 PM", "1/2 3:04PM", "1/2 15:04"}
	fullLayouts     = []string{"2006-01-02 15:04", "2006-01-02 3:04 PM", "2006-01-02 3:04PM"}
)

// fmtWhen is how the time field shows t, in a layout parseWhen accepts: the time alone on the
// same day as ref, else with the date.
func fmtWhen(t, ref time.Time) string {
	t = t.In(ref.Location())
	if t.Year() == ref.Year() && t.YearDay() == ref.YearDay() {
		return t.Format("3:04 PM")
	}
	return t.Format("2006-01-02 3:04 PM")
}

// parseWhen reads s in the zone of ref, relative to ref (when the form opened). A time with no date
// is the latest such moment that is not after ref, so 11:50 PM typed just after midnight is last night.
func parseWhen(s string, ref time.Time) (time.Time, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	loc := ref.Location()
	for _, l := range fullLayouts {
		if t, err := time.ParseInLocation(l, s, loc); err == nil {
			return t, nil
		}
	}
	for _, l := range monthDayLayouts {
		if t, err := time.ParseInLocation(l, s, loc); err == nil {
			t = time.Date(ref.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc)
			if t.After(ref) {
				t = t.AddDate(-1, 0, 0)
			}
			return t, nil
		}
	}
	for _, l := range timeOnlyLayouts {
		if t, err := time.ParseInLocation(l, s, loc); err == nil {
			t = time.Date(ref.Year(), ref.Month(), ref.Day(), t.Hour(), t.Minute(), 0, 0, loc)
			if t.After(ref) {
				t = t.AddDate(0, 0, -1)
			}
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a time (try 3:45 PM, 15:45 or 6/2 9:05 AM)", s)
}

// rankByUse is the distinct non-blank names in all, most used first (ties alphabetical). Names that
// differ only in case are one, shown as most often typed.
func rankByUse(all []string) []string {
	type tally struct {
		count   int
		spell   map[string]int
		display string
	}
	byKey := map[string]*tally{}
	for _, v := range all {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		key := strings.ToLower(v)
		t := byKey[key]
		if t == nil {
			t = &tally{spell: map[string]int{}}
			byKey[key] = t
		}
		t.count++
		t.spell[v]++
		if t.display == "" || t.spell[v] > t.spell[t.display] {
			t.display = v
		}
	}
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, b int) bool {
		ta, tb := byKey[keys[a]], byKey[keys[b]]
		if ta.count != tb.count {
			return ta.count > tb.count
		}
		return keys[a] < keys[b]
	})
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = byKey[k].display
	}
	return out
}
