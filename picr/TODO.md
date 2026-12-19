# picr to-do

Things asked for and not built yet. Remove an item when it lands.

## Suggest a vendor's usual details (asked 2026-11-19)

When a vendor consistently has the same details (its heaviest item, total weight, item count, longest side, and perhaps
its fit), suggest those values in the form once the Vendor is set, the way the suggestion history already offers
earlier entries. A vendor's loads are often the same (a pharmacy's totes, a steakhouse's coolers), and the weights and
sizes are the details that are tedious to enter and missing from many offers.

Open questions for when it is built:
- **"Consistently":** how many saved offers of the vendor, and how close must the values be (all equal, or within a
  tolerance, or the most common one)? The `MinGroupN` of 3 is a starting point.
- **Which vendors are the same:** the exact name, or the first-word match used to mark rows (`vendormatch.go`)? "CVS AB"
  and "CVS GB" may well carry the same things, but a loose match could suggest wrong weights.
- **Suggested, not filled in:** it must look like a suggestion, and a value you type must always win. (The `ghosts` table in `ghost.go` is the mechanism: gray while the empty field has the cursor, Tab takes it. Each field is one entry.) Since the verdict's
  alerts read these fields (heavy item, fit contradiction), a wrong guess that was accepted without a look would change
  a verdict, so say where the value came from (the source rule for numbers).

## Vehicles: more than the box and the payload (asked 2026-11-20)

The Vehicles screen checks only the longest side of the cargo box and the cargo weight. Later:
- **Per-vehicle costs: mpg and wear done (2026-11-21)**; the EPA lookup too (fueleconomy.gov, 2026-11-22); to do: per-vehicle periodic checks (the mpg and maintenance reminders follow the active vehicle only), and the other costs below.
- **What else belongs to a vehicle:** fuel grade is done (regular or premium, 2026-11-22); an electric one would need $/kWh and mi/kWh, insurance and registration (fixed costs that now would not change with a route, so only for a per-mile total), depreciation or the IRS rate's basis for it, the odometer (wear rises past service intervals; obdx reads it), tires and battery as separate items, and seats up / down boxes.
- **A real fit guide.** The longest side is a very basic guide: a long item fits a box diagonally or not at all, and
  items stack. Packing an item of `MaxDimIn` x unknown width into the box needs more fields.
  Several items each just under the longest side may not fit where one does, so a Fit of No is only certain for a single item or
  the total weight being over; "fits" is never certain.
- **Seats up / seats down.** The Prius v's 89 in is seats down (38 in with them up); a vehicle may have two boxes.
- **A keyed specs source** for cargo box and payload by year, make and model, if a trustworthy one is found (none free was).
- **Metric alert texts.** The alert texts about weight that are not about the vehicle still say pounds.

## Fields that take limits, not only exact values (asked 2026-11-20)
Offers often say "at least" or "up to", or nothing. Support values like `Total Items: 56+`, `Total Weight: < 953 lbs`, `Heaviest Item: --` (none / not given, which is not the same as blank) and `Max Dimension: < 41"`. To settle: how a bound is stored (value plus a `<`, `>` or `+` kind), how each check reads it (a `56+` load can only be more than 56 items; `< 953 lb` is safe against a 740 lb limit but `+` against it is not known), how it sorts and shows in the table and the Analysis bands, and whether `--` for Heaviest means "none" for the weight analysis (today blank is left out of it).

## Plausibility check for miles, time and deliveries (asked 2026-11-20)
A gig of 17 miles, 1 delivery and 3 h 32 min looked too long (4.8 mph, just under the 5 mph floor).

**Done (2026-11-21):**
- the speed (outside 5-65 mph), pace (under 4 min per delivery) and outside-the-norm alerts say what the net $/hr would be if the value were within the norm;
- the Analysis alerts line gives the best possible net $/hr, with the verdict arrow it would earn, when the time is too long;
- a route of 2 deliveries or fewer is held to 10 mph (`FewStops`, `FewStopsMinMph`): with no stops to explain the time, a slow trip is flagged earlier.

**Wait for real data (decided 2026-11-21):** the user is importing the trip logs; revisit when they are in, then pick the numbers from the user's own closed gigs. Design to revisit: one alert in place of the speed and pace alerts, from an expected time, `expected = drive miles / drive speed + deliveries x minutes per stop + a pickup allowance`, flagged when the actual time is over about 2x it or under about 0.5x (starting guesses: 25 mph, 5 min per stop, 10 min pickup; the user's 17 mi, 1 delivery gig would expect about 56 min against 3h32m, 3.8x). The fixed floors are a stopgap: the 10 mph rule for 2 deliveries or fewer has a cliff at 3. The `net $/hr if within the norm` text and the best possible net would then use the expected time.

**What the user knows that the formula must respect:** a route is mostly a faster, non-delivery drive to the delivery area, then the local stops. With one delivery nearly all of it is at a highway-like speed; even routes with 5 or 6 or more deliveries often have long gaps between stops, so the drive is rarely at "delivery speed" (25 mph). So do not model all the miles at a delivery speed: split the miles into the leg to the area (fast) and the miles among the stops (slow), or let the data decide (fit time = a + b x miles + c x deliveries over the closed gigs, where b comes out as the real average speed and c as the real time per stop). Check whether the route's own miles can be split at all; `TravelMiles` / `TravelDuration` are the drive to the pickup, not the leg to the delivery area.

**Still to do (the same, for reference):** check miles, time and deliveries together. An expected time = drive time (miles / a local speed, about 20-30 mph) + a few minutes per delivery + a pickup allowance, flagged when the offer is far above or below it (today "too short for the stops" is only the 4 min per delivery floor). Better, learn it from your own offers: fit time against miles and deliveries (a least-squares line over the saved offers) and flag the ones more than about 2 standard deviations off, as the "far from the rest" alert does for money. To settle: the allowance for pickup and loading.

## Toggle the sort direction (to discuss, 2026-11-19)

Today `s` and `S` step through the sort keys, each with one fixed direction (best first). How to flip the current
column between ascending and descending is open. Skipped for now (2026-11-19); options were a separate key (`r`) or
`s` on the current column, which would change what `s` means.

## Analysis by weight (asked 2026-11-18; first tab built 2026-11-20)

Are routes with heavier items better pay? And is that so for some carriers and not others? The **Heaviest item** tab (`8` on
the analysis screen) now bands the offers by heaviest item (under 25, 25-70, 70-100, 100+ lb (cut 50 until 2026-11-22)) with the usual columns, leaves out
the offers with no weight and says how many have one. Still to do:
- a **carrier by weight matrix**, like vendor by length (`VendorLength` in `analysis.go`), with the best band marked and an advice
  line ("Roadie pays more for heavy items: ... over ...") only when both bands have `MinGroupN` offers;
- the same for **total weight**, and **pay per pound** beside net $/hr;
- one line in the Analysis tab of the panel for the highlighted route: its weight band, and what that band pays for its carrier;
- say when a band is mostly "tight" or "no" fits (weight is also a fit problem: the active vehicle's cargo weight);
- the band labels are in lb whatever the Units setting (like the weight alert texts).

## Analysis: show the details of the selected Best / Worst offer (asked 2026-11-20)

The Best offers and Worst offer lines at the top of the analysis screen are one-line summaries. Let a line be selected and show
its details (the route's form values, its alerts and the working of its net, like the table's panel), and say which set it is in.
Open: whether to select with the keys the tabs already use or new ones, whether the details open under the line or in the panel, and
whether Enter goes to that route in its set.

## Verdict: let the money outweigh the work, with a weight/importance factor (asked 2026-11-19)

*Many deliveries* stays a downgrade of the verdict, but unless the money outweighs the work. Today the verdict lowers a
route one step for each of a short list of alerts (many deliveries, an item over 100 lb, travel that eats the pay, a fit that
is not known or contradicts the load) whatever it pays. The idea: add an **effort** side to the verdict (stops, weight, items,
heavy lifting) that is weighed against how far over the good line the money is, so a route that pays a lot more than the line
can carry more work before it drops a step, and a route barely over it can carry none.

To settle before building:
- a measure of **work** from what is known: deliveries, items, total and heaviest weight, travel share; and how it turns into a
  required margin over the good line ($/hr, or a share of it);
- whether weight is a factor by itself (see the weight analysis above: do heavier routes pay more?) or only through the alerts;
- how the Analysis tab says it ("Take: over the good line by $4.20/hr, enough for 27 stops").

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

**Your view (2026-11-19): pricing changes are unlikely to be enough to change the verdict**, since the market is efficient
and the changes are small. So this is low priority and should not be built before there is evidence it matters.

**Second example (2026-12-18): a Best Buy route went from $38.09 to $42.52 in about an hour: +$4.43, 11.6%**, about eight
times the Omaha Steaks move, big enough to flip a $/hr verdict. Two noticed in a month, so still anecdote, but it is
evidence against "the changes are small". It does not say whether offers only rise: a drop or a vanished offer would
not be noticed the same way, so the first thing the data must show is direction.

Why it might be noise: most changes will be cents; the weight of a rise is small against $/hr; and it means entering
the offer again (or editing it) each time you look, which you may not do.

Open questions:
- **How do you record a change today?** Editing the route overwrites it, and re-adding it makes a near-duplicate. Which
  would you do, and would a key like "this offer changed" on the highlighted row be easier than either?
- **What counts as the same offer?** The vendor, origin, destination and posting time are stable; pay, miles and time can
  move. The id exists only once a route is accepted, so earlier ones would need a key.

A cheap first step, before any screen: keep a short list of revisions on the route (when, pay, miles, duration), added
only when pay, miles or time change on an existing route, and show nothing. **Prototype (2026-12-18, branch offer-revisions):** `Revisions` on the route, written by `Revised` in revisions.go
when an edit changes pay, miles or time; the first change also keeps the old terms (stamped with the posted time). The table
marks a changed pay, miles or time with a green ↑ or red ↓ before it, and the form adds the Δ and size (README). After a few dozen changes, look at the data
and decide whether a line in the Working or Analysis tab ("pay history: $41.19 13:45, $41.81 15:13, +1.5%") earns its place.
