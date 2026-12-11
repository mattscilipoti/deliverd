# picr-web

picr as a web page: enter each candidate delivery route and it ranks them by net pay per hour (or pay, per mile, per delivery), and flags the ones that are tight, heavy, far away or too good to be true. It is the same tool as [picr](../picr/README.md), the terminal one, and gives the same answers: the alerts, ranking and numbers are ported from its Go code and checked against it (see Tests).

It is **local-first**: everything is kept in your browser (IndexedDB), nothing is sent anywhere, and once it has loaded once it works offline. Plain JavaScript modules, CSS and HTML, no framework and no build step. Later it will sync between one person's devices peer to peer (see Syncing later).

## Run

```
./serve.sh            # http://localhost:8080   (./serve.sh 9000 for another port)
```

Any static file server works (`python3 -m http.server`, nginx, a folder on a phone's web server). Open it, and on a phone use "Add to home screen" to install it. A service worker keeps the files, so it opens offline; a new version shows on the second visit.

`?` opens the key list and field formats. To bring picr's data in, press **Import** and choose its files (they are in `~/.config/deliverd/picr/`).

## What is the same as picr

- **The form** has picr's fields in its order. When you leave a field, what you typed is replaced by what it was read as: `5 39` becomes `5h:39m`, `$45.50` becomes `45.5`, `e` becomes `easy`, `3pm` becomes the full date, time and zone, `Bowie` becomes `Bowie, MD`. A field that doesn't read is left as typed, with the reason under the form. Posted is filled in when you leave Pay. Carrier, origin and vendor carry over from the last route. A gray suggestion from your saved sets (most used first) follows what you type; Tab or a tap on ⇥ takes it. (`js/core/formnorm.js`, `suggest.js`)
- **The table** is ranked by net $/hr, with `s` / `S` stepping through the other columns, closed routes sunk to the bottom and routes that don't fit below them, the shorter route winning when values are within $0.25 (marked `*`), the top three of each column marked ¹ ² ³, and the typical-values row (median, middle half, mean, off). (`rank.js`, `stats.js`, `columns.js`)
- **Alerts** are all there, with picr's symbols, colours (yellow, gold, red), order and text: heavy, duplicate, implausible speed, low net pay, too few minutes per delivery, many deliveries, fit contradicts the load, pay far above the others, outside the norm, travel eats the pay, details that do not add up, same origin and destination, missing info on a top route, missing required info, tight fit, does not fit. The thresholds are in `js/core/config.js`. (`alerts.js`, `dups.js`)
- **Net pay** is the pay less the cost of the route's miles plus the travel miles, spread over the route's time plus the travel time, on the estimate (gas + wear), IRS rate or gas-only basis. The working is shown for the selected route. (`settings.js`, `breakdown.js`)
- **Posted and closed**: every route has a posted time (a missing one is an alert), is closed by the end of its day in the time zone setting (checked on open and once a minute), and can be closed or reopened by hand. (`route.js`, `when.js`, `zone.js`)
- **Costs** (`g`): mpg, gas price, IRS rate, wear allowance, home state, city and ZIP, time zone, and each number's source line (`User 26-10-31, EPA 41 26-11-01, Δ 0 (0%)`), yellow when yours differs. The defaults are the same as picr's, dated 2026-10-31, sourced in [picr/COSTS.md](../picr/COSTS.md); refresh them together once a year. A warning shows when the costs were last saved over 3 months ago.
- **Keys** on a keyboard, when you are not typing in a field: `Esc`, `↑↓`/`jk`, `e d u s S f D n x b r g o O N w a ?`, and `Ctrl+X` in the form to close the route now and add it. (`js/ui/keys.js`)

## What is different

- **No Save, and no sets.** Every change is written to the browser's database as you make it, so there is no unsaved state. All routes live together in one pool: importing a picr file adds its routes to it instead of making a set, and `w` exports everything as one file.
- **Today first.** The table shows the routes posted **today** (in the time zone setting) until you pick other dates: under the table's controls, **Posted** is Today, Date range (from / to, either may be blank) or All dates. The title says how many routes the dates hide, and how many have no posted time (those show only under All dates, since they were never posted on a day). Alerts, duplicates and the typical row look only at the routes shown, as picr's filters do.
- **A phone layout.** The form folds behind "+ Add a route" and the table shows route, alerts, Net/hr and Pay; wider screens add the other columns, and a tap on a row opens its details, working, alerts and Edit / Close / Delete.

## Your data, and picr's files

Everything is kept in IndexedDB in this browser, per address (so `localhost:8080` and a hosted copy are separate). Clearing the site's data deletes it, so export what matters.

- **Import** (the button, `o`, or drop files anywhere on the page) reads any number of picr's `.json` sets, including old ones that say `start`/`end`, and adds their routes to the pool. A route already here is skipped, so importing the same file again, or a file that overlaps another, adds nothing new; a route counts as the same when its posted time, pay, miles, duration, deliveries, places, vendor and carrier are. If none of the imported routes are in the dates shown (a file with no posted times, for one) it switches to All dates so you can see them, and says so. The detail of an imported route says which file it came from.
- **Export** (the button, `w`) writes every route, not just the ones shown, as one picr file (`picr-web-2026-11-03.json`) that picr opens from its sets folder, `~/.config/deliverd/picr/`.
- **Entry numbers** (`№`) are given pool-wide, in the order routes were added or imported, since two files' own numbers would clash; a route keeps its number when it is edited or sorted.
- A first version of picr-web kept named sets; on first start any such sets are merged into the pool the same way.

Inside, every route and settings field has an id and a change stamp, and deleting leaves a tombstone, which is what syncing needs (below). Durations are milliseconds and times epoch milliseconds in the browser; the files picr reads and writes have nanoseconds and RFC 3339, converted in `js/core/picrjson.js`. Keeping routes in groups would not help storage here (a few thousand small records in one IndexedDB store), so there is no grouping. The Go picr keeps one JSON file per set instead; its README ("Saved sets", for developers) says what files are good for and when a database (here, IndexedDB already; there, SQLite as a rebuildable index) is worth considering.

## Not yet in picr-web

These are in picr and not here yet, in the order they're planned:

1. **Travel lookups**: blank travel miles looked up on OpenStreetMap (Nominatim and OSRM) from home, the vendor's shop in the origin's city, `V` for the wrong shop, the offline ZIP table. Travel can be typed now, and counts in net pay, the alerts and the working. Home city and ZIP are stored for it.
2. **EIA weekly gas price** (key kept on the device), and the periodic-reminders table (IRS rate, mpg and the rest).
3. Command palette, copy / cut / paste of routes, `v` (the alerts are always listed), `.settings.json` import, and the `-dir` idea of several saved folders (not needed: there is one pool).

## Syncing later

One person, several devices, no server: devices pair by scanning a code or pasting an offer and talk over WebRTC data channels. Records merge by their hybrid-logical-clock stamp (`js/db/hlc.js`), the later change winning per record, and per field for the costs, so two devices that changed different numbers both keep theirs. Deleting is a tombstone so it syncs too. No CRDT library is needed for that; if two devices editing the *same* route turns out to lose changes, look at one then. Nothing in the repository (`js/db/repo.js`) assumes a single device.

## How it is laid out

```
index.html, styles.css          the page
js/core/    no DOM, no storage: everything picr computes (each file says which Go file it ports)
js/db/      IndexedDB or in-memory stores, the repository (stamps, tombstones), the clock
js/ui/      view.js (HTML for the table from the state), form.js, dialogs.js (costs, help, prompts), app.js (state and actions), keys.js
sw.js, manifest.webmanifest     offline and install
test/       node --test; e2e/  the browser test
```

## Tests

```
npm test                      # node --test "test/*.test.js"  (no install needed)
```

- `test/crosscheck.test.js` compares ranking, every alert's text, kind and colour, the alerts column, the top-three marks and the typical row with what **picr's own Go code** gives for `picr/testdata/alerts-demo.json` (`test/golden/alerts-demo.json`). If you change the alert rules in picr, regenerate it.
- `fixed()` in `parse.js` rounds halves to even like Go's `%.2f`, so the two tools print the same cents.
- `test/sw.test.js` fails if a file is missing from the service worker's list: raise `VERSION` in `sw.js` when the list changes.
- `test/range.test.js` and `test/db.test.js` cover the date range (midnight to the last second in the zone, both end dates included) and the pool: import numbering, skipping what is already there, merging old sets.
- `e2e/e2e.mjs` drives Chromium through the whole page: import and re-import, alerts match picr, the today / range / all dates filter, keyboard entry, suggestions, edit, close, costs, reload, export, offline and 360 / 390 px phones. It needs `npm i` (Playwright) and the app served: `./serve.sh 8765 &` then `npm run e2e`.

## Known limits

- The alert symbols (`☍ ⧉ ⇅ ⇢ ⊘ …`) come from your system's symbol fonts; a device without one shows a box. The names are in the tooltip and the lines under the table.
- Times use the browser's `Intl` zone data, so a time zone name must be one it knows (the Costs dialog lists them).
