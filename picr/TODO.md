# picr to-do

Things asked for and not built yet. Remove an item when it lands.

## Analysis tab in the Info area (asked 2026-11-18)

Add a fourth tab to the panel under the table (the Alerts, Activity and Working tabs, keys 1, 2, 3): **Analysis**, key 4.
A very succinct analysis of the routes on screen (the open set or the group shown), compared with all saved
offers if there is room. Mostly it should give insight into the **highlighted route**, above all set against the
other routes of **its carrier and its vendor**.

Ideas to start from (all of it exists in `analysis.go`; the screen `A` already works on every saved offer):
- where the highlighted route's net $/hr falls among the offers of its vendor and of its carrier (rank, percentile, median) and among all;
- whether its length (miles or hours) is a band that pays well or badly for that vendor (`VendorLength`, `Bands`);
- whether the hour and weekday it was posted are ones where good offers are more common (`GroupBy` on `DimHour`, `DimWeekday`);
- one line of advice at most: take, watch for, or skip, and why;
- the open set's own summary (offers, typical pay, median net $/hr) against all saved offers, one line each.

Needs: a panel tab in `panel.go` (see `tabAlerts`, `tabActivity`, `tabWorking`), the key in `hotkeys.go` and
`palette.go`, a compact view that fits the panel's height, and tests.

## Compare this vehicle's costs against the IRS rate (asked 2026-11-18, to discuss first)

How much of the profit is the difference between what this car costs per mile (gas + wear) and what the IRS
rate lets you deduct, and how do we show it? Open questions to settle before building:
- **What to show:** the gap per route and in total: the IRS mileage deduction less the vehicle's own cost per mile, which is the part of the deduction that is effectively untaxed profit; and the tax it saves (the deduction x the tax rates). The net on "Vehicle + tax" against "IRS rate" is already two of the bases.
- **Where:** a line in the Working tab for the highlighted route (it already breaks net down), a small block on the analysis screen's summary (totals over the offers on screen), or a column. A column is the noisiest.
- **Honesty about the IRS side:** the rate covers insurance and depreciation the vehicle basis leaves out, and a standard-mileage deduction cannot be switched year to year for a car you own once actual expenses were used. Say so wherever it is shown.
