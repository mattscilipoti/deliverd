// The net-pay breakdown shown under the table: the working for the highlighted route, line by
// line, on each cost basis.

package main

import (
	"fmt"
	"time"
)

// breakdownRows is how many lines breakdownLines always gives, so the table below
// doesn't move as the highlight changes or the basis does.
const breakdownRows = 8

// breakdownLines shows how a route's pay becomes its net pay and net per hour:
// the miles and time with the travel added, what each mile costs on the chosen
// basis, and the two divisions. The first line is the headline; the rest are
// label, working and amount columns.
func breakdownLines(r Route, s Settings) []string {
	total := s.DrivenMiles(r)
	row := func(label, working, amount string) string {
		return fmt.Sprintf("  %-9s %s %9s", label, padRight(working, 40), amount)
	}
	loss := func(f float64) string { return "-" + money(f) }

	headline := fmt.Sprintf("From %s/hr paid to %s/hr net", money(r.PerHour()), money(s.NetPerHour(r)))
	if !r.PostedAt.IsZero() {
		headline += "  ·  posted " + FormatWhen(r.PostedAt, time.Time{})
	}
	if r.AutoClosed() {
		headline += "  ·  auto-closed at the end of the day"
	} else if r.Closed() {
		headline += "  ·  closed " + FormatWhen(r.ClosedAt, r.PostedAt)
	}
	lines := []string{headline}
	lines = append(lines,
		row("Pay", fmt.Sprintf("%s for %s", money(r.Pay), FormatDuration(r.Duration)), money(r.Pay)),
		row("Driven", fmt.Sprintf("%.1f mi route + %.1f mi travel = %.1f mi", r.Miles, r.TravelMiles, total), ""),
		row("Duration", fmt.Sprintf("%s route + %s travel = %s", FormatDuration(r.Duration), FormatDuration(r.TravelDuration), FormatDuration(r.TotalDuration())), ""),
	)
	if !s.CountsTravel() { // this basis leaves the drive to the pickup out
		lines[len(lines)-2] = row("Driven", fmt.Sprintf("%.1f mi route (travel of %.1f mi not counted)", r.Miles, r.TravelMiles), "")
		lines[len(lines)-1] = row("Duration", fmt.Sprintf("%s route (travel of %s not counted)", FormatDuration(r.Duration), FormatDuration(r.TravelDuration)), "")
	}
	if tm := r.TravelMark(); tm != "" { // looked up: say to what, and from where
		where := r.Origin + " (the city)"
		if tm == ZipMark {
			where = r.Origin + " (the ZIP)"
		}
		if r.TravelTo == TravelToVendor {
			where = r.Vendor
			if r.TravelAddress != "" {
				where += ", " + r.TravelAddress
			}
		}
		if r.TravelFrom != "" {
			where += " from " + r.TravelFrom
		}
		lines = append(lines, row("Travel to", tm+" "+where, ""))
	}
	if h := r.HomeLeg(); h != "" { // the drive home from the destination, not counted in the net
		lines = append(lines, row("Home from", HomeMark+" "+r.Destination+": "+h+" (not counted)", ""))
	}
	switch s.Basis {
	case BasisIRS:
		lines = append(lines,
			row("IRS rate", fmt.Sprintf("%.1f mi × $%.3f/mi", total, s.IRSPerMile), loss(s.IRSCost(total))),
			row("", "(fuel and wear are inside the IRS rate)", ""),
		)
	case BasisGas:
		lines = append(lines,
			row("Gas", fmt.Sprintf("%.1f mi ÷ %g mpg × $%.4f/gal", total, s.MPG, s.GasPerGal), loss(s.GasCost(total))),
			row("", "(wear is not counted on this basis)", ""),
		)
	case BasisAfterTax: // gas and wear share a line, to leave one for the tax and keep the panel's height
		tx := s.Tax(r)
		lines = append(lines,
			row("Gas + wear", fmt.Sprintf("%.1f mi × ($%.3f gas + $%.3f wear)/mi", total, s.GasCost(1), s.WearPerMile), loss(s.Cost(total))),
			row("Tax", fmt.Sprintf("%s profit: SE %s, fed %s, state+county %s", money(tx.Profit), money(tx.SE), money(tx.Fed), money(tx.State+tx.County)), loss(tx.Total())),
		)
	default:
		lines = append(lines,
			row("Gas", fmt.Sprintf("%.1f mi ÷ %g mpg × $%.4f/gal", total, s.MPG, s.GasPerGal), loss(s.GasCost(total))),
			row("Wear", fmt.Sprintf("%.1f mi × $%.3f/mi", total, s.WearPerMile), loss(total*s.WearPerMile)),
		)
	}
	lines = append(lines,
		row("Net pay", fmt.Sprintf("%s - %s", money(r.Pay), money(r.Pay-s.Net(r))), money(s.Net(r))),
		row("Net/hr", fmt.Sprintf("%s ÷ %s", money(s.Net(r)), fmt.Sprintf("%s (%.2f h)", FormatDuration(s.DrivenDuration(r)), s.DrivenDuration(r).Hours())), money(s.NetPerHour(r))),
	)
	return lines
}

func init() {
	if len(breakdownLines(Route{Duration: time.Hour}, Settings{})) != breakdownRows {
		panic("breakdownRows is out of step with breakdownLines")
	}
}
