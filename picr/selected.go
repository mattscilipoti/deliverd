package main

import (
	"fmt"
	"strings"

	"github.com/mattn/go-runewidth"
)

// selectedLines describes the highlighted route in two lines, for the panel above the table.
// The first is the route: its rank, where it goes and what it pays. The second is everything the
// columns leave out or squeeze: the fit, the pickups, the optional details, the travel and what
// the route nets once the travel is counted. Only what was entered is mentioned.
func selectedLines(r Route, s Settings, rank int) (summary, detail string) {
	where := "no start or end given"
	switch start, end := displayPlace(r.Start), displayPlace(r.End); {
	case start != "" && end != "":
		where = start + " → " + end
	case start != "":
		where = "from " + start
	case end != "":
		where = "to " + end
	}
	summary = fmt.Sprintf("#%d  %s  ·  %s, %.1f mi, %s, %s", rank, where, money(r.Pay), r.Miles,
		FormatDuration(r.Duration), plural(r.Deliveries, "delivery", "deliveries"))

	var parts []string
	switch r.Fit {
	case FitEasy:
		parts = append(parts, "easy fit")
	case FitTight:
		parts = append(parts, "tight fit")
	case FitNo:
		parts = append(parts, "does not fit")
	}
	if r.MultiPickup {
		parts = append(parts, "multi-pickup")
	}
	if r.Items > 0 {
		parts = append(parts, plural(r.Items, "item", "items"))
	}
	if r.HeaviestLb > 0 {
		parts = append(parts, fmt.Sprintf("heaviest %g lb", r.HeaviestLb))
	}
	if r.TotalLb > 0 {
		parts = append(parts, fmt.Sprintf("%g lb in all", r.TotalLb))
	}
	if r.MaxDimIn > 0 {
		parts = append(parts, fmt.Sprintf("longest %g in", r.MaxDimIn))
	}
	net := fmt.Sprintf("net %s, %s/hr", money(s.Net(r)), money(s.NetPerHour(r)))
	if r.TravelMiles > 0 || r.TravelTime > 0 {
		var t []string
		if r.TravelMiles > 0 {
			t = append(t, fmt.Sprintf("%g mi", r.TravelMiles))
		}
		if r.TravelTime > 0 {
			t = append(t, FormatDuration(r.TravelTime))
		}
		parts = append(parts, fmt.Sprintf("travel %s keeps %.0f%% of the pay", strings.Join(t, ", "), r.TravelKept()*100))
		net += " with the travel"
	}
	parts = append(parts, net)
	return summary, strings.Join(parts, "  ·  ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// clipLine cuts s to fit a terminal w cells wide, with an ellipsis, so the panel never wraps and
// pushes the table down. A width of 0 (not known yet) leaves it alone; the last column is left free.
func clipLine(s string, w int) string {
	if w <= 1 || runewidth.StringWidth(s) < w {
		return s
	}
	return runewidth.Truncate(s, w-1, "…")
}
