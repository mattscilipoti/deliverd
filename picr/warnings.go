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
	// MinMinutesPerDelivery is the least time one delivery is expected to take.
	MinMinutesPerDelivery = 4.0
	// OutlierFactor is how many times the median $/hr or $/mile a route can pay before it looks like a typo.
	OutlierFactor = 2.0
	// OutlierMinRoutes is how many routes there must be for a median to mean anything.
	OutlierMinRoutes = 4

	// MaxItemsInCar is how many boxed items a Prius v is taken to hold, seats down. A
	// delivery is at least one item, so more deliveries than this can't all fit. From
	// deliverd's packer on the 2013 Prius v's cargo box (89x42x31 in seats down; seats up
	// is about half): 12x12x8 in cartons, 63; 14x10x10, 72; 16x12x12, 30; 12x9x6, over 150.
	// 60 suits medium cartons; much smaller parcels would allow more.
	MaxItemsInCar = 60
)

// AlertKind says what a warning is about; each has its own symbol.
type AlertKind int

const (
	AlertHeavy     AlertKind = iota // the heaviest item is HeavyLb or more (red over RedHeavyLb)
	AlertDuplicate                  // may be a duplicate of another route
	AlertSpeed                      // miles and time imply an implausible speed
	AlertLoss                       // net pay is negative
	AlertPace                       // too few minutes per delivery
	AlertFit                        // fit or multi-pickup contradicts a very heavy item
	AlertOutlier                    // pay far above the other routes
	AlertLoop                       // start and end are the same place
	AlertMissing                    // a top route with no fit or heaviest item
	numAlertKinds
)

// FitMark is U+2608, the fit contradiction's symbol: a fit that is marked easy (or a
// multi-pickup route) with a very heavy item, or more deliveries than a Prius v holds.
const FitMark = "☈"

// Symbol is the symbol shown for the kind: one cell, except the two about
// money, which are a $ and a dashed arrow (down and red for losing money, up
// and yellow for pay that looks too good), two cells.
func (k AlertKind) Symbol() string {
	return [...]string{HeavyMark, "⧉", "↯", "$⇣", "⧖", FitMark, "$⇡", "↻", "?"}[k]
}

func (k AlertKind) String() string {
	return [...]string{"heavy item", "possible duplicate", "implausible speed", "loses money", "too few minutes per delivery",
		"fit contradicts the load", "pay far above the others", "start and end are the same", "missing info on a top route"}[k]
}

// An AlertLevel is how an alert is drawn. Every alert is yellow (worth a look)
// unless LevelFor gives it a reason to be red.
type AlertLevel int

const (
	LevelReview AlertLevel = iota // yellow, the default
	LevelBad                      // red: money is being lost, or something is over a limit
)

// LevelFor is the only place that decides an alert's colour; the table, the
// lines under it and the tests all ask it. Yellow is the default, so a new
// alert kind needs no entry here. The exceptions are red: losing money, and a
// heaviest item over RedHeavyLb (the barbell is yellow from HeavyLb up to that).
func LevelFor(k AlertKind, r Route) AlertLevel {
	switch {
	case k == AlertLoss:
		return LevelBad
	case k == AlertHeavy && r.VeryHeavy():
		return LevelBad
	}
	return LevelReview
}

// A Warning is something to review, not an error: the route is still used.
type Warning struct {
	Kind  AlertKind
	Ranks []int // positions in the displayed list, starting at 1
	Text  string
	Level AlertLevel // how its symbol is drawn
}

func (w Warning) String() string { return w.Text }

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
	add(delta <= DuplicateTimeTolerance, "time", FormatDuration(a.Duration), FormatDuration(b.Duration))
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
			if matched, _ := duplicateFields(routes[idx[p]], routes[idx[q]]); len(matched) >= DuplicateMatches {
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

// maxWarningLines caps how many warnings are listed under the table.
const maxWarningLines = 6

// Warnings are the things worth a second look in the displayed routes (order:
// indexes into routes, best first), in row order: a line sorts by the lowest
// row it is about, so a duplicate pair "#4 and #6" sorts as 4.
func Warnings(routes []Route, order []int, s Settings) []Warning {
	out := Duplicates(routes, order)
	add := func(k AlertKind, pos int, text string) {
		out = append(out, Warning{Kind: k, Ranks: []int{pos + 1}, Text: fmt.Sprintf("#%d %s", pos+1, text), Level: LevelFor(k, routes[order[pos]])})
	}

	perHour, perMile := make([]float64, len(order)), make([]float64, len(order))
	for p, i := range order {
		perHour[p], perMile[p] = routes[i].PerHour(), routes[i].PerMile()
	}
	medHour, medMile := median(perHour), median(perMile)

	// The top routes by net $/hr among those shown (never one that doesn't fit).
	top := map[int]bool{}
	shown := make([]Route, len(order))
	for p, i := range order {
		shown[p] = routes[i]
	}
	for _, p := range Ranked(shown, SortNetPerHour, Filter{}, s) {
		if len(top) >= min(TopRoutesMarked, 9) {
			break
		}
		if shown[p].Fit != FitNo {
			top[p] = true
		}
	}

	for p, i := range order {
		r := routes[i]
		if r.Heavy() {
			if r.VeryHeavy() {
				add(AlertHeavy, p, fmt.Sprintf("has a %g lb heaviest item, over the %g lb limit.", r.HeaviestLb, RedHeavyLb))
			} else {
				add(AlertHeavy, p, fmt.Sprintf("has a %g lb heaviest item (%d lb or more is flagged).", r.HeaviestLb, HeavyLb))
			}
		}
		if mph := r.Miles / r.Duration.Hours(); mph > MaxPlausibleMph || mph < MinPlausibleMph {
			add(AlertSpeed, p, fmt.Sprintf("covers %.1f mi in %s, %.0f mph: check the miles or the time.", r.Miles, FormatDuration(r.Duration), mph))
		}
		if net := s.Net(r); net < 0 {
			add(AlertLoss, p, fmt.Sprintf("loses money: net %s on the %s basis.", money(net), s.Basis))
		}
		if per := r.Duration.Minutes() / float64(r.Deliveries); per < MinMinutesPerDelivery {
			add(AlertPace, p, fmt.Sprintf("has %d deliveries in %s, %.1f min each: check the time or the count.", r.Deliveries, FormatDuration(r.Duration), per))
		}
		if r.VeryHeavy() && r.Fit == FitEasy {
			add(AlertFit, p, fmt.Sprintf("is marked an easy fit but its heaviest item is %g lb.", r.HeaviestLb))
		}
		if r.Deliveries > MaxItemsInCar && r.Fit != FitNo {
			add(AlertFit, p, fmt.Sprintf("has %d deliveries, so at least that many items: more than the roughly %d boxed items a Prius v holds.", r.Deliveries, MaxItemsInCar))
		}
		if r.VeryHeavy() && r.MultiPickup {
			add(AlertFit, p, fmt.Sprintf("is a multi-pickup route with a %g lb item.", r.HeaviestLb))
		}
		if len(order) >= OutlierMinRoutes {
			var why []string
			if medHour > 0 && r.PerHour() > OutlierFactor*medHour {
				why = append(why, fmt.Sprintf("%s/hr is %.1fx the median %s", money(r.PerHour()), r.PerHour()/medHour, money(medHour)))
			}
			if medMile > 0 && r.PerMile() > OutlierFactor*medMile {
				why = append(why, fmt.Sprintf("%s/mi is %.1fx the median %s", money(r.PerMile()), r.PerMile()/medMile, money(medMile)))
			}
			if len(why) > 0 {
				add(AlertOutlier, p, "pays far above the others ("+strings.Join(why, ", ")+"): check the pay, miles or time.")
			}
		}
		if samePlace(r.Start, r.End) {
			add(AlertLoop, p, fmt.Sprintf("starts and ends at %s: a round trip?", displayPlace(r.Start)))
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
	// In row order, by the lowest row a line is about; the kind breaks a tie.
	sort.SliceStable(out, func(a, b int) bool {
		if ra, rb := out[a].Ranks[0], out[b].Ranks[0]; ra != rb {
			return ra < rb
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
// shows as many whole symbols as fit in one cell less, then an ellipsis; the
// lines under the table (v for all) have the rest.
const MaxAlertCells = 4

// HeavyMark is U+260D, which looks like a barbell: a route whose heaviest item
// is HeavyLb or more (yellow, or red over RedHeavyLb).
const HeavyMark = "☍"

// A Badge is part of a row's alerts column: a symbol, which may be two cells.
type Badge struct {
	Text  string
	Level AlertLevel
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

// RowBadges is what a route shows in the alerts column: one symbol for each of
// its kinds (the heavy flag first), cut to MaxAlertCells with a trailing ellipsis.
// Colours come from LevelFor.
func RowBadges(r Route, kinds []AlertKind) []Badge {
	var out []Badge
	seen := map[AlertKind]bool{}
	for _, k := range kinds {
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, Badge{Text: k.Symbol(), Level: LevelFor(k, r)})
	}
	if BadgesWidth(out) <= MaxAlertCells {
		return out
	}
	for len(out) > 0 && BadgesWidth(out) > MaxAlertCells-1 {
		out = out[:len(out)-1]
	}
	return append(out, Badge{Text: "…", Level: LevelReview})
}
