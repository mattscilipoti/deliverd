# Tax miles: how triplog decides which miles are business

This is analysis, so it lives in `triplog/core` and is shown by the triplog UIs. scanin only translates the
scanned log into data and keeps the first link of the chain of evidence; it decides none of this. Terms are
in [GLOSSARY.md](GLOSSARY.md). This is a record of how the app treats miles, not tax advice: confirm the
treatment with a tax preparer.

## The simple answer first

The easy case: a business session's miles are its stop odometer reading minus its start reading. That is the
first answer, and it needs a clear, verified definition of a session (see GLOSSARY.md). Trip-level work is
only for the exceptions inside or between sessions, such as a detour. Decided 2026-11-20: get this answer
before analysing gigs, vendors and routes.

## The principle

The IRS cares about business miles and the evidence for them. It does not care about gigs, routes or trips.
So the question for every mile is: is it deductible? A **trip** (the travel from one entry's odometer
reading to the next) is the unit that gets that answer.

## Evidence

Every deduction must show its working in the chain of evidence. For the example: the legs driven (10, 1 and 2,
each with its two entries, their odometer readings and the page they came from), the direct drive (3 legs
compared with 2.5, and where that figure came from), and the result (10 + 2.5 business, 0.5 personal). It is
written to the evidence log as a record of what the analysis concluded, so that it can be checked later.

## Which trips are which

- **Inside a session** (delivery to delivery, delivery to return, and so on): business miles. A session is a
  run of entries that are clearly business by their action (pickup, deliver, return, cancel).
- **Between sessions** (last delivery to a lunch place, lunch place to the next pickup, the drive home):
  decided here, in analysis. These are the ones that need a category and a reason.

## The worked example

A day has 10 miles driven doing 3 gigs, then 1 mile from the last delivery to the lunch place, then 2 miles
from the lunch place to a pickup.

| Miles | Trip | Treatment |
|---|---|---|
| 10 | Inside the session | Business |
| 1 | Last delivery to lunch | Personal |
| 2 | Lunch to the pickup | Business only up to the direct drive; see below |

**The rule for a personal stop.** What can be deducted is what the direct drive from the last delivery to the
pickup would have cost, not the detour through the lunch place. The two legs together (1 + 2 = 3 miles) are
compared with the direct drive. If the direct drive is 2.5 miles, 2.5 are business and 0.5 are personal. The
business part can never be more than the miles actually driven.

## What analysis records for a trip between sessions

- its miles (or "unknown" when a reading is missing: the trip is incomplete);
- its category: commute, business, personal or unknown;
- why: the rule used, or the question that is still open;
- the entries on both ends, so the evidence leads back to the page.

A detour (the legs through a personal stop, and the direct drive they replace) is recorded as one group, so
the split between business and personal miles is made once, for the group. "Detour" is a proposed word,
not yet agreed.

## The direct drive

We do the exact calculation whenever we can. The direct drive is the road distance from the last delivery to
the pickup, and it needs a place for each end. The log has vendor names and sometimes an address, but not
coordinates, so the sources are, in order:

1. coordinates or addresses on both entries, with a distance worked out from them (needs a routing source;
   none is chosen yet);
2. a distance the user types in, with where it came from (such as a maps lookup);
3. otherwise the detour is not calculated. The trips are marked **unknown**, with both legs and their miles
   shown, and flagged as **a question for the tax preparer**. Nothing is deducted or dropped until it is
   answered.

When the preparer answers, the answer is applied to every trip with the same question, and recorded in the
evidence log with who gave it and when.

## Estimates and app records

- **Estimates.** Any entry can lack an odometer reading. Analysis derives one from the time, between the
  readings before and after it (`core.Estimates`), and marks it as derived with the readings it came from.
  The raw entry is never changed, and a trip that uses an estimate says so. The reverse (a time worked out
  from an odometer reading) is wanted too, but core cannot store an entry with no time; that waits for a case.
- **Offer.** An optional entry for an Accepted Bid (A on paper): just a time. It is business-purpose, and business
  starts there. It is expected to be rare unless it can be automated.
- **App records.** The Roadie app's Gig Details and Gig History screens (seen 2026-11-19 as screenshots) give:
  - per gig: the vendor as the title (such as a CVS checkout or an airline at BWI), the number of deliveries,
    the date, the time it was completed, and the pay;
  - per stop: pickup or delivery, the time to the minute (written with a zone, "EST"), the city and ZIP, a
    Support ID for each delivery, and an item count. Each delivery has its own Add Expense button, which
    matches expenses belonging to a delivery;
  - per payment (a payout date, not a work date): gig pay, expenses and tips, with the total paid.
  It has no odometer reading, no street address and no coordinates; every stop of the sample gig was in the
  same city and ZIP. So it can confirm times and what a stop was, and it can anchor estimates, but it cannot
  give a direct drive. Not built; whether scanin reads the screenshots is undecided. Dasher not yet seen.

## Status

Decided: a drive to a break is personal, whatever its length. The suspect-gap rule lives in analysis (`core.SuspectGaps`), not in import.

Built: `core.Estimates`, the Offer action (TUI key `o`), `core.TripsOf` (trips with their miles, incomplete ones kept) and `core.GuessSessionCategory`
(business when the first and last entries are clearly business and nothing in the middle clearly is not).

scanin shows trips only as a plausibility check on the translation (decided 2026-11-20); it does not categorise them or
save them. The rules above are for analysis.

Not built:
- trips between sessions, with category and reason;
- detours and the direct-drive calculation;
- the "question for the tax preparer" list and applying an answer;
- derived sessions (a session as a run of entries with the same purpose), and ending one at a suspect gap;
- showing any of it in the TUI Analysis tab.

## Open questions

- **Detour** as the word for the legs through a personal stop.
- Whether the stored `Session` becomes **Shift** and a session is derived (see GLOSSARY.md); this document
  assumes it, but nothing is renamed yet.
- Which routing source to use for the direct drive, if any.
