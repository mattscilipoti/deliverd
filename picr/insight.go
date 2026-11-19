// The Analysis tab's text: a few short lines about one route against the other offers, mostly against the offers
// of its vendor and of its carrier, in the routes on screen ("this set") and in every saved offer ("all"). It is
// built on the arithmetic of analysis.go and says nothing it does not have the offers for: a comparison needs
// MinGroupN offers, and a route is never compared with itself.

package main

import (
	"fmt"
	"sort"
	"strings"
)

// InsightGreat is how many net dollars an hour over its median a route must be for the Analysis tab to colour the
// difference as really good (bright green); any gain under it is good (green) and any loss bad (red).
var InsightGreat = 5.0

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
	if t := groupText(inSet, s); t != "" {
		parts = append(parts, "here "+t)
	}
	if t := groupText(inAll, s); t != "" {
		parts = append(parts, "all "+t)
	}
	ref := inAll
	if len(ref) < MinGroupN {
		ref = inSet
	}
	if len(ref) >= MinGroupN {
		parts = append(parts, "this "+signedHr(s.NetPerHour(r)-medianNPH(ref, s)))
	}
	return fmt.Sprintf("%s %s median: %s", label, name, strings.Join(parts, " · "))
}

// RouteInsight is the Analysis tab for route r: one line of advice first (Take, Fair or Skip), then where it stands, how it
// compares with its vendor and its carrier, its length and the hour it was posted. set is the routes on screen and all every saved offer
// (either may be empty). The lines are plain text; the panel dims and wraps them.
func RouteInsight(r Route, set, all []Route, s Settings, b Bands) []string {
	if !usable(r) {
		return []string{"This route needs a pay and a duration to be compared."}
	}
	nph := s.NetPerHour(r)
	setPool, allPool := withoutRoute(set, r), withoutRoute(all, r)
	wide := allPool
	if len(wide) < MinGroupN {
		wide = setPool
	}
	good, rule := GoodLine(append(append([]Route(nil), wide...), r), s)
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
		stand = append(stand, fmt.Sprintf("#%d of %d here", rank, len(setPool)+1))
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
	var advice []string
	vendorGroup := matching(wide, sameVendor)
	switch {
	case nph >= good && (len(vendorGroup) < MinGroupN || nph >= medianNPH(vendorGroup, s)):
		advice = append(advice, "Take: over the good line and at least as good as its vendor usually is.")
	case nph >= good:
		advice = append(advice, "Take, but below what this vendor usually pays.")
	case len(vendorGroup) >= MinGroupN && nph >= medianNPH(vendorGroup, s):
		advice = append(advice, "Fair: under the good line, but better than this vendor usually pays.")
	default:
		advice = append(advice, "Skip unless nothing better turns up: under the good line"+map[bool]string{true: " and below its vendor's usual", false: ""}[len(vendorGroup) >= MinGroupN && nph < medianNPH(vendorGroup, s)])
	}
	return append(advice, out...)
}
