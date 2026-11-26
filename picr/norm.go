// The typical-values row above the table: mean, median and range of a column, and how each is
// shown.

package main

import (
	"math"
	"sort"

	"github.com/mattn/go-runewidth"
)

// normView is what the typical-values row above the column headings shows.
type normView int

const (
	normMedian normView = iota // each column's median over the routes shown: the middle value, which outliers can't drag
	normMiddle                 // the middle half (25th to 75th percentile) where that fits the column; the median elsewhere
	normMean                   // each column's mean, which a single odd route does drag
	normOff                    // no row
	numNormViews
)

func (v normView) String() string {
	return [...]string{"median", "middle half", "mean", "off"}[v]
}

// label heads the row, in the Route column.
func (v normView) label() string {
	return [...]string{"median", "mid 50%", "mean", ""}[v]
}

var (
	// DeviationFence is how many middle-half widths past the middle half a value must be
	// before it counts as outside the norm (1.5 is the usual fence for an outlier). 0 would
	// flag everything outside the middle half, which is about half of every column.
	DeviationFence = 1.5
	// DeviationMinRoutes is how many routes a column needs before its quartiles mean anything.
	DeviationMinRoutes = 4
	// ItemsMatchShare is the share of a vendor's other routes (with both counts given) whose items equal their
	// deliveries for that to be the vendor's norm, so a route whose items differ is outside it. 0.9 allows a rare
	// exception (a route with two items for one stop) without dropping the check.
	ItemsMatchShare = 0.9
)

// colStats summarises one column over the routes shown.
type colStats struct {
	n                    int
	mean, median, q1, q3 float64
	lo, hi               float64
}

// percentile is the p-th (0 to 1) value of a sorted list, interpolating between neighbours.
func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	pos := p * float64(len(sorted)-1)
	lo, hi := int(math.Floor(pos)), int(math.Ceil(pos))
	return sorted[lo] + (sorted[hi]-sorted[lo])*(pos-float64(lo))
}

func statsOf(vals []float64) colStats {
	if len(vals) == 0 {
		return colStats{}
	}
	sorted := append([]float64(nil), vals...)
	sort.Float64s(sorted)
	sum := 0.0
	for _, v := range sorted {
		sum += v
	}
	return colStats{
		n:    len(sorted),
		mean: sum / float64(len(sorted)), median: percentile(sorted, .5),
		q1: percentile(sorted, .25), q3: percentile(sorted, .75),
		lo: sorted[0], hi: sorted[len(sorted)-1],
	}
}

// side says whether v is far above the column's middle half (+1), far below it (-1) or
// not far from it (0). A column with fewer than DeviationMinRoutes routes marks nothing.
func (s colStats) side(v float64) int { return s.sideMin(v, 0) }

// sideMin is side with the middle half counted as at least minWidth wide, for a column (a count) where a difference
// of one is never remarkable.
func (s colStats) sideMin(v, minWidth float64) int {
	if s.n < DeviationMinRoutes {
		return 0
	}
	width := math.Max(s.q3-s.q1, minWidth)
	switch {
	case v > s.q3+DeviationFence*width:
		return 1
	case v < s.q1-DeviationFence*width:
		return -1
	}
	return 0
}

// normText is a column's cell in the typical-values row. format is the column's own
// formatter, so the numbers look like the ones below them. The middle-half view shows
// the range when it fits in width cells and the median otherwise, so a column never overflows.
func normText(v normView, s colStats, format func(float64) string, width int) string {
	switch v {
	case normMean:
		return format(s.mean)
	case normMiddle:
		if r := format(s.q1) + "–" + format(s.q3); runewidth.StringWidth(r) <= width {
			return r
		}
	}
	return format(s.median)
}

func padLeft(s string, w int) string {
	if n := runewidth.StringWidth(s); n < w {
		return spaces(w-n) + s
	}
	return s
}

func spaces(n int) string {
	if n < 0 {
		n = 0
	}
	b := make([]byte, n)
	for i := range b {
		b[i] = ' '
	}
	return string(b)
}

// vendorStats is a column's values over the shown routes of r's vendor (the same brand, r included). A route with no
// vendor gets no stats.
func vendorStats(shown []Route, r Route, num func(Route) float64) colStats {
	return statsOver(sameBrandRoutes(shown, r), num)
}

// sameBrandRoutes are the shown routes of r's vendor (the same brand, r included); none when r has no vendor. It is
// worked out once per route, not once per column: matching brands lowercases every vendor, and that adds up.
func sameBrandRoutes(shown []Route, r Route) []Route {
	b := vendorBrand(r.Vendor)
	if b == "" {
		return nil
	}
	var out []Route
	for _, x := range shown {
		if vendorBrand(x.Vendor) == b {
			out = append(out, x)
		}
	}
	return out
}

// statsOver is a column's values over some routes.
func statsOver(routes []Route, num func(Route) float64) colStats {
	if len(routes) == 0 {
		return colStats{}
	}
	vals := make([]float64, len(routes))
	for i, x := range routes {
		vals[i] = num(x)
	}
	return statsOf(vals)
}
