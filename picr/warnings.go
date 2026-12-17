// Alerts and duplicate detection: the checks that flag a route to review, their symbols and
// colours, and the warning texts.

package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"
)

// Thresholds for the checks. Warnings are things to review, not errors.
// MinMinutesPerDeliveryDate is when MinMinutesPerDelivery was last set from the saved offers (the periodic table's row).
var MinMinutesPerDeliveryDate = time.Date(2026, time.November, 22, 0, 0, 0, 0, time.UTC)

var (
	// DuplicateMatches is how many of a pair's pay, miles, time and deliveries
	// must match for the pair to be flagged as possible duplicates. Three, not
	// four, because the pay can change slightly between views of the same route.
	DuplicateMatches = 3
	// DuplicatePayTolerance is how far apart two pays, in dollars, can be and still match.
	DuplicatePayTolerance = 0.50
	// DuplicateTimeTolerance is how far apart two times can be and still match.
	DuplicateTimeTolerance = 5 * time.Minute

	// MaxPlausibleMph and MinPlausibleMph bound miles / time; outside them the miles or time is probably a typo.
	MaxPlausibleMph = 65.0
	MinPlausibleMph = 5.0
	// A route of FewStops deliveries or fewer has no stops to explain a slow trip, so it is held to FewStopsMinMph (a
	// 17 mile, 1 delivery gig that took 3h32m was 4.8 mph and only just tripped the 5 mph floor).
	FewStops       = 2
	FewStopsMinMph = 10.0
	// MinMinutesPerDelivery is the least time one delivery is expected to take, for every vendor. Judgment, not a
	// measurement (2026-11-22): the fastest of 130 saved offers is 5.2 min per delivery, the 1st percentile 5.3, the median
	// 20; it is a typo check on the duration or the count. (It was 4, a guess from the first alerts commit.)
	MinMinutesPerDelivery = 5.0
	// OutlierFactor is how many times the median $/hr or $/mile a route can pay before it looks like a typo.
	OutlierFactor = 2.0
	// OutlierMinRoutes is how many routes there must be for a median to mean anything.
	OutlierMinRoutes = 4

	// MaxItemsInCar is how many boxed items a Prius v is taken to hold, seats down; another vehicle's count is
	// scaled by the volume of its cargo box (Vehicle.MaxItems). A
	// delivery is at least one item, so more deliveries than this can't all fit. From
	// deliverd's packer on the 2013 Prius v's cargo box (89x42x31 in seats down; seats up
	// is about half): 12x12x8 in cartons, 63; 14x10x10, 72; 16x12x12, 30; 12x9x6, over 150.
	// 60 suits medium cartons; much smaller parcels would allow more.
	MaxItemsInCar = 60
	// NetPerHourWarn and NetPerHourBad are the net pay per hour (travel included) below which a
	// route is worth a second look (yellow) and is poor (red). Both colour the $ and the Net/hr cell.
	NetPerHourWarn = 14.0
	NetPerHourBad  = 10.0

	// TravelWarnKept and TravelBadKept are the shares of the hourly (or per-mile) pay that must
	// be left once travel is counted. Below the first is yellow, below the second red.
	TravelWarnKept = 0.70
	TravelBadKept  = 0.50
)

// AlertKind says what a warning is about; each has its own symbol.
type AlertKind int

const (
	AlertHeavy        AlertKind = iota // the heaviest item is HeavyLb or more (red over RedHeavyLb)
	AlertDuplicate                     // may be a duplicate of another route
	AlertSpeed                         // miles and time imply an implausible speed
	AlertLowNet                        // net pay per hour is under NetPerHourWarn (negative included)
	AlertPace                          // too few minutes per delivery
	AlertMany                          // more deliveries than ManyDeliveries
	AlertFit                           // fit or multi-pickup contradicts a very heavy item
	AlertOutlier                       // pay far above the other routes
	AlertDeviation                     // far above or below the rest of the routes in some column
	AlertTravel                        // travel takes a big share of the hourly or per-mile pay
	AlertInconsistent                  // details that cannot all be true (the heaviest item outweighs the total)
	AlertLoop                          // origin and destination are the same place
	AlertMissing                       // a top route with no fit or heaviest item
	AlertRequired                      // a required field has no value (the posted time)
	AlertTight                         // the fit is marked tight
	AlertNoFit                         // the fit is marked no: it does not fit in the car
	AlertBidOffered                    // you offered a bid on the gig (set by hand)
	AlertBidAccepted                   // and the bid was accepted
	AlertBidDenied                     // or denied
	AlertFitUnsure                     // the fit is not entered or unsure ("?"), and not confirmed
	numAlertKinds
)

// FitMark is U+2608, the fit contradiction's symbol: a fit that is marked easy (or a
// multi-pickup route) with a very heavy item, or more deliveries than a Prius v holds.
const FitMark = "☈"

// Symbol is the one-cell symbol shown for the kind. Some kinds share one and are told apart by
// colour: the two weight alerts are both the barbell, and the two money alerts are both a $
// (yellow or red for low net pay, gold for pay far above the others).
func (k AlertKind) Symbol() string {
	return [...]string{HeavyMark, "⧉", "↯", "$", "⧖", "⋮", FitMark, "$", "⇅", "⇢", HeavyMark, "↻", "?", "∅", "⊟", "⊘", BidFlag, BidFlag, BidFlag, "⊟"}[k]
}

func (k AlertKind) String() string {
	return [...]string{"heavy item", "possible duplicate", "implausible speed", "low net pay", "too few minutes per delivery", "many deliveries",
		"fit contradicts the load", "pay far above the others", "outside the norm", "travel eats the pay", "details that do not add up", "origin and destination are the same", "missing info on a top route", "missing required info", "tight fit", "does not fit", "bid offered", "bid accepted", "bid denied", "fit not known"}[k]
}

// An AlertLevel is how an alert is drawn. Every alert is yellow (worth a look)
// unless LevelFor gives it a reason to be red, or gold for pay that looks too good.
type AlertLevel int

const (
	LevelReview   AlertLevel = iota // yellow, the default
	LevelBad                        // red: money is being lost, or something is over a limit
	LevelCheck                      // gold: too much money to be true, so check it (pay far above the others)
	LevelOffered                    // blue: a bid you offered
	LevelAccepted                   // green: a bid that was accepted
	LevelUnsure                     // magenta: the fit is unsure (not known)
	LevelDenied                     // dull red: a bid that was denied (informational, so not the red of LevelBad)
)

// LevelFor is the only place that decides an alert's colour; the table, the
// lines under it and the tests all ask it. Yellow is the default, so a new
// alert kind needs no entry here. The exceptions are red: net pay under NetPerHourBad an hour
// (which includes losing money), a heaviest item over RedHeavyLb (the barbell is yellow from HeavyLb up to that),
// and travel that leaves less than TravelBadKept of the pay.
func LevelFor(k AlertKind, r Route, s Settings) AlertLevel {
	r = r.ForVehicle(s.Vehicle)
	switch {
	case k == AlertLowNet && s.NetPerHour(r) < NetPerHourBad:
		return LevelBad
	case k == AlertHeavy && r.VeryHeavy():
		return LevelBad
	case k == AlertTravel && s.TravelKept(r) < TravelBadKept:
		return LevelBad
	case k == AlertBidOffered:
		return LevelOffered
	case k == AlertBidAccepted:
		return LevelAccepted
	case k == AlertBidDenied:
		return LevelDenied
	case k == AlertFitUnsure:
		return LevelUnsure
	case k == AlertTight && r.FitConfirmed():
		return LevelAccepted // checked, and it fits: green instead of yellow
	case k == AlertNoFit:
		return LevelBad // it will not go in the car
	case k == AlertInconsistent:
		return LevelBad // the numbers cannot all be true, so something has to change
	case k == AlertOutlier:
		return LevelCheck // pay far above the others: probably a typo, so check it
	}
	return LevelReview
}

func hasKind(kinds []AlertKind, want AlertKind) bool {
	for _, k := range kinds {
		if k == want {
			return true
		}
	}
	return false
}

// MoneyCellLevel is the colour the Net/hr cell takes from the money alerts on its row, so the cell
// and the $ always agree: the alert's own colour, with red winning if there is a red one, and
// otherwise low net pay (yellow) before pay far above the others (gold). With neither, a tight fit
// that is not yet confirmed makes it yellow, so the squeeze is hard to miss, and a fit that is not entered or
// is unsure makes it magenta; once confirmed the colour goes. ok is false when the row has none of these.
func MoneyCellLevel(kinds []AlertKind, r Route, s Settings) (level AlertLevel, ok bool) {
	r = r.ForVehicle(s.Vehicle)
	for _, k := range []AlertKind{AlertLowNet, AlertOutlier} {
		if !hasKind(kinds, k) {
			continue
		}
		lv := LevelFor(k, r, s)
		if lv == LevelBad {
			return lv, true
		}
		if !ok {
			level, ok = lv, true
		}
	}
	if !ok && !r.FitConfirmed() {
		switch r.Fit {
		case FitTight:
			return LevelReview, true
		case FitUnsure:
			return LevelUnsure, true
		}
	}
	return level, ok
}

// A Warning is something to review, not an error: the route is still used.
type Warning struct {
	Kind  AlertKind
	Ranks []int // positions in the displayed list, starting at 1
	Text  string
	Level AlertLevel // how its symbol is drawn
}

func (w Warning) String() string { return w.Text }

// duplicateMatches is how many of pay, miles, time and deliveries two routes have alike: duplicateFields' count, without
// building its text, since the table and the verdict ask it of every pair.
func duplicateMatches(a, b Route) int {
	n := 0
	if math.Abs(a.Pay-b.Pay) <= DuplicatePayTolerance {
		n++
	}
	if math.Abs(a.Miles-b.Miles) <= 0.05 {
		n++
	}
	if d := a.Duration - b.Duration; d <= DuplicateTimeTolerance && -d <= DuplicateTimeTolerance {
		n++
	}
	if a.Deliveries == b.Deliveries {
		n++
	}
	return n
}

// duplicateFields compares two routes and returns which of pay, miles, time
// and deliveries match and which differ (with both values).
func duplicateFields(a, b Route) (matched, differ []string) {
	add := func(ok bool, name, av, bv string) {
		if ok {
			matched = append(matched, name)
		} else {
			differ = append(differ, fmt.Sprintf("%s %s vs %s", name, av, bv))
		}
	}
	add(math.Abs(a.Pay-b.Pay) <= DuplicatePayTolerance, "pay", money(a.Pay), money(b.Pay))
	add(math.Abs(a.Miles-b.Miles) <= 0.05, "miles", fmt.Sprintf("%.1f", a.Miles), fmt.Sprintf("%.1f", b.Miles))
	delta := a.Duration - b.Duration
	if delta < 0 {
		delta = -delta
	}
	add(delta <= DuplicateTimeTolerance, "duration", FormatDuration(a.Duration), FormatDuration(b.Duration))
	add(a.Deliveries == b.Deliveries, "deliveries", fmt.Sprint(a.Deliveries), fmt.Sprint(b.Deliveries))
	return matched, differ
}

func joinAnd(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// DuplicateRoutes is the set of routes (indexes into routes), among those in
// idx, that may be a duplicate of another one of them.
func DuplicateRoutes(routes []Route, idx []int) map[int]bool {
	out := map[int]bool{}
	for p := 0; p < len(idx); p++ {
		for q := p + 1; q < len(idx); q++ {
			if duplicateMatches(routes[idx[p]], routes[idx[q]]) >= DuplicateMatches {
				out[idx[p]], out[idx[q]] = true, true
			}
		}
	}
	return out
}

// Duplicates flags pairs of the displayed routes (order, indexes into routes,
// best first) where at least DuplicateMatches of the pay, miles, time and
// deliveries match.
func Duplicates(routes []Route, order []int) []Warning {
	var out []Warning
	for p := 0; p < len(order); p++ {
		for q := p + 1; q < len(order); q++ {
			if duplicateMatches(routes[order[p]], routes[order[q]]) < DuplicateMatches {
				continue // most pairs: no need to word what differs
			}
			matched, differ := duplicateFields(routes[order[p]], routes[order[q]])
			if len(matched) < DuplicateMatches {
				continue
			}
			text := fmt.Sprintf("#%d and #%d may be duplicates: %s match", p+1, q+1, joinAnd(matched))
			if len(differ) > 0 {
				text += "; " + strings.Join(differ, ", ")
			}
			out = append(out, Warning{Kind: AlertDuplicate, Ranks: []int{p + 1, q + 1}, Text: text + ". Review."})
		}
	}
	return out
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	if n := len(s); n%2 == 0 {
		return (s[n/2-1] + s[n/2]) / 2
	}
	return s[len(s)/2]
}

// samePlace reports whether two places are the same once spaces, case and
// the state's spelling are ignored.
func samePlace(a, b string) bool {
	ca, cb := strings.ToLower(compact(a, "")), strings.ToLower(compact(b, ""))
	return ca != "" && ca == cb
}

// lowNetText says what the route nets per hour: whether it loses money or just pays little.
func lowNetText(r Route, s Settings) string {
	nph := s.NetPerHour(r)
	if net := s.Net(r); net < 0 {
		return fmt.Sprintf("loses money: net %s, %s/hr, on the %s basis.", money(net), money(nph), s.BasisName())
	}
	return fmt.Sprintf("nets only %s/hr on the %s basis, under the %s/hr minimum.", money(nph), s.BasisName(), money(NetPerHourWarn))
}

// travelFacts is what the travel alert is worded from: the route's time and miles, the drive's, its name and whether the
// net $/hr counts it.
type travelFacts struct {
	routeTime, driveTime   time.Duration
	routeMiles, driveMiles float64
	name                   string
	inNet                  bool
}

func (t travelFacts) timeKept() float64 {
	if t.driveTime <= 0 {
		return 1
	}
	return float64(t.routeTime) / float64(t.routeTime+t.driveTime)
}

func (t travelFacts) milesKept() float64 {
	if t.driveMiles <= 0 {
		return 1
	}
	return t.routeMiles / (t.routeMiles + t.driveMiles)
}

// netNote says the drive is, or is not, in the net $/hr.
func (t travelFacts) netNote() string {
	return "The drive " + t.name + " is in your net." // a drive is only warned about when the miles scope adds it
}

// quarters says a share rounded to the nearest quarter as a fraction: 57% is "1/2", 31% "1/4".
func quarters(share float64) string {
	return map[float64]string{0: "0", 0.25: "1/4", 0.5: "1/2", 0.75: "3/4", 1: "1"}[math.Round(share*4)/4]
}

// roughly says a share to the nearest quarter, as words: "more than half" for 57%, "less than half" for 48%.
func roughly(share float64) string {
	q := math.Round(share*4) / 4
	words := map[float64]string{0: "none", 0.25: "a quarter", 0.5: "half", 0.75: "three quarters", 1: "all"}[q]
	switch {
	case share-q > 0.005:
		return "more than " + words
	case q-share > 0.005:
		return "less than " + words
	}
	return words
}

// travelText words the travel alert for whichever of time and miles is below TravelWarnKept, to the nearest quarter as a
// fraction with the percent (57% is 1/2: the user's pick of six wordings, 2026-11-21), and says whether the drive
// (Settings.TravelLeg) is in the net $/hr: on "route only" it is the longer leg and it is not.
func travelText(r Route, s Settings) string {
	m, d, name, inNet := s.TravelLeg(r)
	t := travelFacts{r.Duration, d, r.Miles, m, name, inNet}
	var parts []string
	if k := t.timeKept(); t.driveTime > 0 && k < TravelWarnKept {
		parts = append(parts, fmt.Sprintf("%s of your time (%.0f%%)", quarters(k), k*100))
	}
	if k := t.milesKept(); t.driveMiles > 0 && k < TravelWarnKept {
		parts = append(parts, fmt.Sprintf("%s of your miles (%.0f%%)", quarters(k), k*100))
	}
	return "travel eats the pay. You are paid for about " + strings.Join(parts, " and ") + ". " + t.netNote()
}

// deviations names the columns where route r is far above or below the rest, most extreme
// first (the money columns are left out: the two $ alerts speak for them), each with its value and
// the typical (median) one: "Miles 45.0 (typical 15.5)". That leaves miles, time and deliveries.
//
// Miles, time and deliveries are judged against the route's own vendor (vendorStats, over the routes shown of the same
// brand), not all vendors: a pharmacy's 12 stops are normal, a steakhouse's are 1 or 2. With fewer than DeviationMinRoutes
// of the vendor's routes shown, or none named, miles and time are judged against all routes, and deliveries are not
// judged here (the flat ManyDeliveries alert covers them).
//
// vendor is each column's stats over the shown routes of r's vendor (vendorColStats), nil when r has no vendor.
func deviations(cols []column, stats []colStats, r Route, s Settings, shown []Route, vendor []colStats) []string {
	type hit struct {
		text  string
		score float64
	}
	var hits []hit
	for ci, c := range cols {
		v := c.num(r)
		st, minWidth, own := stats[ci], 1e-9, false
		if vendor != nil && vendor[ci].n >= DeviationMinRoutes {
			vs := vendor[ci]
			st, own = vs, true
		} else if c.name == "Del" {
			continue
		}
		if c.name == "Del" {
			minWidth = 1 // one stop more than the vendor's usual is not odd
		}
		if c.money || st.sideMin(v, minWidth) == 0 {
			continue
		}
		// How many middle-half widths from the median; a column with no spread counts by the value alone.
		width := math.Max(st.q3-st.q1, minWidth)
		typical := c.format(st.median)
		if own { // against the vendor's own routes: say whose, and what all routes say
			typical += " for " + strings.TrimSpace(r.Vendor) + ", all: " + c.format(stats[ci].median)
		}
		switch c.name { // what the pay would come to at the typical miles or time
		case "Miles":
			typical += "; " + netIfText(s, r, st.median, r.Duration)
		case "Dur":
			typical += "; " + netIfText(s, r, r.Miles, time.Duration(st.median*float64(time.Hour)))
		}
		hits = append(hits, hit{
			text:  fmt.Sprintf("%s %s (typical %s)", c.name, c.format(v), typical),
			score: math.Abs(v-st.median) / width,
		})
	}
	if text, score := itemsOffNorm(shown, r); text != "" {
		hits = append(hits, hit{text, score})
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].score > hits[b].score })
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.text
	}
	return out
}

// itemsOffNorm says that route r's item count differs from its delivery count when that vendor's other routes shown
// nearly always have the two equal (RoadieXD: one item per delivery), as "Items 12 for 14 deliveries (RoadieXD's other
// routes match: 21 of 21)", with how far off it is as a score. Both counts must be given (more than 0) on r and on at
// least DeviationMinRoutes of the vendor's other routes, so a blank is never a mismatch, and a vendor whose items are
// often not the deliveries (several items to a stop) is never asked to match.
func itemsOffNorm(shown []Route, r Route) (string, float64) {
	if r.Items <= 0 || r.Deliveries <= 0 || r.Items == r.Deliveries || vendorBrand(r.Vendor) == "" {
		return "", 0
	}
	n, match := 0, 0
	for _, x := range shown {
		if x.Items <= 0 || x.Deliveries <= 0 || !sameBrand(x.Vendor, r.Vendor) || sameOffer(x, r) {
			continue
		}
		n++
		if x.Items == x.Deliveries {
			match++
		}
	}
	if n < DeviationMinRoutes || float64(match) < ItemsMatchShare*float64(n) {
		return "", 0
	}
	return fmt.Sprintf("Items %d for %d deliveries (%s's other routes match: %d of %d)", r.Items, r.Deliveries, strings.TrimSpace(r.Vendor), match, n),
		math.Abs(float64(r.Items-r.Deliveries)) / float64(max(r.Deliveries, 1))
}

// netIfText says what the route's net $/hr would be with other miles and time (the value that is outside the norm brought back
// within it), against what it is: "net $12.40/hr if so, now $6.10".
func netIfText(s Settings, r Route, miles float64, dur time.Duration) string {
	was := s.NetPerHour(r)
	r.Miles, r.Duration = miles, dur
	return fmt.Sprintf("net %s/hr if so, now %s/hr", money(s.NetPerHour(r)), money(was))
}

// maxWarningLines caps how many warnings are listed under the table.
const maxWarningLines = 6

// Warnings are the things worth a second look in the displayed routes (order:
// indexes into routes, best first), in row order: a line sorts by the lowest
// row it is about, so a duplicate pair "#4 and #6" sorts as 4; within a row, red first.
func Warnings(routes []Route, order []int, s Settings) []Warning {
	out := Duplicates(routes, order)
	add := func(k AlertKind, pos int, text string) {
		out = append(out, Warning{Kind: k, Ranks: []int{pos + 1}, Text: fmt.Sprintf("#%d %s", pos+1, text), Level: LevelFor(k, routes[order[pos]], s)})
	}

	perHour, perMile := make([]float64, len(order)), make([]float64, len(order))
	for p, i := range order {
		perHour[p], perMile[p] = routes[i].PerHour(), routes[i].PerMile()
	}
	medHour, medMile := median(perHour), median(perMile)

	// Each column's typical values over the routes shown, for the outside-the-norm check.
	cols := tableColumns(s)
	stats := make([]colStats, len(cols))
	for ci, c := range cols {
		vals := make([]float64, len(order))
		for p, i := range order {
			vals[p] = c.num(routes[i])
		}
		stats[ci] = statsOf(vals)
	}

	// The top routes by net $/hr among those shown (never one that doesn't fit).
	top := map[int]bool{}
	shown := make([]Route, len(order))
	for p, i := range order {
		shown[p] = routes[i].ForVehicle(s.Vehicle)
	}
	for _, p := range Ranked(shown, SortNetPerHour, Filter{}, s) {
		if len(top) >= min(TopRoutesMarked, 9) {
			break
		}
		if shown[p].Fit != FitNo {
			top[p] = true
		}
	}

	// Each vendor's column stats, worked out once per vendor brand: every route of a vendor is judged against the same ones.
	byBrand := map[string][]colStats{}
	vendorStatsFor := func(r Route) []colStats {
		b := vendorBrand(r.Vendor)
		if b == "" {
			return nil
		}
		if vs, ok := byBrand[b]; ok {
			return vs
		}
		mine := sameBrandRoutes(shown, r)
		vs := make([]colStats, len(cols))
		for ci, c := range cols {
			vs[ci] = statsOver(mine, c.num)
		}
		byBrand[b] = vs
		return vs
	}

	for p, i := range order {
		r := routes[i].ForVehicle(s.Vehicle)
		stale := routes[i].Fit != FitUnknown && routes[i].FitStale(s.Vehicle)
		switch {
		case r.Accepted():
			add(AlertBidAccepted, p, "your bid was accepted"+atClock(r.BidAcceptedAt)+".")
		case r.Denied():
			add(AlertBidDenied, p, "your bid was denied"+atClock(r.BidDeniedAt)+".")
		case r.Offered():
			add(AlertBidOffered, p, "you offered a bid on this gig"+atClock(r.BidOfferedAt)+".")
		}
		switch r.Fit {
		case FitUnsure:
			if r.FitConfirmed() {
				add(AlertTight, p, "has an unsure fit, but it was confirmed to fit"+atClock(r.FitConfirmedAt)+".")
			} else {
				if stale {
					add(AlertFitUnsure, p, fmt.Sprintf("was judged for another vehicle: check that it fits the %s (F confirms it).", s.Vehicle.DisplayName()))
				} else {
					add(AlertFitUnsure, p, "has an unsure fit: check that it fits (F confirms it).")
				}
			}
		case FitTight:
			if r.FitConfirmed() {
				add(AlertTight, p, "is a tight fit, confirmed to fit"+atClock(r.FitConfirmedAt)+".")
			} else {
				add(AlertTight, p, "is a tight fit: it will be a squeeze.")
			}
		case FitNo:
			if tooLong, tooHeavy := Fits(s.Vehicle, r, s.Units); tooLong == "" && tooHeavy == "" { // else the reasons below say why
				add(AlertNoFit, p, "does not fit in the car.")
			}
		}
		if r.Heavy() {
			if r.VeryHeavy() {
				add(AlertHeavy, p, fmt.Sprintf("has a %g lb heaviest item, over the %g lb limit.", r.HeaviestLb, RedHeavyLb))
			} else {
				add(AlertHeavy, p, fmt.Sprintf("has a %g lb heaviest item (%d lb or more is flagged).", r.HeaviestLb, HeavyLb))
			}
		}
		if mph := r.Miles / r.Duration.Hours(); mph > MaxPlausibleMph || mph < r.MinMph() {
			norm := MaxPlausibleMph // too fast: the time at the fastest plausible speed; too slow: at the slowest
			if mph < r.MinMph() {
				norm = r.MinMph()
			}
			ok := time.Duration(r.Miles / norm * float64(time.Hour))
			add(AlertSpeed, p, fmt.Sprintf("covers %.1f mi in %s, %.0f mph: check the miles or the time. At %.0f mph (%s) it would be %s.", r.Miles, FormatDuration(r.Duration), mph, norm, FormatDuration(ok), netIfText(s, r, r.Miles, ok)))
		}
		if nph := s.NetPerHour(r); nph < NetPerHourWarn {
			add(AlertLowNet, p, lowNetText(r, s))
		}
		if per := r.Duration.Minutes() / float64(r.Deliveries); per < MinMinutesPerDelivery {
			ok := time.Duration(float64(r.Deliveries) * MinMinutesPerDelivery * float64(time.Minute))
			add(AlertPace, p, fmt.Sprintf("has %d deliveries in %s, %.1f min each: check the duration or the count. At %.0f min each (%s) it would be %s.", r.Deliveries, FormatDuration(r.Duration), per, MinMinutesPerDelivery, FormatDuration(ok), netIfText(s, r, r.Miles, ok)))
		}
		if r.VeryHeavy() && r.Fit == FitEasy {
			add(AlertFit, p, fmt.Sprintf("is marked an easy fit but its heaviest item is %g lb.", r.HeaviestLb))
		}
		if r.Many() {
			if limit, u := ManyLimit(r.Vendor); u.Offers > 0 {
				add(AlertMany, p, fmt.Sprintf("has %d deliveries, more than %g (%g × %s's usual %g, the median of %d offers, worked out %s): a lot of stops for them.",
					r.Deliveries, limit, VendorManyFactor, strings.TrimSpace(r.Vendor), u.Median, u.Offers, vendorUsualDate.Format("2006-01-02")))
			} else {
				add(AlertMany, p, fmt.Sprintf("has %d deliveries, more than %d: a lot of stops to get through.", r.Deliveries, ManyDeliveries))
			}
		}
		if maxItems := MaxItems(s.Vehicle); r.ItemCount() > maxItems && r.Fit != FitNo {
			if r.Items > 0 {
				add(AlertFit, p, fmt.Sprintf("has %d items, more than the roughly %d boxed items the %s holds.", r.Items, maxItems, s.Vehicle.DisplayName()))
			} else {
				add(AlertFit, p, fmt.Sprintf("has %d deliveries, so at least that many items: more than the roughly %d boxed items the %s holds.", r.Deliveries, maxItems, s.Vehicle.DisplayName()))
			}
		}
		{ // an item longer than the cargo box, or more weight than the vehicle carries, does not fit: whatever the fit says
			tooLong, tooHeavy := Fits(s.Vehicle, r, s.Units)
			for _, why := range []string{tooLong, tooHeavy} {
				if why != "" {
					add(AlertNoFit, p, "does not fit: it has "+why+".")
				}
			}
		}
		if r.HeaviestLb > 0 && r.TotalLb > 0 && r.HeaviestLb > r.TotalLb {
			add(AlertInconsistent, p, fmt.Sprintf("has a heaviest item of %g lb but only %g lb in all: one of the two is wrong.", r.HeaviestLb, r.TotalLb))
		}
		if kept := s.TravelKept(r); kept < TravelWarnKept {
			add(AlertTravel, p, travelText(r, s))
		}
		if r.VeryHeavy() && r.MultiPickup {
			add(AlertFit, p, fmt.Sprintf("is a multi-pickup route with a %g lb item.", r.HeaviestLb))
		}
		var why []string
		if r.Pay > PayMaxDollars { // not a comparison with the other routes: no offer seen so far came near it
			why = append(why, fmt.Sprintf("%s is over %s, %.1fx the highest pay seen so far (%s)", money(r.Pay), money(PayMaxDollars), r.Pay/PaySeenHigh, money(PaySeenHigh)))
		}
		if len(order) >= OutlierMinRoutes {
			if medHour > 0 && r.PerHour() > OutlierFactor*medHour {
				why = append(why, fmt.Sprintf("%s/hr is %.1fx the median %s", money(r.PerHour()), r.PerHour()/medHour, money(medHour)))
			}
			if medMile > 0 && r.PerMile() > OutlierFactor*medMile {
				why = append(why, fmt.Sprintf("%s/mi is %.1fx the median %s", money(r.PerMile()), r.PerMile()/medMile, money(medMile)))
			}
		}
		if len(why) > 0 {
			add(AlertOutlier, p, "pays far above the others ("+strings.Join(why, ", ")+"): check the pay, miles or time.")
		}
		if parts := deviations(cols, stats, r, s, shown, vendorStatsFor(r)); len(parts) > 0 {
			add(AlertDeviation, p, "is outside the norm: "+strings.Join(parts, ", ")+".")
		}
		if missing := r.Missing(); len(missing) > 0 {
			add(AlertRequired, p, "is missing required info: "+strings.Join(missing, ", ")+".")
		}
		if samePlace(r.Origin, r.Destination) {
			add(AlertLoop, p, fmt.Sprintf("starts and ends at %s: a round trip?", displayPlace(r.Origin)))
		}
		if top[p] {
			var missing []string
			if r.Fit == FitUnknown {
				missing = append(missing, "fit")
			}
			if r.HeaviestLb == 0 {
				missing = append(missing, "heaviest item")
			}
			if len(missing) > 0 {
				add(AlertMissing, p, "is a top route with no "+strings.Join(missing, " or ")+": check before taking it.")
			}
		}
	}
	// In row order, by the lowest row a line is about. Within a row the red ones come first, as
	// they do in the alerts column, and the kind breaks the rest.
	sort.SliceStable(out, func(a, b int) bool {
		if ra, rb := out[a].Ranks[0], out[b].Ranks[0]; ra != rb {
			return ra < rb
		}
		if ba, bb := out[a].Level == LevelBad, out[b].Level == LevelBad; ba != bb {
			return ba
		}
		return out[a].Kind < out[b].Kind
	})
	return out
}

// RowAlerts lists, for each displayed position (starting at 1), the kinds of
// alert on that row, in kind order and without repeats.
func RowAlerts(ws []Warning) map[int][]AlertKind {
	seen := map[int]map[AlertKind]bool{}
	for _, w := range ws {
		for _, r := range w.Ranks {
			if seen[r] == nil {
				seen[r] = map[AlertKind]bool{}
			}
			seen[r][w.Kind] = true
		}
	}
	out := map[int][]AlertKind{}
	for r, kinds := range seen {
		for k := AlertKind(0); k < numAlertKinds; k++ {
			if kinds[k] {
				out[r] = append(out[r], k)
			}
		}
	}
	return out
}

// AlertSymbols is a row's alert symbols in order, each kind once.
func AlertSymbols(kinds []AlertKind) string {
	var b strings.Builder
	seen := map[AlertKind]bool{}
	for _, k := range kinds {
		if !seen[k] {
			seen[k] = true
			b.WriteString(k.Symbol())
		}
	}
	return b.String()
}

// MaxAlertCells is the most cells the alerts column takes. A row with more
// shows as many whole symbols as fit beside a two-cell count (⁺ and a digit), then
// that count of the ones left out; the lines under the table (v for all) have them all.
const MaxAlertCells = 5

// HeavyMark is U+260D, which looks like a barbell, for every weight issue: a route whose
// heaviest item is HeavyLb or more (yellow, or red over RedHeavyLb), and a heaviest item that
// outweighs the total (always red, since that cannot be true). Both can be on one row.
const HeavyMark = "☍"

// A Badge is part of a row's alerts column: a symbol, which may be two cells.
type Badge struct {
	Text  string
	Level AlertLevel
	Dim   bool // the count of alerts left out, drawn gray rather than as an alert
}

func (b Badge) Width() int { return runewidth.StringWidth(b.Text) }

// BadgesWidth is the cells a row's badges take.
func BadgesWidth(bs []Badge) int {
	n := 0
	for _, b := range bs {
		n += b.Width()
	}
	return n
}

// RowBadges is what a route shows in the alerts column: one symbol for each of its
// kinds, the red ones first and then the rest in kind order (the heavy flag first among
// them), so that if the row is cut a red one is still shown. When they don't fit in
// MaxAlertCells, as many whole symbols as fit beside a two-cell count are kept, followed by
// the count of those left out. Colours come from LevelFor.
func RowBadges(r Route, kinds []AlertKind, s Settings) []Badge {
	var out []Badge
	seen := map[AlertKind]bool{}
	for _, k := range kinds {
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, Badge{Text: k.Symbol(), Level: LevelFor(k, r, s)})
	}
	// Red first; the sort is stable, so each group keeps its kind order.
	sort.SliceStable(out, func(a, b int) bool { return out[a].Level == LevelBad && out[b].Level != LevelBad })
	if BadgesWidth(out) <= MaxAlertCells {
		return out
	}
	kept := out
	for len(kept) > 0 && BadgesWidth(kept) > MaxAlertCells-unseenWidth {
		kept = kept[:len(kept)-1]
	}
	return append(kept, Badge{Text: unseenMark(len(out) - len(kept)), Dim: true})
}

// unseenWidth is the cells the count of left-out alerts takes: ⁺ and a digit.
const unseenWidth = 2

// unseenMark is the count of alerts left out of a row, as a superscript plus and digit: ⁺3.
// Ten or more is ⁺⁺.
func unseenMark(n int) string {
	if n > 9 {
		return "⁺⁺"
	}
	return "⁺" + Superscript(n)
}
