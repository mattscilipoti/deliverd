// The analysis of every offer picr has seen: no screen code here, only the arithmetic the analysis screen
// shows (analysis_ui.go). It takes the routes of all the saved sets, drops the ones that are the same offer
// entered twice, filters them (bid status, how recently posted), and gives: a summary (pay, hours, $/hr,
// net $/hr on the chosen basis, the tax), breakdowns by carrier, vendor, origin, posting hour, weekday
// and route length, the vendor-by-length matrix, and plain-English advice: which jobs to take, which to
// watch for, when to look, and per vendor whether short or long routes pay better.
//
// Rates are aggregates (total pay over total hours), not averages of the rows' rates, so a long route
// counts for more than a short one, as it does in your day; the median is of the rows' own net $/hr. What
// counts as good is the NetHrTarget setting, or, with none, the top quarter of the offers on screen.
// Every threshold is a named variable below.

package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	// MinGroupN is how many offers a group needs before the advice speaks of it: fewer is too little to go on.
	MinGroupN = 3
	// GoodTopShare is where "good" starts when no target is set: the net $/hr that this share of the offers
	// is at or below (0.75: the top quarter is good).
	GoodTopShare = 0.75
	// WatchOpen is how soon a good offer must usually be gone for the advice to say they go fast.
	WatchOpen = time.Hour
	// LengthEdge is how many net dollars an hour the best length band must beat the worst by before the
	// advice calls it a preference.
	LengthEdge = 2.0
	// SameOfferWithin is how far apart two possible duplicates may have been posted to count as one offer.
	SameOfferWithin = 24 * time.Hour
	// AdviceLines is how many lines each kind of advice gives.
	AdviceLines = 3
	// LengthBandsMi and LengthBandsHr are where the route-length bands break, in route miles and route hours:
	// 30, 60 and 100 miles make four bands. They were picked to split a Roadie day's range, not measured.
	LengthBandsMi = []float64{30, 60, 100}
	LengthBandsHr = []float64{1, 2, 4}
)

// StatusFilter picks the offers by what became of them.
type StatusFilter int

const (
	StatusAll      StatusFilter = iota // every offer
	StatusBidOn                        // offers you bid on (accepted ones were bid on)
	StatusAccepted                     // offers you took
)

func (f StatusFilter) String() string {
	switch f {
	case StatusBidOn:
		return "bid on"
	case StatusAccepted:
		return "accepted"
	}
	return "all offers"
}

func (f StatusFilter) Next() StatusFilter { return (f + 1) % 3 }

// RangeFilter picks the offers by how recently they were posted.
type RangeFilter int

const (
	RangeAll RangeFilter = iota
	Range7d
	Range30d
)

func (f RangeFilter) String() string {
	switch f {
	case Range7d:
		return "last 7 days"
	case Range30d:
		return "last 30 days"
	}
	return "all time"
}

func (f RangeFilter) Next() RangeFilter { return (f + 1) % 3 }

func (f RangeFilter) window() time.Duration {
	switch f {
	case Range7d:
		return 7 * 24 * time.Hour
	case Range30d:
		return 30 * 24 * time.Hour
	}
	return 0
}

// AnalysisFilter is what the analysis screen's f and r keys set.
type AnalysisFilter struct {
	Status StatusFilter
	Range  RangeFilter
}

func (f AnalysisFilter) String() string { return f.Status.String() + ", " + f.Range.String() }

// statusRank orders what became of an offer, so the one entered twice keeps its better-known state.
func statusRank(r Route) int {
	switch {
	case r.Accepted():
		return 3
	case r.Denied():
		return 2
	case r.Offered():
		return 1
	}
	return 0
}

// sameOffer reports that two routes are one offer entered twice: possible duplicates (DuplicateMatches of
// pay, miles, time and deliveries) from the same vendor, posted within SameOfferWithin of each other (or
// both with no posted time). The same pay on another day is another offer.
func sameOffer(a, b Route) bool {
	if duplicateMatches(a, b) < DuplicateMatches || !strings.EqualFold(strings.TrimSpace(a.Vendor), strings.TrimSpace(b.Vendor)) {
		return false
	}
	if a.PostedAt.IsZero() || b.PostedAt.IsZero() {
		return a.PostedAt.IsZero() && b.PostedAt.IsZero()
	}
	d := a.PostedAt.Sub(b.PostedAt)
	return d > -SameOfferWithin && d < SameOfferWithin
}

// Dedupe drops the routes that are the same offer as an earlier one (keeping the one with the further
// bid status) and says how many it dropped.
func Dedupe(routes []Route) (kept []Route, dropped int) {
	for _, r := range routes {
		found := false
		for i := range kept {
			if sameOffer(kept[i], r) {
				if statusRank(r) > statusRank(kept[i]) {
					kept[i] = r
				}
				found, dropped = true, dropped+1
				break
			}
		}
		if !found {
			kept = append(kept, r)
		}
	}
	return kept, dropped
}

// usable is a route the rates can be worked out for: it has pay and a time.
func usable(r Route) bool { return r.Duration > 0 && r.Pay > 0 }

// FilterRoutes keeps the usable routes that pass the filter. A route with no posted time never passes a
// date range.
func FilterRoutes(routes []Route, f AnalysisFilter, now time.Time) []Route {
	var out []Route
	for _, r := range routes {
		switch {
		case !usable(r):
			continue
		case f.Status == StatusBidOn && !r.Offered(), f.Status == StatusAccepted && !r.Accepted():
			continue
		}
		if w := f.Range.window(); w > 0 && (r.PostedAt.IsZero() || now.Sub(r.PostedAt) > w) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// A Summary is the whole of the filtered offers at once.
type Summary struct {
	Offers      int
	Pay         float64
	Hours       float64 // the hours the basis spreads the pay over
	Miles       float64 // the miles the basis charges
	Net         float64
	PerHour     float64 // pay / hours
	NetPerHour  float64 // net / hours, on the basis
	PerMile     float64
	MedianNPH   float64 // the median of the offers' own net $/hr
	AvgPay      float64 // per offer: the totals above are for the rates, since you cannot take every offer
	MedianPay   float64
	AvgHours    float64
	AvgMiles    float64
	AvgNet      float64
	Tax         TaxBreakdown
	Good        float64 // the net $/hr that counts as good
	GoodRule    string  // where Good came from
	GoodOffers  int     // how many offers are at or above it
	CostPerMile float64 // the basis's cost of a mile, for the line that shows it
}

// GoodLine is the net $/hr that counts as good: the target, or the top quarter of the offers.
func GoodLine(routes []Route, s Settings) (float64, string) {
	if s.NetHrTarget > 0 {
		return s.NetHrTarget, "your target"
	}
	nph := netPerHours(routes, s)
	if len(nph) == 0 {
		return 0, "no offers"
	}
	sort.Float64s(nph)
	return percentile(nph, GoodTopShare), "the top quarter of these offers"
}

func netPerHours(routes []Route, s Settings) []float64 {
	out := make([]float64, 0, len(routes))
	for _, r := range routes {
		out = append(out, s.NetPerHour(r))
	}
	return out
}

// Summarize adds up the offers on the basis in s.
func Summarize(routes []Route, s Settings) Summary {
	sum := Summary{Offers: len(routes), CostPerMile: s.Cost(1)}
	for _, r := range routes {
		sum.Pay += r.Pay
		sum.Hours += s.DrivenDuration(r).Hours()
		sum.Miles += s.DrivenMiles(r)
		sum.Net += s.Net(r)
		t := s.Tax(r)
		sum.Tax.Pay += t.Pay
		sum.Tax.Deduction += t.Deduction
		sum.Tax.Profit += t.Profit
		sum.Tax.SE += t.SE
		sum.Tax.Fed += t.Fed
		sum.Tax.State += t.State
		sum.Tax.County += t.County
	}
	if sum.Hours > 0 {
		sum.PerHour, sum.NetPerHour = sum.Pay/sum.Hours, sum.Net/sum.Hours
	}
	if sum.Miles > 0 {
		sum.PerMile = sum.Pay / sum.Miles
	}
	sum.MedianNPH = median(netPerHours(routes, s))
	if n := float64(len(routes)); n > 0 {
		pays := make([]float64, 0, len(routes))
		for _, r := range routes {
			pays = append(pays, r.Pay)
		}
		sum.AvgPay, sum.MedianPay, sum.AvgHours, sum.AvgMiles, sum.AvgNet = sum.Pay/n, median(pays), sum.Hours/n, sum.Miles/n, sum.Net/n
	}
	sum.Good, sum.GoodRule = GoodLine(routes, s)
	for _, r := range routes {
		if s.NetPerHour(r) >= sum.Good {
			sum.GoodOffers++
		}
	}
	return sum
}

// A Dim is what the breakdown groups the offers by.
type Dim int

const (
	DimCarrier Dim = iota
	DimVendor
	DimOrigin
	DimHour
	DimWeekday
	DimLength
	DimWeight
	NumDims
)

func (d Dim) String() string {
	return [...]string{"Carrier", "Vendor", "Origin", "Hour posted", "Weekday", "Length", "Heaviest item"}[d]
}

// natural says the dimension has an order of its own (the clock, the week, the length), not a ranking.
func (d Dim) natural() bool {
	return d == DimHour || d == DimWeekday || d == DimLength || d == DimWeight
}

// A Group is the offers that share one value of a dimension, and what they come to.
type Group struct {
	Name       string
	Order      int // the dimension's own order, for the hour, weekday and length
	N          int
	Pay, Hours float64 // totals, for the rates only: you cannot take every offer, so the screen shows AvgPay and MedianPay
	Net, Miles float64
	AvgPay     float64 // the pay of a typical offer: the mean and the median
	MedianPay  float64
	PerHour    float64
	NetPerHour float64
	PerMile    float64
	MedianNPH  float64
	GoodN      int
	GoodShare  float64
	MedianOpen time.Duration // how long its offers stayed open, from those closed by hand (0: unknown)
	OpenN      int           // how many that is from
}

// Enough says the group has MinGroupN offers: advice may speak of it.
func (g Group) Enough() bool { return g.N >= MinGroupN }

// lengthLabels names the length bands: "<30 mi", "30-60 mi", "60-100 mi", "100+ mi".
func lengthLabels(cuts []float64, unit string) []string {
	n := func(f float64) string { return fmt.Sprintf("%g", f) }
	out := []string{"<" + n(cuts[0]) + " " + unit}
	for i := 1; i < len(cuts); i++ {
		out = append(out, n(cuts[i-1])+"-"+n(cuts[i])+" "+unit)
	}
	return append(out, n(cuts[len(cuts)-1])+"+ "+unit)
}

// WeightCuts are where the heaviest-item bands break, in lb: the alerts already treat HeavyLb as heavy and RedHeavyLb as very heavy.
func WeightCuts() []float64 { return []float64{25, HeavyLb, RedHeavyLb} }

// weightLabels names the heaviest-item bands: "<25 lb", "25-70 lb", "70-100 lb", "100+ lb".
func weightLabels() []string { return lengthLabels(WeightCuts(), "lb") }

// WithWeight counts the offers that say how heavy their heaviest item is: the weight analysis can only use those.
func WithWeight(routes []Route) int {
	n := 0
	for _, r := range routes {
		if r.HeaviestLb > 0 {
			n++
		}
	}
	return n
}

// bandOf is the index of the length band v falls in.
func bandOf(v float64, cuts []float64) int {
	for i, c := range cuts {
		if v < c {
			return i
		}
	}
	return len(cuts)
}

// Bands is a length unit: miles or hours of the route itself.
type Bands struct {
	Hours bool
}

func (b Bands) cuts() []float64 {
	if b.Hours {
		return LengthBandsHr
	}
	return LengthBandsMi
}

func (b Bands) unit() string {
	if b.Hours {
		return "h"
	}
	return "mi"
}

func (b Bands) labels() []string { return lengthLabels(b.cuts(), b.unit()) }

func (b Bands) of(r Route) int {
	if b.Hours {
		return bandOf(r.Duration.Hours(), b.cuts())
	}
	return bandOf(r.Miles, b.cuts())
}

func hourLabel(h int) string {
	if Clock24 {
		return fmt.Sprintf("%02d:00", h)
	}
	return time.Date(2000, 1, 1, h, 0, 0, 0, time.UTC).Format("3pm")
}

// keyOf names the group a route is in on one dimension, with its place in the dimension's own order;
// ok is false when the route has no value for it (no posted time, say).
func keyOf(d Dim, r Route, b Bands) (name string, order int, ok bool) {
	text := func(s string) (string, int, bool) {
		if s = strings.TrimSpace(s); s == "" {
			return "(none)", 0, true
		}
		return s, 0, true
	}
	switch d {
	case DimCarrier:
		return text(r.Carrier)
	case DimVendor:
		return text(r.Vendor)
	case DimOrigin:
		return text(r.Origin)
	case DimHour:
		if r.PostedAt.IsZero() {
			return "", 0, false
		}
		h := r.PostedAt.Local().Hour()
		return hourLabel(h), h, true
	case DimWeekday:
		if r.PostedAt.IsZero() {
			return "", 0, false
		}
		w := r.PostedAt.Local().Weekday()
		return w.String()[:3], (int(w) + 6) % 7, true // Monday first
	case DimLength:
		i := b.of(r)
		return b.labels()[i], i, true
	case DimWeight:
		if r.HeaviestLb <= 0 {
			return "", 0, false // most offers do not say: they are left out, and the screen counts them
		}
		i := bandOf(r.HeaviestLb, WeightCuts())
		return weightLabels()[i], i, true
	}
	return "", 0, false
}

// GroupBy groups the offers on one dimension and works out each group. good is the net $/hr that counts as good.
func GroupBy(routes []Route, s Settings, good float64, d Dim, b Bands) []Group {
	type acc struct {
		g    Group
		nph  []float64
		pay  []float64
		open []float64
	}
	by := map[string]*acc{}
	var order []string
	for _, r := range routes {
		name, ord, ok := keyOf(d, r, b)
		if !ok {
			continue
		}
		k := strings.ToLower(name)
		a := by[k]
		if a == nil {
			a = &acc{g: Group{Name: name, Order: ord}}
			by[k] = a
			order = append(order, k)
		}
		nph := s.NetPerHour(r)
		a.g.N++
		a.g.Pay += r.Pay
		a.g.Hours += s.DrivenDuration(r).Hours()
		a.g.Miles += s.DrivenMiles(r)
		a.g.Net += s.Net(r)
		a.nph = append(a.nph, nph)
		a.pay = append(a.pay, r.Pay)
		if nph >= good {
			a.g.GoodN++
		}
		if r.Closed() && !r.AutoClosed() && !r.PostedAt.IsZero() && r.ClosedAt.After(r.PostedAt) {
			a.open = append(a.open, float64(r.ClosedAt.Sub(r.PostedAt)))
		}
	}
	out := make([]Group, 0, len(by))
	for _, k := range order {
		a := by[k]
		g := a.g
		if g.Hours > 0 {
			g.PerHour, g.NetPerHour = g.Pay/g.Hours, g.Net/g.Hours
		}
		if g.Miles > 0 {
			g.PerMile = g.Pay / g.Miles
		}
		g.MedianNPH = median(a.nph)
		g.AvgPay, g.MedianPay = g.Pay/float64(g.N), median(a.pay)
		g.GoodShare = float64(g.GoodN) / float64(g.N)
		g.OpenN = len(a.open)
		g.MedianOpen = time.Duration(median(a.open))
		out = append(out, g)
	}
	return out
}

// GroupSort is a column the breakdown can be sorted by.
type GroupSort int

const (
	SortGroupMedian GroupSort = iota // median net $/hr, best first
	SortGroupNetHr                   // aggregate net $/hr
	SortGroupCount                   // most offers
	SortGroupGood                    // share of good offers
	SortGroupName
	NumGroupSorts
)

func (s GroupSort) String() string {
	return [...]string{"median net/hr", "net/hr", "offers", "% good", "name"}[s]
}

// SortGroups orders the groups: by the column, best first. A dimension with an order of its own (the
// clock, the week, the length) keeps it unless a column was asked for (by is not the default).
func SortGroups(g []Group, d Dim, by GroupSort) {
	less := func(i, j int) bool {
		switch by {
		case SortGroupNetHr:
			return g[i].NetPerHour > g[j].NetPerHour
		case SortGroupCount:
			return g[i].N > g[j].N
		case SortGroupGood:
			return g[i].GoodShare > g[j].GoodShare
		case SortGroupName:
			return strings.ToLower(g[i].Name) < strings.ToLower(g[j].Name)
		}
		return g[i].MedianNPH > g[j].MedianNPH
	}
	if d.natural() && by == SortGroupMedian {
		less = func(i, j int) bool { return g[i].Order < g[j].Order }
	}
	sort.SliceStable(g, func(i, j int) bool {
		if less(i, j) != less(j, i) {
			return less(i, j)
		}
		return g[i].N > g[j].N // ties: the better evidenced first
	})
}

// A Cell is one vendor on one length band.
type Cell struct {
	N         int
	MedianNPH float64
}

// A VendorLengthRow is one vendor across the length bands. Best and Worst are band indexes among the
// bands with enough offers (MinGroupN), or -1 when fewer than two bands have enough to compare.
type VendorLengthRow struct {
	Vendor      string
	N           int
	Cells       []Cell
	Best, Worst int
}

// VendorLength is the matrix of vendor by length band, the vendor with most offers first.
func VendorLength(routes []Route, s Settings, b Bands) []VendorLengthRow {
	nb := len(b.cuts()) + 1
	type acc struct {
		row VendorLengthRow
		nph [][]float64
	}
	by := map[string]*acc{}
	var order []string
	for _, r := range routes {
		name, _, _ := keyOf(DimVendor, r, b)
		k := strings.ToLower(name)
		a := by[k]
		if a == nil {
			a = &acc{row: VendorLengthRow{Vendor: name, Cells: make([]Cell, nb), Best: -1, Worst: -1}, nph: make([][]float64, nb)}
			by[k] = a
			order = append(order, k)
		}
		i := b.of(r)
		a.row.N++
		a.row.Cells[i].N++
		a.nph[i] = append(a.nph[i], s.NetPerHour(r))
	}
	out := make([]VendorLengthRow, 0, len(by))
	for _, k := range order {
		a := by[k]
		best, worst, enough := -1, -1, 0
		for i := range a.row.Cells {
			a.row.Cells[i].MedianNPH = median(a.nph[i])
			if a.row.Cells[i].N < MinGroupN {
				continue
			}
			enough++
			if best < 0 || a.row.Cells[i].MedianNPH > a.row.Cells[best].MedianNPH {
				best = i
			}
			if worst < 0 || a.row.Cells[i].MedianNPH < a.row.Cells[worst].MedianNPH {
				worst = i
			}
		}
		if enough >= 2 {
			a.row.Best, a.row.Worst = best, worst
		}
		out = append(out, a.row)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].N > out[j].N })
	return out
}

// BestAndWorst ranks the offers by net $/hr on the basis in s: the top three, and the worst one when it is not
// already among them (there are more than three offers).
func BestAndWorst(routes []Route, s Settings) (top []Route, worst *Route) {
	if len(routes) == 0 {
		return nil, nil
	}
	ranked := append([]Route(nil), routes...)
	sort.SliceStable(ranked, func(i, j int) bool { return s.NetPerHour(ranked[i]) > s.NetPerHour(ranked[j]) })
	top = ranked[:min(3, len(ranked))]
	if len(ranked) > 3 {
		worst = &ranked[len(ranked)-1]
	}
	return top, worst
}

// Advice is the plain-English conclusions, in four kinds.
type Advice struct {
	Take, Watch, Time, Length []string
}

func perHour(f float64) string { return money(f) + "/hr" }

func offers(n int) string {
	if n == 1 {
		return "1 offer"
	}
	return fmt.Sprintf("%d offers", n)
}

// BuildAdvice reads the groups and says what to do. Only groups with enough offers are advised on, except
// the "promising so far" lines under Watch, which say how few there are.
func BuildAdvice(routes []Route, s Settings, good float64, b Bands) Advice {
	var a Advice
	top := func(lines []string) []string { return lines[:min(len(lines), AdviceLines)] }

	for _, d := range []Dim{DimVendor, DimOrigin, DimCarrier} {
		if d == DimCarrier && len(GroupBy(routes, s, good, DimCarrier, b)) < 2 {
			continue // one carrier: nothing to choose between
		}
		groups := GroupBy(routes, s, good, d, b)
		SortGroups(groups, d, SortGroupMedian)
		var take, watch []string
		for _, g := range groups {
			switch {
			case g.Name == "(none)":
			case g.Enough() && g.MedianNPH >= good:
				take = append(take, fmt.Sprintf("%s %s: median %s net over %s", strings.ToLower(d.String()), g.Name, perHour(g.MedianNPH), offers(g.N)))
			case !g.Enough() && g.MedianNPH >= good:
				watch = append(watch, fmt.Sprintf("%s %s looks promising (%s net) but has only %s so far", strings.ToLower(d.String()), g.Name, perHour(g.MedianNPH), offers(g.N)))
			}
			if g.Name != "(none)" && g.GoodN > 0 && g.OpenN > 0 && g.MedianOpen <= WatchOpen {
				watch = append(watch, fmt.Sprintf("%s %s: its offers go fast (open about %s), so act when one appears", strings.ToLower(d.String()), g.Name, FormatDuration(g.MedianOpen.Round(time.Minute))))
			}
		}
		a.Take = append(a.Take, top(take)...)
		a.Watch = append(a.Watch, top(watch)...)
	}

	// Only hours and days where good offers are more common than overall are worth naming.
	base, goodN := 0.0, 0
	for _, r := range routes {
		if s.NetPerHour(r) >= good {
			goodN++
		}
	}
	if len(routes) > 0 {
		base = float64(goodN) / float64(len(routes))
	}
	hours := GroupBy(routes, s, good, DimHour, b)
	SortGroups(hours, DimHour, SortGroupGood)
	var times []string
	for _, g := range hours {
		if g.Enough() && g.GoodN > 0 && g.GoodShare > base {
			times = append(times, fmt.Sprintf("posted around %s: %d of %s are good (median %s net)", hourLabel(g.Order), g.GoodN, offers(g.N), perHour(g.MedianNPH)))
		}
	}
	a.Time = top(times)
	days := GroupBy(routes, s, good, DimWeekday, b)
	SortGroups(days, DimWeekday, SortGroupGood)
	for _, g := range days {
		if g.Enough() && g.GoodN > 0 && g.GoodShare > base && len(a.Time) < 2*AdviceLines {
			a.Time = append(a.Time, fmt.Sprintf("%s: %d of %s are good (median %s net)", g.Name, g.GoodN, offers(g.N), perHour(g.MedianNPH)))
			break
		}
	}

	labels := b.labels()
	line := func(who string, best, worst Cell, bi, wi int) string {
		return fmt.Sprintf("%s: prefer %s routes (%s net) over %s (%s)", who, labels[bi], perHour(best.MedianNPH), labels[wi], perHour(worst.MedianNPH))
	}
	overall := GroupBy(routes, s, good, DimLength, b)
	var bestG, worstG *Group
	for i := range overall {
		g := &overall[i]
		if !g.Enough() {
			continue
		}
		if bestG == nil || g.MedianNPH > bestG.MedianNPH {
			bestG = g
		}
		if worstG == nil || g.MedianNPH < worstG.MedianNPH {
			worstG = g
		}
	}
	if bestG != nil && bestG != worstG && bestG.MedianNPH-worstG.MedianNPH >= LengthEdge {
		a.Length = append(a.Length, line("Overall", Cell{bestG.N, bestG.MedianNPH}, Cell{worstG.N, worstG.MedianNPH}, bestG.Order, worstG.Order))
	} else if bestG != nil && worstG != nil {
		a.Length = append(a.Length, "Overall: length makes little difference to your net $/hr so far")
	}
	for _, row := range VendorLength(routes, s, b) {
		if row.Best >= 0 && row.Vendor != "(none)" && row.Cells[row.Best].MedianNPH-row.Cells[row.Worst].MedianNPH >= LengthEdge {
			a.Length = append(a.Length, line(row.Vendor, row.Cells[row.Best], row.Cells[row.Worst], row.Best, row.Worst))
		}
	}
	return a
}

// RatePct shows a tax rate as a percent, with decimals only when it has them: 0.0475 is 4.75%.
func RatePct(f float64) string { return strconv.FormatFloat(math.Round(f*1e4)/100, 'f', -1, 64) + "%" }

// Pct is a share as a whole percent.
func Pct(f float64) string {
	if math.IsNaN(f) {
		return "-"
	}
	return fmt.Sprintf("%.0f%%", f*100)
}
