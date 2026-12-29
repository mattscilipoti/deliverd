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
| **Trip** | Travel from one entry's odometer reading to the next: pickup to delivery, delivery to delivery, home to the staging zone, delivery to home, delivery to return. It carries the category. Incomplete when a reading was not written down: kept, with the miles unknown. Worked out in analysis (`core.TripsOf`), never stored. |
| **Gig** | A pickup and one or more deliveries, plus any returns. A gig cancelled before the pickup has no pickup. Entries are grouped into gigs by analysis, which infers it; nothing is stored. (core's `Gig` is picr's record of an accepted one.) |
| **Carrier** | The delivery company whose app the gig came through: Roadie, DoorDash, Walmart Spark (stored `roadie`, `doordash`, `spark`), or `other`. It is who pays you, not where you pick up. A Walmart pickup on Roadie has carrier Roadie and vendor Walmart. Written R, DD, WS, O on paper. |
| **Vendor** | The business you pick up from (CVS, Walmart, Petco), as written in the log; free text. Usually the pickup place, and so where a return goes. Not the carrier, and not the customer you deliver to. |
| **Accepted** | An action: **Accepted Bid** (written A on paper; stored as `accepted`). You bid on a gig and it can be denied or accepted; only the acceptance is logged, because it starts the drive to the pickup, which is business. Optional, and usually only a time (nobody reads the odometer while driving). |
| **Estimate** | A value derived rather than written (an odometer reading worked out from the time). Never replaces the raw entry; always labelled, with the readings it came from. |
| **Return** | An action: driving an item back to the store (usually the pickup place) and writing down time and odometer. The note says what, such as 3/4. |
| **Gap** | A stretch with no entries. Usually the session simply went on unrecorded; it may be waiting in a lot, or driving from a delivery to the start of a dash. All of those are business. Only analysis decides, and only an "off" gap is not business. Kinds: worked, waiting, relocating, delay, off, unknown. |
| **Route** | A candidate gig, being ranked in picr. It becomes a gig when accepted. |

## Action (an entry's kind of stop)

An entry says what you did or what was happening at that time and odometer reading. That is its **action** (the paper's
"Act" column). Most values are things you did (picked up, delivered, got gas); some are where you were (home, office,
the staging zone). It is not the address or the vendor's name: "CVS Annap" is the vendor, "pickup" is the action.
Which entry starts or ends a shift is a separate flag on the first and last entry, not an action. (Settled 2026-11-22.
Earlier proposals PlaceType, Place and Type were dropped: the values mix events and places.) The values:

| Value | Paper | Meaning |
|---|---|---|
| **staging_zone** (shown **Staging**) | S | In the staging zone, waiting for orders (or driving between staging zones, which is business). Optional: write it when it changes a tax answer. |
| **office** | O | Parked at the place of business (the garage or office where the vehicle is kept). A trip from or to it is business. If you and your preparer decide your home is your principal place of business, a setting tells analysis to treat **home** the same way from a date on; until then trips from home are commute, questionable. O in the Act column is office; O in the Carrier column is other. |
| **business** | | Business other than the delivery work itself: a meeting, an errand for the business. A trip to or from it is business. The note says what it was. No paper letter yet: write the word. |
| **accepted** | A | **Accepted Bid** (A): the bid on a gig was accepted; business starts here. Optional, usually only a time. The one value that is an event, not a place. |
| **pickup** | P | At the pickup location. |
| **delivery** | D | At the delivery location. |
| **cancel** | X | A delivery was canceled (the reason says why; it may carry a fee). |
| **return** | | Returning an item to the store; the note says what. |
| **break** | B | At the break location (lunch, a personal stop). |
| **gas** | G | At a gas station. |
| **home** | H | At home. |

**Abbreviations.** The phone's entry lists show an action by its paper letter, and **bus** (business), **ret** (return)
and **exp** (expense: money on its own, hung under the entry it belongs to), which have none. The buttons and the TUI
use whole words.

A trip is named by the actions at its two ends, and analysis proposes its category (you confirm): home to
pickup/delivery, commute and questionable; staging zone to pickup/delivery, business and questionable; pickup to deliver,
business; deliver to break, personal; break to pickup/deliver, personal (the direct rule may apply). The pairs not listed
(deliver to pickup, deliver to staging zone, deliver to home, home to staging zone, staging zone to staging zone, gas to
anything) are not settled. A session needs only the entries that bound it and its pickups and deliveries: staging-zone and
accepted entries are optional refinements that say business began earlier.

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

## Vehicle (a session's car)

The **vehicle** is the short name written in a log's header ("Miata", "Prius v"; `Session.Vehicle`). The names are a
plain list, and the user keeps them unique between vehicles (two similar cars get two different names). A blank name
is the default vehicle. Odometer checks and mileage rollups are per vehicle, with a total beside them: an odometer jump
between two vehicles is expected, not an error. Only the name is stored now (settled 2026-11-22); the per-vehicle checks
and rollups are not built yet.

## Words still to settle

- **Detour**: the legs through a personal stop (lunch), compared with the direct drive they replace. See [TAX-MILES.md](TAX-MILES.md).
- **What marks a lunch break** in the log, so import or analysis can end the session there.
- **Shift** in the import file and the evidence: it has no id yet. The tax facts (left home, home again) belong to the shift, but sit on the first session today.
- **Log** (proposed 2026-11-21): one scanned PDF, of one or more pages, read and imported as a unit. scanin's code,
  draft files and the page list still call this unit a "page" (`doc.page`, `/api/pages/…`, `20261029_log`). A
  one-sheet log is the same thing as before; for a log of several sheets, "page" and "log" differ. Settle whether
  to rename the unit in scanin to "log" (and keep "page" for the sheet).
