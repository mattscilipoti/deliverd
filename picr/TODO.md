# picr to-do

Things asked for and not built yet. Remove an item when it lands.

## Analysis by weight (asked 2026-11-18)

Are routes with heavier items better pay? And is that so for some carriers and not others? The offers carry
`HeaviestLb`, `TotalLb`, `Items` and `MaxDimIn` (all optional, so many offers have none), so first count how many
saved offers have a weight at all and say so on the screen: a comparison needs `MinGroupN` offers per group.

Ideas to start from (the arithmetic is `GroupBy` and `VendorLength` in `analysis.go`; a new `Dim` and `Bands`):
- a **Weight** tab on the analysis screen (`A`): bands of heaviest item (for example under 25, 25-50, 50-100, 100+ lb; the
  alerts already treat 50 lb as heavy and 100 lb as very heavy, `HeavyLb` and `RedHeavyLb`) with median net $/hr per band;
- a carrier by weight matrix, like vendor by length, with the best band marked and the advice line ("Roadie pays more for
  heavy items: ... over ... ") only when both bands have enough offers;
- the same for total weight, and for pay per pound beside net $/hr;
- one line in the Analysis tab of the panel for the highlighted route: its weight band, and what that band pays for its carrier;
- watch for: weight is also a fit problem (the Prius v carries about 740 lb with a driver), so say when a band is mostly "tight" or "no" fits.

## Compare this vehicle's costs against the IRS rate (asked 2026-11-18, to discuss first)

How much of the profit is the difference between what this car costs per mile (gas + wear) and what the IRS
rate lets you deduct, and how do we show it? Open questions to settle before building:
- **What to show:** the gap per route and in total: the IRS mileage deduction less the vehicle's own cost per mile, which is the part of the deduction that is effectively untaxed profit; and the tax it saves (the deduction x the tax rates). The net on "Vehicle + tax" against "IRS rate" is already two of the bases.
- **Where:** a line in the Working tab for the highlighted route (it already breaks net down), a small block on the analysis screen's summary (totals over the offers on screen), or a column. A column is the noisiest.
- **Honesty about the IRS side:** the rate covers insurance and depreciation the vehicle basis leaves out, and a standard-mileage deduction cannot be switched year to year for a car you own once actual expenses were used. Say so wherever it is shown.

## Track how an offer changes over time? (asked 2026-11-18, to discuss first)

Some offers change after they are posted: an Omaha Steaks route went from $41.19 at 13:45 to $41.81 at 15:13. Should
picr keep what an offer was before, and would that be insight or noise? This one moved $0.62 (1.5%) in 88 minutes,
which on its own is noise. The question is whether the pattern is not.

Why it might matter:
- **Pay drift while unclaimed.** If an offer that nobody takes creeps up, then how fast and how far it rises tells you
  whether waiting is worth it, and which carriers or vendors do it. One example cannot say; fifty could.
- **How long offers last.** A change is also a sign the offer was still open at the second time, which is better data than
  the closed time you type by hand (the analysis's "open" column is only when you closed it).
- **Duplicates.** `DuplicatePayTolerance` is $0.50, so this change ($0.62) would already stop it being flagged as a
  possible duplicate of itself. Knowing it is the same offer, revised, would be more honest than "two similar offers".

Why it might be noise: most changes will be cents; the weight of a rise is small against $/hr; and it means entering
the offer again (or editing it) each time you look, which you may not do.

Open questions:
- **How do you record a change today?** Editing the route overwrites it, and re-adding it makes a near-duplicate. Which
  would you do, and would a key like "this offer changed" on the highlighted row be easier than either?
- **What counts as the same offer?** The vendor, origin, destination and posting time are stable; pay, miles and time can
  move. The id exists only once a route is accepted, so earlier ones would need a key.

A cheap first step, before any screen: keep a short list of revisions on the route (when, pay, miles, duration), added
only when pay, miles or time change on an existing route, and show nothing. After a few dozen changes, look at the data
and decide whether a line in the Working or Analysis tab ("pay history: $41.19 13:45, $41.81 15:13, +1.5%") earns its place.
