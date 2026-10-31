package main

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Fit is how well the load fits the vehicle. The zero value means unknown.
type Fit int

const (
	FitUnknown Fit = iota
	FitEasy
	FitTight
)

func (f Fit) String() string {
	switch f {
	case FitEasy:
		return "easy"
	case FitTight:
		return "tight"
	}
	return ""
}

// HeavyLb is the heaviest-item weight from which a route is flagged as heavy.
const HeavyLb = 50

// Route is one candidate route to compare.
type Route struct {
	Pay         float64       `json:"pay"` // USD
	Miles       float64       `json:"miles"`
	Duration    time.Duration `json:"duration"`
	Deliveries  int           `json:"deliveries"`
	Fit         Fit           `json:"fit,omitempty"`
	MultiPickup bool          `json:"multiPickup,omitempty"`
	Start       string        `json:"start,omitempty"`
	End         string        `json:"end,omitempty"`
	HeaviestLb  float64       `json:"heaviestLb,omitempty"` // 0 when unknown
}

func (r Route) PerHour() float64     { return r.Pay / r.Duration.Hours() }
func (r Route) PerMile() float64     { return r.Pay / r.Miles }
func (r Route) PerDelivery() float64 { return r.Pay / float64(r.Deliveries) }

func (r Route) Heavy() bool { return r.HeaviestLb >= HeavyLb }

// Label names the route by its endpoints, falling back to its position.
func (r Route) Label(n int) string {
	switch {
	case r.Start != "" && r.End != "":
		return r.Start + " → " + r.End
	case r.Start != "":
		return "from " + r.Start
	case r.End != "":
		return "to " + r.End
	}
	return fmt.Sprintf("Route %d", n)
}

// ParseMoney reads dollars such as "45", "$45.50" or "1,200".
func ParseMoney(s string) (float64, error) {
	s = strings.ReplaceAll(strings.TrimPrefix(strings.TrimSpace(s), "$"), ",", "")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, errors.New("pay must be a dollar amount like 45.50")
	}
	return v, nil
}

// ParseNumber reads a non-negative decimal such as a mile count or a weight.
func ParseNumber(s, what string) (float64, error) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, fmt.Errorf("%s must be a number", what)
	}
	return v, nil
}

var durationRE = regexp.MustCompile(`^(?:(\d+)\s*h)?\s*:?\s*(?:(\d+)\s*m?)?$`)

// ParseDuration reads "1h:30m", "1h30m", "1h", "45m", "1:30" or "1 30"
// (hours and minutes), or a bare number of minutes.
func ParseDuration(s string) (time.Duration, error) {
	bad := errors.New("duration must look like 1h:30m")
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return 0, bad
	}
	var h, m int
	var err error
	if f := strings.Fields(s); len(f) == 2 && !strings.ContainsAny(s, "h:") {
		// "5 39" is 5h39m.
		if h, err = strconv.Atoi(f[0]); err != nil {
			return 0, bad
		}
		if m, err = strconv.Atoi(strings.TrimSuffix(f[1], "m")); err != nil {
			return 0, bad
		}
	} else if !strings.Contains(s, "h") && strings.Contains(s, ":") {
		hs, ms, _ := strings.Cut(s, ":")
		if h, err = strconv.Atoi(strings.TrimSpace(hs)); err != nil {
			return 0, bad
		}
		if m, err = strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(ms), "m")); err != nil {
			return 0, bad
		}
	} else {
		g := durationRE.FindStringSubmatch(s)
		if g == nil {
			return 0, bad
		}
		if g[1] != "" {
			h, _ = strconv.Atoi(g[1])
		}
		if g[2] != "" {
			m, _ = strconv.Atoi(g[2])
			// A bare number with no h is minutes; so is a trailing m.
		}
	}
	if h < 0 || m < 0 || h > 99 || m > 5999 {
		return 0, bad
	}
	d := time.Duration(h)*time.Hour + time.Duration(m)*time.Minute
	if d <= 0 {
		return 0, errors.New("duration must be more than zero")
	}
	return d, nil
}

// FormatDuration is the inverse of ParseDuration: 1h:05m, or 45m under an hour.
func FormatDuration(d time.Duration) string {
	mins := int(d.Round(time.Minute) / time.Minute)
	if mins < 60 {
		return fmt.Sprintf("%dm", mins)
	}
	return fmt.Sprintf("%dh:%02dm", mins/60, mins%60)
}

// ParseFit reads "", "easy"/"e" or "tight"/"t".
func ParseFit(s string) (Fit, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return FitUnknown, nil
	case "e", "easy":
		return FitEasy, nil
	case "t", "tight":
		return FitTight, nil
	}
	return FitUnknown, errors.New("fit must be easy or tight")
}

// ParseBool reads "", "y"/"yes" or "n"/"no"; blank means no.
func ParseBool(s, what string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "n", "no":
		return false, nil
	case "y", "yes":
		return true, nil
	}
	return false, fmt.Errorf("%s must be y or n", what)
}

// SortKey is what the route list is ranked by, best first.
type SortKey int

const (
	SortPerHour SortKey = iota
	SortPerMile
	SortPerDelivery
	SortPay
	numSortKeys
)

func (k SortKey) String() string {
	return [...]string{"$/hr", "$/mile", "$/delivery", "total pay"}[k]
}

func (k SortKey) value(r Route) float64 {
	switch k {
	case SortPerMile:
		return r.PerMile()
	case SortPerDelivery:
		return r.PerDelivery()
	case SortPay:
		return r.Pay
	}
	return r.PerHour()
}

// Ranked returns indexes into routes, best first by k. Ties keep entry order.
func Ranked(routes []Route, k SortKey) []int {
	idx := make([]int, len(routes))
	for i := range idx {
		idx[i] = i
	}
	// Insertion sort keeps equal routes in the order they were entered.
	for i := 1; i < len(idx); i++ {
		for j := i; j > 0 && k.value(routes[idx[j]]) > k.value(routes[idx[j-1]]); j-- {
			idx[j], idx[j-1] = idx[j-1], idx[j]
		}
	}
	return idx
}
