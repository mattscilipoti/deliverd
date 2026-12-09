# Daybook: to-do

Updated 2026-11-22. **daybook** is the job of reviewing and interpreting trip data that is already in the
database. It takes over what was prototyped in `triplog/scanin/web/index.html` apart from reading handwriting.
`[x]` marks what already exists.

**Where daybook lives now (2026-11-22).** There is no separate `triplog/daybook` program. The job is being done by
the **Analysis tab of the triplog TUI**, over `triplog/core/analysis.go`: gaps, checks, blank entries with suggestions
a person accepts, the confidence line. The open items below belong to that tab unless a separate daybook is planned
later (a planning session may still decide that); until then, "daybook" in this file means the Analysis tab.

## The boundary

| scanin (web tool, stays) | daybook (TUI) |
|---|---|
| PDF → page image; keeps the scan files | Works on data; **never needs the scan** |
| Handwriting → fields per line; keeps a line's data together | Validate, verify, correct, add, delete rows |
| Shows the scan beside the rows; **fixes reading problems** (7 or 2, smudged time, struck-out value) | Rules: carrier, vendor memory, tolls, cancels |
| Reports confidence and what it could not read or associate | Gap kinds, breaks, time, summaries |
| Writes the staged tables | Tax check; analysis; follow-ups; reports |
| | Publishes verified days from staging into the real tables |

scanin's review page keeps only what is about reading: the scan, row numbers on it, editing the read values,
confidence and reading problems. Everything about interpreting the data moves here.

## Chain of evidence (required)

Keep the evidence trail as scans are imported and as updates are made.

- [x] Every scan is registered by SHA-256 when imported (`documents`), and an append-only, hash-chained
  log (`evidence`) records it; `VerifyEvidence` shows any tampering (triplog/core).
- [ ] scanin registers each scan on import, refuses a scan whose bytes differ from the one registered
  under that name, and has a `verify` command (re-hash `scans/` against the registry and verify the chain).
- [ ] Log, with who and when: each row read from a page (page, position, the text as written, confidence),
  every change a person makes (field, from, to), every verification, every publish.
- [ ] Every published entry keeps its `source_ref` back to the page and row, and the page's SHA-256.
- [ ] Scans are never edited or deleted by any program; the `scans/` directory is the originals.
- [ ] Re-reading a page appends to the trail and shows a diff; it never overwrites.

## Data layout (decided)

- One SQLite file per device, in its own **data directory** outside the code repo (default
  `<user config dir>/deliverd/triplog/`, since 2026-11-21), with the scan files in `scanin/scans/`. The data directory is
  backed up separately; the method is not chosen yet (a private git repo with text snapshots was
  suggested). Throwaway test databases go in temp directories.
- A shared Go module `triplog/core` holds the schema, migrations, HLC, validation, import/apply, staging and
  rate math. `tui`, `scanin` and `daybook` use it through a `go.work` at `triplog/`.
- scanin writes **staging tables only**; daybook publishes verified days to the real tables. Only the
  real tables sync between devices later.

## Foundations (do first)

- [x] `triplog/core` exists: store, HLC, types, validation, summary and import moved into it, with the
  tests; the TUI keeps thin aliases (committed).
- [x] HLC stamping for several programs on one file: a node id per program, and the latest stamp read inside
  the write transaction (`OpenSQLiteAs`).
- [ ] Staging tables (`staged_sessions`, `staged_entries`: read problems, raw text, scan position,
  confidence, review state, original reading), written by scanin through the core.
- [ ] Publish: staging → real tables, with a dry run, idempotent by id, and **never overwriting a human edit**
  (a re-read page shows a diff instead).
- [x] Seven optional entry columns: `ended_at`, `gap_kind`, `expense_kind`, `follow_up`, `source`,
  `source_ref`, `read_confidence` (triplog/tui, committed).
- [x] `triplog -import` with a dry run (to be replaced by publish).
- [ ] Tax columns once agreed: `tax_class` on entries; `start_place`, `end_place` and the leaving-home and
  got-home readings on sessions.
- [x] Data directory setting (`-dir` / `TRIPLOG_DIR` / `-dev`) in core, the TUI and scanin, with a confirmed
  first run that creates the directory and database.
- [ ] Backup and restore (method to be decided).

## Review core

- [x] 2026-11-19: analysis (gaps with guesses, rule checks, toll targets) is in `triplog/core/analysis.go`; the TUI has an Analysis tab. Other UIs next; scanin's Analysis tab is to be retired.

- [ ] Day list: which days need review, with tax and analysis status.
- [ ] Row view and edit: time, ended at, odometer, action (incl. cancel and reason), carrier, vendor, pay,
  expense and its type, note, follow up. Add and delete rows.
- [ ] Validation: times and odometers in order and inside the session; money not negative; a reason only on
  a cancel; a pickup needs a carrier (a delivery without one is a warning).
- [ ] Per-row **verify**: required for rows with something to decide; blocked while items are open; editing
  a verified row reopens it; verifying moves to the next row.
- [ ] To-check list, numbered; fill-in items resolved automatically and kept as an audit trail.
- [ ] Keep each row's first reading; show corrected versus accepted.
- [ ] Totals in view (deliveries, gross, expenses, net, miles, hours, $/hr, $/mi).

## Rules (each with its source in the prototype)

- [ ] **Carrier**: required on pickups; flagged on deliveries.
- [ ] **Vendor → carrier memory**: fill a blank carrier when every earlier entry for that vendor agrees
  (a query over reviewed entries); mark it inferred and queue a confirm. (`applyVendors`)
- [ ] **Carrier from the pickup** when the link is clear.
- [ ] **Tolls** belong to the delivery that needed them; move a pickup's toll to its only delivery, or the
  delivery for the same vendor when pickups are stacked, else leave it with `follow_up`. Gray-area rule for
  old logs: a toll between a delivery and the next pickup belongs to the pickup below. (`tollTarget`)
- [ ] **Cancels and X rows**: flag every X; a delayed pickup is not a cancel; link the rows.
- [ ] **Review the suggestion confidences** (`triplog -suggestions`) every month or two while blanks are being filled: compare each rule's accepted rate with its stated confidence in `core/suggest.go`.
- [x] **Blank time or type**: stored as blank (not guessed); Analysis suggests a value, a person accepts it (2026-11-22). Replaces "time approximated by user".
- [ ] Pickup–delivery link (`pickup_id`) so rules stop guessing by vendor and order.

## Gaps, breaks and time

- [x] Rate math uses `ended_at` and `gap_kind`; only `off` is left out (triplog/tui `summary.go`).
- [ ] Gap candidates (90 minutes or more) with a **guessed kind, confidence and reasoning**; one key to
  accept; unanswered gaps count as worked. (`gaps`, `guessGap`)
- [ ] Kinds: worked, waiting, relocating, delay, off; a delay keeps its cause (the 10/29 I-95 closure).
- [ ] A way to mark a gap shorter than 90 minutes.
- [ ] Breaks and long entries with `ended_at`.

## Tax (a short, separate check: a few readings per day)

- [ ] Day start and end (time, odometer, place), each possibly blank. The import and lab only correct them; **Analysis asks for what is missing** (a finding and a count on the tab). Place is the first or last entry's action: home, office, staging zone (decided 2026-11-22).
- [ ] Home → work area, relocations, not-worked stretches, work area → home, each with a category
  (commute, business, personal) and each verified.
- [ ] Dash started at the work area: the leaving-home reading, or mark it not logged.
- [ ] Arrival home forgotten: offer the next logged day's starting odometer unless that day started at the
  work area; add a real home entry. (`arrivalForm`)
- [ ] Expenses: what each was for, verified; tolls need receipts (follow-up list).
- [ ] Day totals reconcile to the odometer: total, business, commute, personal, uncategorised.
- [ ] Tax verification reopens when anything it covers changes; a day can be tax-verified before its
  analysis is reviewed; **import tax information without the rest**.
- [ ] Yearly odometer at the start and end of the year (obdx can supply it).
- [ ] State that this is a record, not tax advice.

## Analysis and reports

- [ ] Active, waiting, relocating, delay and break time per day; average time between jobs.
- [ ] Pay per job and per hour with and without a delay.
- [ ] Follow-up list: tolls to assign to a delivery, receipts to attach.
- [ ] Show the new fields in the live-logging TUI.

## Housekeeping

- [ ] Table-driven tests for each rule; CI jobs for core, daybook and scanin.
- [ ] Update the api and mobile copies of the rate math when sync is built.
- [ ] Decide whether daybook also edits live-logged days.

## Decided 2026-11-22 (import, lab, analysis)

- [x] The import is a transcription: start and end are corrected in the Overview (time, odometer, place), any may be blank; nothing blocks on them.
- [x] The field is the **Action**. New values: `staging_zone` (shown Staging, paper S), `office` (O), `accepted` (Accepted Bid, A; was `offer`), `delivery` (was `deliver`); old names are migrated and still read. See GLOSSARY.md.
- [x] A session has an optional **vehicle** name (a plain list; the user keeps names unique).
- [ ] Per-vehicle odometer checks and mileage rollups, with a total beside them.
- [ ] The setting "home is my office from this date" (decided with the tax preparer), and the trip rules that read it: home to pickup/delivery is commute, questionable, until it is set; office to anything is business.
- [ ] The trip-category table for the pairs not yet settled (see GLOSSARY.md, Action section).
- [ ] Analysis findings for a missing start, end or place, with a count on the tab.
- [ ] **A time the driver wrote wrong (added 2026-11-29, 11/08 11/9 section: 15:59 written, 14:59 meant).** Scanin keeps the time as written and doubts it (the time goes back past the entry below it). Analysis suggests the correction by the same rule as the 12-hour times: a time out of order that one changed digit (15:59 to 14:59) would put in order, shown as a suggestion for a person to accept.
- [ ] **Days, shifts and pauses are Analysis's to work out (added 2026-11-29, from 11/08).** One scanned page can hold several shifts and several days (11/08: two shifts on 11/08, then a 11/9 date line and a third). A date line on its own line only says "the rows below are on this date"; it can start a new day or just a new shift on the same day. Scanin does not decide which: it carries the date, time and partial odometer forward, keeps the date lines as markers (not entries), flags implausible jumps, and exports one session per written date (a page with two dates is two sessions; a new shift on the same date stays in the session), each entry stamped with its own date. Analysis regroups the entries into shifts, decides what a pause means (off the clock, the unlogged miles between two entries, such as 261418 to 261428), and the hours and miles per shift.
- [ ] The Overview's place list (home / work area) becomes the action values above; migrate "work area".
- [ ] The reader's S letter currently maps to home; decide whether S means staging zone for new logs.

## Open decisions

1. The backup method for the data directory.
2. The tax columns, and what a tax-only import carries.
3. Whether tax verification alone counts a day as reviewed.

## Prototype code to port from scanin, then remove

`triplog/scanin/web/index.html` and `checks.go`: `validate`, `syncAuto`, `gaps` / `guessGap`, `applyVendors`,
`tollTarget`, `taxModel`, the originals snapshot. They are the reference. Until daybook does the same,
scanin's page stays as the interim tool with **no new features**. After the port scanin keeps: ingest, the
scan beside the rows, reading corrections, reading problems, staging.

## Monthly miles: personal, business, projections

- [ ] Analysis: miles per month split into business (inside shifts) and personal (odometer between shifts), from the
  odometer and the imported shifts. Projections for the quarter and the year, with the basis shown (days of data,
  per-day rate) and labelled as an estimate until there is a full month.
- First estimate (2026-12-01, 15 logs, 10/25 to 11/13): odometer 4,079 mi in 20 days, about 204 mi/day, about 6,200 mi
  a month all driving; inside logged shifts 3,390 mi (83%), about 5,100 a month as a floor. Gaps between logs include
  unlogged work days (10/27 unread, 11/06-07), so business and personal cannot be split from logs alone yet.
