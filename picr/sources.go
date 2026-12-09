// Where each cost comes from, in detail: costDetail is shown on the costs screen for the cost you
// are on, and only then, so the screen stays short. The long version, with the arithmetic and what
// is still unverified, is in COSTS.md.

package main

import (
	"fmt"
	"strings"
)

const costsMD = "Details and open items: picr/COSTS.md"

// HintLabel starts the costs screen's hint area, in the text colour; the content after it is in the hint colour,
// with the field's name in bold.
const HintLabel = "Hint"

// hintNameWidth is the room for the field's name in the hint area, so the content lines up.
const hintNameWidth = 8

// hintWidth is how wide the whole hint area may be.
const hintWidth = 80

// costDetail is the hint for the field the costs screen is on: the cost fields (0 mpg, 1 gas, 2 IRS rate, 3 wear)
// say where the number comes from, the home fields (4 state, 5 city, 6 ZIP, 7 address) what each is for and how
// it is used; "" for the others.
func (m model) costDetail(field int) string {
	var name string
	var paras []string
	switch field {
	case 0:
		name = "mpg"
		paras = []string{"Your own average, reported 2026-10-31. EPA: fueleconomy.gov, 2013 Toyota Prius v, combined 41 (43 city, 39 highway; first published as 42), retrieved 2026-11-01."}
	case 1:
		name = "gas"
		text := "Default: AAA average regular, Washington DC metro area, 2026-10-31, gasprices.aaa.com/?state=DC. Replaced by the EIA price (weekly regular, your state's PADD region) once fetched, with p or Ctrl+G."
		if m.settings.GasSource != "" {
			text += " Fetched: " + m.settings.GasSource + ", retrieved " + m.settings.GasFetched.Format(dateFmt) + ". Source: " + eiaCredit + "."
		}
		paras = []string{text}
	case 2:
		name = "IRS"
		paras = []string{"Business rate Jul-Dec 2026, Announcement 2026-11, irs.gov/tax-professionals/standard-mileage-rates. It already includes fuel, so net pay uses one basis, never gas on top of it."}
	case 3:
		name = "wear"
		paras = []string{"NOT measured: the midpoint of two estimates that disagree, for a 2013 Prius v past 150k miles (excludes fuel, insurance, registration, depreciation): low ~12.6 c: AAA 2025 maint/repair/tires 11.04 c (new cars) and a RepairPal $437/yr + YourMechanic $736/yr + tires build-up 9.2 c, plus battery 2.5 c; high ~23.8 c: AAA's calculator (Vincentric data), 2021 Prius, MD, 20k mi/yr, 55% city: maint+repair $4,254/yr = 21.3 c, plus battery 2.5 c (aaa.com/autorepair/drivingcosts). Battery: your quotes, $2,500 OEM / $1,500 third-party. Unverified: what AAA's maint+repair line includes. Your service records beat this."}
	case 4:
		name = "state"
		paras = []string{"Your home state. Fills in the state of places you type without one (Bowie becomes Bowie, MD), is left out of route names, and picks the EIA gas-price region. Used on this computer only."}
	case 5:
		name = "city"
		paras = []string{"Where travel starts, with the state: Glen Burnie, MD. Looked up on OpenStreetMap (the city is sent there). The smallest of your address, ZIP and city that the map finds is used as home, and the lookup below marks it. From home and To home are road miles from that point (OSRM)."}
	case 6:
		name = "ZIP"
		paras = []string{"Where travel starts, five digits. Looked up offline in the Census ZIP table (its centre), so nothing is sent. Used when it is a smaller area than the city (a ZIP beats a big city; a city beats a big rural ZIP)."}
	case 7:
		name = "address"
		paras = []string{"The exact start: a street address like 123 Main St (the city, state and ZIP above supply the rest). Looked up on OpenStreetMap (sent there): first with the city and ZIP, then with the state and ZIP alone. A found address is the smallest area, so it beats the ZIP and city and makes From home and To home exact; if it is not found, home stays the ZIP or city."}
	case 8:
		name = "fed %"
		paras = []string{"Federal income tax rate on the next dollars you earn: 12% is the bracket for a married couple filing jointly with $24,801 to $100,800 of taxable income in 2026 (Rev. Proc. 2025-32, read 2026-11-16 on NerdWallet and Pennycalc; the IRS rates page still showed 2025: irs.gov/filing/federal-income-tax-rates-and-brackets). Tax is worked out on the pay less the IRS mileage deduction, less half the self-employment tax and a 20% business-income deduction. Used by the after-tax basis (x) and the analysis screen."}
	case 9:
		name = "state %"
		paras = []string{"Maryland income tax rate: 4.75% is its bracket from $3,000 of taxable income (to $100,000 single; the $150,000 joint limit is not read from a document), from the Comptroller's 2026 withholding memo, marylandcomptroller.gov, read 2026-11-16."}
	case 10:
		name = "county %"
		paras = []string{"Anne Arundel County income tax: 2.70% of Maryland taxable income up to $75,000 (joint; $50,000 single), 2.94% from there to $480,000, 3.20% above (Comptroller of Maryland Tax Alert, revised 2025-12-22; DLS Local Income Tax Rates 2026). Change it to your county's rate if you move."}
	case 11:
		name = "target"
		paras = []string{"The net $/hr you call a good job, on the basis chosen with x. The analysis screen takes jobs at or above it as good. Blank: the top quarter of the offers counts as good."}
	default:
		return ""
	}
	if field >= 8 && field <= 10 {
		paras = append(paras, "Not tax advice: a planning estimate that uses marginal rates and ignores the standard deduction and credits.")
	}
	if field <= 3 {
		paras = append(paras, costsMD)
	}
	return hintArea(name, paras)
}

// hintArea draws a hint: the label in the text colour, then the content in the hint colour with the field's name
// in bold, each paragraph wrapped so the content lines up under itself and the whole stays within hintWidth.
func hintArea(name string, paras []string) string {
	indent := len(HintLabel) + 2 + hintNameWidth
	pad := strings.Repeat(" ", indent)
	var b strings.Builder
	for pi, para := range paras {
		for li, line := range wrapWords(para, hintWidth-indent) {
			switch {
			case pi == 0 && li == 0:
				b.WriteString(HintLabel + "  " + hintStyle.Bold(true).Render(fmt.Sprintf("%-*s", hintNameWidth, name)) + hintStyle.Render(line))
			default:
				b.WriteString(pad + hintStyle.Render(line))
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// wrapWords breaks text into lines of at most width cells, at spaces.
func wrapWords(text string, width int) []string {
	var lines []string
	line := ""
	for _, w := range strings.Fields(text) {
		switch {
		case line == "":
			line = w
		case len(line)+1+len(w) <= width:
			line += " " + w
		default:
			lines = append(lines, line)
			line = w
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}
