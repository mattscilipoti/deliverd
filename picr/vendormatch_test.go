package main

import "testing"

func TestVendorsOfOneBrandMatch(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"CVS AB", "CVS GB", true},
		{"Omaha Steaks", "omaha steaks inc", true},
		{"The Home Depot", "Home Depot", true},
		{"  Delta ", "Delta", true},
		{"Delta", "Walmart", false},
		{"", "", false},
		{"Delta", "", false},
		{"CVS", "CVX", false},
	} {
		if got := sameBrand(c.a, c.b); got != c.want {
			t.Errorf("sameBrand(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
