package main

// costSources is shown under the costs fields. The long version, with the
// arithmetic and what is still unverified, is in COSTS.md.
const costSources = `Defaults looked up 2026-10-31 (details and open items: picr/COSTS.md)
  mpg    42        EPA combined, 2013 Prius v. From memory, not re-checked online.
  gas    $4.0896   AAA, avg regular, Washington DC metro area, gasprices.aaa.com/?state=DC
  IRS    $0.76     IRS business rate Jul-Dec 2026, Announcement 2026-11,
                   irs.gov/tax-professionals/standard-mileage-rates
  wear   $0.12     My estimate for a Prius v past 150k miles: AAA 2025 maintenance, repair
                   and tires 11.04 c/mi (new cars) + ~3 c battery reserve; cross-checked with
                   RepairPal $437/yr repairs and YourMechanic $736/yr maintenance (repairpal.com/
                   toyota/prius-v, yourmechanic.com/estimates/toyota/prius-v). Excludes insurance,
                   registration and depreciation. AAA's hybrid figure and battery cost: unverified.
The IRS rate already includes fuel, so net pay uses one basis, never gas on top of it.`
