// Which vendors are "the same" for marking routes in the list: a vendor is known by its first word, so "CVS AB" and
// "CVS GB" (two stores of one chain) and "Omaha Steaks" and "Omaha Steaks Inc" mark each other. This is looser than the
// statistics, which still group by the exact name (insight.go), and it is a try: if it marks too many unlike vendors
// ("Home Depot" and "Home Goods"), tighten it here.

package main

import "strings"

// vendorBrand is the word a vendor is matched by: its first word, lower case, without punctuation around it and
// skipping a leading "the". "" when there is none.
func vendorBrand(v string) string {
	for _, w := range strings.Fields(strings.ToLower(v)) {
		w = strings.Trim(w, ".,;:!?'\"()[]-&/")
		if w == "" || w == "the" {
			continue
		}
		return w
	}
	return ""
}

// sameBrand says whether two vendors share their brand word; vendors with none match nothing.
func sameBrand(a, b string) bool {
	x := vendorBrand(a)
	return x != "" && x == vendorBrand(b)
}
