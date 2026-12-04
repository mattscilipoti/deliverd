// The Analysis tab's text: a few short lines about one route against the other offers, mostly against the offers
// of its vendor and of its carrier, in the routes on screen ("this set") and in every saved offer ("all"). It is
// built on the arithmetic of analysis.go and says nothing it does not have the offers for: a comparison needs
// MinGroupN offers, and a route is never compared with itself.

package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// InsightGreat is how many net dollars an hour over its median a route must be for the Analysis tab to colour the
// difference as really good (bright green); any gain under it is good (green) and any loss bad (red).
var InsightGreat = 5.0

// FairLowShare and FairDelta set where Fair ends and Skip begins. Fair is "not materially under what is usual": a route is
// Skip only when it is under both the lower quartile (the bottom quarter) of the offers it is compared with and under their
// median by at least FairDelta net dollars an hour, so a route a few cents under the middle is never a Skip. The quartile is
// the usual statistician's "unusually low" cut that the table's middle-half row already shows; FairDelta ($1/hr, half
// LengthEdge) is the smallest difference worth acting on.
var (
	FairLowShare = 0.25
	FairDelta    = 1.0
)

// withoutRoute is the offers other than r (an offer entered twice counts as r).
func withoutRoute(pool []Route, r Route) []Route {
	var out []Route
	for _, x := range pool {
		if !usable(x) || sameOffer(x, r) {
			continue
		}
		out = append(out, x)
	}
	return out
}

// matching is the offers for which keep is true.
func matching(pool []Route, keep func(Route) bool) []Route {
	var out []Route
	for _, x := range pool {
		if keep(x) {
			out = append(out, x)
		}
	}
	return out
}

func medianNPH(pool []Route, s Settings) float64 { return median(netPerHours(pool, s)) }

// shareBelow is the share of the offers whose net $/hr is under nph (0 for none).
func shareBelow(pool []Route, s Settings, nph float64) float64 {
	if len(pool) == 0 {
		return 0
	}
	n := 0
	for _, x := range pool {
		if s.NetPerHour(x) < nph {
			n++
		}
	}
	return float64(n) / float64(len(pool))
}

// DeltaMark stands for "this route against the median" in the Analysis tab: "Δ +$13.83/hr".
const DeltaMark = "Δ"

func signedHr(f float64) string {
	if f < 0 {
		return "-" + perHour(-f)
	}
	return "+" + perHour(f)
}

// groupText is a group's median net $/hr and how many offers it is over: "$14.93/hr (26)", with "few" added under
// MinGroupN, and "" for an empty one.
func groupText(pool []Route, s Settings) string {
	if len(pool) == 0 {
		return ""
	}
	text := fmt.Sprintf("%s (%d", perHour(medianNPH(pool, s)), len(pool))
	if len(pool) < MinGroupN {
		text += ", few"
	}
	return text + ")"
}

// vsLine is one short line comparing r with the offers sharing a name on one field (its vendor, its carrier): the
// median net $/hr of the group in this set and in all saved offers, and how far r is from the wider median that has
// enough offers behind it.
func vsLine(label, name string, r Route, setPool, allPool []Route, s Settings, same func(Route) bool) string {
	if strings.TrimSpace(name) == "" {
		return ""
	}
	inSet, inAll := matching(setPool, same), matching(allPool, same)
	if len(inSet) == 0 && len(inAll) == 0 {
		return fmt.Sprintf("%s %s: no other offers to compare with", label, name)
	}
	var parts []string
	ref := inAll
	if len(ref) < MinGroupN {
		ref = inSet
	}
	if len(ref) >= MinGroupN { // the difference first: how far this route is from the wider median
		parts = append(parts, DeltaMark+" "+signedHr(s.NetPerHour(r)-medianNPH(ref, s)))
	}
	if t := groupText(inSet, s); t != "" {
		parts = append(parts, "here "+t)
	}
	if t := groupText(inAll, s); t != "" {
		parts = append(parts, "all "+t)
	}
	return fmt.Sprintf("%s %s median: %s", label, name, strings.Join(parts, " · "))
}

// insightPools is what the advice and the lines are worked out from: the route's net $/hr, the other offers in this set and
// in all saved offers (never the route itself), the pool compared with (all if it has MinGroupN offers, else this set),
// and the good line over that pool with the route in it.
func insightPools(r Route, set, all []Route, s Settings) (nph float64, setPool, allPool, wide []Route, good float64, rule string) {
	nph = s.NetPerHour(r)
	setPool, allPool = withoutRoute(set, r), withoutRoute(all, r)
	wide = allPool
	if len(wide) < MinGroupN {
		wide = setPool
	}
	good, rule = GoodLine(append(append([]Route(nil), wide...), r), s)
	return nph, setPool, allPool, wide, good, rule
}

// RouteAdvice is the RowAdvice for a route against the offers, for the Analysis tab's alerts line; ok is false for a route that
// cannot be rated.
func RouteAdvice(r Route, set, all []Route, s Settings, kinds []AlertKind) (RowAdvice, bool) {
	if !usable(r) {
		return RowAdvice{}, false
	}
	nph, _, _, wide, good, _ := insightPools(r, set, all, s)
	sameVendor := func(x Route) bool { return strings.EqualFold(strings.TrimSpace(x.Vendor), strings.TrimSpace(r.Vendor)) }
	return adviceFor(r, nph, good, matching(wide, sameVendor), wide, s, kinds), true
}

// RouteVerdict is only the verdict of RouteInsight's first line, for the table's advice column; ok is false for a route
// that cannot be rated (no pay or time).
func RouteVerdict(r Route, set, all []Route, s Settings, kinds []AlertKind) (v verdict, ok bool) {
	if !usable(r) {
		return verdictSkip, false
	}
	nph, _, _, wide, good, _ := insightPools(r, set, all, s)
	sameVendor := func(x Route) bool { return strings.EqualFold(strings.TrimSpace(x.Vendor), strings.TrimSpace(r.Vendor)) }
	return adviceFor(r, nph, good, matching(wide, sameVendor), wide, s, kinds).V, true
}

// RouteInsight is the Analysis tab for route r: one line of advice first (Take, Fair or Skip), then where it stands, how it
// compares with its vendor and its carrier, its length and the hour it was posted. kinds are the route's alerts on screen,
// which can stop or lower the advice. set is the routes on screen and all every saved offer
// (either may be empty). The lines are plain text; the panel dims and wraps them.
func RouteInsight(r Route, set, all []Route, s Settings, b Bands, kinds []AlertKind) []string {
	if !usable(r) {
		return []string{"This route needs a pay and a duration to be compared."}
	}
	nph, setPool, allPool, wide, good, rule := insightPools(r, set, all, s)
	if strings.Contains(rule, "top quarter") {
		rule = "top quarter" // the screen's longer wording would wrap the line
	}
	var out []string

	// Where it stands.
	stand := []string{fmt.Sprintf("Net %s", perHour(nph))}
	if len(setPool) > 0 {
		rank := 1
		for _, x := range setPool {
			if s.NetPerHour(x) > nph {
				rank++
			}
		}
		stand = append(stand, fmt.Sprintf("net #%d of %d here", rank, len(setPool)+1)) // "net": the table may be ranked by the verdict, so this is not its row number
	}
	if len(allPool) >= MinGroupN {
		stand = append(stand, fmt.Sprintf("beats %s of %d saved", Pct(shareBelow(allPool, s, nph)), len(allPool)))
	}
	verdict := "under"
	if nph >= good {
		verdict = "over"
	}
	out = append(out, strings.Join(stand, " · ")+fmt.Sprintf(" · %s the good line %s (%s)", verdict, perHour(good), rule))

	// Against its vendor and its carrier.
	sameVendor := func(x Route) bool { return strings.EqualFold(strings.TrimSpace(x.Vendor), strings.TrimSpace(r.Vendor)) }
	sameCarrier := func(x Route) bool {
		return strings.EqualFold(strings.TrimSpace(x.Carrier), strings.TrimSpace(r.Carrier))
	}
	vendorLine := vsLine("Vendor", strings.TrimSpace(r.Vendor), r, setPool, allPool, s, sameVendor)
	carrierLine := vsLine("Carrier", strings.TrimSpace(r.Carrier), r, setPool, allPool, s, sameCarrier)
	for _, l := range []string{vendorLine, carrierLine} {
		if l != "" {
			out = append(out, l)
		}
	}

	// Its length, for its vendor if there are offers enough, else for all.
	labels := b.labels()
	band := b.of(r)
	lengthPool, whose := matching(wide, sameVendor), "its vendor's"
	if strings.TrimSpace(r.Vendor) == "" || len(lengthPool) < 2*MinGroupN {
		lengthPool, whose = wide, "all"
	}
	if in := matching(lengthPool, func(x Route) bool { return b.of(x) == band }); len(in) >= MinGroupN {
		line := fmt.Sprintf("Length %s, %s offers: %s", labels[band], whose, groupText(in, s))
		type bandMedian struct {
			label string
			med   float64
			n     int
		}
		var best []bandMedian
		for i := range labels {
			if g := matching(lengthPool, func(x Route) bool { return b.of(x) == i }); len(g) >= MinGroupN {
				best = append(best, bandMedian{labels[i], medianNPH(g, s), len(g)})
			}
		}
		sort.Slice(best, func(i, j int) bool { return best[i].med > best[j].med })
		if len(best) > 1 && best[0].label != labels[band] && best[0].med-medianNPH(in, s) >= LengthEdge {
			line += fmt.Sprintf(" · better at %s: %s (%d)", best[0].label, perHour(best[0].med), best[0].n)
		}
		out = append(out, line)
	}

	// The hour it was posted.
	if !r.PostedAt.IsZero() {
		hour := r.PostedAt.Local().Hour()
		at := func(x Route) bool { return !x.PostedAt.IsZero() && x.PostedAt.Local().Hour() == hour }
		if in := matching(wide, at); len(in) >= MinGroupN {
			goodN := 0
			for _, x := range in {
				if s.NetPerHour(x) >= good {
					goodN++
				}
			}
			out = append(out, fmt.Sprintf("Posted around %s: %s · %d of %d good", hourLabel(hour), groupText(in, s), goodN, len(in)))
		}
	}

	// One line of advice, which goes first: the conclusion, then what it rests on.
	adv := adviceFor(r, nph, good, matching(wide, sameVendor), wide, s, kinds)
	advice := []string{adv.V.String() + ": " + adv.Text}
	if line := driveChangedVerdict(r, adv.V, set, all, s, kinds); line != "" {
		advice = append(advice, line) // right under the verdict it explains
	}
	return append(advice, out...)
}

// driveChangedVerdict says, for a route measured from Here, when the drive moved its verdict: "Lowered from Take to
// Fair by the drive from Here (6h:40m 400mi): net $12.67/hr, was $209.04/hr". It is "" when the drive did not change
// it, when the miles are not route + from here, or when the route has no good measurement. The verdict without the
// drive is worked out the same way as with it, with the travel alert (which the drive causes) left out.
func driveChangedVerdict(r Route, with verdict, set, all []Route, s Settings, kinds []AlertKind) string {
	if s.Scope() != MilesHere || !r.Here.Calculated() || r.Here.FromErr != "" || r.Here.FromMiles == 0 && r.Here.FromDuration == 0 {
		return ""
	}
	without := r
	without.Here = HereLegs{}
	var others []AlertKind
	for _, k := range kinds {
		if k != AlertTravel {
			others = append(others, k)
		}
	}
	was, ok := RouteVerdict(without, set, all, s, others)
	if !ok || was == with {
		return ""
	}
	word := "Lowered"
	if with > was {
		word = "Raised"
	}
	return fmt.Sprintf("%s from %s to %s by the drive from Here (%s): net %s, was %s", word, was, with, hereCompact(r.Here), perHour(s.NetPerHour(r)), perHour(s.NetPerHour(without)))
}

// verdict is how good a route is to take; the numbers are its order.
type verdict int

const (
	verdictSkip verdict = iota
	verdictFair
	verdictTake
)

func (v verdict) String() string { return [...]string{"Skip", "Fair", "Take"}[v] }

// RowAdvice is the verdict of a route, the short reason for it, and the alerts that changed it, so the Analysis tab can show the
// reason on its first line and the alerts on the line under it.
type RowAdvice struct {
	V      verdict
	Text   string   // the first line after the word: "over the good line · lowered by alerts"
	Stops  []string // the alerts that stopped it (Skip whatever the money)
	Lowers []string // the alerts that lowered it one step
	Notes  []string // the alerts that are only noted
}

// adviceFor works out the RowAdvice. The money decides the start: Take over the good line; Fair when it is under that but not
// materially under what is usual (see FairLowShare and FairDelta), for its vendor if there are MinGroupN offers of it,
// else for all offers, else over NetPerHourWarn; else Skip. The alerts then change it:
//   - stops, Skip whatever the money: it does not fit; its details do not add up;
//   - lowers it one step (once, however many): the fit is not known (until confirmed), the fit contradicts the load, many
//     deliveries, travel keeping under half the pay, net pay under NetPerHourBad, an item over RedHeavyLb;
//   - only noted: a tight fit, pay far above the others, an implausible speed or pace, a heavy item, missing info.
//
// The money reason is not an alert (it is relative to the other offers, which an alert is not), so it stays in Text.
func adviceFor(r Route, nph, good float64, vendorGroup, wide []Route, s Settings, kinds []AlertKind) RowAdvice {
	r = r.ForVehicle(s.Vehicle)
	ref, refName := vendorGroup, "its vendor's"
	if len(ref) < MinGroupN {
		ref, refName = wide, "all"
	}
	boundary, low := NetPerHourWarn, "over the "+perHour(NetPerHourWarn)+" minimum"
	if len(ref) >= MinGroupN {
		vals := netPerHours(ref, s)
		sort.Float64s(vals)
		boundary = math.Min(percentile(vals, FairLowShare), median(vals)-FairDelta)
		low = fmt.Sprintf("over %s, the low end of %s offers", perHour(boundary), refName)
	}
	v, reason := verdictSkip, fmt.Sprintf("under the good line and under %s", strings.Replace(low, "over ", "", 1))
	switch {
	case nph >= good:
		v, reason = verdictTake, "over the good line"
	case nph >= boundary:
		v, reason = verdictFair, "under the good line, but "+low
	}

	adv := RowAdvice{}
	for _, c := range []struct {
		kind AlertKind
		on   bool
		list *[]string
		text string
	}{
		{AlertNoFit, true, &adv.Stops, "does not fit"},
		{AlertInconsistent, true, &adv.Stops, "details do not add up"},
		{AlertFitUnsure, !r.FitConfirmed(), &adv.Lowers, "fit not known"},
		{AlertFit, true, &adv.Lowers, "fit contradicts the load"},
		{AlertMany, true, &adv.Lowers, "many deliveries"},
		{AlertTravel, s.TravelKept(r) < TravelBadKept, &adv.Lowers, "travel eats the pay"},
		{AlertLowNet, nph < NetPerHourBad, &adv.Lowers, "net under " + perHour(NetPerHourBad)},
		{AlertHeavy, r.VeryHeavy(), &adv.Lowers, fmt.Sprintf("an item over %g lb", RedHeavyLb)},
		{AlertTight, !r.FitConfirmed(), &adv.Notes, "tight fit"},
		{AlertOutlier, true, &adv.Notes, "pay far above the others"},
		{AlertSpeed, true, &adv.Notes, "speed"},
		{AlertPace, true, &adv.Notes, "pace"},
		{AlertHeavy, !r.VeryHeavy(), &adv.Notes, "heavy item"},
		{AlertRequired, true, &adv.Notes, "missing info"},
		{AlertMissing, true, &adv.Notes, "missing info"},
	} {
		if c.on && hasKind(kinds, c.kind) && !hasText(*c.list, c.text) {
			*c.list = append(*c.list, c.text)
		}
	}
	switch {
	case len(adv.Stops) > 0:
		v, reason = verdictSkip, "stopped by alerts"
	case len(adv.Lowers) > 0 && v > verdictSkip:
		v--
		reason += " · lowered by alerts"
	}
	adv.V, adv.Text = v, reason
	return adv
}

func hasText(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
