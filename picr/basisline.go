// The table's Basis line: the cost basis in bold, the miles scope after it in the info blue and in brackets (so
// the two independent choices read as two things), then how net pay is worked out; and the sentence the m key says
// about the scope it switched to.

package main

import (
	"fmt"
	"strings"
)

// basisLineRender is the line under the table title: "Basis(1/4), Vehicle + tax [route only]: pay - gas ...". With
// the "route + from here" miles it also says, in yellow inside the bracket, what is wrong with the highlighted row's
// legs: no Here, not calculated, could not be measured, or stale.
func basisLineRender(m model) string {
	s := m.settings
	n, of := s.Basis.Position()
	_, detail := s.BasisLine()
	detail = strings.TrimSuffix(detail, "; "+s.scopeNote()) // the bracket says it; m says it in words
	scope := infoStyle.Render("[" + s.Scope().String())
	if s.Scope() == MilesHere { // only this basis depends on Here, so only here is it said what is wrong with it
		switch {
		case strings.TrimSpace(m.herePlace) == "":
			scope += warnStyle.Render(" · no Here: travel is not counted (H, l, or type one)")
		case m.herePlaceOf(m.herePlace).Empty(): // Here is Home and there is no Home to be at
			scope += warnStyle.Render(" · Here is Home but no Home is set (g)")
		default:
			if age := m.hereAge(); age > HereOldAfter {
				scope += warnStyle.Render(fmt.Sprintf(" · Here is %s old (H refreshes it)", ageShort(age)))
			}
			if r, ok := m.shownRoute(); ok {
				if note := m.hereNote(r); note != "" {
					scope += warnStyle.Render(" · " + note)
				}
			}
		}
	}
	if p := m.hereProgress(); p != "" {
		scope += warnStyle.Render(" · " + p)
	}
	scope += infoStyle.Render("]")
	return dimStyle.Render(fmt.Sprintf("Basis(%d/%d),", n, of)) + " " + titleStyle.Render(s.Basis.String()) + " " + scope + titleStyle.Render(":") + " " + dimStyle.Render(detail) // the label dim, the basis bold
}

// scopeSentence says what the miles scope counts.
func scopeSentence(s Settings) string {
	switch s.Scope() {
	case MilesFrom:
		return "the route plus the drive from home to the pickup"
	case MilesTo:
		return "the route plus the drive home from the destination"
	case MilesLonger:
		return "the route plus the longer of the drive to the pickup and the drive home"
	case MilesHere:
		return "the route plus the drive from Here to the pickup (Here is set, and every available route is measured from it)"
	}
	return "the route's own miles and time only"
}
