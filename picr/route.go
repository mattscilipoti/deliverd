// The Route type and what is computed from it: fit, $/hr, $/mile, travel totals, parsing money,
// numbers and durations, and ranking and filtering routes by a sort key.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Fit is how well the load fits the vehicle. The zero value means unknown: not entered, which a route needs. Unsure is entered
// but not known (you could not tell, or have not checked): an alert until it is confirmed.
//
// A Fit is saved as its word ("easy", "tight", "no", "unsure"); sets saved earlier hold its number (1 to 4), which is still read.
type Fit int

const (
	FitUnknown Fit = iota
	FitEasy
	FitTight
	FitNo     // does not fit; added after easy and tight so saved files keep their values
	FitUnsure // the fit is not known (shown "?" in alerts, "unsure" in words); different from unknown, which is not entered
)

func (f Fit) String() string {
	switch f {
	case FitEasy:
		return "easy"
	case FitTight:
		return "tight"
	case FitNo:
		return "no"
	case FitUnsure:
		return "unsure"
	}
	return ""
}

// MarshalJSON saves a Fit as its word.
func (f Fit) MarshalJSON() ([]byte, error) { return json.Marshal(f.String()) }

// UnmarshalJSON reads a Fit as its word (or "?", "n/a": see ParseFit), or as the number earlier sets saved.
func (f *Fit) UnmarshalJSON(data []byte) error {
	var n int
	if err := json.Unmarshal(data, &n); err == nil {
		if n < int(FitUnknown) || n > int(FitUnsure) {
			return fmt.Errorf("fit %d is not one of the fits", n)
		}
		*f = Fit(n)
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	v, err := ParseFit(s)
	*f = v
	return err
}

// ManyDeliveries is the delivery count above which a route's count is shown in
// the warning colour, for a vendor without a usual count of its own (vendorusual.go).
var ManyDeliveries = 8

// Many reports a delivery count over the limit for its vendor (ManyLimit: 1.5 times the vendor's median, else
// ManyDeliveries).
func (r Route) Many() bool {
	limit, _ := ManyLimit(r.Vendor)
	return float64(r.Deliveries) > limit
}

// HeavyLb is the heaviest-item weight from which a route is flagged as heavy.
const HeavyLb = 70

// RedHeavyLb is the heaviest-item weight above which the heavy note and
// indicator are shown in red.
var RedHeavyLb = 100.0

// Route is one candidate route to compare.
type Route struct {
	// ID names the gig for good: a random v4 UUID, given when the route is first accepted (or on the first save
	// after that, for older routes). It survives save, load and edits; a pasted copy is another gig and gets none.
	ID         string        `json:"id,omitempty"`
	Pay        float64       `json:"pay"` // USD
	Miles      float64       `json:"miles"`
	Duration   time.Duration `json:"duration"`
	Deliveries int           `json:"deliveries"`
	Fit        Fit           `json:"fit,omitempty"`
	// FitVehicle is the cargo space (Vehicle.FitKey) the Fit and its confirmation were judged against; empty on a route saved
	// before vehicles, which was judged against the Prius v. A Fit for another cargo space does not count (FitStale).
	FitVehicle  string `json:"fitVehicle,omitempty"`
	MultiPickup bool   `json:"multiPickup,omitempty"`
	Origin      string `json:"origin,omitempty"` // older sets call these "start" and "end": see UnmarshalJSON
	Destination string `json:"destination,omitempty"`
	// Entry is the order the route was entered in its set (1, 2, ...), kept so it can be found again in the
	// source material; it is not reused when a route is deleted. 0 for a route saved before it was kept.
	Entry   int    `json:"entry,omitempty"`
	Carrier string `json:"carrier,omitempty"` // the delivery company: Roadie, DoorDash
	Vendor  string `json:"vendor,omitempty"`  // who the goods are from or for: Walmart, CVS, Omaha Steaks
	// Optional details; zero means not given.
	Items          int           `json:"items,omitempty"`          // how many items, which can be more than the deliveries
	HeaviestLb     float64       `json:"heaviestLb,omitempty"`     // the heaviest one
	TotalLb        float64       `json:"totalLb,omitempty"`        // all of them
	MaxDimIn       float64       `json:"maxDimIn,omitempty"`       // the longest side of the largest one, inches
	TravelMiles    float64       `json:"travelMiles,omitempty"`    // getting there (and back, if you count it) on top of Miles
	TravelDuration time.Duration `json:"travelDuration,omitempty"` // the same, as a duration, on top of Duration
	// Notes is anything you want to remember about the gig, in your own words.
	Notes string `json:"notes,omitempty"`
	// TravelFrom is set when the two travel numbers were looked up (road miles from
	// this place to Origin) rather than typed; they are then redone if the place changes.
	TravelFrom string `json:"travelFrom,omitempty"`
	// TravelTo says what a looked-up travel was measured to: TravelToCity (the origin city's centre) or
	// TravelToVendor (the vendor's shop in that city, whose street address is TravelAddress). VendorPick
	// is which match for the vendor is used: 0 the first, 1 the next after V said the first was wrong.
	// HomeMiles and HomeDuration are the drive home from the destination, looked up like the travel to the
	// origin; HomeFrom is the destination they were measured from, so changing the destination looks again.
	HomeMiles    float64       `json:"homeMiles,omitempty"`
	HomeDuration time.Duration `json:"homeDuration,omitempty"`
	HomeFrom     string        `json:"homeFrom,omitempty"`

	TravelTo      string `json:"travelTo,omitempty"`
	TravelAddress string `json:"travelAddress,omitempty"`
	VendorPick    int    `json:"vendorPick,omitempty"`
	// BidOfferedAt and BidAcceptedAt are when you offered a bid on the gig and when it was accepted, set by
	// hand; a non-zero time is the flag being set (see Offered and Accepted). An accepted bid was offered, so
	// accepting sets both and clearing the offer clears both. Saved in UTC, held in local time.
	// FitConfirmedAt is when the fit was checked and confirmed (set by hand); any fit can be.
	// Saved in UTC, held in local time.
	FitConfirmedAt time.Time `json:"fitConfirmedAt,omitzero"`
	// BidDeniedAt is the other answer to an offered bid: when it was denied. A bid is accepted or denied, never
	// both, so setting one clears the other.
	BidOfferedAt  time.Time `json:"bidOfferedAt,omitzero"`
	BidAcceptedAt time.Time `json:"bidAcceptedAt,omitzero"`
	BidDeniedAt   time.Time `json:"bidDeniedAt,omitzero"`
	// PostedAt is when the route was posted. It is a required field; zero means it is missing (a set
	// saved before it was kept), which is an alert. Saved in UTC, held in local time.
	PostedAt time.Time `json:"postedAt,omitzero"`
	// Set is the saved set a route came from, filled in when all the sets are shown together; never saved.
	Set string `json:"-"`
	// ClosedAt is when the route stopped being available: the time you noticed (taken, closed), or the
	// end of the day it was posted, set automatically. Zero while it is open. Saved in UTC, held in local time.
	ClosedAt time.Time `json:"closedAt,omitzero"`
	// Here holds the legs measured from where you are now (here.go). Never saved: a drive measured from where you
	// stood is stale once you move.
	Here HereLegs `json:"-"`
	// Reopened says you reopened a closed route, so it is not closed automatically again.
	Reopened bool `json:"reopened,omitempty"`
	// Revisions is the terms the offer has had, oldest first, kept once its pay, miles or time has been edited
	// (revisions.go). Empty for an offer that has not changed.
	Revisions []Revision `json:"revisions,omitempty"`
}

// Closed reports that the route is no longer available.
func (r Route) Closed() bool { return !r.ClosedAt.IsZero() }

// endOfDay is 23:59:59 local time on the day of t.
func endOfDay(t time.Time) time.Time {
	t = t.Local()
	return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 0, time.Local)
}

// AutoClosed reports that the route was closed by the end of its day, not by you.
func (r Route) AutoClosed() bool {
	return r.Closed() && !r.PostedAt.IsZero() && r.ClosedAt.Equal(endOfDay(r.PostedAt))
}

// AutoClose closes the route at the end of the day it was posted, if that day is over, it is still
// open, and it has not been reopened; it says whether it did. A route with no PostedAt has no day to end.
func (r *Route) AutoClose(now time.Time) bool {
	if r.PostedAt.IsZero() || r.Closed() || r.Reopened {
		return false
	}
	end := endOfDay(r.PostedAt)
	if !now.After(end) {
		return false
	}
	r.ClosedAt = end
	return true
}

// RequirePosted makes a missing PostedAt an alert; the tests that predate the field turn it off.
var RequirePosted = true

// Missing lists the required fields the route has no value for. Pay, miles, time and deliveries
// cannot be missing (a set that lacks them does not load), so today that is only the posted time.
func (r Route) Missing() []string {
	var missing []string
	if RequirePosted && r.PostedAt.IsZero() {
		missing = append(missing, "Posted")
	}
	if r.Fit == FitUnknown { // blank: a fit is required, and "unsure" says it is not known
		missing = append(missing, "Fit")
	}
	return missing
}

// UnmarshalJSON reads a route, taking the origin and destination from the keys "start" and "end"
// that saved sets used to have when "origin" and "destination" are not there, and the times from
// "created" and "goneAt", their earlier names. Saving always writes
// the new keys, so a set is converted the next time it is saved. Once no old sets are left, delete this.
func (r *Route) UnmarshalJSON(data []byte) error {
	type plain Route // no methods, so decoding it does not come back here
	old := struct {
		*plain
		Start   string    `json:"start"`
		End     string    `json:"end"`
		Created time.Time `json:"created"` // PostedAt's earlier name
		GoneAt  time.Time `json:"goneAt"`  // ClosedAt's earlier name
		// A duration is read from either name; it is saved as duration and travelDuration.
		Time       time.Duration `json:"time"`
		TravelTime time.Duration `json:"travelTime"`
		// The bid flags were booleans before they were times.
		BidOffered  bool `json:"bidOffered"`
		BidAccepted bool `json:"bidAccepted"`
	}{plain: (*plain)(r)}
	if err := json.Unmarshal(data, &old); err != nil {
		return err
	}
	if r.Duration == 0 {
		r.Duration = old.Time
	}
	if r.TravelDuration == 0 {
		r.TravelDuration = old.TravelTime
	}
	if old.BidOffered && r.BidOfferedAt.IsZero() {
		r.BidOfferedAt = BidUnknownTime
	}
	if old.BidAccepted && r.BidAcceptedAt.IsZero() {
		r.BidAcceptedAt = BidUnknownTime
	}
	if r.Origin == "" {
		r.Origin = old.Start
	}
	if r.Destination == "" {
		r.Destination = old.End
	}
	if r.PostedAt.IsZero() {
		r.PostedAt = old.Created
	}
	if r.ClosedAt.IsZero() {
		r.ClosedAt = old.GoneAt
	}
	return nil
}

// What a looked-up travel was measured to (Route.TravelTo), and the icon that says so.
const (
	TravelToCity   = "city"
	TravelToVendor = "vendor"
)

// Offered, Accepted and Denied are the bid flags: set when their time is. An offered bid is then either
// accepted or denied.
func (r Route) Offered() bool  { return !r.BidOfferedAt.IsZero() }
func (r Route) Accepted() bool { return !r.BidAcceptedAt.IsZero() }
func (r Route) Denied() bool   { return !r.BidDeniedAt.IsZero() }

// MinMph is the slowest plausible speed for the route: MinPlausibleMph, or FewStopsMinMph for one with FewStops deliveries or fewer.
func (r Route) MinMph() float64 {
	if r.Deliveries > 0 && r.Deliveries <= FewStops {
		return FewStopsMinMph
	}
	return MinPlausibleMph
}

// FitStale is a Fit (and its confirmation) that was judged against another cargo space than the vehicle's: it says nothing about
// this vehicle. A vehicle with no numbers at all is never stale.
func (r Route) FitStale(v Vehicle) bool {
	if v == (Vehicle{}) {
		return false
	}
	key := r.FitVehicle
	if key == "" {
		key = fitKeyOf(DefaultVehicle())
	}
	return key != fitKeyOf(v)
}

// fitKeys keeps each vehicle's FitKey: it is formatted text, and the screen asks it of every route, many times over.
// Typing on the Vehicles screen makes a new vehicle at each key, so it is emptied when it grows.
var fitKeys = struct {
	sync.Mutex
	m map[Vehicle]string
}{m: map[Vehicle]string{}}

// fitKeyOf is v.FitKey(), worked out once per vehicle.
func fitKeyOf(v Vehicle) string {
	fitKeys.Lock()
	defer fitKeys.Unlock()
	if k, ok := fitKeys.m[v]; ok {
		return k
	}
	if len(fitKeys.m) >= 64 {
		clear(fitKeys.m)
	}
	k := v.FitKey()
	fitKeys.m[v] = k
	return k
}

// ForVehicle is the route as the checks see it with this vehicle: a load over its limits is a No; a stale Fit is unsure and unconfirmed (the "fit not known" alert,
// which lowers the verdict until you confirm it again), whatever was typed. The saved route is not changed, so the Fit comes
// back when the vehicle does.
func (r Route) ForVehicle(v Vehicle) Route {
	if r.Fit != FitUnknown && r.FitStale(v) {
		r.Fit, r.FitConfirmedAt = FitUnsure, time.Time{}
	}
	if CannotFit(v, r) { // the longest item or the total weight is over the vehicle's: no, whatever was typed or confirmed
		r.Fit, r.FitConfirmedAt = FitNo, time.Time{}
	}
	return r
}

// FitConfirmed is a fit that was confirmed: any fit can be. A confirmed tight or "?" fit loses its colour; an easy
// fit has no alert to lose, and one that is no stays an alert.
func (r Route) FitConfirmed() bool { return !r.FitConfirmedAt.IsZero() }

// BidUnknownTime stands for a bid marked before its time was kept: set, but with no time to show.
var BidUnknownTime = time.Unix(0, 0)

// BidClock is a bid time as shown, "3:45pm": the date is left off since the Posted time gives it. Blank
// for a bid marked before the time was kept.
func BidClock(t time.Time) string {
	if t.IsZero() || t.Year() <= 1970 {
		return ""
	}
	return t.Local().Format(clockLayout())
}

// The icons for the bid flags.
const (
	BidOfferedMark   = "🙋" // you offered a bid
	BidAcceptedMark  = "🤝" // and it was accepted
	BidDeniedMark    = "🙅" // or it was denied
	FitConfirmedMark = "✔" // a fit that was confirmed to fit
	// BidFlag is the flag symbol of both bid alerts and of the form's flags: blue for an offered bid, green once accepted, red once denied.
	BidFlag = "⚑"
)

// What a looked-up travel was measured to is shown with an icon: a taxi for the city, colour
// shopping bags for the vendor's shop (the emoji form, U+FE0F, so a terminal draws them in colour).
const (
	CityMark   = "🚕"
	VendorMark = "🛍\uFE0F"
)

// TravelMark is the icon for what the looked-up travel was measured to, or "" for typed numbers.
func (r Route) TravelMark() string {
	switch {
	case r.TravelTo == TravelToVendor:
		return VendorMark
	case r.TravelTo == TravelToCity, r.TravelFrom != "": // looked up before the vendor could be: the city
		if zipIn(r.Origin) != "" {
			return ZipMark // a ZIP was typed in the origin, and it is the ZIP's centre
		}
		return CityMark
	}
	return ""
}

// TotalMiles and TotalTime count the travel to the start as well as the route itself;
// net pay uses them, while the $/hr, $/mile and $/delivery columns stay the route's own.
func (r Route) TotalMiles() float64          { return r.Miles + r.TravelMiles }
func (r Route) TotalDuration() time.Duration { return r.Duration + r.TravelDuration }

// ItemCount is how many items there are: the count given, or else the deliveries,
// which are at least one item each.
func (r Route) ItemCount() int {
	if r.Items > 0 {
		return r.Items
	}
	return r.Deliveries
}

// TravelKept is the share, from 0 to 1, of the route's pay per hour or per mile that
// is left once the travel is counted, whichever of the two is lower: a 60-minute route
// with 40 minutes of travel keeps 60/100 = 60% of its hourly pay. 1 means no travel.
func (r Route) TravelKept() float64 {
	kept := 1.0
	if r.TravelDuration > 0 {
		kept = math.Min(kept, float64(r.Duration)/float64(r.TotalDuration()))
	}
	if r.TravelMiles > 0 {
		kept = math.Min(kept, r.Miles/r.TotalMiles())
	}
	return kept
}

func (r Route) PerHour() float64     { return r.Pay / r.Duration.Hours() }
func (r Route) PerMile() float64     { return r.Pay / r.Miles }
func (r Route) PerDelivery() float64 { return r.Pay / float64(r.Deliveries) }

func (r Route) Heavy() bool { return r.HeaviestLb >= HeavyLb }

// VeryHeavy reports a heaviest item over RedHeavyLb.
func (r Route) VeryHeavy() bool { return r.HeaviestLb > RedHeavyLb }

// What the pays you have entered say about a realistic pay, for reading a pay typed as cents and for warning
// about one that is not. From the 115 offers in the saved sets on 2026-11-16 (Roadie, Oct 31 to Nov 16, 15
// repeats left out): the lowest $7.48, the median $74.39, the highest $190.50. They are the starting values: paylimits.go refreshes them from the saved sets every six months
// (picr --pay-limits shows what a refresh would give, with --write it saves it).
var (
	PaySeenLow, PaySeenMedian, PaySeenHigh = 7.48, 74.39, 190.50
	// PayMaxDollars is the most a pay is taken to be in dollars: about two and a half times the highest seen.
	// A whole number typed with no point or $ above it is read as cents (2995 is $29.95).
	PayMaxDollars = 500.0
	// PayMinDollars is the least a pay is taken to be: under the lowest seen, so a cents reading below it
	// is not made (a typed 300 is $300, which is far too much, but 3.00 would be too little to be a gig).
	PayMinDollars = 5.0
)

var centsRE = regexp.MustCompile(`^\d+$`)

// ParsePay reads a pay typed in the form: dollars as ParseMoney does, except that a whole number with no
// point, comma or $ that is above PayMaxDollars is read as cents when that gives at least PayMinDollars:
// 2995 is $29.95 and 4550 is $45.50. cents says it was read that way. Type $2995 or 2995.00 to mean dollars.
func ParsePay(s string) (dollars float64, cents bool, err error) {
	s = strings.TrimSpace(s)
	dollars, err = ParseMoney(s)
	if err != nil || !centsRE.MatchString(s) || dollars <= PayMaxDollars || dollars/100 < PayMinDollars {
		return dollars, false, err
	}
	return math.Round(dollars) / 100, true, nil
}

// PayUnusual says why a pay in dollars is outside what the saved offers make realistic, or "" when it is not.
func PayUnusual(f float64) string {
	seen := fmt.Sprintf("%s to %s, median %s", money(PaySeenLow), money(PaySeenHigh), money(PaySeenMedian))
	switch {
	case f > PayMaxDollars:
		return fmt.Sprintf("Pay %s is far above the offers seen so far (%s): check it", money(f), seen)
	case f < PayMinDollars:
		return fmt.Sprintf("Pay %s is below the offers seen so far (%s): check it", money(f), seen)
	}
	return ""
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

// BareHoursMax is the biggest bare number the Duration field reads as hours: 1, 2 and 3 are hours, since no delivery on record
// is under 18 minutes, so a minute count that small is a slip for hours. 4 to 9 stay minutes, as every other bare number does.
const BareHoursMax = 3

// ParseRouteDuration is ParseDuration for the Duration field and the posted filter: a bare 1, 2 or 3 is that many hours.
func ParseRouteDuration(s string) (time.Duration, error) {
	if bareHours(s) {
		n, _ := strconv.Atoi(strings.TrimSpace(s))
		return time.Duration(n) * time.Hour, nil
	}
	return ParseDuration(s)
}

// bareHours says whether s is a bare 1, 2 or 3, which the Duration field reads as hours.
func bareHours(s string) bool {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return err == nil && n >= 1 && n <= BareHoursMax && strings.TrimSpace(s) == strconv.Itoa(n)
}

// FormatDuration is the inverse of ParseDuration: 1h:05m, or 45m under an hour.
func FormatDuration(d time.Duration) string {
	mins := int(d.Round(time.Minute) / time.Minute)
	if mins < 60 {
		return fmt.Sprintf("%dm", mins)
	}
	return fmt.Sprintf("%dh:%02dm", mins/60, mins%60)
}

// ParseFit reads "" (unknown), "easy"/"e", "tight"/"t", "no"/"n" (does not fit) or "unsure"/"u" (not known; "?", "n/a" and "na"
// read as unsure too, which is what earlier versions typed).
func ParseFit(s string) (Fit, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return FitUnknown, nil
	case "e", "easy":
		return FitEasy, nil
	case "t", "tight":
		return FitTight, nil
	case "n", "no":
		return FitNo, nil
	case "u", "unsure", "?", "n/a", "na":
		return FitUnsure, nil
	}
	return FitUnknown, errors.New("fit must be easy, tight, no or unsure (e, t, n, u)")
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

// SortKey is what the route list is ranked by, best first. The keys are in
// the order of the table's columns, which is the order the s key cycles in.
type SortKey int

const (
	SortVerdict SortKey = iota // Take before Fair before Skip (see model.ranked), then net $/hr: the first column and the default
	SortNetPerHour
	SortPerHour
	SortNet
	SortPay
	SortPosted
	SortMiles
	SortDuration
	SortDeliveries
	SortPerMile
	SortPerDelivery
	numSortKeys
)

// ProductionSort is what the list is ranked by on startup: the verdict, then net $/hr. DefaultSort is a variable only so
// the older tests, which were written for a net $/hr ranking, can keep it (main_test.go).
const ProductionSort = SortVerdict

// DefaultSort is what the list is ranked by on startup.
var DefaultSort = ProductionSort

func (k SortKey) String() string {
	return [...]string{"verdict", "net $/hr", "$/hr", "net pay", "total pay", "posted (newest first)",
		"miles (fewest first)", "duration (shortest first)", "deliveries (fewest first)",
		"$/mile", "$/delivery"}[k]
}

// Arrow marks k's table column: ▼ when the biggest value is first, ▲ when the smallest is.
func (k SortKey) Arrow() string {
	if k.money() || k == SortPosted {
		return "▼"
	}
	return "▲"
}

// money reports whether k ranks by dollars, so TieTolerance applies.
func (k SortKey) money() bool {
	switch k {
	case SortVerdict, SortMiles, SortDuration, SortDeliveries, SortPosted:
		return false // the verdict has its own ties rule: net $/hr within a verdict
	}
	return true
}

// value is what the routes are ranked on, with s for net pay; higher is better. Miles, duration
// and deliveries are negated so the fewest or shortest comes first.
func (k SortKey) value(r Route, s Settings) float64 {
	switch k {
	case SortPerMile:
		return r.PerMile()
	case SortPerDelivery:
		return r.PerDelivery()
	case SortPay:
		return r.Pay
	case SortPosted:
		return float64(r.PostedAt.Unix()) // routes with no time sort last
	case SortNet:
		return s.Net(r)
	case SortNetPerHour, SortVerdict: // the verdict itself needs the other offers and the alerts: model.ranked adds it
		return s.NetPerHour(r)
	case SortMiles:
		return -r.Miles
	case SortDuration:
		return -r.Duration.Hours()
	case SortDeliveries:
		return -float64(r.Deliveries)
	}
	return r.PerHour() // SortPerHour
}

// TopRoutesMarked is how many routes get their rank (¹ ² ³) shown after the
// value in each column, whatever the list is ranked by. At most 9.
var TopRoutesMarked = 3

// Superscript returns n (1-9) as a superscript digit, or a space for anything else.
func Superscript(n int) string {
	if n < 1 || n > 9 {
		return " "
	}
	return []string{"¹", "²", "³", "⁴", "⁵", "⁶", "⁷", "⁸", "⁹"}[n-1]
}

// TopBy maps the routes (indexes into routes) that pass f and rank in the
// first TopRoutesMarked when ranked by k to that rank, starting at 1. Routes
// that don't fit the vehicle are never among them.
func TopBy(routes []Route, k SortKey, f Filter, s Settings) map[int]int {
	top := map[int]int{}
	for _, i := range Ranked(routes, k, f, s) {
		if len(top) >= min(TopRoutesMarked, 9) {
			break
		}
		if k == SortPosted && routes[i].PostedAt.IsZero() {
			continue // no time, no rank
		}
		if routes[i].ForVehicle(s.Vehicle).Fit != FitNo && !routes[i].Closed() {
			top[i] = len(top) + 1
		}
	}
	return top
}

// TopByNetPerHour is TopBy for the net $/hr column.
func TopByNetPerHour(routes []Route, f Filter, s Settings) map[int]int {
	return TopBy(routes, SortNetPerHour, f, s)
}

// Filter hides routes from the list. The zero value shows everything.
type Filter struct {
	PostedWithin   time.Duration // show only routes posted this recently; 0 is off. A route with no posted time is not recent
	DuplicatesOnly bool          // show only routes that may be duplicates of another
	Vendor         string        // show only this vendor's routes (the same brand: "Home Depot" and "The Home Depot"); "" is off
	Search         string        // the search box (/): words, numbers, from:, to:, vendor: that every shown route has (see search.go); "" is off
}

func (f Filter) Active() bool {
	return f.PostedWithin > 0 || f.DuplicatesOnly || f.Vendor != "" || strings.TrimSpace(f.Search) != ""
}

// Match applies the filters that look at one route alone; DuplicatesOnly needs
// the other routes too, so Ranked applies it.
func (f Filter) Match(r Route) bool {
	if f.Vendor != "" && !sameBrand(r.Vendor, f.Vendor) {
		return false
	}
	if !searchMatch(r, parseSearch(f.Search)) {
		return false
	}
	return f.PostedWithin <= 0 || !r.PostedAt.IsZero() && filterNow().Sub(r.PostedAt) <= f.PostedWithin
}

// filterNow is the clock the posted filter measures from; tests replace it.
var filterNow = time.Now

func (f Filter) String() string {
	var parts []string
	if f.PostedWithin > 0 {
		parts = append(parts, "posted in the last "+FormatDuration(f.PostedWithin))
	}
	if f.DuplicatesOnly {
		parts = append(parts, "possible duplicates only")
	}
	if f.Vendor != "" {
		parts = append(parts, "vendor "+f.Vendor)
	}
	if q := strings.TrimSpace(f.Search); q != "" {
		parts = append(parts, "search "+q)
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

// TieTolerance is how close two routes' sort values, in dollars, must be for
// the shorter one to win.
var TieTolerance = 0.25

// Ranked returns indexes into routes that pass f, best first by k. Routes
// whose values are within TieTolerance are ordered shortest time first, and
// routes that don't fit the vehicle come last. Ties keep entry order.
// rankTier is which group a route is ranked in: the open ones first, then the closed, then the
// ones that do not fit (closed or not), which are never worth taking.
func rankTier(r Route, v Vehicle) int {
	r = r.ForVehicle(v)
	switch {
	case r.Fit == FitNo:
		return 2
	case r.Closed():
		return 1
	}
	return 0
}

func Ranked(routes []Route, k SortKey, f Filter, s Settings) []int {
	var idx []int
	for i, r := range routes {
		if f.Match(r) {
			idx = append(idx, i)
		}
	}
	if f.DuplicatesOnly {
		dups := DuplicateRoutes(routes, idx)
		kept := idx[:0]
		for _, i := range idx {
			if dups[i] {
				kept = append(kept, i)
			}
		}
		idx = kept
	}
	// Each route's value and tier are worked out once: net pay is not cheap, and the sort compares a route many times.
	val, tier := make([]float64, len(routes)), make([]int, len(routes)) // by index into routes
	for _, i := range idx {
		val[i], tier[i] = k.value(routes[i], s), rankTier(routes[i], s.Vehicle)
	}
	better := func(a, b int) bool {
		va, vb := val[a], val[b]
		if !k.money() {
			return va > vb
		}
		if math.Abs(va-vb) > TieTolerance {
			return va > vb
		}
		return routes[a].Duration < routes[b].Duration
	}
	// Insertion sort keeps equal routes in the order they were entered.
	for i := 1; i < len(idx); i++ {
		for j := i; j > 0 && better(idx[j], idx[j-1]); j-- {
			idx[j], idx[j-1] = idx[j-1], idx[j]
		}
	}
	// Closed routes sink to the bottom, and below them the ones that do not fit; each group keeps its order.
	sort.SliceStable(idx, func(a, b int) bool { return tier[idx[a]] < tier[idx[b]] })
	return idx
}

// TiebreakAffected reports which routes in order (indexes into routes) were
// ranked differently because of the TieTolerance rule: those in a pair that
// sits in the opposite order to what plain value ranking would give.
func TiebreakAffected(routes []Route, order []int, k SortKey, s Settings) map[int]bool {
	out := map[int]bool{}
	if !k.money() {
		return out
	}
	val, tier := make([]float64, len(routes)), make([]int, len(routes)) // by index into routes, worked out once
	for _, i := range order {
		val[i], tier[i] = k.value(routes[i], s), rankTier(routes[i], s.Vehicle)
	}
	for p, i := range order {
		for _, j := range order[p+1:] {
			if tier[i] != tier[j] {
				continue
			}
			va, vb := val[i], val[j]
			// i is ahead of j; plain ranking would put j first if it is worth
			// more, or, when equal, if it was entered earlier.
			if vb > va || (vb == va && j < i) {
				out[i], out[j] = true, true
			}
		}
	}
	return out
}
