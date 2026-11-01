// US state names and codes: normalising a state, splitting "City, ST", and adding or dropping the
// home state in a place.

package main

import (
	"strings"
)

// stateNames maps a lower-case US state or DC name to its two-letter code.
var stateNames = map[string]string{
	"alabama": "AL", "alaska": "AK", "arizona": "AZ", "arkansas": "AR", "california": "CA",
	"colorado": "CO", "connecticut": "CT", "delaware": "DE", "district of columbia": "DC",
	"florida": "FL", "georgia": "GA", "hawaii": "HI", "idaho": "ID", "illinois": "IL",
	"indiana": "IN", "iowa": "IA", "kansas": "KS", "kentucky": "KY", "louisiana": "LA",
	"maine": "ME", "maryland": "MD", "massachusetts": "MA", "michigan": "MI", "minnesota": "MN",
	"mississippi": "MS", "missouri": "MO", "montana": "MT", "nebraska": "NE", "nevada": "NV",
	"new hampshire": "NH", "new jersey": "NJ", "new mexico": "NM", "new york": "NY",
	"north carolina": "NC", "north dakota": "ND", "ohio": "OH", "oklahoma": "OK", "oregon": "OR",
	"pennsylvania": "PA", "rhode island": "RI", "south carolina": "SC", "south dakota": "SD",
	"tennessee": "TN", "texas": "TX", "utah": "UT", "vermont": "VT", "virginia": "VA",
	"washington": "WA", "west virginia": "WV", "wisconsin": "WI", "wyoming": "WY",
}

var stateCodes = func() map[string]bool {
	m := map[string]bool{}
	for _, c := range stateNames {
		m[c] = true
	}
	return m
}()

// NormalizeState turns "MD", "md", "D.C.", "Maryland" or "west virginia" into
// the two-letter code; ok is false for anything that isn't a US state or DC.
func NormalizeState(s string) (code string, ok bool) {
	s = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(s, ".", "")))
	if c, found := stateNames[s]; found {
		return c, true
	}
	if c := strings.ToUpper(s); len(c) == 2 && stateCodes[c] {
		return c, true
	}
	return "", false
}

// splitState separates a trailing state from a place and gives it as a
// two-letter code: "Sterling, VA", "Sterling VA", "Sterling, Virginia" and
// "Sterling Virginia" all give ("Sterling", "VA"). Without a comma a two-letter
// state must be upper case, so "in" and "or" stay ordinary words, and a state
// name needs a place in front of it ("Virginia Beach" is not split).
func splitState(s string) (place, state string) {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, ","); i >= 0 {
		if code, ok := NormalizeState(s[i+1:]); ok {
			return strings.TrimSpace(s[:i]), code
		}
		return s, ""
	}
	words := strings.Fields(s)
	for k := 3; k >= 1; k-- {
		if len(words) <= k {
			continue
		}
		tail := strings.Join(words[len(words)-k:], " ")
		if k == 1 && len(tail) == 2 && tail != strings.ToUpper(tail) {
			continue
		}
		if code, ok := NormalizeState(tail); ok {
			return strings.Join(words[:len(words)-k], " "), code
		}
	}
	return s, ""
}

// displayPlace is a place as it is shown: the state, if there is one, as its
// two-letter code after a comma ("Glen Burnie, Maryland" is "Glen Burnie, MD").
func displayPlace(s string) string {
	place, state := splitState(s)
	if state == "" {
		return strings.TrimSpace(s)
	}
	return place + ", " + state
}

// WithHomeState is a place as it is shown and saved, with the home state added
// when it names none: "Bowie" is "Bowie, MD" for home MD. Blank stays blank, and
// so does a place when there is no home state.
func WithHomeState(s, home string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if code, ok := NormalizeState(s); ok {
		return code // just a state, as in "Virginia"
	}
	if _, state := splitState(s); state != "" || home == "" {
		return displayPlace(s)
	}
	return s + ", " + home
}
