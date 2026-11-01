package main

import (
	"fmt"
	"math"
	"strconv"
	"time"
)

// A column is one of the table's numeric columns. The table draws them, the
// typical-values row summarises them, and the outside-the-norm alert compares
// a route with the rest of each.
type column struct {
	name   string
	key    SortKey
	w      int                 // value width; a rank mark follows
	num    func(Route) float64 // the column's number
	format func(float64) string
	// money columns are in dollars: the outside-the-norm alert (⇅) leaves them to the $ alerts.
	money bool
	// level colours the value: yellow or red, with ok false for none. nil for no colour.
	level func(Route) (AlertLevel, bool)
}

// count formats a delivery count: whole numbers as they are, an average with a decimal.
func count(f float64) string {
	if f == math.Trunc(f) {
		return strconv.Itoa(int(f))
	}
	return fmt.Sprintf("%.1f", f)
}

// tableColumns are the numeric columns, left to right (the order the s key steps
// through them); s supplies the costs behind net pay.
func tableColumns(s Settings) []column {
	manyLevel := func(r Route) (AlertLevel, bool) { return LevelReview, r.Many() }
	return []column{
		{"Net/hr", SortNetPerHour, 7, s.NetPerHour, money, true, nil}, // coloured from the row's money alerts (MoneyCellLevel)
		{"$/hr", SortPerHour, 8, Route.PerHour, money, true, nil},
		{"Pay", SortPay, 9, func(r Route) float64 { return r.Pay }, money, true, nil},
		{"Net", SortNet, 9, s.Net, money, true, nil},
		{"Miles", SortMiles, 6, func(r Route) float64 { return r.Miles }, func(f float64) string { return fmt.Sprintf("%.1f", f) }, false, nil},
		{"Time", SortDuration, 8, func(r Route) float64 { return r.Duration.Hours() },
			func(f float64) string { return FormatDuration(time.Duration(f * float64(time.Hour))) }, false, nil},
		{"Del", SortDeliveries, 4, func(r Route) float64 { return float64(r.Deliveries) }, count, false, manyLevel},
		{"$/mi", SortPerMile, 7, Route.PerMile, money, true, nil},
		{"$/del", SortPerDelivery, 7, Route.PerDelivery, money, true, nil},
	}
}
