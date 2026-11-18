// The table's Basis line: the cost basis in bold, the miles scope after it in the info blue and in brackets (so
// the two independent choices read as two things), then how net pay is worked out; and the sentence the m key says
// about the scope it switched to.

package main

import (
	"fmt"
	"strings"
)

// basisLineRender is the line under the table title: "Basis(1/4), Vehicle + tax [route only]: pay - gas ...".
func basisLineRender(s Settings) string {
	n, of := s.Basis.Position()
	_, detail := s.BasisLine()
	detail = strings.TrimSuffix(detail, "; "+s.scopeNote()) // the bracket says it; m says it in words
	return titleStyle.Render(fmt.Sprintf("Basis(%d/%d), %s ", n, of, s.Basis)) + infoStyle.Render("["+s.Scope().String()+"]") + titleStyle.Render(":") + " " + dimStyle.Render(detail)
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
	}
	return "the route's own miles and time only"
}
