# Where picr's cost numbers come from

Defaults looked up **2026-10-31**. picr warns when saved costs are over `CostsStaleMonths` (3) old. Re-check this list then. Pages marked "ask the user" could not be read by a fetch tool; the user can open them and read the figure.

| Number | Default | Source | Refresh by |
|---|---|---|---|
| Gas price | $4.0896/gal | AAA, average regular, **Washington (entire metro area)** row at <https://gasprices.aaa.com/?state=DC>. DC alone was $4.2824 the same day. | Fetch the page; it works. |
| Gas price, **EIA** (since 2026-11-01) | fetched | The U.S. Energy Information Administration's weekly regular-gasoline average for the **PADD region** of the home state (Maryland: PADD 1B), via its open data API with a free key in `EIA_API_KEY`. `p` fetches it; with a key, picr also refreshes it at startup once a week. | The user's first fetch gave **$4.25/gal, PADD 1B, week of 2026-10-26**, against the AAA Washington-metro default of $4.09 on 2026-10-31. A regional average is not a local price: the user's own station may differ. The AAA figure stays the default when there is no key or no fetch. If you type a price, the EIA price is kept beside it for comparison. |
| IRS rate | $0.76/mi | IRS business standard mileage rate, July 1 - Dec 31 2026, [Announcement 2026-11](https://www.irs.gov/tax-professionals/standard-mileage-rates). It was 72.5¢ for Jan - Jun (Notice 2026-10). The July raise was attributed to fuel prices. | The rate is reset each January and sometimes mid-year. Check the IRS page. I confirmed 76¢ through search summaries of IRS pages, not by reading the page itself. |
| MPG | 41 | The user's own average, reported 2026-10-31. **EPA:** [fueleconomy.gov](https://fueleconomy.gov/feg/byclass/Midsize_Station_Wagons2013.shtml) lists the 2013 Prius v at **41 combined** (43 city / 39 highway), read 2026-11-01. Earlier, from memory, this file said 42 (44/40); a search snippet of a DOE page ("Fact #765", not fetchable on 2026-11-01) and several review sites also give 42/44/40, so 42 looks like the rating as first published. The user's 41 matches the current EPA listing. | Ask the user for their current average. |
| Wear | $0.18/mi | **Not measured: the midpoint of two disagreeing estimates.** See below. | The user's own service records beat all of this. |

## How the $0.18/mile wear default was built

For a 2013 Prius v past 150,000 miles: maintenance, repairs, tires and a hybrid battery reserve. It leaves out fuel (counted separately), insurance and registration (fixed costs that don't change with the route) and depreciation.

Two estimates disagree, and the user asked to **split the difference** (their rule: average conflicting sources after discarding crazy outliers; neither seemed crazy), so the default is their midpoint. All figures are cents per mile.

**Battery reserve (both estimates), 2.5¢:** the user's quotes are $2,500 OEM and $1,500 third-party. I used OEM, spread over an assumed ~100,000 more miles ($1,500 would be 1.5¢). The life is a guess.

**Low estimate, about 12.6¢:**
- AAA's 2025 *Your Driving Costs* puts maintenance, repair and tires at **11.04¢**, a weighted average across vehicle categories for **new** cars over five years and 75,000 miles. An older car costs more to repair; a Prius spends less on brakes. + 2.5¢ battery = 13.5¢.
- Build-up at 15,000 mi/yr: [RepairPal](https://www.repairpal.com/toyota/prius-v) $437/yr repairs (2.9¢) + [YourMechanic](https://YourMechanic.com/estimates/toyota/prius-v) $736/yr maintenance (4.9¢, may overlap the repairs figure) + tires about $650 a set per 45,000 miles (1.4¢, **my assumption**) = 9.2¢. + 2.5¢ battery = 11.7¢.
- Average of those two: **about 12.6¢**.

**High estimate, about 23.8¢:** the user found [AAA's Your Driving Costs calculator page](https://www.aaa.com/autorepair/drivingcosts/MD-U-2021/Toyota/Prius/LE%204D%20Hatchback/prime/at-20000-miles/on-55-city) for a **2021** Toyota Prius (Maryland, MSRP $25,735, 20,000 miles a year per the URL, 55% city). The page, read directly on 2026-10-31, gives per year: fuel $1,716.80, Maintenance/Repair $4,254.40, depreciation $2,535.40, insurance $1,113.60, fees & taxes $416.00, finance $640.00; total $10,676.20 a year, $0.53/mile, $53,381 over five years. Data is from Vincentric, "as is". Maintenance and repair are **one combined line**, and the page does not say what it includes (no split for tires, repairs or a warranty). At 20,000 mi/yr that line is **21.3¢/mi**. + 2.5¢ battery (assuming the line excludes it) = 23.8¢. The user expects a 2013 to run somewhat higher.

This is AAA's own calculator, but its figure is nearly twice AAA's 11.04¢ category average and many times RepairPal's repair figure. AAA's category study says its maintenance/repair/tires figure includes a *comprehensive extended warranty*; if this line does too, part of it is a premium the user doesn't pay. That is a guess; it was not treated as an outlier.

**Midpoint:** (12.6 + 23.8) / 2 = 18.2¢, rounded to **$0.18**.

The page's other lines are fixed ownership costs and are not used. Its fuel line, 8.6¢/mi, is a cross-check on the 10.0¢ picr computes from 41 mpg and $4.0896.

## How the $0.11/mile wear estimate for a Mazda MX-5 Miata was built (2026-11-22)

Asked for by the user: an average wear value for the Miata, with the Prius v staying at 0.18 (`Vehicle.WearDefault` in `vehicle.go`). The same 0.11 is used for any vehicle with no estimate of its own (AAA's average), so no other car borrows the Prius v's hybrid-battery reserve. It is an estimate from search snippets: I did not open the KBB or RepairPal pages, and **the year of the user's Miata is not known to me**, so it is not age-adjusted (an older car costs more).

Annual figures, turned into cents per mile at an assumed **15,000 mi/yr** (the same assumption as the Prius v build-up; a gig driver covers more, which lowers the per-mile share of any fixed yearly item):
- **Kelley Blue Book, 2025 Miata** ([cost to own](https://www.kbb.com/mazda/mx-5-miata/2025/cost-to-own)): about $906 maintenance + $395 repairs = $1,301/yr = **8.7¢**. Whether its maintenance includes tires is not known.
- **[RepairPal](https://repairpal.com/mazda/mx-5-miata)** $429/yr repairs (2.9¢) + **[YourMechanic](https://www.yourmechanic.com/estimates/mazda/mx-5-miata)** $1,159/yr maintenance (7.7¢) = **10.6¢**, before tires. My own tire allowance, not a sourced figure: about $600 a set for a sports-car size over 40,000 mi = 1.5¢, which makes it **12.1¢**.
- **AAA 2025** *Your Driving Costs* ([fact sheet](https://newsroom.aaa.com/wp-content/uploads/2025/09/UPDATE-AAA-Fact-Sheet-Your-Driving-Cost-9.2025-1.pdf)): maintenance, repair and tires, weighted average for new cars, **11.04¢**.

The three sit between 8.7¢ and 12.1¢ with nothing crazy in them, and AAA's average is in the middle, so the estimate is **$0.11** (the midpoint of 10.2¢ and 12.1¢ is 11.2¢; AAA's 11.04¢ rounds to the same). There is no battery reserve: it is a gasoline car with an ordinary 12-volt battery. Replace it with the user's own service records.

## Premium gas (the Miata, 2026-11-22)

A vehicle takes `regular` or `premium` (`Vehicle.Fuel`; blank is by model). The Miata takes premium: the 2012 owner's manual ([ManualsLib copy](https://www.manualslib.com/manual/516747/Mazda-Mx-5.html?page=132)) lists 91 octane or above, and the [2012 Smart Start Guide](https://portal.mazdausa.com/m176/MusaWeb/musa2/pdf/smartguides/2012_MX5_Miata_QT.pdf) allows 87 only temporarily. The price used is the regular price (global, EIA or typed) plus the **premium spread**. With an EIA key picr stores the difference of the EIA's premium and regular prices for the same week and area. Without one, `DefaultPremiumSpread` is **$0.90**, which is **an approximation from memory of recent years' US average difference, not looked up on a date**: a search on 2026-11-22 found no 2026 premium figure. **Ask the user** for the premium and regular prices at their station to check it. The EIA has the weekly premium series ([EIA Gasoline and Diesel Fuel Update](https://www.eia.gov/petroleum/gasdiesel/)).

## Tax rules (the after-tax basis)

Read **2026-11-16**. The user chose: married filing jointly, the 12% federal bracket, Anne Arundel County, MD. Refresh every January (the periodic table's Fed tax and MD tax rows check the sources by themselves).

| Number | Default | Source | Notes |
|---|---|---|---|
| Federal rate | 12% | 2026 married-filing-jointly 12% bracket, $24,801-$100,800 of taxable income, Rev. Proc. 2025-32, as reported by NerdWallet, Pennycalc and others. | **Not read from the IRS.** The IRS page <https://www.irs.gov/filing/federal-income-tax-rates-and-brackets> still showed the 2025 tables (12% to $96,950) when read, with the 2026 ones in a news release. Check Rev. Proc. 2025-32 itself. |
| Maryland rate | 4.75% | Comptroller of Maryland 2026 withholding memo (<https://www.marylandcomptroller.gov/content/dam/mdcomp/md/state-payroll/memos/2026/2026-maryland-state-and-local-withholding-information.pdf>): the 4.75% band, $3,000 to $100,000, **for single filers**. | **Unverified: the joint filer limit** of that band ($150,000 as I recall it) was not read from a document. |
| County rate | 2.70% | Comptroller of Maryland Tax Alert, revised 2025-12-22 (read by extracting the PDF's text): Anne Arundel has three brackets; 2.94% applies from $75,001 to $480,000 for joint filers ($50,001 to $400,000 single), and the first bracket is below that. The 2026 withholding memo lists 2.70% to $50,000 and 2.94% to $400,000 for single filers. DLS "Local Income Tax Rates in Maryland" 2026 lists Anne Arundel as graduated ("Varies"). | The 2.70% first bracket for joint filers (up to $75,000) is inferred from those, not quoted. Above $75,000 of Maryland taxable income the rate is 2.94%. A third-party calculator said 2.81%, which was Anne Arundel's middle rate in 2023-24. |
| Self-employment tax | 15.3% of 92.35% | IRC section 1401, Schedule SE. | Not modeled: the Social Security wage base ($184,500 for 2026 per search summaries, not verified), which matters only at high income. |
| Business income deduction | 20% | IRC section 199A. | I believe it is permanent as of 2025 law; **not re-verified**. |

The tax is a marginal estimate on each route (see the README): it ignores the standard deduction, credits, the 2026 Maryland itemized/standard deduction changes and the Maryland rate steps above $150,000.

## What is shaky

- **AAA category figure for hybrids: not verified** (the Prius-specific AAA page above is the best AAA number we have now). A search summary said 9.75¢/mi for hybrids but flagged that older AAA brochures disagree. The fact sheet PDF (<https://newsroom.aaa.com/wp-content/uploads/2025/09/UPDATE-AAA-Fact-Sheet-Your-Driving-Cost-9.2025-1.pdf>) is image-only to WebFetch, and <https://exchange.aaa.com/automotive/aaas-your-driving-costs> keeps its category table in an image dated 2022. **Ask the user to open the AAA brochure/calculator (<https://www.aaa.com/autorepair/drivingcosts>) and read the hybrid maintenance, repair and tires cents/mile.**
- **Battery cost** is the user's own quotes ($2,500 OEM, $1,500 third-party). The **~100,000 miles of remaining life** is a guess; web pages said 100,000-200,000 miles total, from low-quality sources.
- **AAA's 2021 Prius page** is for a newer car, its maintenance/repair line is not itemized, and it may include an extended-warranty premium. It is the main reason the default is as high as it is.
- **The default is a midpoint, not a measurement.** The user's actual maintenance, repair and tire spend per mile over the last year or two would replace it. **Ask the user for it.**
- **Tires** is an assumption.
- **Annual mileage:** 15,000 for the low estimate (AAA's convention), 20,000 for the high one (from its URL). A gig driver may do more, which makes fixed-ish costs per mile lower.

## Why four bases, and the miles scope

The cost basis (`x`) and the miles scope (`m`) are independent (README, Net pay and costs). The bases, in the order `x` steps through them:

- **Vehicle + tax** (default): your car's gas and wear, less the tax the pay owes (see Tax rules). What you keep.
- **Vehicle**: gas + wear alone: closest to what a route costs you in the pocket.
- **IRS rate**: the figure for a standard mileage deduction. It already includes fuel, insurance and depreciation for an average car, so never add gas on top. Don't edit it to fit the Prius: it's a number you file, not an estimate.
- **Gas only**: a floor.

The miles scope is the route's own miles and time plus nothing (**route only**, the default, since it does not depend on where you start or go home to), the drive from home (**from home**), the drive home (**to home**) or the longer of those two (**longer leg**).

## Open asks to the user

Things I asked for and have not had yet. Remind them when we next work on costs (their rule: if I ask and they ignore it, remind them).

- **Their real maintenance, repair and tire spend** per mile (or per year and miles). It would replace the $0.18 midpoint. (Also a dated item in picr: on `g`, Wear $/mile shows it as due 27-08-06.) **Deferred on purpose:** the user bought the Prius v on 2026-08-06 and has no history yet. **Remind them on or after 2027-08-06** (one year of ownership), not before. Ask for: total spent on maintenance, repairs and tires since purchase, and the odometer reading then and now.
- **Whether AAA's Maintenance/Repair line includes an extended-warranty premium** (it may not be separable on the page). If it does, the high estimate is overstated. No action needed from the user unless they happen to know.

## Vehicle limits (the Vehicles screen, `vehicle.go`)

Not costs, but numbers with sources, kept here with the others. They are the starting vehicle, the 2013 Toyota Prius v; a vehicle you add has the numbers you type.

| Number | Value | Source |
|---|---|---|
| Payload | 915 lb | The limit on the Prius v's door plaque ("Tire and Loading Information"), the figure deliverd has always used. People and cargo together. |
| Driver | 175 lb | deliverd's figure, kept as the default (`DefaultDriverLb`) when a vehicle has none of its own. The user kept 175 on 2026-11-20 when 200 was suggested. Cargo weight is payload less driver: **740 lb**. |
| Cargo box | 89 x 42 x 31 in, seats down | **deliverd's estimate, not a measurement.** 38 in long with the seats up. The longest side, 89 in, is the longest item that fits. |
| Boxed items | about 60 | deliverd's packer on that box (12x12x8 in cartons 63; 14x10x10 72; 16x12x12 30; 12x9x6 over 150). Another vehicle's count is scaled by the volume of its box. |

Open: **measure the real cargo box** of the Prius v (seats down, and seats up) and replace the estimate. Cargo dimensions and payload by year, make and model are not in any free source found on 2026-11-20 (NHTSA's vPIC lists makes and models only), so they are typed from the door plaque or the owner's manual.
