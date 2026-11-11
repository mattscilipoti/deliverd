# scanin

Turns scanned handwritten trip logs into reviewed triplog data. Local only for now.

    scanin [-dir DIR] serve            # ingests new scans, then the page on http://127.0.0.1:8099
    scanin [-dir DIR] ingest <pdf>...  # register and read particular scans
    scanin [-dir DIR] export [file]    # reviewed pages as a file for `triplog -import`
    scanin [-dir DIR] verify           # re-check the scans and the chain of evidence
    scanin [-dir DIR] where            # print where everything is

Everything lives in the **data directory**, shared with the other triplog programs and outside the code
repository: `-dir`, else `$TRIPLOG_DIR`, else `<user config dir>/triplog` (`~/.config/triplog` on Linux).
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

`go run . -dev serve` (or any command with `-dev`, before the subcommand) keeps the database, drafts and
caches in `<data dir>-dev` and reads the real `scans/`, so developing never changes real data. Delete the
dev directory to start over. See `../README.md`.

## Chain of evidence

Importing a scan **registers it by its SHA-256** in the database and appends it to an append-only,
hash-chained evidence log (`triplog/core`, `evidence.go`). `scanin verify` re-hashes every registered scan
and checks the chain: it reports a scan that **changed** or went **missing**, one in `scans/` that was
**never registered**, and any entry of the log that was altered, removed or reordered, and exits non-zero if
anything is wrong. What happens to the data after import (rows read, values changed, verified, published) is
appended to the same chain as those steps are built. Back up `scans/` and `triplog.db` together.

## Moving to the data directory

Before the data directory existed, scanin kept `scans/`, `drafts/` and `data/pages/` inside
`triplog/scanin/`. It no longer reads them there, and says so when it finds them. To move:

1. Rebuild (`triplog/tui/build.sh`, `triplog/scanin/build.sh`). On the machine that runs the programs, from
   `triplog/scanin/` (where the old folders are), check where the data directory is:
   `../../dist/scanin-linux-amd64 where`.
2. `../../dist/scanin-linux-amd64 migrate` **copies** `scans/*.pdf` to `<data dir>/scans/` and `drafts/*.json`
   to `<data dir>/scanin/drafts/`. It never overwrites a file that differs (it reports a CONFLICT), never
   touches the old copies, and can be run again. The drafts hold your review work.
3. `../../dist/scanin-linux-amd64 serve` (then stop it) ingests the copied scans and registers each as
   evidence. `../../dist/scanin-linux-amd64 verify` should then say "0 problems".
4. Open `serve` and check the pages and your review state are all there.
5. Only then delete the old copies in `triplog/scanin/` (`scans/`, `drafts/`, `data/`, `export/`), which
   also silences the note.

The scans registered here start the chain of evidence: nothing before the first registration is in it.

## Flow

1. **Ingest**: PDF to PNG plus a JSON record with the PDF's SHA-256.
2. **Draft**: a transcription (by Claude's vision, for now) in `<data dir>/scanin/drafts/<page>.json`: one row per
   entry with the raw text, parsed values, `flags`, and a `doubt` list per row. The first time a draft
   is opened, those become a **checklist** stored in the draft.
3. **Review** (the app): the scan on the left with the selected row highlighted. On the right, a triage
   section (session, "To check" list, totals) above one editable card per entry.
   - The "To check" list is **informational**: numbered items (and G1, G2… for gaps), each crossed out
     once its own checkbox is ticked (a gap, once answered). Click anywhere on one to jump to its entry (the cursor changes to the
     "alias" arrow). Ticking happens on the entry itself, where the checkbox and its text are one
     click target (hand cursor). Page-wide items (date, abbreviation legend) have their checkbox in the
     session box.
   - Entries are numbered `#1`, `#2`… (the numbers the "To check" list uses). The same numbers appear as
     badges down the right edge of the scan, next to each row (click one to jump to its entry; blue,
     green once verified, highlighter yellow for the selected row; red is kept for problems; they are translucent so handwriting shows through). A "row numbers" box above the scan hides them.
   - The active entry has a blue ring with a halo and a 10px blue strip outside its left edge, clear of the
     tint and severity bar.
   - Each card shows its read **confidence** (0-100, colour-coded) and is tinted pale yellow, orange or
     red while something on it is open or invalid; its open items sit inside the card, with the same
     checkboxes as the "To check" list. "Next open" jumps to the next row that needs you.
   - Verifying a row selects the very next row, so rows are eyeballed in order.
   - A time typed into an entry that had none adds the note "time approximated by user" (edit or delete it
     like any note).
   - A row with an item or gap to decide must be **verified** (button at the card's bottom right); other
     rows may be. Verify is only possible once its items are ticked and it has no validation errors.
     Verified rows are dimmed, and editing one or unticking an item reopens it.
   - A page can be marked reviewed when every item is ticked, every decision row is verified, and
     validation passes (times and odometers in order, inside the session, money not negative). Any later
     edit reopens the page.
4. **Export and import**: `scanin export` writes the reviewed pages as `export/import.json`; `triplog -import`
   shows what it would do and, with `-apply`, writes it. See below.

## Draft format

Per row: `time` (HH:MM), `ended_at` (optional, any entry), `odometer` (full number), `action`
(`pickup deliver break gas home`), `carrier`, `vendor`, `pay_cents`, `expense_cents`, `note`, plus review
fields (`raw`, `y` scan pixel, `confidence`, `verified`, `expense_kind`, `follow_up`, `flags`, `doubt`, `doubt_note`). `toll` flags mark rows to match with a
receipt later in triplog. `x` flags mark every X entry for a decision.

## Tax and Analysis tabs

The review has two tabs. **Tax** opens first and is short: a few readings per day to verify, against the scan.
**Analysis** is everything else (entries, gap kinds, delays, confidence, averages).

The Tax tab lists, in order: **Day start**; **Home → work area**; any **relocation** (to another dash area)
or **not worked** stretch inside the session; **Work area → home**; **Day end**; and the page's
**Expenses**. Each has a Verify button; the two points need a place (home or work area) and each drive needs
a **category**: commute, business or personal. Click a line to see its rows on the scan.

- If the dash was started at the work area (closer to the restaurants, to be near jobs), the drive from home
  happened before the log began: enter the leaving-home time and odometer, or tick "not logged (estimate
  later)". The same goes for the end of the day if you stopped at the work area and drove home after.
- Business miles are the first job to the last job, less relocations and time not worked, plus any drive you
  called business. A relocation to another dash area is a gray area: it is listed so you can categorise it
  (commonly personal) and verify it.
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

Tax verification is separate from the Analysis review, so a page can be tax-verified before its entries are
reviewed. Exporting only the tax information is not built yet.

## Gaps

A stretch between two entries is a **gap**, and the reviewer says what it was (`gap_kind` on the later entry):

- `worked`: driving or working a job. Counts.
- `waiting`: waiting for a job. Counts.
- `relocating`: driving to the next job with none in hand. Counts.
- `delay`: a job in hand but stuck (traffic, a road closure, a locked gate). Counts, and is totalled so it
  can be reported.
- `off`: not worked, like a refuel stop. Left out of the hours, and the odometer miles in it out of the miles.

Unset means undecided, and counts as worked until decided (and blocks marking the page reviewed). The app
proposes every interval of 90 minutes or more (`GAP_MIN` in `web/index.html`, measured from the earlier
entry's `ended_at` when it has one; a break with no `ended_at` runs to the next entry and is never a
candidate). For each it **guesses** a kind with a confidence and the reasoning, shown on the entry (the
guess's button has a dashed outline) and in the To check list. A guess changes nothing until you click a
kind. The rules: with a job in hand (a pickup not yet delivered) it guesses `delay` (90%) when the notes
mention a closure or traffic, else `worked` (60%) after a long drive or `delay` (50%) if the car barely
moved; with no job in hand it guesses `relocating` (65%) after a real drive, `waiting` (70%) with almost
none, and `off` (45%) for a very long, motionless stretch. An old `gap_before` true/false in a draft is
converted to `off`/`worked` when it is opened or exported.

## Vendor and carrier memory

If every earlier entry for a vendor had the same carrier, an entry for that vendor with no carrier gets
it, outlined as inferred with an item asking you to confirm. "Earlier" means the other pages' saved
drafts plus this page (`GET /api/vendors` counts the others), so choosing Roadie for one CVS fills the
other blank CVS entries now, and later pages pick it up. Guesses never count as evidence, and a vendor
seen with two carriers is never guessed. Matching is on the vendor text, ignoring case and spaces.

The totals sit in the fixed header so they stay visible while the entries scroll.

For the handwritten logs made before 2026-11-08, a toll is unlikely to appear on both a pickup and its
delivery. A toll written in the gray area between a delivery and the next pickup belongs to the pickup
below, and is then recorded on that pickup's delivery.

## Export and import

`scanin export [file]` (default `export/import.json`) writes every page whose status is `reviewed` as a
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
