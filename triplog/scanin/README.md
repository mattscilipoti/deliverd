# scanin

Turns scanned handwritten trip logs into reviewed triplog data. Local only for now.

**Scope.** scanin does two things: (1) gets **tax-related information** from the scans, and (2) reads and
translates **handwritten or scanned pages into data** of the right types for review and analysis in the
triplog UIs. It asks an admin when a reading is in doubt, and it keeps the **first link of the chain of
evidence** back to the source scan. It does not analyse. Gaps, rule checks, rates and totals live in
`triplog/core` (`analysis.go`) and are shown by the triplog UIs (the TUI's Analysis tab now; others soon).

    scanin [-dir DIR] serve            # ingests new scans, then the page on http://127.0.0.1:8099
    scanin [-dir DIR] ingest <pdf>...  # register and read particular scans
    scanin [-dir DIR] export [file]    # reviewed pages as a file for `triplog -import`
    scanin [-dir DIR] verify           # re-check the scans and the chain of evidence
    scanin [-dir DIR] where            # print where everything is
    scanin [-dir DIR] seed             # development only: fake scans and drafts to try things on

Everything lives in the **data directory**, shared with the other triplog programs and outside the code
repository: `-dir`, else `$TRIPLOG_DIR`, else `<user config dir>/triplog` (`~/.config/triplog` on Linux). A
`go run` build uses development data instead (see Development).
It can be run from any directory.

    <data dir>/triplog.db        the database (the TUI, daybook and scanin share it)
    <data dir>/scans/            the original scanned PDFs: evidence, never changed by any program
    <data dir>/scanin/drafts/    one JSON per page: transcription plus review state (until staging tables)
    <data dir>/cache/pages/      page images made from the scans: a cache, safe to delete
    <data dir>/export/           the default export file

Put new scans in `scans/`, one page per PDF, named `YYYYMMDD_log.pdf`. `serve` ingests any new one each
time the page loads. A PDF already ingested (same SHA-256) is skipped; a different scan with the name of an
ingested one is refused, so rename it.

## Development

`go run . serve` uses **development data** (`triplog/devdata/`, gitignored, with its own database and
scans) and prints "DEV"; a built `scanin` from `triplog/build.sh` uses your real data directory. `-prod`
and `-dev` (before the subcommand) switch. `go run . seed` makes fake scanned pages and drafts to try things
on; it refuses to run on real data. See `../README.md`.

## Chain of evidence

Importing a scan **registers it by its SHA-256** in the database and appends it to an append-only,
hash-chained evidence log (`triplog/core`, `evidence.go`). `scanin verify` re-hashes every registered scan
and checks the chain: it reports a scan that **changed** or went **missing**, one in `scans/` that was
**never registered**, and any entry of the log that was altered, removed or reordered, and exits non-zero if
anything is wrong. Every save of a page is compared with the one before, and what a person
did is appended to the same chain: each **correction** (field, from, to; a row added or deleted), each
**verification** (a row, a doubt ticked, the tax record) and each tax choice, marked `by: user`; so is each
**import**. What the app filled in on its own is not recorded as a person's. Reading a row and publishing are
still to be built. Back up `scans/` and `triplog.db` together.

## First run

When the data directory, the database or the `scans/` folder does not exist yet, scanin says exactly what it
is about to create and asks `Create them? [y/N]`. Nothing is created until you answer yes. With no terminal
to ask on it refuses and says so, and `-yes` (before the subcommand) answers for you, for scripts. `triplog`
does the same for its database (`triplog -yes`).

## Flow

1. **Ingest**: PDF to PNG plus a JSON record with the PDF's SHA-256.
2. **Draft**: a transcription (by Claude's vision, for now) in `<data dir>/scanin/drafts/<page>.json`: one row per
   entry with the raw text, parsed values, `flags`, and a `doubt` list per row. The first time a draft
   is opened, those become a **checklist** stored in the draft.
3. **Import tab** (the app; Tax is the other tab): the scan on the left with the selected row highlighted. On
   the right, from the top: a **summary** (the page's session fields, entries, verified, errors, questions,
   confidence, and the Import button), a numbered **To check** list, then one editable **card per entry**.
   - To check lists, in row order: **errors** (`!`, stop the import), **questions** (`?`, a misread is
     suspected: imported flagged) and the reader's **doubts** (numbered, ticked on the entry). Click an item to
     jump to its entry. "Next open" jumps to the next row that needs you.
   - Entries are numbered `#1`, `#2`… and the same numbers appear as badges down the right edge of the scan
     (click one to jump; green once verified; a "row numbers" box hides them).
   - Each card shows the read **confidence**, what was **written** (`scan →`), whether it was **corrected**
     (`✎ field`) or is `as read`, and is tinted while something on it is open.
   - **Verify** (bottom right of a card) says "I checked this reading against the scan". Only an error
     blocks it. Verifying selects the next row. Editing a verified row reopens it.
   - A time typed into an entry that had none adds the note "time approximated by user".
   - **Corrections and verifications are recorded** in the chain of evidence (see below).
4. **Export and import**: the Import button writes the page into the database; `scanin export` writes the
   same as `export/import.json` for `triplog -import`. See below.

## Draft format

Per row: `time` (HH:MM), `ended_at` (optional, any entry), `odometer` (full number), `action`
(`pickup deliver break gas home`), `carrier`, `vendor`, `pay_cents`, `expense_cents`, `note`, plus review
fields (`raw`, `y` scan pixel, `confidence`, `verified`, `expense_kind`, `follow_up`, `flags`, `doubt`, `doubt_note`). `toll` flags mark rows to match with a
receipt later in triplog. `x` flags mark every X entry for a decision.

## Import tab

Tabs are **Tax** and **Import** (the old Analysis tab is gone). Import's only job is an accurate
recreation of the handwriting as data, quickly. It does not interpret the work: carriers, tolls, gaps, order
of events and categories are left for the trip log's analysis.

- **Required:** tax verified (the Tax tab owns the tax record), and every value the right type: a time is
  HH:MM, an action is present, and an odometer or an amount is a number. A value read as text where a number
  belongs (say `2593o3`) is **blocking**, not silently dropped: correct it, or clear it if it was not written.
  Click a blocking item to jump to its row.
- **Reading questions:** the reader's doubts (a smudged digit, a struck-out value), a missing time, odometer
  or amount, and a reading confidence under 65 are listed. They do not stop the import: the row goes in as
  read with the question appended to `follow_up` ("scan question: ..."), so it is not lost.
- **Import this page** previews (new / changed / unchanged), then writes through `triplog/core` and appends an
  `import` entry to the evidence log. Importing again is harmless (stable ids).
- The tax record (places, readings, categories a person chose, when verified) is stored on the session
  (`sessions.tax`, one JSON column) and carried by the export file.

Endpoints: `GET /api/pages/{name}/import` (check and preview), `POST` (import).

## Tax tab

**Tax** opens first and is short: the basic facts per day, to check against the scan. They are imported as
they stand (unverified is fine); analysis in the triplog UIs asks for whatever is still unverified.

The Tax tab lists, in order: **Day start**; **Home → work area**; **Work area → home**; **Day end**; and the
page's **Expenses**. Each has a Verify button; the two points need a place (home or work area). A drive can
be given a **category** (commute, business, personal or **unknown**), but that is only a guess made here:
analysis confirms it. Click a line to see its rows on the scan.

- If the dash was started at the work area (closer to the restaurants, to be near jobs), the drive from home
  happened before the log began: enter the leaving-home time and odometer, or tick "not logged (estimate
  later)". The same goes for the end of the day if you stopped at the work area and drove home after.
- **Trip colours.** A strip down the left edge of the scan shows each trip (from one entry's row to the next) in
  the colour of its category, and the Tax tab has a **Where the miles went** bar of the same trips in order, with
  miles by category under it. Business is green, commute blue, personal magenta, unknown amber and hatched (the drive from a break to the next job starts out unknown, as a question for the tax preparer), and
  a trip with no category yet is grey. Hover a piece to see its times and miles. The "trip colors" box above
  the scan turns the strip off.
- The business figure here is the first job to the last job: a guess for analysis to refine. scanin does
  not decide gaps (relocating, not worked, unknown): that is analysis.
- If the day's log has no arrival-home reading (it is easy to forget), the **Day end** line says so and shows
  a small form: the time you got home and the odometer. It offers the **next logged day's starting
  odometer** as a one-click suggestion (the car sat overnight), with that day's date shown, and does not
  offer it when that day started at the work area (the car had moved). "Add arrival home" adds a real
  `home` entry (note: "arrived home; reading from …; time approximated by user") and ends the session
  there if it had no end, so it is exported and imported like any other entry. If no later day is logged
  yet, type the reading when you know it.
- "Mark tax verified" needs every line verified and categorised. Changing anything it covers (a reading, a
  category, an expense) reopens it. The header shows `tax ✓` or `tax: N to do`.
- The tab is a record, not tax advice: confirm with your tax preparer how each category is treated.

Tax verification is separate from checking the entries, so a page can be tax-verified first. The Import tab stores the tax record with the entries.

## Trips tab

The **Trips** tab (after Import) lists every trip between two odometer readings and what it counts as for tax:
business, commute, personal or unknown. Anything not clear is **unknown** (be generous with questions).
Click a trip to see it on the scan (its pill shows its category and miles beside the colour strip, which
is on every tab); change its category if you know better. It is the same record as the Tax tab's.

Rules used (a prototype of analysis in core, which will own them): between the first and last job is business;
a drive to a break is personal; the drive from a break to the next job is unknown (the direct drive rule: only
what the direct drive from the last delivery would have cost is deductible); home to the first job and the last
job to home are unknown until you choose (commute is the usual answer); the leg between home and the work area
that happens outside the log is listed too.

## What moved out

Gap kinds and guesses, rate totals, toll placement, carrier inference from vendors and the rest of the
interpretation moved to the trip log: `triplog/core/analysis.go` and the TUI's Analysis tab. scanin keeps
only the one tax-related decision that needs the scan: whether a long stretch was a relocation or time not
worked (on the Tax tab).

## Export and import

`scanin export [file]` (default `export/import.json`) writes every page whose **tax is verified** and whose rows can be stored as a
session with its entries, in the format `triplog -import` reads, and lists the pages it left out. Times are
converted from New York time (`logZone`) to UTC, so daylight saving is right: 12:18 on 10/29 is 16:18Z,
09:26 on 11/2 is 14:26Z. Ids are version 5 UUIDs of `<page>#<row id>` (the session's is `<page>#session`), so
exporting again after a correction updates the same entries; never change the namespace in `export.go`.
Each entry carries `source` = `scan`, `source_ref` = `<page>#<row id>` and `read_confidence`. The session
start row is not an entry; a session that ends before it starts is taken to end the next day. `verified`,
`inferred`, `orig` and the flags stay in the draft and are not exported.

## Originals

The first time a draft is opened, each row's values are copied to `orig` (not for rows added by hand, which
show "added"). Each entry shows "as read" while it matches that reading and "✎ time, pay…" once review has
changed it, so corrected entries can be told from accepted ones. A draft that was already edited before this
existed has its originals taken from what it held at that first opening, not from the transcription.

## Cancels

Actions are `pickup deliver break gas home cancel`, as in triplog. A cancel can carry a reason
(`customer no-show unavailable closed address other`), which is only valid on a cancel.

## To do

- **Read app screenshots (Roadie, Dasher).** Take a screenshot of a gig-history or gig-details screen as a new
  kind of document, register it as evidence by hash like a scan, and translate it into typed data: per gig the
  vendor, date, completed-at time, number of deliveries and pay; per stop the kind (pickup or delivery), time,
  city and ZIP, Support ID and item count; per payout the gig pay, expenses and tips. It is reading only:
  matching the records to entries (times, missing entries, reimbursed expenses) is analysis in triplog.
  A payout date is not a work date. The Roadie format is in [../TAX-MILES.md](../TAX-MILES.md); the Dasher
  format has not been seen yet. Added 2026-11-19; not started.
