package main

// costSources is shown under the costs fields. The long version, with the
// arithmetic and what is still unverified, is in COSTS.md.
const costSources = `Defaults looked up 2026-10-31 (details and open items: picr/COSTS.md)
  mpg    42        EPA combined, 2013 Prius v. From memory, not re-checked online.
  gas    $4.0896   AAA, avg regular, Washington DC metro area, gasprices.aaa.com/?state=DC
  IRS    $0.76     IRS business rate Jul-Dec 2026, Announcement 2026-11,
                   irs.gov/tax-professionals/standard-mileage-rates
  wear   $0.18     NOT measured: the midpoint of two estimates that disagree, for a 2013 Prius v
                   past 150k miles (excludes fuel, insurance, registration, depreciation):
                   low ~12.6 c: AAA 2025 maint/repair/tires 11.04 c (new cars) and a RepairPal
                   $437/yr + YourMechanic $736/yr + tires build-up 9.2 c, plus battery 2.5 c;
                   high ~23.8 c: a 2021 Prius cost tool you found, $4,254/yr = 21.3 c at 20k mi/yr,
                   plus battery 2.5 c. Battery: your quotes, $2,500 OEM / $1,500 third-party.
                   Unverified: AAA's hybrid figure; the tool's name. Your service records beat this.
The IRS rate already includes fuel, so net pay uses one basis, never gas on top of it.`
