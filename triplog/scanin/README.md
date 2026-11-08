# scanin

Turns scanned handwritten trip logs into reviewed triplog data. Local only for now.

    scanin serve    # the review app on http://127.0.0.1:8099

Run from `triplog/scanin/`. Layout:

- `scans/`: the scanner PDFs. Put new ones here, one page per PDF, named `YYYYMMDD_log.pdf`.
- `drafts/`: one JSON per page: transcription plus review state.
- `data/pages/`: page images and hashes, regenerated from `scans/`. Disposable.

All three are gitignored: the logs are personal. Nothing needs managing by hand except the PDFs: the
app rescans `scans/` whenever the page is loaded and ingests anything new. A PDF already ingested
(same SHA-256) is skipped, so it is safe to leave old scans in place. A different scan with the name of
an ingested one is refused, so rename it. `scanin ingest <pdf>...` does just that step by hand.

## Flow

1. **Ingest**: PDF to PNG plus a JSON record with the PDF's SHA-256.
2. **Draft**: a transcription (by Claude's vision, for now) in `drafts/<page>.json`: one row per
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

## Gaps

Like a refuel, a stretch between two entries that is not worked time is kept on record but left out of
the time and mile totals. The app proposes every interval of 90 minutes or more (`GAP_MIN` in
`web/index.html`, measured from the earlier entry's `ended_at` when it has one) and you answer
"contiguous" or "not contiguous". The answer is stored as `gap_before` on the later entry: `true`
excluded, `false` confirmed worked, unset unanswered (blocks marking the page reviewed). A break with
no `ended_at` runs to the next entry and is never a candidate. Excluded gaps also drop the odometer
miles between the two entries. This will need a matching field in the shared contract.

## Tolls

A toll belongs to the delivery that needed it, not to its pickup. Mark an expense as a toll with
`expense_kind` = `toll`. For a toll on a pickup the app applies the rule: if the pickup has exactly one
delivery (the next delivery, with no other pickup first) there is a "Move toll to its delivery" button.
Stacked pickups work too when the delivery can be told by vendor (the first later delivery for the same
vendor). Otherwise (several deliveries, no vendor match) the toll stays on the pickup and `follow_up` is set
("Flag toll for follow-up"), because the log cannot say which delivery it was for. A toll on a pickup
with neither is a validation error. `follow_up` is free text meaning "decide later": triplog's reports
and review will list those entries so the toll can be assigned to a delivery and a receipt attached.
scanin only records the toll and the flag; it does not do that processing.

## Carrier

A pickup must have a carrier (validation error, blocks verifying). A delivery should have one, because
it links the delivery to its pickup, but for now that is only a warning (shown on the entry and counted
in the totals). Revisit once imports and reports show whether to require it.

## Fill-in items (auto)

A "To check" item that only says a required field is empty (time, odometer, carrier, expense) is marked
`auto`. The reviewer does not tick it: the app marks it done itself once the field holds a value (and
undoes that if the value is cleared), and records `resolved_by: "auto"` on the item so there is an
audit trail. It looks different in each place:

- In **To check** it keeps its number and is tagged `auto`, crossed out once filled.
- In the **entry**, while empty it is a red "fill in: …" line with no checkbox; once filled it stays as
  a dim, crossed-out "filled in: …" line.

Doubts about anything else (is that a 7? was that X a cancel?) are judgment items and need a tick.

## Inferred carriers

A delivery with no carrier gets its pickup's carrier when the link is clear: the pickup's only
delivery, or a delivery for the same vendor as a pickup that has a carrier. The field gets a dashed
outline, `inferred: ["carrier"]` is stored, and an ordinary check asks the reviewer to confirm. Editing
the field removes the mark. Pickups are never inferred.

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
