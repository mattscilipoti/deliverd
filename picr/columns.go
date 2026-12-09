// The table's numeric columns: their headings, formats and values for a route under the current
// settings.

package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"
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
	// small columns are diminished: dim, and in whole dollars.
	small bool
}

// noKey is the key of a column with no sort of its own.
const noKey = numSortKeys

// smallMoney is a dollar value in whole dollars, for the columns that matter
// less; the table draws them dim.
func smallMoney(f float64) string {
	if f < 0 && math.Round(-f) > 0 {
		return fmt.Sprintf("-$%.0f", -f)
	}
	return fmt.Sprintf("$%.0f", math.Abs(f))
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
func tableColumns(s Settings) []column { return tableColumnsAt(s, time.Now()) }

// tableColumnsAt is tableColumns with the day that "today" is, for the Posted column, which leaves the date off a
// time posted today to save room.
func tableColumnsAt(s Settings, now time.Time) []column {
	manyLevel := func(r Route) (AlertLevel, bool) { return LevelReview, r.Many() }
	cols := []column{
		{name: "Net/hr", key: SortNetPerHour, w: 7, num: s.NetPerHour, format: money, money: true}, // coloured from the row's money alerts (MoneyCellLevel)
		{name: "Rte/hr", key: noKey, w: 5, num: func(r Route) float64 { return (r.Pay - s.Cost(r.Miles)) / r.Duration.Hours() }, format: smallMoney, money: true, small: true},
		{name: "$/hr", key: SortPerHour, w: 5, num: Route.PerHour, format: smallMoney, money: true, small: true},
		{name: "Net Pay", key: SortNet, w: 9, num: s.Net, format: money, money: true},
		{name: "Pay", key: SortPay, w: 7, num: func(r Route) float64 { return r.Pay }, format: money, money: true},
		{name: "Posted", key: SortPosted, w: 12, num: postedNum, format: func(f float64) string { return postedTextOn(f, now) }, money: true}, // newest first; no alert compares times
		{name: "Miles", key: SortMiles, w: 4, num: func(r Route) float64 { return r.Miles }, format: func(f float64) string { return fmt.Sprintf("%.0f", f) }},
		{name: "Dur", key: SortDuration, w: 8, num: func(r Route) float64 { return r.Duration.Hours() },
			format: func(f float64) string { return FormatDuration(time.Duration(f * float64(time.Hour))) }},
		{name: "Del", key: SortDeliveries, w: 4, num: func(r Route) float64 { return float64(r.Deliveries) }, format: count, level: manyLevel},
		{name: "$/mi", key: SortPerMile, w: 7, num: Route.PerMile, format: money, money: true},
		{name: "$/del", key: SortPerDelivery, w: 5, num: Route.PerDelivery, format: smallMoney, money: true},
	}
	return cols
}

// postedNum is when a route was posted as seconds, 0 for a route saved before the time was kept.
func postedNum(r Route) float64 {
	if r.PostedAt.IsZero() {
		return 0
	}
	return float64(r.PostedAt.Unix())
}

// postedTextOn is postedText, but a moment on the same day as now is only the time: "3:45p", not "11/2 3:45p".
func postedTextOn(f float64, now time.Time) string {
	if f == 0 {
		return ""
	}
	t := time.Unix(int64(f), 0)
	if y1, m1, d1 := t.Local().Date(); func() bool { y2, m2, d2 := now.Local().Date(); return y1 == y2 && m1 == m2 && d1 == d2 }() {
		if Clock24 {
			return t.Format("15:04")
		}
		return t.Format("3:04") + strings.ToLower(t.Format("PM"))[:1]
	}
	return postedText(f)
}

// fitPostedColumn makes the Posted column as wide as its widest value among the routes shown (and its heading with
// the sort arrow), so a table of routes all posted today does not leave the room for dates.
func fitPostedColumn(cols []column, routes []Route, order []int, now time.Time) {
	for ci := range cols {
		if cols[ci].key != SortPosted {
			continue
		}
		w := runewidth.StringWidth(cols[ci].name + SortPosted.Arrow())
		for _, i := range order {
			w = max(w, runewidth.StringWidth(cols[ci].format(cols[ci].num(routes[i]))))
		}
		cols[ci].w = w
	}
}

// postedText is a moment from postedNum as "11/2 3:45p": short, since the table is wide; blank for none.
func postedText(f float64) string {
	if f == 0 {
		return ""
	}
	t := time.Unix(int64(f), 0)
	if Clock24 {
		return t.Format("1/2 15:04")
	}
	return t.Format("1/2 3:04") + strings.ToLower(t.Format("PM"))[:1]
}
