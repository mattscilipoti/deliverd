# picr

A terminal tool for picking between delivery routes. Enter each candidate and it ranks them by pay per hour, per mile, per delivery or total, and flags the ones that are tight, heavy or have several pickups.

## Run

```
go run .                 # from the picr directory
go run . -dir ./sets     # keep saved sets somewhere else
```

Press `?` for the key list and field formats.

## Entering a route

| Field | Notes |
|---|---|
| Pay | USD: `45`, `$45.50` |
| Miles | decimal |
| Time | `1h:30m`, `1h30m`, `1:30`, `5 39` (5h39m), `90m` or `45` (minutes) |
| Deliveries | whole number, 1 or more |
| Fit | optional: `easy`, `tight` or `no` (does not fit), or just `e` / `t` / `n` |
| Multi-pickup | optional: `y` or `n` |
| Start, End | optional; used as the route's name |
| Heaviest lb | optional; flagged as heavy from 50 lb |

Pay, miles, time and deliveries are required. Tab moves between fields; Enter moves on, and adds the route once you are past Deliveries.

## Keys

`Esc` switches to command mode: `↑↓` select, `e` edit, `d` delete, `s` / `S` step forward / back through what routes are ranked by (in the order of the table columns: net $/hr, $/hr, pay, net, miles, time, deliveries, $/mile, $/delivery), `f` filter, `D` show only possible duplicates, `v` list every alert description, `g` costs, `x` net basis (estimate, IRS rate, gas only), `w` save, `W` save as, `o` open, `c` clear all, `a` back to the form, `?` help, `q` quit.

In the form, `?` in an empty field (or `F1`) opens help.

## Net pay and costs

Each route shows **Net** (pay minus the cost of driving its miles) and **Net/hr**. `g` opens the costs screen to set the vehicle's mpg, the gas price per gallon, the IRS mileage rate and a wear allowance. `x` cycles what net pay subtracts, in this order:

1. **Estimate** (the default): gas plus wear. Wear is a per-mile allowance for maintenance, repairs, tires and a hybrid battery reserve. It leaves out insurance and registration (the same whichever route you take) and depreciation.
2. **IRS rate**: miles × the IRS business rate. The rate already includes fuel, so gas is not added on top. This is the figure for a standard mileage deduction; it is not an estimate of what the car costs you.
3. **Gas only**: miles ÷ mpg × the gas price. A floor.

The list starts ranked by net $/hr (`DefaultSort` in `route.go`); `s` steps on from there, left to right through the table's columns, and `S` steps back. The ranked column's header has an arrow: ▼ means biggest first, ▲ means smallest first (miles, time and deliveries). Costs are saved in `.settings.json` in the saved-sets folder, which is not listed as a set, along with the date you last saved them on the costs screen (switching the basis with `x` does not change that date).

If the costs were last saved more than 3 months ago (`CostsStaleMonths` in `settings.go`), a warning shows under the set name until you open `g` and save. The built-in defaults count as saved on 2026-10-31, when they were looked up.

Defaults, as of 2026-10-31:
- **41 mpg**: your own average (EPA combined for a 2013 Prius v is 42).
- **$4.0896/gal**: AAA average regular for the Washington DC metro area.
- **$0.76/mile**: IRS business rate for July-December 2026 (Announcement 2026-11; it was 72.5¢ from January to June).
- **$0.18/mile wear**: not measured. It is the midpoint of two estimates that disagree for a Prius v past 150,000 miles: about 12.6¢ from AAA, RepairPal and YourMechanic figures, and about 23.8¢ from AAA's driving-cost calculator for a 2021 Prius (Vincentric data, 20,000 mi/yr). Both include a 2.5¢ battery reserve ($2,500 OEM replacement over ~100,000 miles). Use your own service records if you have them.

The sources, the arithmetic, what is still unverified and how to refresh each number are in [COSTS.md](COSTS.md). The costs screen (`g`) shows the same sources.

The gas price and IRS rate change, so update them on the costs screen. picr does not fetch prices itself. A settings file saved before the estimate basis existed is switched to the estimate with the default wear the first time it loads.

## The Route column

Routes are shown start first, but the destination matters more, so the start is dim and short and the destination keeps the room. Spaces are removed so more fits. `r` switches between two layouts:

| Layout | Example (Sterling, VA to Fort George G. Meade, MD) |
|---|---|
| **initials** (the default) | `S,VA→FortGeorgeG.Meade` |
| no spaces | `Sterling,VA→FortGeorgeG.Meade` |

- Your **home state** is left out, at either end; any other state is shown as a two-letter code after a comma. Set the home state on the costs screen (`g`); it defaults to `MD`. Full state names (`Virginia`) and `D.C.` are converted, so `Sterling, Virginia` and `Sterling VA` both give `VA`.
- The start's initials are one letter per word (`Glen Burnie` is `GB`), up to 8 cells with the state and arrow.
- A destination too long for the column is cut at the city, and an ellipsis takes the place of the comma so its state is kept: `DullesInternationalA…VA`. With no state to show (your home state, or none given) it just ends in an ellipsis.
- A route with only a start shows `S,VA→`, one with only a destination shows `→FortMeade`, and one with neither shows `Route N`.
- The home state can't be read from the terminal, so it is a setting rather than detected.

## Table markers

A delivery count over 8 (`ManyDeliveries` in `route.go`) is shown in yellow, the same warning colour as a tight fit; in the selected row it is just bold.

A gray superscript `¹`, `²` or `³` after a value gives that route's rank among the three best in that column (`TopRoutesMarked` in `route.go`): biggest first, except fewest miles, shortest time and fewest deliveries. The marks stay put as you change the ranking, so you can see each column's leaders while sorting by something else. A route that doesn't fit is never ranked.

Two columns sit side by side between Route and Net/hr, each only as wide as it needs to be (and gone when empty):

- **`F⇶`**: the fit as a letter, a green `E` (easy), a yellow `T` (tight) or an orange `N` (does not fit; those routes always rank last), then `⇶` (three right arrows, `MultiPickupMark` in `tui.go`) for a multi-pickup route.
- **`⚠`**: the alerts below.

## Alerts

Alerts are things to review, not errors: the route is still counted. Each has a symbol in the `⚠` column and a line under the table that explains it, in row order (by the lowest row the line is about). The symbols:

| Symbol | Meaning | Raised when |
|---|---|---|
| `☍` | heavy item | the heaviest item is 50 lb or more (`HeavyLb`) |
| `⧉` | possible duplicate | 3 of pay, miles, time and deliveries match (`DuplicateMatches`), with a $0.50 delta on pay and 5 minutes on time |
| `↯` | implausible speed | miles ÷ time is over 65 mph or under 5 mph |
| `$⇣` | loses money | net pay is negative on your chosen basis |
| `⧖` | too few minutes per delivery | under 4 minutes each |
| `☈` | fit contradicts the load | an easy fit or a multi-pickup route with an item over 100 lb, or more deliveries than a Prius v holds (`MaxItemsInCar`, 60) |
| `$⇡` | pay far above the others | $/hr or $/mile over 2x the median, with at least 4 routes |
| `↻` | start and end are the same | `Sterling, VA` and `Sterling Virginia` count as the same place |
| `?` | missing info | a top-3 route has no fit or no heaviest item |

Every alert is yellow unless `LevelFor` in `warnings.go` gives it a reason to be red: losing money (`$⇣`) and a heaviest item over 100 lb (`RedHeavyLb`). A new alert is yellow without an entry. In the selected row the symbols are just bold. Every threshold above is a variable at the top of `warnings.go`.

A row shows at most 4 cells of symbols (`MaxAlertCells`). More than that shows what fits in three cells and a `…`; the lines under the table always have everything. Only the first 6 lines are listed; `v` lists them all.

`D` shows only the routes that may be duplicates of another (combined with the time filter). The demo set `picr/testdata/alerts-demo.json` has an example of every alert, some on the same route; copy it into the saved-sets folder and open it with `o`.

## Filters

`f` asks for the longest route time to show, in the same format as the Time field (`1h:30m`, `5 39`, `90m`). Only routes strictly shorter than that are listed; the rest are hidden, not deleted. Leave it blank to clear. The active filter is shown under the title and is not saved with a set. `D` is a second filter: only the routes that may be duplicates of another (see Alerts).

## Saved sets

`w` saves the routes under a name (asking the first time), `W` saves under a new name, and `o` opens one. A `*` next to the set name means unsaved changes; quitting or opening another set asks before discarding them. Nothing is saved automatically.

Each set is one JSON file in `~/.config/deliverd/picr/` (or `-dir`). That is inside deliverd's config directory, so in the dev container it lands on the same `deliverd-saved-loads` volume and survives rebuilds.

## Notes

- A route marked `no` (does not fit) is shown in red and always ranks last, whatever it pays.
- Ranking by miles, duration or deliveries puts the fewest or shortest first, and has no tie rule.
- If two routes are within $0.25 of each other on the value you rank by ($/hr, $/mile, $/delivery, total pay, net pay or net $/hr; not miles, duration or deliveries), the shorter one ranks first and both get a `*` in the `#` column. The threshold is `TieTolerance` in `route.go`.
- Apart from that, the ranking uses only the numbers. Fit, pickups and weight are shown beside each route, not scored, so a high-paying tight route still ranks first; read the notes column.
- Weight is in pounds, as in deliverd.
