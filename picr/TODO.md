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
