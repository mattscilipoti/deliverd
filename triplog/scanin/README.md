# scanin

Turns scanned handwritten trip logs into reviewed triplog data. Local only for now.

**Scope.** scanin does two things: (1) gets **tax-related information** from the scans, and (2) reads and
translates **handwritten or scanned pages into data** of the right types for review and analysis in the
triplog UIs. It asks an admin when a reading is in doubt, and it keeps the **first link of the chain of
evidence** back to the source scan. It does not analyse. Gaps, rule checks, rates and totals live in
`triplog/core` (`analysis.go`) and are shown by the triplog UIs (the TUI's Analysis tab now; others soon).

    scanin [-dir DIR] serve [-open]    # ingests new scans, then the page on http://127.0.0.1:8099 (-open launches the browser)
    scanin [-dir DIR] ingest <pdf>...  # register and read particular scans
    scanin [-dir DIR] export [file]    # reviewed pages as a file for `triplog -import`
    scanin [-dir DIR] verify           # re-check the scans and the chain of evidence
    scanin [-dir DIR] where            # print where everything is
    scanin [-dir DIR] files            # table per page: scan, registered, cached, draft (read-only)
    scanin [-dir DIR] seed             # development only: fake scans and drafts to try things on

Everything lives in the **data directory**, shared with the other triplog programs and outside the code
repository: `-dir`, else `$TRIPLOG_DIR`, else `<user config dir>/deliverd/triplog` (`~/.config/deliverd/triplog` on Linux, with the other deliverd apps). A
`go run` build uses development data instead (see Development).
It can be run from any directory.

    <data dir>/triplog.db        the database (the TUI, daybook and scanin share it)
    <data dir>/scanin/scans/     the original scanned PDFs: evidence, never changed by any program
    <data dir>/scanin/drafts/    one JSON per page: transcription plus review state (until staging tables)
    <data dir>/scanin/cache/pages/  page images made from the scans: a cache, safe to delete
    <data dir>/scanin/export/    the default export file

Put new scans in `scanin/scans/`, one log per PDF, named `YYYYMMDD_log.pdf`. A log of several pages is one PDF: its pages are
stacked into one tall image, first page on top, so the log is read, reviewed and imported as one (one start,
one end, row positions all measured down the same image; the cache record keeps where each later page begins). All
the pages must be scanned the same way (same width and depth), or the PDF is refused. `serve` ingests any new one each
time the page loads. A PDF already ingested (same SHA-256) is skipped; a different scan with the name of an
ingested one is refused, so rename it.

## Development

`go run . serve` uses **development data** (`triplog/devdata/`, gitignored, with its own database and
scans) and prints "DEV"; a built `scanin` from `triplog/build.sh` uses your real data directory. `-prod`
and `-dev` (before the subcommand) switch. `go run . seed` makes fake scanned pages and drafts to try things
on; it refuses to run on real data. See `../README.md`.

**Starting fresh on development data.** Close triplog and scanin, then from `triplog/scanin`:

- `go run . reset` deletes the development database (sessions, entries and the evidence log), the drafts, the
  page cache and the export file, and **keeps the scans** in `devdata/scanin/scans` (the originals are evidence, and
  yours may be real). It lists what it will delete and asks first; `go run . -yes reset` skips the question.
- `go run . seed -reset` does the same and then makes the fake pages again (`-yes` goes before `seed`).
- Both refuse to run on real data. A fresh `go run . serve` reads the kept scans again.
- The TUI's `go run . -seed` (in `triplog/tui`) fills the database with sample sessions; it replaces any that
  exist.

## Chain of evidence

Importing a scan **registers it by its SHA-256** in the database and appends it to an append-only,
hash-chained evidence log (`triplog/core`, `evidence.go`). `scanin verify` re-hashes every registered scan
and checks the chain: it reports a scan that **changed** or went **missing**, one in `scanin/scans/` that was
**never registered**, and any entry of the log that was altered, removed or reordered, and exits non-zero if
anything is wrong. Every save of a page is compared with the one before, and what a person
did is appended to the same chain: each **correction** (field, from, to; a row added or deleted), each
**verification** (a row, a doubt ticked, the tax record) and each tax choice, marked `by: user`; so is each
**import**. What the app filled in on its own is not recorded as a person's. Reading a row and publishing are
still to be built. Back up `scanin/scans/` and `triplog.db` together.

## Preparation

Today the process has a manual step in the middle. scanin can show a scan but can't read the handwriting.

What you do:

1. Scan the log as a PDF named YYYYMMDD_log.pdf, one PDF per log. A log of several pages is one PDF, with all pages scanned the same way.
2. Put it in ~/.config/deliverd/triplog/scanin/scans/ on your host. Don't edit or rename it afterwards, because scanin registers it by its SHA-256 as evidence.
3. Get it read. This is the manual step. A draft is the typed copy of the handwriting, one row per entry, in scanin/drafts/YYYYMMDD_log.json. Right now only a Claude session reads the page image and writes that draft. I can only see the dev container, so you'd give me the PDF there (or tell me it's already in devdata/scanin/scans/). I write the draft, and you copy it into your host's scanin/drafts/. Without a draft, the page opens empty.
4. Start scanin on the host with scanin serve -open. It registers new scans and builds the page images.
5. Review each page in the browser:
- Check each reading against the scan and fix what's wrong. Your fixes show as "was X".
- Answer the To check list and verify the date, pay and expenses on the Overview tab.
- Look at the Trips tab for implausible hops.
6. Import this page on the Import tab. It previews first (new, changed, unchanged), then writes into triplog.db.
7. Open the TUI to see the shift in History and Analysis. Importing again is harmless.

Where it's rough:

- Step 3 is the weak point. It depends on a Claude session, it can't be done on your host alone, and it moves files by hand.
- Dev and production are separate. Drafts I write in devdata aren't in your host's folder until you copy them.

## First run

When the data directory, the database or the `scanin/scans/` folder does not exist yet, scanin says exactly what it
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
   - A **blank time or type** on the scan stays blank: it is a question (Verify confirms the scan is blank there), not
     an error and not something to fill in. It imports as blank (`blank`, `seq` in the import file) and triplog's
     Analysis tab suggests a value for a person to accept. The import only checks that the reading matches the scan.
   - **Corrections and verifications are recorded** in the chain of evidence (see below).
4. **Export and import**: the Import button writes the page into the database; `scanin export` writes the
   same as `export/import.json` for `triplog -import`. See below.

## Draft format

Per row: `time` (HH:MM), `ended_at` (optional, any entry), `odometer` (full number), `action`
(`pickup deliver break gas home`), `carrier`, `vendor`, `pay_cents`, `expense_cents`, `note`, plus review
fields (`raw`, `y` scan pixel, `confidence`, `verified`, `expense_kind`, `follow_up`, `flags`, `doubt`, `doubt_note`). `toll` flags mark rows to match with a
receipt later in triplog. `x` flags mark every X entry for a decision.

## Import tab

Tabs are **Overview**, **Trips** and **Import** (the old Analysis tab is gone). Import's only job is an accurate
recreation of the handwriting as data, quickly. It does not interpret the work: carriers, tolls, gaps, order
of events and categories are left for the trip log's analysis.

- **Required:** every value the right type (the Overview does not block an import): a time is
  HH:MM, an action is present, and an odometer or an amount is a number. A value read as text where a number
  belongs (say `2593o3`) is **blocking**, not silently dropped: correct it, or clear it if it was not written.
  Click a blocking item to jump to its row.
- **Reading questions:** the reader's doubts (a smudged digit, a struck-out value), a missing time, odometer
  or amount, and a reading confidence under 65 are listed. They do not stop the import: the row goes in as
  read with the question appended to `follow_up` ("scan question: ..."), so it is not lost.
- **The page's date, start and end are read-only on the Import tab.** The start time and odometer are edited in
  the first entry (the one flagged as the session start) and the end in the last home entry (or the one flagged
  as the session end); the page follows. If the page's value differs from that entry, a note says so with a
  button to use the entry's values. The date has no entry, so it is edited at the top of the Overview, where the
  same page information (date, start, end) is also shown. The date has a **Verify date** button (listed in the
  overview's to-do); changing the date reopens it.
- **Add entry** adds an entry that is not on the scan: a forgotten delivery, the way home. It starts as a blank
  entry with every field, like any other, at the end; once you give it a time it moves to its place in the
  timeline. It is marked as added by you: its source is `user`, not `scan` (the first link of the chain of
  evidence is the scan), it has no numbered badge on the scan and no "was" value. Everything worked out from
  the entries (trips, plausibility, miles, the page's end when it is the last home entry) follows. A value you
  do not know can stay empty.
- **Date lines.** A line of its own with only a date ("11/9/26"), apart from the log lines, says "the rows below are on
  this date, from here on". It can start a new day or only a new shift on the same day; scanin does not decide which.
  The reader keeps each as a marker (`date_lines` in the draft, never an entry, shown as a dashed card in Entries and a
  📅 on the scan) and gives every row below it a `date`; the time continues from the clock above, so 23:50 then 00:20
  under the next date is 30 minutes, not a time going backwards. A year far from the page's is read as the page's year
  and doubted. Checks: a date that goes back or jumps more than a day, and a year that was not the page's; the reviewer
  verifies the line against the scan. The export stamps each entry with its own date.
  **One session per date**: a page whose rows are on more than one date (a date line with a new date) is checked and
  imported one date at a time. The Overview has a button per date, and each date has its own start, end and tax check
  (`days` in the draft holds every date but the page's own, which keeps `session` and `tax`); the other dates are
  greyed on the scan and labelled "not in this import". Only a written date starts a session: a new shift under a
  date line with the same date stays in the same session. The page's end is the *last* end entry of its date; an end
  entry with timed entries after it is a pause, and the entry after it says so in its follow-up ("the page goes on
  after the end entry at 18:10 ... analysis may split it"). The second and later dates import as `PAGE@DATE`.
  What days and shifts the lines mean is analysis's (see `../DAYBOOK-TODO.md`). Not yet: changes to a date line are not in
  the evidence log, and the 11/08 reference has no date lines or 11/9 rows yet.
- **Deleting the entry that gave the page its start or end** hands it to the next entry that can (the last home
  entry for the end), or back to what the reader first made of the page. The page's info follows every change.
  Two entries at the same minute and odometer reading are flagged as a possible duplicate (a Trips "check" and an
  import question).
- **A page with no start or end** is not blocked and never imported as an open shift (an open shift is measured
  up to now and looks like the live session). The import starts the shift at the first entry and ends it at the
  last, even a pickup, and says so in that entry's follow-up ("scan: the page has no end; the shift was ended at
  this entry: analysis may extend it"). It is also a structured mark on the shift: `start_from` is "first entry" and
  `end_from` is "last entry" in the import file, stored on the session, and analysis lists each as a finding until
  it is confirmed or extended. The page's info and the To check list say it beforehand. Analysis can
  extend it from the neighbouring pages. Add an entry first if you know better.
- **"Columns are read as: …"** is the reader's own statement of how it interpreted the page's columns (the draft's
  `header_note`). It is the same kind of line for dev and real pages: the generator for fake pages writes the
  real column list, not a "fake page" notice.
- **The original reading stays visible.** When a value is changed after the reader first read it, the original is
  shown next to it ("✎ was 16:30", "was $8.00", "was empty"): on each entry's fields, and on the page's date,
  start and end. The first reading is kept in the draft (`orig` per entry, `orig_page` for the page) and the
  change is also recorded in the evidence chain.
- **Import this page** previews (new / changed / unchanged), then writes through `triplog/core` and appends an
  `import` entry to the evidence log. Importing again is harmless (stable ids).
- The tax facts (places, readings outside the log, when verified) are stored on the session
  (`sessions.tax`, one JSON column) and carried by the export file.

Endpoints: `GET /api/pages/{name}/import` (check and preview), `POST` (import).

## Overview tab

**Overview** opens first and is short (it was called the Tax tab until 2026-11-20): the facts of the day that only the page can give, to check against the scan.
They are imported as they stand (unverified is fine); analysis in the triplog UIs asks for whatever is still
unverified. scanin does not decide what a mile counts as for tax (business, commute, personal, unknown): that
is analysis, where the rules live (see [../TAX-MILES.md](../TAX-MILES.md)).

The Overview lists, in order: **Day start**; **Day end**; and the page's **Pay** and **Expenses**. Each has a
Verify button; the two points need a place (home or work area). Click a line to see its rows on the scan.

- If the dash was started (or ended) at the work area, there is an **optional note** for the drive between home
  and the work area, which happens outside the log: the time and odometer when you left (or got) home, or "not
  logged". Nothing needs it. When a reading is entered, the Trips tab also lists that drive. (The drive's
  category, commute, is decided in analysis; for tax the answer comes from a session's start and stop readings.)
- If the day's log has no arrival-home reading (it is easy to forget), the **Day end** line says so and shows
  a small form: the time you got home and the odometer. It offers the **next logged day's starting
  odometer** as a one-click suggestion (the car sat overnight), with that day's date shown, and does not
  offer it when that day started at the work area (the car had moved). "Add arrival home" adds a real
  `home` entry (note: "arrived home; reading from …; time approximated by user") and ends the session
  there if it had no end, so it is exported and imported like any other entry. If no later day is logged
  yet, type the reading when you know it.
- **Pay and expenses.** Both are gathered from the page and verified. The summary on the Import tab shows
  `pay $… (n)` and `expenses $… (n)` as buttons. Click one (the Overview has a "highlight all" button too) to
  draw attention to all those entries on the scan and in the list; click again to clear. Clicking one pay or
  expense line on the Overview highlights just that entry. The entries are not hidden otherwise: highlighting
  only draws the eye.
  - Accessibility: every control is a real button, so Tab and Enter or Space work; the on state shows in words
    ("highlighting all", "highlighted"), in the symbol (◎ becomes ◉) and in `aria-pressed`, not in colour alone;
    the words keep the normal text colour (at least 4.5 to 1 in both themes) and the purple is only for
    symbols, rings and borders (at least 3 to 1); there is a 3px focus outline; nothing appears only on hover.
- "Mark overview verified" needs every line verified. Changing anything it covers (a reading, pay, an expense)
  reopens it. The header shows `overview ✓` or `overview: N to do`. The stored record is still called `tax`
  (`core.SessionTax`, the `sessions.tax` column); only the tab was renamed.
- The Import tab shows whether the overview is verified. Importing before they are is allowed ("Import
  anyway", after a confirmation): they go in as they stand.

## Trips tab

The **Trips** tab (between Tax and Import, since the import happens on the last tab) lists every trip from one
reading to the next and checks that each is **plausible**. It checks the translation of the times and odometer
readings, not what a trip was for. A trip is:

- **plausible**: nothing odd (green);
- **check** (amber, hatched): faster than 80 mph, or more than 60 miles in one hop. Probably a misread digit or a
  missing entry;
- **impossible** (red): the odometer goes backwards, the time goes backwards, or miles with no time passing;
- **no reading**: a reading is missing at one end (grey).

The same checks appear on the Import tab's To check list as questions ("misread?"), and the import check sends
them as `follow_up` text, so nothing is lost. A strip down the left edge of the scan, on every tab, shows each
trip in these colours (the "trip colors" box above the scan turns it off). Click a trip to see it on the scan:
both entries get a ring and a see-through arrow runs between them, with its miles, speed and status. Nothing
here is saved or imported as a record: trips are worked out again in analysis (`core.TripsOf`).

## What moved out

Gap kinds and guesses, rate totals, toll placement, carrier inference, trip categories (business, commute,
personal, unknown), the direct drive rule and the rest of the interpretation moved to the trip log:
`triplog/core` (`analysis.go`, `trips.go`) and the TUI's Analysis tab. scanin keeps what needs the page.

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

## Running it for real

Reviewing is a desk job, on the machine that has the scans. Run the release binary built by `triplog/build.sh`
(it uses real data, `~/.config/deliverd/triplog`):

    scanin serve -open

It opens the page in your browser (without `-open`, go to http://127.0.0.1:8099 yourself) and stops with
Ctrl-C. It listens on this machine only and has no login, so nothing else on the network can reach your scans.
It is not kept running in the background. The TUI and scanin may be open together: a write that finds the
other one mid-write waits for it. Reaching the page from a phone would need a login and TLS first, and is not
built.

**If your data is in an older place** (`~/.config/triplog`, or `scans/` directly under the data directory),
scanin and the TUI stop and print the `mv` command to run. Nothing is moved for you.

## Reader lab

A place to compare ways of reading the handwriting (open-source models, a local model server, later a cloud model),
**apart from the import process**. It has its own directories, `scanin/lab/` in the data directory, and its own
commands; it never opens `triplog.db`, never writes the evidence log, `scanin/drafts` or `scanin/scans`, and its
review page has no import (the server refuses it): the Import tab is called **Entries** there, and it lists each entry
with what the reader read, beside the scan, for correcting; the Overview has a "This reference is reviewed" box to tick when you have
checked every entry.

    scanin lab init [-ref DIR] FILE.pdf...   copy scans into the lab, make their page images, and copy the drafts that
                                             read them (from -ref, default the import's drafts) as reference drafts
    scanin lab serve [-open] [addr]          the review page on the reference drafts, on 127.0.0.1:8098, with a purple bar
    scanin lab run -reader NAME [-page P]    have the reader in readers/NAME/ read the lab's scans (all, or one log)
    scanin lab refine [-reader NAME]         apply the reading rules again to drafts already made (vendor book, tidy, note
                                             entries, 24-hour times, odometers), from the values as written; no model runs
    scanin lab reread -reader NAME -page P -y TOP-BOTTOM[,...]
                                             read only those stretches of a page again and replace the rows there
    scanin lab score [-reader NAME]          compare each reader's drafts with the reference; a table, also kept in reports/

    scanin/lab/scans/           copies of the logs under test
    scanin/lab/reference/       the answer key: reference drafts, read by Claude, corrected by you in `lab serve`
    scanin/lab/readers/NAME/    one directory per prospective reader: reader.json (what it is), drafts/ (same draft format), run.log
    scanin/lab/reports/         score tables

**Readers.** A reader is a directory with a `reader.json`. The one kind built is `ollama`: a local model server
(<https://ollama.com>, default `http://localhost:11434`; nothing leaves the machine). Install Ollama, pull a model
(`ollama pull MODEL`), then:

    readers/glm-ocr/reader.json:   {"kind":"ollama","model":"MODEL NAME"}     optional: host, prompt ("v1"), band_px, overlap_px,
                                                                               timeout_sec, options (such as {"num_ctx":8192})

`lab run` cuts each page image into overlapping bands (blank bands are not sent), asks the model to transcribe each
line exactly as written (the prompt is versioned: `prompt` in reader.json, text in `reader.go`), and writes the rows as
a draft in `readers/NAME/drafts/`, a line per band and page in `run.log`. A type letter becomes an action (P pickup, D
deliver, S/H/Stop home), 3 or 4 odometer digits become the full reading from the last full one, and the fields the
model said it was unsure of become the draft's doubt list; nothing else is guessed. A page whose reply cannot be read
fails alone and the run goes on. The host has no GPU, so use small models (about 1B parameters); a 7B vision model
takes minutes per band.

A reference draft says who read it (`reference: {by, reviewed}`). Scores for unreviewed references are shown apart and
marked as not independent evidence: an answer key Claude wrote is not proof, least of all for a Claude reader. The score
lines up rows in order (a missed row does not shift the rest), compares each field exactly, counts rows missed and
invented, and counts how many wrong values the reader had flagged as doubts: that is how many a reviewer would catch.

**Vendor and note.** In a future log, write the vendor, a slash, then the note: `Casa Della Nonna / Annap`. The part
before the `/` is the vendor, the part after is the note. Without a slash, a name in the vendor book (`vendors.json`
in the scanin data directory, with abbreviations such as HD) is split from what follows it; a name the book does not
know stays whole as the vendor and is a doubt, for the reviewer to correct. A known vendor in the carrier's column is
swapped into the vendor; a carrier code (R, DD, WS) at the end of the vendor's words becomes the carrier when the carrier
column is blank; both are doubts.

### Reader lab: results

Reader `qwen7-v2` (qwen2.5vl:7b, 8 threads, `num_ctx` 4096, prompt v1 with the vendor book and date-line rules), scored
2026-11-30 against reviewed references only. About 85 to 95 s per band; a 7020 px page takes roughly 50 minutes of
reading. Sample sizes are small; read the percentages as leads.

| Field | 7 logs (earlier) | 8 logs, 180 rows (2026-11-30) | 11/08 alone, 53 rows |
|---|---|---|---|
| Rows found | - | 86% (25 missed, 13 invented) | 83% (9 missed, 1 invented) |
| Time | 66% | 70% | 81% |
| Odometer | 86% | 88% | 93% |
| Action | 81% | 80% | 77% |
| Carrier | 50% | 49% | 44% |
| Vendor | 35% | 32% | 26% |
| Pay | 57% | 57% | - |
| Every field right | - | 14% (26 rows) | 19% (10 rows) |

Wrong values the reader had flagged as doubts: 159 of 181 (88%) across the 8 logs, so review catches most misses. Carrier,
vendor and pay were often written where the reference has nothing (30, 35 and 14). 11/05 (unreviewed, 20 rows) scores apart
and is not independent evidence. Weakest fields: vendor and carrier; then time.

**Other readers, same 7 logs** (10/25, 10/26, 10/29, 11/02, 11/03, 11/08, 11/10; 173 reference rows; scored 2026-12-08).
`glm-text` is `glm-ocr` (0.9B) on text bands; `qwen3b-v2` is `qwen7-v2` with qwen2.5vl:3b. Speed: glm-text about 7 minutes
a page, the 3B about 15 to 30 minutes, the 7B about 50.

| Field | qwen7-v2 | qwen3b-v2 | glm-text |
|---|---|---|---|
| Rows found | **86%** (149) | 72% (126) | 68% (119) |
| Time | 69% | 68% | **80%** |
| Odometer | **87%** | 47% | 46% |
| Action | **79%** | 75% | 78% |
| Carrier | 46% | **53%** | 41% |
| Vendor | 29% | 5% | **34%** |
| Pay | **57%** | 50% | 34% |
| Rows invented | **13** | 30 | 44 |
| Wrong values flagged as doubts | 158 of 180 (88%) | 163 of 215 (76%) | 73 of 185 (39%) |

`qwen7-v2` stays the reader: the smaller models are faster but lose the odometer and invent rows. Odometer and vendor
separate the readers; vendor is weak for all (5 to 34%). A merge that takes the time from glm-text for rows that match
(by odometer) lifted the 7B's time from 69% to 71% only, and matching by position made it worse (65%): not worth a step.
11/04 is left out of scoring (messy page). The glm-text 11/10 read stopped at band 8, which came back empty.

### Reader lab: to do

- [ ] Read a few more logs, in preparation for training and scoring. Only 8 logs (180 rows) are reviewed, one of them
  lined, so every score above is a small sample: aim for 10 or more, with lined and unlined pages, then correct and
  review each reference in `lab serve`. Candidates: 10/28, 10/30, 10/31 (references unreviewed), 10/27 and 11/03 to
  11/13 (not yet read).
- [ ] Teach the reader prompt the S / O / A letters (staging zone, office, accepted bid) and the `/` delimiter; S still reads as home.
- [ ] Copy `vendors.json` and the real logs and drafts to the host, and score there.
