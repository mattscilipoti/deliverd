// A cache of the verdicts of every route and of the order the verdict sort gives them. The verdict of a route needs the
// other offers and the alerts of every route, so working out all of them takes a good part of a second at a hundred routes,
// and the table asks for the ranking dozens of times to draw one screen. The cache is filled once and used until something
// the verdicts depend on changes: the routes, the settings, the filter or the saved offers compared with. "Changes" is found
// by a fingerprint of the routes (fields that alter a verdict or an alert), which costs microseconds, not by tracking edits.
// The cache is a pointer shared by every copy of the model, so a copy made for one key press uses what the last one worked out.

package main

import (
	"math"
	"sort"
)

// verdictCache is filled by model.verdicts.
type verdictCache struct {
	valid    bool
	fp       uint64
	settings Settings
	filter   Filter
	offers   *Route // the first of the saved offers, and how many: a new read gives another slice
	offersN  int
	verdicts map[int]rowVerdict // by index into routes
	order    []int              // the routes that pass the filter, ranked by the verdict and then net $/hr
}

// fingerprint is a hash of everything about the routes that changes a verdict, an alert or the order.
func fingerprint(routes []Route) uint64 {
	h := uint64(14695981039346656037)
	mix := func(x uint64) { h = (h ^ x) * 1099511628211 }
	f := func(v float64) { mix(math.Float64bits(v)) }
	str := func(s string) {
		for i := 0; i < len(s); i++ {
			mix(uint64(s[i]))
		}
		mix(0xff)
	}
	for _, r := range routes {
		f(r.Pay)
		f(r.Miles)
		f(r.HeaviestLb)
		f(r.TotalLb)
		f(r.MaxDimIn)
		f(r.TravelMiles)
		f(r.HomeMiles)
		f(r.Here.FromMiles)
		mix(uint64(r.Duration))
		mix(uint64(r.TravelDuration))
		mix(uint64(r.HomeDuration))
		mix(uint64(r.Here.FromDuration))
		mix(uint64(r.Deliveries))
		mix(uint64(r.Items))
		mix(uint64(r.Fit))
		str(r.FitVehicle)
		if r.MultiPickup {
			mix(1)
		}
		for _, t := range []int64{r.PostedAt.Unix(), r.ClosedAt.Unix(), r.FitConfirmedAt.Unix(), r.BidOfferedAt.Unix(), r.BidAcceptedAt.Unix(), r.BidDeniedAt.Unix()} {
			mix(uint64(t))
		}
		str(r.Vendor)
		str(r.Carrier)
		str(r.Origin)
		str(r.Destination)
		mix(0xfe)
	}
	return h
}

// verdictState returns the cache, filled and current.
func (m model) verdictState() *verdictCache {
	c := m.vcache
	if c == nil { // a model built without newModel (a test): nothing is kept
		c = &verdictCache{}
	}
	fp := fingerprint(m.routes)
	var first *Route
	if len(m.allOffers) > 0 {
		first = &m.allOffers[0]
	}
	if c.valid && c.fp == fp && c.settings == m.settings && c.filter == m.filter && c.offers == first && c.offersN == len(m.allOffers) {
		return c
	}
	base := Ranked(m.routes, SortNetPerHour, m.filter, m.settings)
	kinds := RowAlerts(Warnings(m.routes, base, m.settings))
	verdicts := make(map[int]rowVerdict, len(base))
	for pos, i := range base {
		v, ok := RouteVerdict(m.routes[i], m.routes, m.allOffers, m.settings, kinds[pos+1])
		verdicts[i] = rowVerdict{v, ok}
	}
	order := append([]int(nil), base...)
	rank := func(i int) int { // a route that cannot be rated is under Skip
		if rv := verdicts[i]; rv.ok {
			return int(rv.v)
		}
		return -1
	}
	sort.SliceStable(order, func(a, b int) bool {
		ta, tb := rankTier(m.routes[order[a]], m.settings.Vehicle), rankTier(m.routes[order[b]], m.settings.Vehicle)
		if ta != tb {
			return ta < tb // closed routes and ones that do not fit sink, as in Ranked
		}
		return rank(order[a]) > rank(order[b])
	})
	*c = verdictCache{valid: true, fp: fp, settings: m.settings, filter: m.filter, offers: first, offersN: len(m.allOffers), verdicts: verdicts, order: order}
	return c
}
