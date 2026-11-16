// Tax on gig pay, for the after-tax basis and the analysis screen: what a route's pay owes in
// self-employment tax, federal income tax and Maryland state and county income tax, as a marginal
// estimate. The rates are settings (the costs screen); the constants below are the rules that change
// only by law, each with its source. Sources, dates and open items are in COSTS.md, and tax_check.go
// checks the source pages for changes (the periodic table's tax rows).
//
// This is a planning estimate for choosing jobs, not a tax return: it treats each route's profit as the
// next dollars on top of your other income, so it uses marginal rates, and it ignores the Social Security
// wage base, the standard deduction and credits.

package main

import "time"

// The rates the tax settings start from. Defaults are for a married couple filing jointly in the 12%
// federal bracket, living in Anne Arundel County, MD, as the user chose on 2026-11-16.
const (
	// DefaultFedRate: the 12% bracket. 2026 married-filing-jointly range $24,801 to $100,800 of taxable
	// income (Rev. Proc. 2025-32, as reported by NerdWallet, Pennycalc and others; the IRS rates page still
	// showed the 2025 tables, 12% up to $96,950, when read on 2026-11-16).
	DefaultFedRate = 0.12
	// DefaultStateRate: Maryland's 4.75% bracket (taxable income from $3,000; to $100,000 single, joint
	// upper limit $150,000 not read in a document). Comptroller of Maryland 2026 withholding memo,
	// marylandcomptroller.gov, read 2026-11-16 for single filers.
	DefaultStateRate = 0.0475
	// DefaultCountyRate: Anne Arundel County's lowest bracket, 2.70% of Maryland taxable income up to $75,000
	// joint ($50,000 single); 2.94% from there to $480,000 joint; 3.20% above. Comptroller of Maryland Tax
	// Alert, revised 2025-12-22 (read 2026-11-16), and DLS "Local Income Tax Rates in Maryland" 2026.
	DefaultCountyRate = 0.027
)

// The rules that change only by law.
const (
	// SERate is the self-employment tax: 12.4% Social Security + 2.9% Medicare (IRC section 1401, Schedule SE).
	SERate = 0.153
	// SEBase is the share of profit self-employment tax is charged on (Schedule SE: 92.35%).
	SEBase = 0.9235
	// QBIShare is the share of profit the qualified business income deduction takes off the federal tax
	// (IRC section 199A, 20%); not re-verified for 2026.
	QBIShare = 0.20
)

// TaxRulesDate is when the rules above and the defaults were last read from their sources.
var TaxRulesDate = time.Date(2026, time.November, 16, 0, 0, 0, 0, time.UTC)

// TaxBreakdown is the tax a route's pay owes, by part, so the screens can show where the number comes from.
type TaxBreakdown struct {
	Pay       float64 // the route's pay
	Deduction float64 // the IRS standard mileage deduction on the route's own miles
	Profit    float64 // Pay less Deduction: what is taxed (0 if the deduction is more than the pay)
	SE        float64 // self-employment tax
	Fed       float64 // federal income tax, after the half of SE tax that is deductible and the QBI deduction
	State     float64 // Maryland income tax
	County    float64 // county income tax
}

// Total is all four taxes.
func (t TaxBreakdown) Total() float64 { return t.SE + t.Fed + t.State + t.County }

// Rate is the tax as a share of the pay (0 when there is no pay).
func (t TaxBreakdown) Rate() float64 {
	if t.Pay <= 0 {
		return 0
	}
	return t.Total() / t.Pay
}

// Tax is the tax the route's pay owes: the pay less the IRS mileage deduction on the route's miles is the
// profit; self-employment tax is SERate on SEBase of it; income tax is each rate on the profit less half
// the self-employment tax, and the federal one also less the QBI deduction. The travel to the pickup is
// left out of the deduction, as the route-only bases leave it out of the cost.
func (s Settings) Tax(r Route) TaxBreakdown {
	t := TaxBreakdown{Pay: r.Pay, Deduction: r.Miles * s.IRSPerMile}
	t.Profit = max(r.Pay-t.Deduction, 0)
	if t.Profit == 0 {
		return t
	}
	t.SE = t.Profit * SEBase * SERate
	income := t.Profit - t.SE/2
	t.Fed = income * (1 - QBIShare) * s.FedRate
	t.State = income * s.StateRate
	t.County = income * s.CountyRate
	return t
}
