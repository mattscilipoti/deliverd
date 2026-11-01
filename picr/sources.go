// Where each cost comes from, in detail: costDetail is shown on the costs screen for the cost you
// are on, and only then, so the screen stays short. The long version, with the arithmetic and what
// is still unverified, is in COSTS.md.

package main

import "strings"

const costsMD = "Details and open items: picr/COSTS.md"

// costDetail is the detail for a cost field (0 mpg, 1 gas, 2 IRS rate, 3 wear), or "" for the others.
func (m model) costDetail(field int) string {
	var lines []string
	switch field {
	case 0:
		lines = []string{
			"mpg   Your own average, reported 2026-10-31.",
			"      EPA: fueleconomy.gov, 2013 Toyota Prius v, combined 41 (43 city,",
			"      39 highway; first published as 42), retrieved 2026-11-01.",
		}
	case 1:
		lines = []string{
			"gas   Default: AAA average regular, Washington DC metro area, 2026-10-31,",
			"      gasprices.aaa.com/?state=DC. Replaced by the EIA price (weekly",
			"      regular, your state's PADD region) once fetched, with p or Ctrl+G.",
		}
		if m.settings.GasSource != "" {
			lines = append(lines, "      Fetched: "+m.settings.GasSource+", retrieved "+m.settings.GasFetched.Format(dateFmt)+".",
				"      Source: "+eiaCredit+".")
		}
	case 2:
		lines = []string{
			"IRS   Business rate Jul-Dec 2026, Announcement 2026-11,",
			"      irs.gov/tax-professionals/standard-mileage-rates. It already",
			"      includes fuel, so net pay uses one basis, never gas on top of it.",
		}
	case 3:
		lines = []string{
			"wear  NOT measured: the midpoint of two estimates that disagree, for a",
			"      2013 Prius v past 150k miles (excludes fuel, insurance, registration,",
			"      depreciation): low ~12.6 c: AAA 2025 maint/repair/tires 11.04 c (new",
			"      cars) and a RepairPal $437/yr + YourMechanic $736/yr + tires build-up",
			"      9.2 c, plus battery 2.5 c; high ~23.8 c: AAA's calculator (Vincentric",
			"      data), 2021 Prius, MD, 20k mi/yr, 55% city: maint+repair $4,254/yr =",
			"      21.3 c, plus battery 2.5 c (aaa.com/autorepair/drivingcosts). Battery:",
			"      your quotes, $2,500 OEM / $1,500 third-party. Unverified: what AAA's",
			"      maint+repair line includes. Your service records beat this.",
		}
	default:
		return ""
	}
	lines = append(lines, "      "+costsMD)
	return dimStyle.Render(strings.Join(lines, "\n")) + "\n"
}
