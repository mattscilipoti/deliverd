// The form's two travel fields, "From home" and "To home": each is one drive, typed or shown as its distance and
// its time together ("12.3 mi 25m"). This reads and writes that text, and says when two legs are the same.

package main

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ZipMark is the icon for a travel measured to a ZIP code typed in the origin, next to CityMark (the city's
// centre) and VendorMark (the vendor's shop).
const ZipMark = "📮"

var zipRE = regexp.MustCompile(`\b\d{5}\b`)

// zipIn is the ZIP code in an origin or home text, or "".
func zipIn(s string) string { return zipRE.FindString(s) }

// FormatLeg is a drive as text: the miles, then the time, either left out when it is not known.
func FormatLeg(miles float64, d time.Duration) string {
	var parts []string
	if miles > 0 {
		parts = append(parts, strconv.FormatFloat(miles, 'f', -1, 64)+" mi")
	}
	if d > 0 {
		parts = append(parts, FormatDuration(d))
	}
	return strings.Join(parts, " ")
}

// ParseLeg reads what FormatLeg writes: miles first ("12.3", or "12.3 mi"), then the time in any form
// ParseDuration reads ("25m", "1h:05m", "1 05"). A time alone ("25m") is also fine, and nothing is nothing.
func ParseLeg(s, what string) (miles float64, d time.Duration, err error) {
	bad := errors.New(what + " must look like 12.3 mi 25m (miles, then time)")
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "~"))
	if s == "" {
		return 0, 0, nil
	}
	f := strings.Fields(s)
	first := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(f[0]), "mi"), "miles")
	if len(f) > 1 && (strings.EqualFold(f[1], "mi") || strings.EqualFold(f[1], "miles")) {
		first, f = f[0], f[1:] // "12.3 mi 25m"
	}
	if m, merr := ParseNumber(first, what); merr == nil {
		if m <= 0 {
			return 0, 0, bad
		}
		miles = m
		f = f[1:]
	} else if len(f) > 0 && !strings.ContainsAny(first, "0123456789") {
		return 0, 0, bad
	}
	if rest := strings.Join(f, " "); rest != "" {
		if d, err = ParseDuration(rest); err != nil {
			return 0, 0, bad
		}
	}
	if miles == 0 && d == 0 {
		return 0, 0, bad
	}
	return miles, d, nil
}

// sameLeg is true when two drives are the same as the form shows them (the time to the minute).
func sameLeg(m1 float64, d1 time.Duration, m2 float64, d2 time.Duration) bool {
	return m1 == m2 && d1.Round(time.Minute) == d2.Round(time.Minute)
}
