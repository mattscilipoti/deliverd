// The search box (/): one line that finds routes by any word or number in them. Each term must match (AND):
//
//	walm            a word: found in the vendor, origin, destination, carrier or notes ("partial vendor name")
//	45              a number: found in any field, pay, miles, minutes, deliveries, weights, entry, or text
//	from:austin     only the origin   (also: to:  and  vendor:)
//	to:"san marcos" a quoted value may hold spaces
//
// It is a part of Filter, so it combines with the posted-time, duplicates and vendor filters.

package main

import (
	"strconv"
	"strings"
)

// A searchTerm is one piece of a search: what to look for, and where ("" is any field).
type searchTerm struct {
	field string // "", "from", "to" or "vendor"
	text  string // lowercased
}

// parseSearch splits q into terms. A term may be field:value; a value may be in double quotes to hold spaces.
// A field name that is not one of from, to, vendor is just text (so "10:30" searches for that).
func parseSearch(q string) []searchTerm {
	var terms []searchTerm
	var cur strings.Builder
	inQuote, has := false, false
	flush := func() {
		if !has {
			return
		}
		s := cur.String()
		cur.Reset()
		has = false
		t := searchTerm{text: strings.ToLower(strings.TrimSpace(s))}
		if i := strings.IndexByte(s, ':'); i > 0 {
			switch f := strings.ToLower(s[:i]); f {
			case "from", "to", "vendor":
				t = searchTerm{field: f, text: strings.ToLower(strings.TrimSpace(s[i+1:]))}
			}
		}
		if t.text != "" {
			terms = append(terms, t)
		}
	}
	for _, r := range q {
		switch {
		case r == '"':
			inQuote, has = !inQuote, true
		case (r == ' ' || r == '\t') && !inQuote:
			flush()
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	flush()
	return terms
}

// searchText is everything about r that a search can find, lowercased, one field per line so a term cannot match
// across two fields. Numbers are written the ways they are shown (pay with and without cents).
func searchText(r Route) string {
	num := func(v float64) string {
		if v == 0 {
			return ""
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	fields := []string{
		r.Vendor, r.Origin, r.Destination, r.Carrier, r.Notes,
		num(r.Pay) + " " + strconv.FormatFloat(r.Pay, 'f', 2, 64),
		num(r.Miles), strconv.Itoa(int(r.Duration.Minutes())) + " " + FormatDuration(r.Duration),
		strconv.Itoa(r.Deliveries), strconv.Itoa(r.Items), num(r.HeaviestLb), num(r.TotalLb), num(r.MaxDimIn),
		num(r.TravelMiles), strconv.Itoa(r.Entry),
	}
	return strings.ToLower(strings.Join(fields, "\n"))
}

// searchMatch says whether r has every term. A number may be typed with $ or thousands commas.
func searchMatch(r Route, terms []searchTerm) bool {
	if len(terms) == 0 {
		return true
	}
	all := searchText(r)
	for _, t := range terms {
		var hay string
		switch t.field {
		case "from":
			hay = strings.ToLower(r.Origin)
		case "to":
			hay = strings.ToLower(r.Destination)
		case "vendor":
			hay = strings.ToLower(r.Vendor)
		default:
			hay = all
			if plain := strings.NewReplacer("$", "", ",", "").Replace(t.text); plain != t.text {
				if _, err := strconv.ParseFloat(plain, 64); err == nil {
					t.text = plain
				}
			}
		}
		if !strings.Contains(hay, t.text) {
			return false
		}
	}
	return true
}
