# Log processor (review TUI): to-do

Updated 2026-11-11. The log processor is a **Go TUI** (`triplog/review`, name to be chosen) that reviews and
interprets trip data that is already in the database. It takes over what was prototyped in
`triplog/scanin/web/index.html` apart from reading handwriting. `[x]` marks what already exists.

## The boundary

| scanin (web tool, stays) | log processor (TUI) |
|---|---|
| PDF → page image; keeps the scan files | Works on data; **never needs the scan** |
| Handwriting → fields per line; keeps a line's data together | Validate, verify, correct, add, delete rows |
| Shows the scan beside the rows; **fixes reading problems** (7 or 2, smudged time, struck-out value) | Rules: carrier, vendor memory, tolls, cancels |
| Reports confidence and what it could not read or associate | Gap kinds, breaks, time, summaries |
| Writes the staged tables | Tax check; analysis; follow-ups; reports |
| | Publishes verified days from staging into the real tables |

scanin's review page keeps only what is about reading: the scan, row numbers on it, editing the read values,
confidence and reading problems. Everything about interpreting the data moves here.

## Data layout (decided)

- One SQLite file per device, in its own **data directory** outside the code repo (default
  `<user config dir>/triplog/`), with the scan files in a `scans/` subdirectory. The data directory is
  backed up separately; the method is not chosen yet (a private git repo with text snapshots was
  suggested). Throwaway test databases go in temp directories.
- A shared Go module `triplog/core` holds the schema, migrations, HLC, validation, import/apply, staging and
  rate math. `tui`, `scanin` and `review` use it through a `go.work` at `triplog/`.
- scanin writes **staging tables only**; the processor publishes verified days to the real tables. Only the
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
- [ ] Data directory setting (`-dir` / env) for every program; move the scan files into `scans/`.
- [ ] Backup and restore (method to be decided).

## Review core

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
- [ ] **Time approximated**: a time typed where none was written adds "time approximated by user".
- [ ] Pickup–delivery link (`pickup_id`) so rules stop guessing by vendor and order.

## Gaps, breaks and time

- [x] Rate math uses `ended_at` and `gap_kind`; only `off` is left out (triplog/tui `summary.go`).
- [ ] Gap candidates (90 minutes or more) with a **guessed kind, confidence and reasoning**; one key to
  accept; unanswered gaps count as worked. (`gaps`, `guessGap`)
- [ ] Kinds: worked, waiting, relocating, delay, off; a delay keeps its cause (the 10/29 I-95 closure).
- [ ] A way to mark a gap shorter than 90 minutes.
- [ ] Breaks and long entries with `ended_at`.

## Tax (a short, separate check: a few readings per day)

- [ ] Day start and end, with where (home or work area).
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

- [ ] Table-driven tests for each rule; CI jobs for core, review and scanin.
- [ ] Update the api and mobile copies of the rate math when sync is built.
- [ ] Decide whether the processor also edits live-logged days.

## Open decisions

1. The processor's name (see the shortlist in the conversation; the directory stays `triplog/review` until
   chosen).
2. The exact data directory (default `<user config dir>/triplog/`) and its backup method.
3. The tax columns, and what a tax-only import carries.
4. Whether tax verification alone counts a day as reviewed.

## Prototype code to port from scanin, then remove

`triplog/scanin/web/index.html` and `checks.go`: `validate`, `syncAuto`, `gaps` / `guessGap`, `applyVendors`,
`tollTarget`, `taxModel`, the originals snapshot. They are the reference. Until the processor does the same,
scanin's page stays as the interim tool with **no new features**. After the port scanin keeps: ingest, the
scan beside the rows, reading corrections, reading problems, staging.
