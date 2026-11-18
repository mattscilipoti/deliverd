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
