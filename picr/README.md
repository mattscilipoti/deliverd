# picr

A terminal tool for picking between delivery routes. Enter each candidate and it ranks them by pay per hour, per mile, per delivery or total, and flags the ones that are tight, heavy or have several pickups.

## Run

```
go run .                 # from the picr directory: DEV DATA, in picr/devdata (gitignored)
go run . -dir ./sets     # keep saved sets somewhere else
go run . -prod           # your real sets, from go run
```

**Development data.** Only a build made by `build.sh` (it passes `-X main.release=true`) uses your real sets, settings and gig file (`<config dir>/deliverd/picr`). Anything else (`go run`, `go test`, a plain `go build`) uses `picr/devdata` in the source tree, which starts empty and is disposable, and writes its gig records inside it, so test gigs never reach triplog. The header then shows a red `DEV DATA` bar, and picr prints the folder on start. `-dev` and `-prod` choose either way; a `-dir` is used as given. Keys (the EIA key) and the geo cache are per folder, so a dev run starts without them: copy a key in if you want to test the gas price.

## Install (Ubuntu / Linux)

The target machine needs neither Go nor Docker. There are two ways to build the executable, both writing `../dist/picr-linux-<arch>`:

```
./build.sh [amd64|arm64]          # in the dev environment: uses the Go toolchain there
./build-docker.sh [amd64|arm64]   # anywhere with Docker but no Go: compiles in the golang image
```

Then install it:

```
./install.sh               # copies it to ~/.local/bin/picr
./install.sh --system      # copies it to /usr/local/bin/picr (sudo)
```

To install on another machine, copy `install.sh` and `picr-linux-<arch>` (or the `dist/` folder, with `install.sh` beside it) there and run `./install.sh`, or pass the binary's path: `./install.sh ./picr-linux-amd64`. The binary is static (no libc, no other packages; the ZIP table and time zones are built in). `build-docker.sh` uses the `golang` image tagged with the version in `go.mod`; set `GO_IMAGE` to use another. Saved sets are kept in `~/.config/deliverd/picr`; installing never touches them. Use a UTF-8 terminal.

Press `?` for the key list and field formats; its last section lists every hotkey A to Z, for the table and for the form (kept in step with the keys by a test, `hotkeys.go`). The help is cut to the terminal's height, so it never runs off the top; if it is taller, `↑` `↓` (or `k` `j`), `PgUp` `PgDn`, `Home` and `End` scroll it and any other key goes back.

## All the sets together

`O` opens every saved set together in the one table, like any other open: it replaces the routes on screen (asking first if they have unsaved changes), so you can compare gigs across files, spot a duplicate in another set, or find a route from the Roadie app. Each route's notes say which set it is `in`. While they are shown the table is read-only: adding, editing, deleting, marking closed and saving are refused (with a message), and the set line says so. Sorting, filtering, the alerts and the other views work as usual. There is no going back: open something else with `o`, or start over with `N`, as you would from any set. Nothing is written to any file. It is also in the command palette.

## Opening sets and folders

`o` is a small file browser over the sets directory. Folders are listed first (`▸ testdata/`), then the sets, each group sorted descending so the newest-named (dated) sets are at the top; Enter or `→` goes into one, `←` (or the `..` line) comes back up. Enter on a set opens just that set to edit, and saving writes it back where it came from, so a set opened from `testdata/` stays in `testdata/`. To open several at once, mark them with `Space` (which moves on to the next, to mark a run), or press `a` to mark every set in the folder (again to unmark them); the marks stay as you move between folders, so you can take some from here and some from there. Enter then opens everything marked together in the same read-only view as `O`, replacing the routes on screen (it asks first if they are unsaved): each route notes its set, nothing can be edited or saved, and the set line says `3 selected sets together, read-only`. The dialog starts in the folder of the set that is open. `O` on its own still shows every set at the top level.

## Posted and closed

Every route has a **Posted** time (`postedAt` in the saved set), the moment it was posted. It is a required field: the form fills it in with the time you leave Pay, and a route that has none (a set saved before it was kept) is flagged by the `∅` alert, "missing required info: Posted" (`RequirePosted` in `route.go`). Times are saved in UTC and shown in your local time: the `timezone` setting in `.settings.json` (default `America/New_York`; any name like `America/Chicago`) decides what local is, so it is right inside a container that runs on UTC too. The Posted and Closed fields show the zone (`2026-11-02 2:10pm EST`) and read it back, and a day ends at 23:59:59 in that zone.

Clock times are shown as **24-hour** (`15:45`) by default; set `"timeFormat": "12-hour"` in `.settings.json` (beside the saved sets) for `3:45pm`. It applies everywhere a time is shown: the Posted column, the Posted and Closed fields, the bid times, notes, the Activity list and the close prompt. Typing is never restricted: either form is understood, and what you type is shown back in the format set.

The table has a **Posted** column after Pay (`11/2 3:45p`; a route posted today shows only the time, `3:45p`, and the column is only as wide as its values, so a table of today's routes saves the room for dates). It is one of the `s`/`S` sorts, newest first (`Posted▼`); the three newest get the ¹ ² ³ marks, a route with no time gets none and is left out of the typical value, and no other alert compares times.

A route is **closed** when it is no longer available (`closedAt`). Two things close one:

- **The day ending.** Every route closes by itself at 23:59:59 local time on the day it was posted, so only today's routes are open. This is worked out when a set is opened or added to, and once a minute while picr runs, so it happens at midnight. It is not counted as an unsaved edit (it comes out the same every time), and it is written to the file the next time the set is saved. The notes say `auto-closed`.
- **You.** Highlight a route and press `u`: a prompt offers the time now, so Enter is enough, or type when you saw it go: `3:45pm`, `15:45` or `4pm` (on the date it was posted), or a date and time (`11/2 3:45pm`, `2026-11-02 15:45`). A time before the route was posted is refused. The notes say `closed 3:45pm` (with the date if it is not the day it was posted).

A closed route:

- sinks to the bottom whatever the sort, and every column but the alerts and Net/hr is dim, so what made it good or bad is still visible;
- is left out of the typical values and the top-three marks;
- and the working under the form says when it was posted and closed.

`u` on a closed route reopens it, and it is marked `reopened`, so the day ending does not close it again. Editing a route keeps its times. A route with no posted time has no day to end and is never closed automatically.

## The command palette

`Ctrl+P` (in the form or in command mode) or `:` (in command mode) opens a list of every command, like VS Code's. Type part of a name (`basis`, `dups`, `save as`) to narrow it; the letters only have to appear in order. `↑` `↓` choose, `Enter` runs it, `Esc` cancels. Each line shows the key that does the same thing, and running one is pressing that key, so the palette can't drift from the keys. Commands that act on a route (edit, delete) are left out when there are no routes. Run with `go run` in VS Code's terminal (`TERM_PROGRAM=vscode`), `Ctrl+P` is left to VS Code, which keeps it for its file picker, and only `:` opens the palette. Terminals can't tell `Ctrl+Shift+P` from `Ctrl+P`, so it isn't used.

## Entering a route

**How a field looks.** What is in a field is **bold**; a hint (what an empty field expects) is *italic sea green*; a suggestion (the text in an empty Origin, and the rest of a name or place as you type it) is *italic teal*. A suggestion turns into an ordinary bold value once Tab takes it or you type over it. While a suggestion is showing in the field that has the cursor, a `⇥` cue follows it, in the hint's colour, to say Tab takes it. The colours are `HintColour` and `SuggestColour` (256-colour codes 65 and 30; `tools/colors.sh` lists them).

**Pay.** Type dollars (`45`, `45.50`, `$45.50`, `1,200`) or cents: a whole number with no point, comma or `$` above $500 is read as cents when that gives at least $5, so `2995` becomes `29.95` and `4550` becomes `45.50`. Type `$2995` or `2995.00` to mean dollars. The empty field shows samples as its hint. When the pay (as read) is above the ceiling or below the floor, a yellow `⚠` line under the form says so, with the range of offers seen so far, and says when it was read as cents (`111119` becomes `1111.19`, "far above the offers seen"); it never blocks the route. Once the route is added, a pay over the ceiling is also a "pays far above the others" alert in the table (the gold one).

The limits come from the offers in the saved sets: the ceiling is 2.5 times the highest pay seen (rounded up to $50) and the floor 0.67 of the lowest (`PayMaxFactor`, `PayMinFactor`, `PayCeilingStep` in `paylimits.go`). The built-in ones are from 115 offers on 2026-11-16 (lowest $7.48, median $74.39, highest $190.50, ceiling $500, floor $5). They are refreshed from the sets every six months: the periodic table's **Pay limits** row runs itself at startup when due and saves `.paylimits.json` beside the saved sets. To look or refresh by hand, run `picr -pay-limits` (reports what the sets give against what is in force, saves nothing) and `picr -pay-limits -write` (saves it; picr uses it from its next start). A refresh only reads pays inside the current limits and needs 20 offers, so one mistyped pay cannot raise the ceiling.

**Home, Here, From here, To here.** Four fields about where you are. **Home** is your home as set on the costs screen (read-only; "Home config required" while none is set). An icon **just after the label** (in the room the dots leave: `Home 📍 ·····`), on Home, Here and Origin, says **how exactly that place was located**: **📍** a street address, **📮** a ZIP's centre, **🚕** a city's centre, **⚠** not found by the map. It starts as what was entered (an address if there is one, else a ZIP, else a city) and is corrected when the map lookup lands, since an address the map cannot find falls back to its ZIP or city; the lookups run at startup and when Home or Here changes, and the geo cache answers a place already looked up. **Here** is where you are now: type a city, a ZIP, or a street address with its city after the first comma. It is not part of the route: it is kept in `.here.json` beside the saved sets, with when you set it (shown after it), until you change it, and it is never saved in a set. Enter in it keeps it and moves on without adding the route. **From here** (Here to the origin) and **To here** (the destination to Here) are read-only, formatted like From home and To home, and filled only for the row you pressed `h` on (see Net pay and costs); the cursor skips them, and they are not saved with the set either. A short note in the empty field says what is missing: "set Here first" or "h measures it". On a terminal at least 156 columns wide they are a third column beside the others, under Home, From home and To home (which then leave the second column); narrower, Home, Here and the two legs are lines under the columns (dropped with Notes on a short screen). No icon follows From here or To here: how exact each end is shows by the Origin, Home and Here labels. A **⊕** after a distance (From home, To home or From here) marks the one the miles scope is adding to the route, so the form shows which distance net pay is using (with route + longer leg, the longer of the two).

A field is entered with the cursor at its start, so what is already in it (a carried-over vendor or origin, say) is plainly what the first key you type replaces; taking a suggestion with Tab moves the cursor to the end of it.

The line above the form says where the keys go: a green **FORM** badge when you are typing a route, a cyan **TABLE** badge when you are selecting one (the form then only reads the highlighted route out, with its entry number and row). After you add or update a route the form is ready for the next one, and the table points at the route just added (if a filter hides it, the heading says so): its rank is shown as a reversed block, and the Alerts tab scrolls to its alerts. While you edit a route the table points at that route.

When you leave a field (Tab, Enter or the arrows) what you typed is replaced by what it was read as, so you can review it before Enter adds the route: `5 39` becomes `5h:39m`, `$45.50` becomes `45.5`, `e` becomes `easy`, `3pm` becomes the full date, time and zone, and `Bowie` becomes `Bowie, MD`. A field that doesn't read is left as typed and the reason shows on the error line. The code is in `formnorm.go`.

| Field | Notes |
|---|---|
| Carrier | optional; the delivery company, like `Roadie` or `DoorDash`; the first field, though a new route starts on Vendor, when picr starts, after adding one and with `a` (Shift+Tab or ↑ goes up to it). As you type, the carriers in your saved sets are suggested in gray, most used first (Tab takes one). A new form starts with the carrier of the last route you added, or else of the most recently posted route in your saved sets; the first key you type replaces it. It is only in the form for now |
| Vendor | optional; the field under Carrier. Who the goods are from or for, like `Walmart`, `CVS` or `Omaha Steaks`. As you type, the vendors in all your saved sets (and routes added this session) are suggested in gray, most used first; **Tab** takes the suggestion, and Tab again moves on. Free text, kept with the route |
| Pay | USD: `45`, `$45.50` |
| Miles | decimal |
| Duration | `1h:30m`, `1h30m`, `1:30`, `5 39` (5h39m), `90m` or `45` (minutes) |
| Deliveries | whole number, 1 or more |
| Posted | optional; when the route was added, shown as `2026-11-02 2:10pm`. In a new form it starts blank with the formats as a hint, and is filled in with the time when you leave the first field (Pay); blank at the end also means now. To change it type a time (`1:45pm`, on today's date) or a date and time (`11/1 9am`) |
| Closed | optional; when the route was closed, same formats as Posted (a time alone is on the Posted date); blank means open, and clearing it on a closed route reopens it for good. **Ctrl+X** fills it with now, adds or updates the route and saves the set (in command mode it closes the highlighted route now and saves) |
| Fit | **required**, after Deliveries: `easy`, `tight`, `no` (does not fit) or `?` (unknown), or just `e` / `t` / `n` / `?` (`n/a` also reads as `?`). A new route starts as `easy`; typing in a field that has a value clears it first (`t` suggests `tight`, `n` suggests `no`, Tab takes it), and a blank fit is refused (a saved route with none is flagged `∅`, "missing required info: Fit"). A tight fit, a `no` and a `?` are alerts; an easy fit is not. Any fit can be **confirmed** (the flag after the Fit value, or `F` in the table), which turns a tight or `?` alert green |

**Fit belongs to a vehicle.** A Fit (and its confirmation) is judged against one cargo space, so the route remembers the box and cargo weight of the vehicle it was set for (`fitVehicle`, `Vehicle.FitKey`; a route saved before vehicles counts as the Prius v). When the active vehicle has a different box or weight, that Fit no longer applies: the checks read it as `?` and unconfirmed, so the *fit not known* alert lowers the verdict a step (the alert says it was judged for another vehicle) and a stale `no` no longer sinks the route. Type the Fit again, or press `F`, to set it for the active vehicle. The saved route is not changed, so switching back restores the Fit. Vehicles with the same box (sides in any order) and cargo weight share their Fits. A load over the vehicle's longest side (Max dim) or its cargo weight (Total) is always a **No**, whatever Fit was typed or confirmed: it sinks with the routes that do not fit, its row is red, and the alert gives the numbers. This is worked out each time from the active vehicle and is never saved. Saving such a route stores Fit `no` (for that vehicle's cargo space) and drops any earlier Fit or confirmation, which no longer applies; typing another Fit over it changes nothing. Only the longest item and the total are checked, so a Fit of `no` is certain but "fits" is not: three items just under the longest side may not fit where one does.
| Multi-pickup | optional: `y` or `n` |
| Origin, Destination | optional; used as the route's name. A place with no state gets your home state (set on the costs screen, `MD` by default) added when you add the route, and again on save for sets opened from before: `Bowie` becomes `Bowie, MD`. The hint in the field says so. As you type, places from your saved sets are suggested in gray, most used first, the origins and destinations together (a place you went to is offered as a place to start from); Tab takes the suggestion |
| Vendor carried over, Origin suggested | a new form starts with the carrier and vendor of the route you added last. Origin starts **empty** and shows its ordinary hint until you tab into it; then the suggestion appears in it, the cursor on its first character, followed by a `⇥` cue in the hint's colour (the cue is not part of the value). If the vendor is still the last route's, the suggestion is that route's origin; if you change the vendor, it is the place that vendor was last picked up from (when the history knows one). Like every suggestion it is saved only if you press **Tab** on it; moving on without Tab leaves Origin empty. Typing a first character clears the suggestion and starts the usual place suggestions from it. The next Tab moves on and never swaps in another city. `N` (a new session) starts clean |
| Items | optional; how many items there are (more than the deliveries if some stops have several) |
| Heaviest lb | optional; flagged as heavy from 50 lb (`kg` and a suffix, `400kg` or `900lb`, with Metric units) |
| Total lb | optional; the weight of everything. An icon after the label says whether it is within what the active vehicle carries: `✓` fits, `⊘` too much (and the route does not fit) |
| Max dim in | optional; the longest side of the largest item, in inches (`cm` with Metric units; a suffix such as `2260mm`, `226cm` or `34in` is always understood). The same icon as Total says whether it is within the active vehicle's cargo box. Under it, a read-only **Vehicle** line names the active vehicle and what it takes, `2013 Toyota Prius v · 89 in · 740 lb`; on a narrow screen that line goes under the columns, above the Home and Here lines. The active vehicle's name is also on the title line, on every layout |
| From home | optional; the drive to the origin, miles and time together (`12.3 mi 25m`; the time is entered like the Duration field, and miles may be left out or the time alone), on top of the route's own. Looked up (below), and read-only: the cursor skips it. Saved as `travelMiles` and `travelDuration`. What it was measured to is shown under the **Origin** value (below) |
| To home | optional; the drive from the destination home, in the same form, looked up the same way (read-only, like From home: the cursor skips it). Saved as `homeMiles` and `homeDuration`. Not counted in net pay |
| Notes | optional; anything you want to remember about the gig, in your own words (up to 300 characters). It is the last field, on a line of its own under the two columns, and it takes spaces like any text. Saved with the route as `notes`. In the table it ends the Notes column as `✎ ask for Dana`, cut to 40 cells (the form has all of it); a copy keeps it. A very short terminal (under about 25 rows) leaves the line out of the form to make room |

The form is two columns of seven fields, filled down the first and then down the second (Tab goes in that order; on a wide terminal, with room for a third column, **Posted** and **Closed** are the top of the third, so Tab reaches them after Max dim, and on a narrow one they follow Fit), with a hint in each empty field. Labels are dim, joined to their values by dim dot leaders. A small dim ring (˚) after a label marks a required field, and a dim legend under the form names them. Pay, miles, time, deliveries, fit and Posted are required. **Net and Net/hr count the travel**: the cost covers the route's miles plus the travel miles, and the net is spread over the route's time plus the travel time. The $/hr, $/mile and $/delivery columns stay the route's own. Tab moves between fields; Enter moves on, and adds the route once you are on Fit.

## Keys

`Esc` switches to command mode: `↑↓` select, `e` edit, `d` delete, `y` / `X` / `P` copy, cut and paste a route (see below), `s` / `S` step forward / back through what routes are ranked by (in the order of the table columns: net $/hr, $/hr, net pay, pay, posted (newest first), miles, dur, deliveries, $/mile, $/delivery), `f` filter, `D` show only possible duplicates, `1` `2` `3` choose the panel tab (`3` is Working), `PgUp` `PgDn` scroll it, `v` make it taller, `n` the typical-values row (median, middle half, mean, off), `g` costs, `x` net basis (estimate, IRS rate, gas only), `w` save, `W` save as, `o` open, `N` new session (clears the routes and forgets the open set, so the next save asks for a name and can't overwrite a saved set; it asks first if there are unsaved routes), `a` back to the form, `?` help, `q` quit.

In the form, `?` in an empty field (or `F1`) opens help.

## Net pay and costs

Each route shows **Net Pay** (pay minus what it costs you) and **Net/hr** (that, spread over the route's time). `g` opens the costs screen to set the vehicle's mpg, the gas price per gallon, the IRS mileage rate, a wear allowance and the tax rates. Two independent choices decide how net is worked out, each with its own key:

- **Basis** (`x`): what a mile costs. In order: **Vehicle + tax** (the default: this car's gas and wear, less the tax the pay would owe, see Taxes below), **Vehicle** (gas plus wear: a per-mile allowance for maintenance, repairs, tires and a hybrid battery reserve; it leaves out insurance, registration and depreciation, which do not change with the route you take), **IRS rate** (the IRS business rate per mile, which already includes fuel, so gas is never added on top; the figure for a standard mileage deduction, not an estimate of what the car costs you) and **Gas only** (miles ÷ mpg × the gas price, a floor).
- **Miles** (`m`): which miles and which time. It is always the route's own, plus: **route only** (the default: a route's net does not depend on where you happen to be, or go home to), **route + longer leg** (whichever of the two drives that go with it is longer in miles), **route + from home** (the drive from home, or wherever you are, to the pickup: the From home field) or **route + to home** (the drive home from the destination: the To home field). A drive that was never looked up or typed adds nothing. The travel alert (`⇢`) reports how much the travel takes whichever is on.

**Route + from here** is the fifth scope and a temporary one: the drive from **Here** (where you are now) to the pickup. It is for one row: `h` on a row measures the drive from Here to its origin and from its destination back to Here, switches the miles to route + from here, and leaving the row (moving the highlight) puts the miles back to route only. It is never saved. `Ctrl+G` in the form does the same for the route being edited (Ctrl+H is Backspace on many terminals, so it is not used). A new Here **clears** the measurements on every row, since they answer another question; if route + from here is on, the row it is on is **measured again** as you leave the Here field, and nothing else is looked up. The line under the title says, in yellow inside the brackets, when Here is not set, when this row has not been calculated (`h`), when a leg could not be measured, or when the measurement is stale (from another Here, or over an hour old: `HereStaleAfter` in `here.go`).

`x` leaves the miles as they are and `m` leaves the basis as it is. The line under the table title says which are on: `Basis(1/4), Vehicle + tax`, then the miles scope in brackets, then how net is worked out. Both are saved in `.settings.json`; a file saved before they were separate loads as the pair it meant (the old "route only" basis is Vehicle with route only; the others counted the drive from home), and only new settings start on the defaults, as does the analysis screen (`A`, where `x` and `m` also work on its own copy).

The list starts ranked by **verdict** (`ProductionSort` in `route.go`): all the **Take** routes first, then **Fair**, then **Skip**, with net $/hr deciding within a verdict, and closed routes and ones that do not fit still at the bottom. The verdict is the one in the **A** column between the rank and Route (▲ for Take in green, ► for Fair in yellow or amber, ▼ for Skip in red, darker on a white terminal) and in the Verdict tab (below). The first row is not drawn green: it is at the top already. `s` steps on from there, left to right through the table's columns, and `S` steps back. The ranked column's header has an arrow: ▼ means biggest first, ▲ means smallest first (miles, time and deliveries). The arrow is drawn in amber on the heading band's own colour, and when the table is ranked by anything but the verdict the name in the title ("ranked by net pay") is amber too, so a ranking you stepped to and forgot is easy to see. These and the advice colours are **adaptive**: darker on a white terminal background, where yellow has little contrast, and brighter on a black one (the arrow is the reverse, since its band is dark on a white terminal and light on a black one). If the terminal cannot say which it is, the dark-background pair is used. Costs are saved in `.settings.json` in the saved-sets folder, which is not listed as a set, along with the date you last saved them on the costs screen (switching the basis with `x` does not change that date).

If the costs were last saved more than 3 months ago (`CostsStaleMonths` in `settings.go`), a warning shows under the set name until you open `g` and save. The built-in defaults count as saved on 2026-10-31, when they were looked up.

Defaults, as of 2026-10-31:
- **41 mpg**: your own average (EPA combined for a 2013 Prius v is 42).
- **$4.0896/gal**: AAA average regular for the Washington DC metro area.
- **$0.76/mile**: IRS business rate for July-December 2026 (Announcement 2026-11; it was 72.5¢ from January to June).
- **$0.18/mile wear**: not measured. It is the midpoint of two estimates that disagree for a Prius v past 150,000 miles: about 12.6¢ from AAA, RepairPal and YourMechanic figures, and about 23.8¢ from AAA's driving-cost calculator for a 2021 Prius (Vincentric data, 20,000 mi/yr). Both include a 2.5¢ battery reserve ($2,500 OEM replacement over ~100,000 miles). Use your own service records if you have them.

The sources, the arithmetic, what is still unverified and how to refresh each number are in [COSTS.md](COSTS.md). The costs screen (`g`) shows the same sources.

The gas price and IRS rate change, so update them on the costs screen. picr fetches only the gas price itself (from the EIA, see below); the IRS rate is yours to check. A settings file saved before the estimate basis existed is switched to the estimate with the default wear the first time it loads.

## Comparing routes

Press `c` on a route to mark it **A** (an `A` shows in its row), move to another route and press `c` again: a screen shows the two side by side. Pressing `c` on A again cancels.

```
             A B→Largo·Walmart  B GB→Annapolis               B − A
Net/hr                $34.41          $35.34      +$0.93 (+2.7%)
Pay                   $40.00          $60.00    +$20.00 (+50.0%)
Miles                     20              25         +5 (+25.0%)
Fit                     easy           tight
```

Each number is shown raw for both routes, then the difference **B − A** in units and percent of A. The better value of a pair is green (more pay, fewer miles, a shorter time, fewer deliveries); a tie shows `0 (0%)`. Below the numbers are the facts that are words (fit, pickups, carrier, vendor, origin, destination, posted, bid), next to each other. In the screen `↑` `↓` step B through the other routes in the table's order (A stays), `x` swaps A and B, and `Esc`, `c` or `q` go back and clear the marks. Editing, cutting or deleting a marked route ends the comparison. Only two routes are compared: three would need about 100 columns, past the usual 80. The code is in `compare.go`.

## Bids

**The input area.** Whenever picr asks you for something (a bid or closing time, a set name, a filter, a yes or no) the question opens in an **input area** between the form and the routes table: a gold bar down its left, a title (`bid time`, `closing time`, `name the set`, `filter`, `answer needed`) and the input. A ✏️ beside the title blinks for about two seconds when it opens, so a question is hard to miss; the footer keeps only the keys that answer it. The command palette, the costs screen and the Open dialog open with the same heading (bar, blinking ✏️, title), and the palette's input line has the bar too. The code is in `askarea.go`.

Flags you set by hand for a route: you **offered a bid**, and then the bid was **accepted** or **denied**. Each is the time it was marked, saved with the route as `bidOfferedAt`, `bidAcceptedAt` and `bidDeniedAt` (UTC, like the other times); a time is a flag that is set, so for everything else they are true or false. Sets saved when they were `bidOffered` and `bidAccepted` true/false still load, as flags with no time to show.

**The rules:** a bid is marked after the route was **posted**; an acceptance or a denial is **at or after the offer** (marking either on a route with no offer offers at the same time); a bid is **accepted or denied, never both** (marking one clears the other); and a **closed route takes no bid** (`u` reopens it). A time you type is on the day the route was posted unless you give a date (`11/3 15:45` or `Nov 3 15:45`).

They are shown three ways:
- **In the table**, as alerts in the `⚠` column: a blue `⚑` for an offered bid, a green `⚑` once accepted and a red `⚑` once denied (the same flag in three colours), each with a line in the Alerts tab ("you offered a bid on this gig at 15:45") and a note (`🙋 bid offered 15:45`, `🤝 bid accepted 16:10`, `🙅 bid denied 16:10`).
- **In the form**, after the Carrier value and the route's verdict icon (▲ ► ▼, as in the table's A column; blank until a typed route reads), one time at a time with no date unless it is another day (the Posted time gives the day): nothing set is two dim flags (`⚑⚑`); an offered bid is a blue flag and `offer 15:45`; once accepted, a blue flag, a green flag and `accept 16:10`, the offer time hidden; once denied, a blue flag, a red flag and `deny 16:10` (the second flag is the acceptance or the denial, never both). **Tab from Carrier to a flag** and it shows its own time, editable: the offer flag shows the offer time, the next Tab hides it and shows the acceptance time, the next the denial time. Type to change a time (it is shown back as `16:10` when you leave the field), clear the text to clear the flag (clearing the offer clears the acceptance and the denial; taking one answer replaces the other), and press **Space** on an empty flag to set it to now. The flags sit between Carrier and Vendor in the Tab order, and `a` starts on Vendor. In the table the form reads out the highlighted route.
- **By key in the table**: **`b`** is the offer, **`B`** the acceptance and **`z`** the denial. On a flag that is not set, the key asks for the time ("Offered at: 15:45", prefilled with now; Enter takes it, or type another, or Esc cancels). On a flag that is set, the key asks before clearing anything ("Clear the offer (15:45)?"): Enter or `y` clears it, `Esc` or `n` keeps it, and any other key is ignored, so a stray key never deletes a time. In the form, `Esc` while editing a route cancels all of the edits.

Editing a route keeps its marks and their times (and shows them in the form), a copy keeps them, and `b`, `B` and `z` are refused (read-only) while several sets are shown. Setting them in the table is an unsaved change until you save, like closing a route; in the form they are saved with the route when you add or update it.

## Gig records for triplog

When a gig is marked **Accepted** (`B`, or the form's flag), picr appends a record of it to an exchange file that triplog imports. It is the picr half of a local-first sync: triplog merges the file by `id`, and the record with the highest `hlc` for an id wins. Only accepted gigs make records; offered and denied bids never do.

- **The file** is `<user config dir>/deliverd/exchange/gigs.jsonl` (`~/.config/deliverd/exchange/gigs.jsonl` on Linux), made when the first record is written. `-gigs PATH` uses another file and `-gigs off` turns recording off. Each record is one line written with a single append, so a reader never sees half a line. The code is in `gigs.go`.
- **One record per line**, fields in this order:

  ```json
  {"id":"7b1f0c9e-...","hlc":"1793635800000-0000-<node>","deleted":false,"accepted_at":"2026-11-02T16:10:00Z","carrier":"Roadie","vendor":"CVS","pay_cents":4550,"miles":12.5,"deliveries":3,"origin":"Largo, MD","destination":"Bowie, MD","notes":"","source":"picr"}
  ```

  `id` is the route's own id (`id` in the saved set), a random v4 UUID given when the route is first accepted, or on the first save for an older accepted route; it survives save, load and edits, and a pasted copy gets its own. `pay_cents` is the route's Pay in USD rounded to whole cents; `miles`, `deliveries`, `origin`, `destination`, `carrier`, `vendor` and `notes` are the route's fields as saved; `accepted_at` is the Accepted time in UTC (RFC 3339). `source` is always `picr`.
- **A carrier is required**: triplog uses it to place the gig in a session, so an accepted route with no carrier writes nothing, and the status line says why.
- **Un-accepting** (clearing the acceptance, or the offer, which clears it too) writes a **tombstone**: the same `id` and values with `"deleted":true` and a newer `hlc`. Deleting or cutting an accepted route does the same. Accepting again writes `"deleted":false` with a newer `hlc`; editing an accepted route writes the new values. Nothing is written when nothing in the record changed.
- **`hlc`** is `%013d-%04x-<node>`: 13 digits of wall-clock milliseconds, a 4-digit hex counter and a node id, so plain string order is the clock order. Each one is above every earlier one even if the clock goes back or two are issued in the same millisecond (same millisecond: counter + 1; clock behind: the last wall time kept and counter + 1). The node id (a random UUID, made once) and the last value issued are kept in `.gigs-clock.json` beside the saved sets (`hlcclock.go`).
- **The status line** says when a gig was recorded for triplog (and the file), updated, or withdrawn (tombstone written). If the file cannot be written it says so and the acceptance itself is kept.
- **Backfill:** `picr -export-gigs` reports, for every saved set, the accepted routes that would be recorded; with `-write` it gives them ids (copying each changed set into a `.backup-<time>` folder first, and saving the ids before any record is written) and writes their records. Running it again writes nothing new.

## Copy, cut and paste

`y` copies the highlighted route to a clipboard, `X` cuts it (copies it, then deletes it), and `P` pastes a copy of the clipboard's route into the open set, highlighting it. The clipboard is kept in memory while picr runs, through opening other sets, and pasting again makes another copy (they get `#1`, `#2` in the Route column). A pasted route keeps everything, including its posted and closed times; one posted on an earlier day is auto-closed as usual.

To move a route to another set: highlight it, `X`, `w` to save the cut, `o` to open the other set, `P`, `w`. Quitting with a route only on the clipboard loses it, so paste before you quit. In the all-sets view `y` works, so you can copy a route out of any set, but cut and paste are read-only there. To repeat a route (several from one vendor), copy it, paste, and `e` edit the copy.

## The Route column

Routes are shown origin first, but the destination matters more, so the origin is dim and short and the destination keeps the room. Spaces are removed so more fits. `r` switches between two layouts:

| Layout | Example (Sterling, VA to Fort George G. Meade, MD) |
|---|---|
| **initials** (the default) | `S,VA→FortGeorgeG.Meade` |
| no spaces | `Sterling,VA→FortGeorgeG.Meade` |

- Your **home state** is left out, at either end; any other state is shown as a two-letter code after a comma. Set the home state on the costs screen (`g`); it defaults to `MD`. Full state names (`Virginia`) and `D.C.` are converted, so `Sterling, Virginia` and `Sterling VA` both give `VA`.
- The origin's initials are one letter per word (`Glen Burnie` is `GB`), up to 8 cells with the state and arrow.
- A destination too long for the column is cut at the city, and an ellipsis takes the place of the comma so its state is kept: `DullesInternationalA…VA`. With no state to show (your home state, or none given) it just ends in an ellipsis.
- A route with only an origin shows `S,VA→`, one with only a destination shows `→FortMeade`, and one with neither shows `Route N`.
- The **vendor** stands where a missing destination would: `GB→CVS` for an origin and a vendor, `→Omaha Steaks` for a vendor alone. When there is a destination, the vendor follows it after a dot, dim: `GB→Bowie·CVS`. It is cut to 12 cells (`MaxVendorCells`) and to the room the destination leaves, and left out when less than 4 cells remain, so the destination never loses room to it.
- Routes that would show the same text are numbered in the order they are in the set, so a number stays with its route as the ranking changes: `→Walmart #1`, `→Walmart #2`. A `Route N` name already has its number.
- The home state can't be read from the terminal, so it is a setting rather than detected.

## The selected route

In command mode the form at the top, the same one that adds and edits a route, shows the highlighted route: every field is filled in with its values (pay, miles, duration, deliveries, fit, pickups, origin, destination and the optional details) and follows the highlight as you go up and down the table. It is only a display; `e` edits that route in the form, and `a`, `i` or Enter goes back to the blank form for a new route.

## The highlighted row

In command mode the selected row is underlined and keeps all its colours (fit, alerts, Net/hr, ranks); its rank number is a reversed block. The dim columns stay dim.

## Vehicles

The fit alerts check a route against the **active vehicle**, not a fixed car. `C` in the table (or the command palette) opens the **Vehicles** screen: the list of vehicles with the active one marked `●`; `↑↓` select, `Enter` (or `u`) makes the selected one active, `a` adds one, `e` edits it, `d` deletes it (asking first; the last one stays) and `x` switches the **units**. They are kept in `.vehicles.json` beside the settings; the first run has one vehicle, the 2013 Toyota Prius v, with the numbers picr has always used.

A vehicle has a **name** (blank: its year, make and model, `2013 Toyota Prius v`), a **cargo box** (height, width and depth, in any order), a **payload** and the **driver's weight**. Payload is the figure on the door plaque, the "Tire and Loading Information" sticker (the 2013 Prius v's is 915 lb), or in the owner's manual. The driver is taken off it: 175 lb when none is given (`DefaultDriverLb`), so the Prius v carries 740 lb of cargo. A **note** records where the numbers came from (the Prius v's 89 x 42 x 31 in box, seats down, is deliverd's estimate, not a measurement). The screen shows what the vehicle implies: its **longest item** (the longest side of the box, a very basic guide), the **cargo weight** and roughly how many **boxed items** it holds (`MaxItemsInCar`, 60 for the Prius v, scaled by the volume of the box).

A route whose longest item is longer than the vehicle's longest side, or whose total weight is more than its cargo weight, **does not fit** (`⊘`, red): the same alert and the same Skip verdict as a fit marked `no`, whatever the fit says. The alert gives the numbers. Items, a very heavy item and multi-pickup loads stay in the fit contradiction (`☈`).

**Units** are US (inches and pounds) or Metric (centimetres and kilograms), a setting (`x` on the Vehicles screen, saved with the other settings), US to start. It decides what a bare number means and what is shown first, with the other unit after it (`89 in (226 cm)`); the form's Heaviest, Total and Max dim fields and the table's notes follow it too. A suffix is always understood, whatever the setting: `2260mm`, `226cm`, `34in`, `400kg`, `900lb`. The alert texts about weight that are not about the vehicle (a heavy item) still say pounds.

**Make and model lookup.** When a year and a make are typed, picr asks NHTSA's vPIC service (a free US government service, no key) which models that make sold that year, and says under the form whether the typed model is listed, or which ones are (`vehiclelookup.go`). Only the make and the year are sent. It is a hint: it never changes what you typed, a model it does not list can still be saved, and when the lookup fails the form says so and carries on. NHTSA does not publish cargo boxes or payloads, so those are always typed. The costs screen names the active vehicle; its mpg and wear per mile are the same for every vehicle (per-vehicle costs are on the to-do list).

## The same vendor

While the cursor is off the **Vendor** field of the form, and in command mode on the highlighted row, every route with the same vendor has its row tinted (a faint wash, adaptive to light and dark terminals) and its vendor's name in blue, so one vendor's offers can be seen together as you move through the list. The table's title then ends with the vendor and how many routes in the list have it, hidden ones included: `· "CVS GB" (2)`. Vendors match by their **first word** (`vendormatch.go`): "CVS AB" and "CVS GB", or "Omaha Steaks" and "omaha steaks inc", count as the same, and a leading "the" is ignored. This is looser than the statistics and the verdict, which group by the exact name. If it marks unlike vendors ("Home Depot", "Home Goods"), tighten `sameBrand`.

## The table's headers

The sorted column's heading carries an arrow: ▼ for a sort that puts the highest first, ▲ for the others; the verdict's A column has room for one cell, so its arrow is the small triangle `A▾`. The table is titled "Routes (testdata:3 files,21 routes): ranked by …": what is open (the set's name, `unsaved`, or what is shown together, such as `all saved sets` or `2 selected sets`), how many files that is (only when it is more than one, as in "3 files,") and how many routes are in it, then the sort. It counts every route, including those a filter hides, with a blank line before the typical-values row. That row and the column headings are reversed as one band, the headings in bold, running the full width of the table. The alert descriptions below it have their own "Alerts:" header, shown only when there are alerts.

## How the net pay is worked out

The **Working** tab of the panel under the table (`3`; the same key again goes back to Alerts) shows the numbers behind the highlighted route's Net Pay and Net/hr (or, while typing a route, the route as far as it is typed): the headline from the paid $/hr to the net $/hr, the pay and time, the miles and time with the travel added (or left out, on the route-only basis), what the miles cost on the chosen basis, then net pay and net per hour with their divisions. It is always eight lines. The screen is kept to the terminal's height: when the routes don't fit, the rows scroll to keep the highlighted one in view (the title says which rows are shown); the panel's body shrinks first, then the form's legend goes, then the body.

## Dim columns

The columns that matter least are drawn dim: **Rte/hr** (net per hour *without* the travel, for comparing with the Net/hr beside it, which counts it) and **$/hr**, both in whole dollars. **Pay** is shown in full and as a reversed block (`$57.00`), because the exact amount is how you recognise a route in the Roadie app (it is dim, like the rest of the row, once a route is closed); **$/del** is in whole dollars and not dim. Miles are also whole numbers. The typical-values row sits under the values, not under their rank marks. Rte/hr has no sort of its own.

## Table markers

A delivery count over 8 (`ManyDeliveries` in `route.go`) is shown in yellow, the same warning colour as a tight fit.

A gray superscript `¹`, `²` or `³` after a value gives that route's rank among the three best in that column (`TopRoutesMarked` in `route.go`): biggest first, except fewest miles, shortest duration and fewest deliveries. The marks stay put as you change the ranking, so you can see each column's leaders while sorting by something else. A route that doesn't fit is never ranked.

A dim row above the column headings shows what is typical, so you can see how far a route is from the norm. By default it is the **median** of each column over the routes shown: the middle value, which a few odd routes can't drag (the mean would be pulled by a single $2,000 typo; the median would not move). It is laid out exactly like the headings, using each column's own format, and a filter changes which routes it covers. `n` cycles it:

1. **median** (the default);
2. **mid 50%**, the middle half (25th to 75th percentile) of each column, where that fits the column, and the median where it is too wide;
3. **mean**;
4. off.

The typical values ignore the odd routes; the **outside the norm** alert (`⇅`, below) points them out.

The **`№`** column, right after Route, is the order the route was entered in its set (1, 2, 3, ...), so it can be found again in the source material (the Roadie list, a screenshot). It starts one cell wide and grows with the numbers (10 and over take two cells). A number stays with its route when you sort, filter or edit, and is not reused when a route is deleted; a pasted route gets the next number in the set it is pasted into. A set saved before the numbers were kept is numbered in the order its routes are stored when it is opened, without counting as an unsaved change. It is saved as `entry`.

Two columns then sit side by side, each only as wide as it needs to be (and gone when empty):

- **`⇶`**: three right arrows (`MultiPickupMark` in `tui.go`) for a multi-pickup route. There is no fit column: a tight fit or one that does not fit is an alert (`⊟`, `⊘`), and an easy or unknown fit shows nothing.
- **`⚠`**: the alerts below.

## Alerts

Alerts are things to review, not errors: the route is still counted. Each has a symbol in the `⚠` column and a line in the Alerts tab under the table that explains it, in row order (by the lowest row the line is about). The symbols:

| Symbol | Meaning | Raised when |
|---|---|---|
| `☍` | heavy item | the heaviest item is 50 lb or more (`HeavyLb`): yellow, red over 100 lb (`RedHeavyLb`) |
| `⧉` | possible duplicate | 3 of pay, miles, duration and deliveries match (`DuplicateMatches`), with a $0.50 delta on pay and 5 minutes on duration |
| `↯` | implausible speed | miles ÷ time is over 65 mph or under 5 mph (under 10 mph for a route of 2 deliveries or fewer, which has no stops to explain the time); the alert line says what the net $/hr would be at the nearest plausible time ("At 5 mph (3h:24m) it would be net $12.40/hr if so, now $6.10/hr") |
| `$` | low net pay | net pay per hour (on the basis in use: the drive from home is included with the "route + from home" scope) is under $14 (`NetPerHourWarn`): yellow; under $10 (`NetPerHourBad`): **red**. A route that loses money is far under $10. The Net/hr cell is coloured the same way; with no money alert, a **tight fit** that is not yet confirmed makes the cell yellow too, and confirming the fit (`F`) removes that colour |
| `⧖` | too few minutes per delivery | under 4 minutes each; the alert line says what the net $/hr would be at 4 minutes each |
| `⋮` | many deliveries | more than 8 (`ManyDeliveries`, the same threshold as the yellow count in the Del column) |
| `☈` | fit contradicts the load | an easy fit or a multi-pickup route with an item over 100 lb; or more items than the active vehicle holds (the Prius v: `MaxItemsInCar`, 60, counting the items given, or else the deliveries; another box is scaled by its volume). Not raised for a route already marked as not fitting. A load that is too heavy or an item that is too long is `⊘` (does not fit) |
| `$` (gold) | pay far above the others | $/hr or $/mile over 2x the median, with at least 4 routes. It is the same plain `$` as low net pay, told apart by colour: gold here, yellow or red there |
| `⇅` | outside the norm | a route is far above or below the rest in miles, duration or deliveries: more than 1.5 middle-half widths beyond the middle half (`DeviationFence` in `norm.go`), with at least 4 routes (`DeviationMinRoutes`). The money columns are left to the two `$` alerts. The line names the columns with their value and the typical (median) one; for miles and duration it also says what the net $/hr would be at the typical value (`net $12.40/hr if so, now $6.10/hr`) |
| `⇢` | travel eats the pay | the travel leaves less than 70% (`TravelWarnKept`) of the route's hourly pay or pay per mile: yellow under 70%, **red under 50%** (`TravelBadKept`). A 60-minute route with 40 minutes of travel keeps 60%. The drive measured is the one the miles scope adds to the net (so the alert and the net agree); on `route only`, which adds none, it is the longer leg in miles (from home or to home), and the alert line says that drive is the longest leg and is not in your net. The line reads `travel eats the pay. You are paid for about 1/2 of your time (57%) and 1/2 of your miles (48%). The drive from home is the longest leg, and it is not in your net (route only).`: the shares to the nearest quarter, with the percents |
| `☍` (red) | details that cannot be true | the heaviest item is more than the total weight. It is the same barbell as the heavy flag but always red, since something has to change; a row can show both |
| `↻` | origin and destination are the same | `Sterling, VA` and `Sterling Virginia` count as the same place |
| `⊟` | tight fit | the fit is `tight` (yellow); green once you have confirmed it (`F`, or the flag after Fit in the form) |
| `⊟` (magenta) | fit not known | the fit is `?`; magenta until you confirm it (`F`, or the flag after Fit), then it is the green tight-fit alert. Net/hr is magenta too until then |
| `⊘` | does not fit | the fit is `no` (**red**), and the route ranks below every other, closed or not; or the route's longest item is longer than the **active vehicle**'s cargo box (its longest side), or its total weight is more than the vehicle carries (payload less the driver), whatever the fit says: the line gives the numbers. Either stops the verdict (Skip). Vehicles are on the Vehicles screen |
| `⚑` (blue) | bid offered | you marked a bid offered on the route (`b`, or Space on the form's flag); informational, set by hand |
| `⚑` (green) | bid accepted | the bid was accepted (`B`, or the form's second flag); the same flag, in green |
| `⚑` (red) | bid denied | the bid was denied (`z`, or the form's third flag); the same flag, in a softer red than the red alerts, and informational |
| `?` | missing info | a top-3 route has no fit or no heaviest item |
| `∅` | missing required info | a required field has no value: Posted, for a route saved before it was kept, or Fit (yellow) |

Every alert is yellow unless `LevelFor` in `warnings.go` gives it a reason to be gold (pay far above the others: too much money to be true, so check it) or red: net pay under $10 an hour (the `$`, which includes losing money), a heaviest item over 100 lb (`RedHeavyLb`), travel that leaves under half the pay (`⇢`), and weights that cannot be true (the red `☍`). A new alert is yellow without an entry. In the selected row the symbols are just bold. Every threshold above is a variable at the top of `warnings.go`.

A row shows at most 5 cells of symbols (`MaxAlertCells`). **Red alerts come first**, then the rest in the order of the table above (gold keeps its place), so a red one is always shown. If the row has more than fit, the whole symbols that fit in three cells are kept and the last two cells are a `⁺` and a digit in the normal text colour: how many alerts are left out (`⁺⁺` for ten or more). The Alerts tab lists a row's alerts in the same order, red first, and always have everything.

`D` shows only the routes that may be duplicates of another (combined with the posted filter). `alt+v` shows only the highlighted route's vendor (the same brand, so "Home Depot" and "The Home Depot" go together; combined with the other filters), and again shows all vendors; some terminals need Option sent as Meta for it. The demo set `picr/testdata/alerts-demo.json` has an example of every alert, some on the same route; copy it into the saved-sets folder and open it with `o`.

## Filters

`f` asks how recently a route must have been posted to be shown, in the same format as the Duration field (`2h`, `1h:30m`, `5 39`, `90m`): "posted in the last 2h:00m". Only routes posted that recently are listed (the window slides with the clock); a route with no posted time can't be said to be recent, so it is hidden. The rest are hidden, not deleted. Leave it blank to clear. The active filter is shown under the title and is not saved with a set. `D` is a second filter: only the routes that may be duplicates of another (see Alerts).

## The panel under the table

Under the table is a strip of four tabs, each with its count after a dot (`2 Alerts ·45`) and, below it, the body of the one chosen; keys `1` to `4` (command mode) choose them, and the key of the tab shown goes back to the first. `PgUp` and `PgDn` scroll the body, `v` makes the panel taller.

| Tab | Shows | Strip |
|---|---|---|
| `1 Analysis` (the default) | the highlighted route against its vendor's and carrier's other offers, in this set and in every saved offer (below) | no count: a coloured `▲ Take`, `► Fair` or `▼ Skip` for the highlighted route, whichever tab is shown |
| `2 Alerts` | one line for every alert, in row order, as the `⚠` column explains them; the highlighted row's are set in bold and scrolled into view as you move | the number of alerts; after adding or editing a route, a `◆2` after it counts the alerts about that route (red if any is red, yellow otherwise, dim `◆0` for none), until you add another, move the highlight or the routes change |
| `3 Activity` | every message the app has said, newest first, each with its time | the number of messages; a yellow `◆3` counts those that arrived while another tab was showing, and the tab blinks when a new one comes |
| `4 Working` | how the highlighted route's net pay is worked out (below) | none: it is about one route |

The **Analysis** tab (`1`, shown at start; the key of the tab shown goes back to it) gives the highlighted route's **verdict** and is a few short lines about it, or the route as far as it is typed: where its net $/hr stands (its **net** rank, since the table may be ranked by the verdict) in this set and among all saved offers (read when the tab is chosen; press `4` twice to read them again) against the good line; its **vendor's** and its **carrier's** median net $/hr in this set and in all saved offers, and how far the route is above or below it; how its length band pays for its vendor (with a better band named when it beats this one by `LengthEdge`); how offers posted around the same hour have paid; and, **first**, the verdict: **Take** (over the good line and at least as good as its vendor usually is), **Fair** or **Skip**, the word in bold and the line green, yellow or red. The labels (`Net`, `Vendor X median:`, `Length …:`) are dim and the figures after them are not. **How the advice is decided** (`adviceFor` in `insight.go`): the money first. **Take** is a net $/hr at or over the good line (your Target, or the top quarter of the offers). **Fair** is under it but not materially low: not under both the lower quartile (the bottom quarter) and the median less `FairDelta` ($1/hr) of the offers it is compared with, which are its vendor's if there are `MinGroupN` of them, else all offers, else the `NetPerHourWarn` ($14/hr) minimum. **Skip** is under that. Then the route's alerts change it: some **stop** it (Skip whatever the money: *does not fit*, *details that do not add up*); some **lower it one step**, once however many (*fit not known* until you confirm it, *many deliveries*, *travel eats the pay* when red, *low net pay* when red, an item over 100 lb); and some are only **noted** after "check:" (*tight fit* unless confirmed, *pay far above the others*, an implausible *speed* or *pace*, a *heavy item*, *missing info*). The first line says only that alerts did it (`Fair: over the good line · lowered by alerts`, `Skip: stopped by alerts`); the line under it is the alerts: `Alerts 5: ⊘ ☈ $ ⇢ ⊟ · stopped by: does not fit · lowered by: many deliveries`, the count of the row's alerts, their icons in the colours of the `⚠` column (red ones first), and in words the ones that stopped or lowered it. When the time is too long (an implausible speed under 5 mph, or outside the norm of the routes shown) it also says `best possible net $X/hr ► (now $Y/hr)` with the verdict arrow that net would earn (▲ Take, ► Fair, ▼ Skip, coloured like the verdict): the net $/hr at the slowest plausible speed or at the typical time, whichever is better. The notes are only icons. A route with no alerts has no such line. The money reason (under the good line, under the low end of its vendor's offers) is not an alert, since it is relative to your other offers, so it stays on the first line. The vendor and carrier lines start with the difference, `Δ +$13.83/hr` (this route's net $/hr against the wider median), then `here` and `all` medians with their counts, all set off by dots. Each `Δ` difference is coloured: red for a loss, green for a gain, bright green and bold for a gain of `InsightGreat` ($5/hr) or more. The route is never compared with itself or with an offer entered twice, and a group with under `MinGroupN` offers is marked "few" or left out. It is the highlighted route on the basis in use, so `x`, `m` and `h` change it. The code is `insight.go`.

The last thing the app said is always on the line under the panel, starting with the blue information mark, which is its label (it is the newest message still on show: what the app just said, or the newest entry of the Activity log with the time it was said; an error is red and has no mark), until something newer replaces it, so it is not lost when you press a key. A question (`Delete it?`) shows what was just said above it. The log is kept between runs in `.activity.jsonl` beside the saved sets, limited to the newest 200 messages and 64 KB so it loads at once.

Form feedback ("pay must be a dollar amount", "editing a route") is not activity: it shows on the line under the form's legend, about what you are typing, and is not kept. Errors from anywhere else (a save that failed) are kept.

## The suggestion history

The Carrier, Vendor, Origin, Destination and Fit fields suggest from `.history.json` beside the saved sets: the carriers, vendors and places you have used (origins and destinations together), each with how many routes used it and when last. The most used come first, then the most recent. A route entered or edited in the form is recorded (an edit counts only what it changed), so the suggestions do not depend on reading every saved set and survive deleting an old one. It is limited to the 500 most recent names of each kind. The first time, or when you delete the file, it is built from the saved sets; deleting it is how you rebuild it after copying sets from elsewhere. A new form starts with the carrier last used. The history also remembers, for each vendor, the origin it was last picked up from (`vendorOrigins`): when you change the vendor of a new route, that place is the gray suggestion in Origin (never filled in; Tab takes it). A history file from before this learns the origins from the saved sets the first time.

## Saved sets

`w` saves the routes under a name (asking the first time; today's date, like `20261112`, is suggested as a suggestion, and Tab takes it, or finishes it once you have typed its first digits), `W` saves under a new name, and `o` opens one. A `*` next to the set name means unsaved changes; quitting or opening another set asks before discarding them. After the name on the set line a 💾 says adding or editing a route saves the set, and a ✏️ says saving is up to you; either blinks for about two seconds when a save happens, and **Ctrl+A** (or Alt+A) turns autosave off and on; it is a chord so it is not hit by accident. Once a set has been saved by hand, adding or editing a route in the form saves it again, and the status line says which listing it was (`Saved "today": added →Walmart, $45.00, 12 mi, 1h:30m`); before that, and for deleting, closing, cutting and pasting, nothing is saved until you press `w`.

The message that a set was saved names the folder it went to (`Saved "today" in ~/.config/deliverd/picr`, or the set's own folder when its name has one). Each set is one JSON file in `~/.config/deliverd/picr/` (or `-dir`). That is inside deliverd's config directory, so in the dev container it lands on the same `deliverd-saved-loads` volume and survives rebuilds.

## Notes

- A route marked `no` (does not fit) is shown in red with the `⊘` alert and always ranks last, below the closed routes, whatever it pays.
- Ranking by miles, duration or deliveries puts the fewest or shortest first, and has no tie rule.
- If two routes are within $0.25 of each other on the value you rank by ($/hr, $/mile, $/delivery, total pay, net pay or net $/hr; not miles, duration or deliveries), the shorter one ranks first and both get a `*` in the `#` column. The threshold is `TieTolerance` in `route.go`.
- Apart from that, the ranking uses only the numbers. Fit, pickups and weight are shown beside each route, not scored, so a high-paying tight route still ranks first; read the notes column.
- Weight is in pounds, as in loadcheck.

## Travel miles and the home location (From home, To home)

**The hint area.** Under the costs screen's fields, a **Hint** area (the label in the text colour, the content in the hint colour with the field's name in bold) says about the field you are on: for the costs where the number comes from, for the four home fields what each is for and how it is used (the state fills in bare places and picks the EIA region; the city is looked up on OpenStreetMap; the ZIP is looked up offline in the Census table; the address is the exact start, tried with the city and ZIP and then the state and ZIP, and beats both when found). It fits 80 columns.

**Drive home.** A route with a destination also gets the drive from that destination to home, looked up the same way (same cache and limits) and saved with the route as `homeMiles`, `homeDuration` and `homeFrom` (the destination it was measured from; change the destination and it is looked up again, edit anything else and it is kept). It shows in the **To home** field (`55 mi 55m`), in the Notes column (`🏠 home ~55.0mi 55m`) and in the breakdown ("Home from"). It is information only: net pay does not count it. Type over it and the typed numbers are kept and not looked up again. It needs a home set on the costs screen (`g`): until there is one, the From home and To home fields say `Home config required` in place of their hints (From home does not when you are somewhere else with `l`), and the status line says so once.

Blank travel miles are looked up as road miles on OpenStreetMap (Nominatim for places, OSRM for the drive), from home or from where you are (`l` / `L`). Answers are cached in `.geo.json` beside the saved sets, and requests are spaced and backed off to respect the services' limits. The lookup for a route starts **while you type it**, not after you add it: the form opens with the origin and vendor from your last route, and a lookup starts for them as soon as the form is open (and again whenever you move off the Vendor or Origin field with new text, never mid-word). It only fills the cache, so adding the route then finds its travel miles already answered. Nothing is applied until the route is added.

Lookups queue one behind another (about three seconds each for a new place), so each one's 30-second limit starts when it gets its turn, not when it was asked; one that still times out is tried again after 20 seconds, up to 3 times, before it is given up on. While they run you can watch: each answer fills its routes in at once and the status line says how many places are done of those sent (and how many are waiting to try again); a "Looking up travel: 3 of 14 places done" line stays up through key presses. When every lookup is finished a summary goes on the status line: how many places were looked up, how many routes were filled in and in which sets, and which places couldn't be found and why. If that travel can be kept in a file, it is **saved at once, without asking**, and the status line, the message line under the panel and the Activity log say so (`Saved the travel into "monday" in ~/.config/deliverd/picr`): into the open set, or, when all the sets are shown together (`O`), into each set that got some, changing nothing else in the files. It only fills travel you left blank, never over a number of yours, and it is not asked about, so it never interrupts typing in the form. It is left for you (`w`) when the set has no name yet, or when you turned autosave off (`Ctrl+A`), since that leaves saving to you; a save that fails says so. Lookups made while all the sets are shown never count as unsaved changes. The form can't be entered at all while the sets are shown (the fields at the top are only a read-out of the highlighted route).

**To the vendor's shop.** When a route has both a vendor and an origin, the drive is measured to the vendor's shop in the origin's city (a place search for `Walmart, Glen Burnie, MD`), not to the city's centre, and that more accurate number is the route's travel. The first match is used. The notes column marks what the travel was measured to: `🛍️` the vendor's shop (the street address found, without the city, is beside Travel mi in the form, on the status line, in the breakdown under "Travel to" and in the lookup summary; the city case says `city centre`) or `🚕` the city (no vendor, or the shop wasn't on the map). If the first match is the wrong branch, **`V`** on the route clears its travel and looks for the next match (up to 5; past the last it goes back to the first); the choice is saved with the route as `vendorPick`. Routes measured to their city before the vendor could be found are measured again to the vendor. Editing a route's vendor or origin looks the travel up again; typed travel numbers are never replaced. Searches, including ones that found nothing, are cached in `.geo.json`.

**The origin's address.** Under a looked-up origin's value, indented under it, picr shows what the drive was measured to: its street address (the vendor's shop), "ZIP 20774" or "city centre", with no icon of its own (the one by the label says how exact it is). The icon for how exactly it was located is by the Origin label (📍 for a shop, which is found at a street address). The line is cut to its column.

Home can be a street address, a city, a ZIP, or any of them together; the smallest area is used, so an address makes **From home** and **To home** more exact than a city or ZIP (the **Home address** field of the costs screen, `g`, takes `123 Main St`, with the city and state above it; it is sent to OpenStreetMap's Nominatim like the city, and nowhere else; saved as `homeAddress`; adding or changing it measures travel from home again from the more exact place). If the map files the address under another locality than your mailing city, it is also tried by state and ZIP. **The address is checked before it is saved, without leaving the costs screen:** Tab out of the city, ZIP and address fields and the lookup appears under the fields (the one used is marked `◀ used`). When you press Enter on the last field with a changed home that has an address, picr waits for that lookup if it is not done (any key stops the wait) and, if the match is doubtful, keeps you on the screen with the map's own name for what it found and the reason: found without the city, found as a street but not that house number, or not found at all (home would be the city's or ZIP's centre). `y` keeps the address and saves, `n` removes it and saves, `Esc` goes back to editing. An exact match, a home with no address and an unchanged home are saved at once (shown on the costs screen, `g`, and summarised on the status line after saving; each result says whether it was found offline, from the Census table or the cache, or needed the network). ZIPs are looked up **offline** from the Census Bureau's 2025 ZCTA Gazetteer (`data/zcta.csv.gz`, 33,791 ZIPs with centre and land area). To refresh it, download the new Gazetteer ZCTA file and run `python3 -I data/build_zcta.py <file>.txt data/zcta.csv.gz`. A ZIP missing from the table falls back to Nominatim.

## Gas price from the EIA

`p` (or the palette's "Fetch this week's gas price") sets the gas price to the US Energy Information Administration's latest weekly regular-gasoline average for your home state's region (Maryland is PADD 1B, the Central Atlantic; a state with no regional price gets the national average). With a key set, picr also refreshes it at startup once a week. A price you type on the costs screen is kept: only `p` replaces it, and the EIA price stays beside yours for comparison.

It needs a free API key: register at <https://www.eia.gov/opendata/register.php> (the key is emailed), then enter it in the **EIA key** field at the bottom of the costs screen (`g`). The field is masked, a saved key is never shown again, a blank field keeps it and `-` removes it. Saving a key checks it with a real request, and **the costs screen stays up until it is confirmed**: it says `Checking the key…`, then, when the key works, goes on to the routes. A key that is rejected by the service or couldn't be checked (for example no network) keeps you on the screen with what came back and `Enter the key again…` (Esc leaves). The message is also on the status line and always in the activity log, so it can be read later on the routes screen. The key stays saved in all three cases. A key that works also fetches the gas price at once. Keys are kept one per file in `.secrets/` beside the saved sets (folder `0700`, file `0600`), and the environment variable `EIA_API_KEY` overrides a saved key if you set it. The key is only ever sent to api.eia.gov and is removed from any error message. The client is in `eia.go`, the secret files in `secrets.go`; a new secret is one line in the `Secrets` list and gets its own masked field.

The price is data from the U.S. Energy Information Administration (EIA), and picr names it wherever it shows it. picr is not endorsed or approved by the EIA, and it does not use the EIA logo, which is trademarked.

## Taxes and the after-tax basis

Gig pay is self-employment income. The **Vehicle + tax** basis (`x`, the default) takes off, per route, what its pay would owe: the pay less the IRS mileage deduction on the route's own miles is the profit; **self-employment tax** is 15.3% of 92.35% of it; **federal income tax** is your rate on the profit less half the self-employment tax and a 20% business-income deduction; **Maryland and county income tax** are your rates on the profit less half the self-employment tax. The arithmetic is in `tax.go`. It uses marginal rates, as if each route were the next dollars you earn, and ignores the standard deduction, credits and the Social Security wage base, so it is a planning estimate for choosing jobs, not tax advice.

The rates are on the costs screen (`g`), each with its source and date like the cost numbers, and start as a married couple filing jointly in the 12% federal bracket in Anne Arundel County: **12%** federal, **4.75%** Maryland, **2.70%** county (read 2026-11-16: the IRS rates page still showed 2025 tables, the 2026 bracket comes from Rev. Proc. 2025-32 as reported by NerdWallet; Maryland from the Comptroller's 2026 withholding memo, which lists single filers, so the joint upper limit of the 4.75% band is not read from a document; the county from the Comptroller's Tax Alert of 2025-12-22). The same screen has a **Target $/hr**, the net $/hr you call a good job (blank: the top quarter of the offers is good).

Two rows of the periodic table watch the tax rules, and check themselves when due (every January 1) at startup, or with `Ctrl+G`: **Fed tax** reads the IRS rates page's joint-filer table and its tax year, and **MD tax** looks for the Comptroller's withholding memo for this and next year (the Maryland rates page needs a browser). A page that matches the last look marks the item checked by itself. One that differs, or the first look, leaves it due and says what to read; a program cannot safely turn a changed page into new rates, so you read it, update the rate if it moved, and press `Ctrl+T`. The fingerprints are in `.taxcheck.json` beside the saved sets. The code is `tax_check.go`.

## Analysis

`A` in the table opens an analysis of **every saved offer** (all the sets, read when you open it, so unsaved changes on screen are not in it). An offer entered twice (the same vendor, three of pay, miles, time and deliveries alike, posted within a day) counts once; the screen says how many it left out.

- **Summary**: offers, what a typical offer pays (average and median, never a total, since you cannot take every offer) with its hours and miles, $/hr, net $/hr and median net $/hr on the screen's basis, pay per mile, how many offers are good, and **the tax**: what these offers would owe if you took them all (or, filtered to accepted, what you owe), split into self-employment, federal, Maryland and county, with the share to set aside. The tables show **average and median pay per offer**, not summed pay. The rates ($/hr, net $/hr) are totals over totals, so a long route counts for more than a short one; the median is of the offers' own net $/hr. The tax figure is the one sum: it is what taking them all would owe.
- **Best and worst offers**: the top three offers by net $/hr and the worst one, each on a line with its vendor, origin and destination, pay, miles, time, when it was posted, what became of it (accepted, denied, bid offered) and the set and number to find it by.
- **Good** is your Target $/hr (`g`) or, with none set, the top quarter of the offers on screen.
- **Advice**: *Take* (vendors, origins and carriers whose median net $/hr is good, over at least 3 offers), *Watch for* (good ones with too few offers to call yet, and those whose offers usually go within an hour), *Best time to look* (the hours and weekday where good offers are more common than overall) and *Route length*: whether shorter or longer routes pay better overall and **per vendor** (for example, prefer short routes for one vendor and long ones for another), only when the two bands being compared each have 3 offers and differ by at least $2/hr.
- **Tabs** `1`-`8` (or `←` `→`): carrier, vendor, origin, hour posted, weekday, length, **heaviest item** (bands under 25, 25-50, 50-100 and 100+ lb, where 50 and 100 are the alerts' heavy and very heavy; offers with no weight are left out and the screen says how many have one), and a **vendor × length** matrix of median net $/hr per length band with the best band in green. Groups under 3 offers are dim and left out of the advice. `s` changes the sort, and the sorted column's heading ends in the same arrow as the Routes table (▼ biggest first, ▲ a to z or smallest first; the hour, weekday, length and weight tabs start in the order of their first column, so it has the ▲). Under each table (below the scroll line) a line says how many of the offers carry the detail the tab groups by ("46 of 173 offers say how heavy their heaviest item is; the rest are left out"), and what becomes of the rest. Like the Routes table, a gray superscript after a value ranks the three best groups in that column, whatever the sort. The three best by **median net $/hr** are also picked out whatever the sort: a soft gray row (lighter the lower the rank), a green bar `▌` in front of the name, and the median itself in bold green, greener the better (chosen from 14 ways tried; the row has no green of its own). `l` switches the length bands between route miles (under 30, 30-60, 60-100, 100+) and route hours (under 1, 1-2, 2-4, 4+).
- `x` changes the screen's own basis and `m` its miles scope (they start on the default, Vehicle + tax · route only, whatever the table is on, and leaving does not change the table's), `f` cycles all offers, bid on, accepted, and `r` all time, 7 days, 30 days. `↑` `↓` scroll.

The thresholds are named variables at the top of `analysis.go` (`MinGroupN`, `GoodTopShare`, `WatchOpen`, `LengthEdge`, `LengthBandsMi`, `LengthBandsHr`). "Open" in the table is how long you took to close an offer by hand, not how long it was really up.

## Where the costs came from

On the costs screen every cost has one dim line beside it in a fixed shape: `User 26-10-31, EPA 41 26-11-01, Δ 0 (0%)`. `User` and its date appear when the number is one you set (your mpg is always manual: it is your own average), then the source's number and the date it was retrieved (dates are yy-mm-dd) (EPA for mpg, EIA for gas or AAA until one is fetched, IRS, and the wear estimate, "Est."), then how far yours is from it in units and percent. The line turns yellow when yours differs. The supporting detail (fueleconomy.gov, the EIA week and credit, the wear arithmetic) appears below the fields for the cost you are on, and is in `COSTS.md`. The code is in `overrides.go`.

## Periodic actions

Some things need redoing now and then. A table at the bottom of the costs screen (`g`), laid out like the routes table, always lists them, soonest due first, as a reminder each time you are there: whether it runs itself, how often, when it was last done and when it is next due, with the time in words. A row turns yellow when due or late. The rows for the cost you are on are underlined with a reversed number.

```
Periodic: soonest due first (1 due)
Underlined rows are for the cost you are on. Yellow: due or late.

#   Periodic    how    every    last done               next due
1   Gas price   auto   weekly   never                   now
2   IRS rate    manual Jan/Jul  26-10-31 (2 days ago)   27-01-01 (in 2 months)
```

| Item | How often | Automatic? |
|---|---|---|
| Gas price (EIA) | weekly | yes, at startup, with a key; `Ctrl+G` or `p` runs it now |
| IRS rate | Jan 1 and Jul 1 | no |
| Pay limits (what a realistic pay is) | every 6 months | yes, at startup when due; `picr -pay-limits -write` runs it by hand |
| Fed tax, MD tax (the tax rules) | yearly, from Jan 1 | yes, at startup when due, or `Ctrl+G`: it fetches the page and compares it with the last look |
| Your mpg, EPA rating, AAA default price, ZIP table | yearly | no |
| Maintenance (your real cost) | first due 27-08-06, then yearly | no |
| Costs check | every 3 months (the stale-costs warning) | no |

`Ctrl+G` updates the cost you are on now. Only the gas price can be fetched; for the rest it says where to check, and you type the new value into the field. `Ctrl+T` marks it checked today, even if nothing changed, and saves the date in `.periodic.json` beside the saved sets. The main screen warns when a manual item is due. The list is `PeriodicItems` in `periodic.go`; adding an item is one entry.

## Short and narrow screens

When the form needs more rows than the screen has, it gives up lines in this order: the Home, Here, From here and To here lines under the columns (a wide screen has them in a third column, which costs no row), then the Vehicle line and the Notes line. The title line always names the active vehicle, and when the Notes line is gone and the route shown has notes it adds `✎ notes: M`; `M` in the table puts the highlighted route's notes on the status line (cut to the screen width).
