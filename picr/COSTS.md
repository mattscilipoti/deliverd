# Where picr's cost numbers come from

Defaults looked up **2026-10-31**. picr warns when saved costs are over `CostsStaleMonths` (3) old. Re-check this list then. Pages marked "ask the user" could not be read by a fetch tool; the user can open them and read the figure.

| Number | Default | Source | Refresh by |
|---|---|---|---|
| Gas price | $4.0896/gal | AAA, average regular, **Washington (entire metro area)** row at <https://gasprices.aaa.com/?state=DC>. DC alone was $4.2824 the same day. | Fetch the page; it works. |
| IRS rate | $0.76/mi | IRS business standard mileage rate, July 1 - Dec 31 2026, [Announcement 2026-11](https://www.irs.gov/tax-professionals/standard-mileage-rates). It was 72.5¢ for Jan - Jun (Notice 2026-10). The July raise was attributed to fuel prices. | The rate is reset each January and sometimes mid-year. Check the IRS page. I confirmed 76¢ through search summaries of IRS pages, not by reading the page itself. |
| MPG | 42 | EPA combined (44 city / 40 highway) for the 2013 Prius v, from memory. **Not re-checked online.** | <https://www.fueleconomy.gov>, or better, the user's own fill-up numbers. |
| Wear | $0.12/mi | **My estimate.** See below. | The user's own service records beat all of this. |

## How the $0.12/mile wear estimate was built

For a 2013 Prius v past 150,000 miles. It covers maintenance, repairs, tires and a hybrid battery reserve. It leaves out fuel (counted separately), insurance and registration (fixed costs that don't change with the route) and depreciation.

Top-down:
- AAA's 2025 *Your Driving Costs* puts maintenance, repair and tires at **11.04¢/mi**, a weighted average across vehicle categories, for **new** cars over their first five years and 75,000 miles. An older car costs more to repair; a Prius spends less on brakes.
- Add about **3¢/mi** for the hybrid battery: $3,000 (midpoint of $1,500 - $4,500) over about 100,000 miles.
- That gives about 13-14¢ with the AAA anchor, 12-13¢ with a hybrid-category figure.

Bottom-up, at 15,000 mi/yr:
- Repairs: [RepairPal](https://www.repairpal.com/toyota/prius-v) lists the Prius v at **$437/yr** (unscheduled repairs, all ages) = 2.9¢/mi.
- Maintenance: [YourMechanic](https://YourMechanic.com/estimates/toyota/prius-v) estimates **$736/yr** = 4.9¢/mi. This may overlap with the repairs figure; the two use different methods.
- Tires: roughly $650 a set per 45,000 miles = 1.4¢/mi. **My assumption**, not looked up.
- Battery: 3¢/mi as above.
- Total: about 12¢/mi.

Rounded to $0.12.

## What is shaky

- **AAA hybrid-category figure: not verified.** A search summary said 9.75¢/mi for hybrids but flagged that older AAA brochures disagree. The fact sheet PDF (<https://newsroom.aaa.com/wp-content/uploads/2025/09/UPDATE-AAA-Fact-Sheet-Your-Driving-Cost-9.2025-1.pdf>) is image-only to WebFetch, and <https://exchange.aaa.com/automotive/aaas-your-driving-costs> keeps its category table in an image dated 2022. **Ask the user to open the AAA brochure/calculator (<https://www.aaa.com/autorepair/drivingcosts>) and read the hybrid maintenance, repair and tires cents/mile.**
- **Battery cost and life** come from low-quality content pages (mechanicbase, J.D. Power, blogs): $1,500-$2,000 refurbished, $2,500-$5,000 new, 100,000-200,000 miles of life. Rough. A quote from a hybrid shop for the user's car is better.
- **Tires** is an assumption.
- **Annual mileage** of 15,000 is AAA's convention. A gig driver may do more, which makes fixed-ish costs per mile lower.

## Why three bases

- **Estimate** (gas + wear): closest to what a route costs you in the pocket. Default.
- **IRS rate**: the figure for a standard mileage deduction. It already includes fuel, insurance and depreciation for an average car, so never add gas on top. Don't edit it to fit the Prius: it's a number you file, not an estimate.
- **Gas only**: a floor.
