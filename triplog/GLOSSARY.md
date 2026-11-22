# triplog glossary

One word per concept, in the code, the READMEs and the conversation. Agreed with the user on 2026-11-19.
When a word here and a word in the code differ, the code is wrong. Change this file only by agreement.

## The log

| Term | Meaning |
|---|---|
| **Page** | One scanned sheet. The unit of evidence: every value traces back to a page. Evidence names page, shift and session. |
| **Shift** | One round of logging: the log starts, and later the log ends. It may run past midnight, with no cut-off time; the end of the log makes it clear. A page can hold several shifts, and a shift can span pages. It holds one or more sessions, and the entries between them. (Proposed 2026-11-19, replacing "Day"; WorkingDay rejected.) |
| **Day** | Only the calendar date, as in the History tab's per-date totals (a shift counts on the date it started). Not a unit of the log. |
| **Entry** | One written line of the log: a time, an odometer reading, an action, and any pay or expense. It has no category. "Line" is only the physical line of handwriting. |
| **Session** | A stretch of working inside a shift: all its miles are business miles. A shift has one or more, for example work, drive to a lunch break (the last delivery ends the session), then a new session after lunch. It ends at an obviously non-business entry (home, a lunch break) or at a suspect gap. The entries between sessions (the lunch break, the drive home) belong to the shift, not to a session. It has one category, derived from its trips. |
| **Trip** | Travel from one entry's odometer reading to the next: pickup to delivery, delivery to delivery, home to staging, delivery to home, delivery to return. It carries the category. Incomplete when a reading was not written down: kept, with the miles unknown. Worked out in analysis (`core.TripsOf`), never stored. |
| **Gig** | A pickup and one or more deliveries, plus any returns. A gig cancelled before the pickup has no pickup. Entries are grouped into gigs by analysis, which infers it; nothing is stored. (core's `Gig` is picr's record of an accepted one.) |
| **Offer** | An action: an accepted offer, where business starts. Optional, and usually only a time (nobody reads the odometer while driving). |
| **Estimate** | A value derived rather than written (an odometer reading worked out from the time). Never replaces the raw entry; always labelled, with the readings it came from. |
| **Return** | An action: driving an item back to the store (usually the pickup place) and writing down time and odometer. The note says what, such as 3/4. |
| **Gap** | A stretch with no entries. Usually the session simply went on unrecorded; it may be waiting in a lot, or driving from a delivery to the start of a dash. All of those are business. Only analysis decides, and only an "off" gap is not business. Kinds: worked, waiting, relocating, delay, off, unknown. |
| **Route** | A candidate gig, being ranked in picr. It becomes a gig when accepted. |

## Category (of a trip, and so of a session)

**commute**, **business**, **personal**, **unknown**. Unknown means the use is not known, and analysis must
look at it. The IRS cares only that miles are business miles, with evidence; gigs, routes and trips matter
only as that evidence. A session is business when its first and last entries are clearly business, almost
all the rest are, and none is clearly not. There is no personal session. A session's category is derived
from its trips (a guess at import, confirmed in analysis); supporting other kinds of session later costs little.

Grammatical variants (commute, commuting) are fine. Never switch to "work", "normal work" or "ordinary".

## Steps

- **Import (scanin):** translates the handwriting into data and keeps the first link of the chain of evidence. It knows shifts only (the log clearly shows where one starts and ends); sessions are analysis's job. Where scanin or the code still says "session" for what is a shift, that is the pending rename.
  It asks only about the translation. It carries tax facts as unverified data.
- **Analysis (core, shown in the triplog UIs):** trips, gaps, categories, rule checks, tolls, rates, and
  verifying the tax information.

## Expenses

An **expense** (toll, parking) belongs to an entry: 0, 1 or more per entry. The entry is almost always a
delivery, sometimes a return. An expense on a pickup is questionable and analysis flags it (it should move to
one of the gig's deliveries). Reports that want expenses by trip reach them through the entry the trip ends
at. In the database an expense is stored as a row with action `expense`; its `EntryID` names the entry it
belongs to (it was `TripID`).

## A failed delivery

A **cancel** entry, with its own time, odometer reading and a note. Analysis expects a **return** after a
cancel that follows a pickup (DoorDash does not always force one, so a missing return is a warning).

## Ending a session

Analysis ends a session (import does not: it only translates, and the shift arrives whole). Things that end
one: the user stopping, an entry whose purpose does not fit (home, a lunch break), or a **suspect gap**: at
least 90 minutes with no entries, no pickup in hand, and not an open break (`core.SuspectGaps`). Analysis can
add more rules. A drive to a break is personal.

## Blank (an entry's time or type)

The import is a transcription: what the scan has is what is stored. A time or a type that is not written on the scan is
**blank** (`Entry.Blank`), not an error and not a guess: the entry is stored without it and keeps its place in the log
(`Seq`). Analysis gives a **suggestion** (a proposed value, with a confidence and a reason) and a person accepts it in
the Analysis tab, which stores the value as verified and keeps the blank mark. A session's **confidence** is the share of
its entries that have both a time and a type; the rollups count what they can from the rest. (Settled 2026-11-22.)

## Words still to settle

- **Detour**: the legs through a personal stop (lunch), compared with the direct drive they replace. See [TAX-MILES.md](TAX-MILES.md).
- **What marks a lunch break** in the log, so import or analysis can end the session there.
- **Shift** in the import file and the evidence: it has no id yet. The tax facts (left home, home again) belong to the shift, but sit on the first session today.
- **Log** (proposed 2026-11-21): one scanned PDF, of one or more pages, read and imported as a unit. scanin's code,
  draft files and the page list still call this unit a "page" (`doc.page`, `/api/pages/…`, `20261029_log`). A
  one-sheet log is the same thing as before; for a log of several sheets, "page" and "log" differ. Settle whether
  to rename the unit in scanin to "log" (and keep "page" for the sheet).
