// Format: parsing what the driver types (dollars, odometer) and formatting money, rates, durations
// and miles for the screen.

package main

import (
	"fmt"
	"strconv"
	"strings"
)

// parseMoney turns "12", "12.5", "$1,200.00" into cents. Empty is 0. Negative amounts and more
// than two decimals are errors.
func parseMoney(s string) (int, error) {
	s = strings.NewReplacer("$", "", ",", "", " ", "").Replace(s)
	if s == "" {
		return 0, nil
	}
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if len(frac) > 2 {
		return 0, fmt.Errorf("%q has more than two decimals", s)
	}
	w, err := strconv.ParseUint(whole, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%q is not a dollar amount", s)
	}
	c := uint64(0)
	if frac != "" {
		if c, err = strconv.ParseUint((frac + "0")[:2], 10, 32); err != nil {
			return 0, fmt.Errorf("%q is not a dollar amount", s)
		}
	}
	return int(w*100 + c), nil
}

// parseOdometer turns "104,233.5" into miles. Empty is nil (no reading).
func parseOdometer(s string) (*float64, error) {
	s = strings.NewReplacer(",", "", " ", "").Replace(s)
	if s == "" {
		return nil, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 || v != v {
		return nil, fmt.Errorf("%q is not an odometer reading", s)
	}
	return &v, nil
}

func fmtOdometer(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

func fmtMoney(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s$%d.%02d", sign, cents/100, cents%100)
}

// fmtRate shows dollars per unit, or "-" when the rate is none.
func fmtRate(r *float64, unit string) string {
	if r == nil {
		return "-"
	}
	sign := ""
	if *r < 0 {
		sign = "-"
	}
	v := *r
	if v < 0 {
		v = -v
	}
	return fmt.Sprintf("%s$%.2f/%s", sign, v, unit)
}

func fmtDuration(sec int64) string {
	h, m := sec/3600, sec%3600/60
	if h > 0 {
		return fmt.Sprintf("%dh %02dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}

func fmtMiles(m float64) string { return fmt.Sprintf("%.1f mi", m) }
