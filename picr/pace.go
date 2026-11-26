// The pace report: picr --pace reads the saved offers and says how many minutes per delivery they show, the fastest
// first, against MinMinutesPerDelivery (warnings.go), the floor under which the pace alert fires. It is the check the
// periodic table's "Pace floor" row points at. It changes nothing: the floor is a constant, so to move it edit it and
// its date (MinMinutesPerDeliveryDate) by hand. The durations are what an offer states, not what was driven, so the
// floor is a typo check on the duration or the count: the offers under it are listed to be judged (a typo to fix, or a
// real pace that says the floor is too high), and no floor is suggested, since the fastest offer may itself be a typo.

package main

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// paceOf is one offer's minutes per delivery, with who and what it was.
type paceOf struct {
	Min        float64
	Vendor     string
	Deliveries int
	Duration   time.Duration
	Set        string // the saved set (file) it is in; with no sets given, empty
	Entry      int    // its number in that set's table when saved, 0 if unknown
}

// PaceReport is minutes per delivery over the saved offers that have a duration and a delivery count.
type PaceReport struct {
	N       int
	Fastest []paceOf  // the few fastest, fastest first
	Pct     []float64 // minutes per delivery at paceCuts
	Below   int       // offers under the floor in force
	Under   []paceOf  // those offers, fastest first, with where each one is saved
}

// paceCuts are the percentiles reported, as a fraction of the offers.
var paceCuts = []float64{0, .01, .05, .10, .25, .50}

// paceFastest is how many of the fastest offers are listed.
const paceFastest = 5

// ComputePace works the report out from offers.
// sets, if not nil, names the set of each route.
func ComputePace(routes []Route, sets []string, floor float64) PaceReport {
	var all []paceOf
	for i, r := range routes {
		if r.Deliveries > 0 && r.Duration > 0 {
			set := ""
			if i < len(sets) {
				set = sets[i]
			}
			all = append(all, paceOf{r.Duration.Minutes() / float64(r.Deliveries), strings.TrimSpace(r.Vendor), r.Deliveries, r.Duration, set, r.Entry})
		}
	}
	sort.SliceStable(all, func(a, b int) bool { return all[a].Min < all[b].Min })
	rep := PaceReport{N: len(all)}
	if len(all) == 0 {
		return rep
	}
	sorted := make([]float64, len(all))
	for i, p := range all {
		sorted[i] = p.Min
		if p.Min < floor {
			rep.Below++
			rep.Under = append(rep.Under, p)
		}
	}
	for _, c := range paceCuts {
		rep.Pct = append(rep.Pct, percentile(sorted, c))
	}
	rep.Fastest = all[:min(paceFastest, len(all))]
	return rep
}

// reportPace prints the report. Nothing is saved.
func reportPace(w io.Writer, rep PaceReport, floor float64, err error) {
	if err != nil {
		fmt.Fprintln(w, "could not read the saved sets:", err)
		return
	}
	if rep.N == 0 {
		fmt.Fprintln(w, "no saved offer has both a duration and a delivery count")
		return
	}
	fmt.Fprintf(w, "minutes per delivery over %d saved offers (duration / deliveries; the offer's own figure, not what was driven)\n", rep.N)
	fmt.Fprint(w, " ")
	for i, c := range paceCuts {
		label := fmt.Sprintf("%.0f%%", c*100)
		if c == 0 {
			label = "fastest"
		} else if c == .50 {
			label = "median"
		}
		fmt.Fprintf(w, " %s %.1f ", label, rep.Pct[i])
		if i < len(paceCuts)-1 {
			fmt.Fprint(w, "·")
		}
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "the %d fastest:\n", len(rep.Fastest))
	for _, p := range rep.Fastest {
		fmt.Fprintf(w, "  %5.1f min each  %d deliveries  %s  %s\n", p.Min, p.Deliveries, vendorName(p.Vendor), where(p))
	}
	fmt.Fprintf(w, "floor in force: %g min (MinMinutesPerDelivery); %d of %d offers are under it\n", floor, rep.Below, rep.N)
	if rep.Below > 0 {
		fmt.Fprintf(w, "the %d under %g min each (the pace alert fires on these), fastest first:\n", rep.Below, floor)
		for _, p := range rep.Under {
			fmt.Fprintf(w, "  %5.1f min each  %d deliveries in %s  %s  %s\n", p.Min, p.Deliveries, FormatDuration(p.Duration), vendorName(p.Vendor), where(p))
		}
		fmt.Fprintln(w, "each is a typo in the duration or count to fix, or a real pace that means the floor is too high (then set MinMinutesPerDelivery in warnings.go and MinMinutesPerDeliveryDate to today)")
	}
}

func vendorName(v string) string {
	if v == "" {
		return "(no vendor)"
	}
	return v
}

// where says which saved set an offer is in, and its entry number there.
func where(p paceOf) string {
	switch {
	case p.Set == "":
		return ""
	case p.Entry > 0:
		return fmt.Sprintf("%s.json #%d", p.Set, p.Entry)
	}
	return p.Set + ".json"
}
