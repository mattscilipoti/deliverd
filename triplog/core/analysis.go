// Analysis: interpreting a session's entries. Finds the gaps between entries and guesses what each was,
// checks the entries against the rules (order, odometer, carrier, tolls), and pairs them with the rate
// summary. Ported from the scanin review page, where it was prototyped; scanin now only reads scans, and
// every triplog program that shows an analysis uses this.

package core

import (
	"fmt"
	"strings"
	"time"
)

// GapMinMinutes is the shortest stretch between two entries that is offered as a gap to decide.
const GapMinMinutes = 90

// GapGuess is a suggestion for what a gap was. It changes nothing until a person accepts it.
type GapGuess struct {
	Kind string
	Conf int // 0-100
	Why  string
}

// Gap is a stretch between consecutive entries that needs saying what it was. Entry is the later one:
// its GapKind holds the decision (nil or "unknown": undecided, which counts as worked).
type Gap struct {
	Index       int // of Entry in the session's entries
	Prev        Entry
	Entry       Entry
	Minutes     int
	Miles       float64
	Undelivered int // pickups not yet delivered or canceled when the gap began
	Guess       GapGuess
}

// Finding is a problem with an entry: an Error must be fixed, a warning is only worth a look.
type Finding struct {
	EntryID string // "" for one about the session
	Row     int    // 1-based position in the session's entries; 0 for the session
	Warning bool
	Text    string
}

// Analysis is everything the Analysis tab shows for one session.
type Analysis struct {
	Session   Session
	Entries   []Entry
	Summary   Summary
	Gaps      []Gap
	Findings  []Finding
	Undecided int // gaps with no kind yet
	FollowUps int // entries with follow-up text
	// Suggestions are values analysis proposes for what the scan left blank. Nothing here is stored until a person
	// verifies it.
	Suggestions []Suggestion
}

// Suggestion is a proposed value for a blank field of an entry, with how sure analysis is (0-100) and why.
type Suggestion struct {
	EntryID string
	Row     int    // 1-based, as in Finding
	Field   string // BlankTime or BlankAction
	Value   string // "15:04" (local) for a time, an action for an action
	Conf    int
	Why     string
	Rule    string // which rule made it (see suggest.go), so its hit rate can be reviewed
}

// Analyze analyzes one session. entries must be ordered by time. now stands in for the end of an open session.
func Analyze(s Session, entries []Entry, now time.Time) Analysis {
	a := Analysis{Session: s, Entries: entries, Summary: Summarize(s, entries, now)}
	a.Gaps = FindGaps(s, entries)
	for _, g := range a.Gaps {
		if g.Entry.GapKind == nil || *g.Entry.GapKind == GapUnknown {
			a.Undecided++
		}
	}
	a.Findings = Check(s, entries)
	a.Suggestions = Suggest(entries)
	for _, e := range entries {
		if e.FollowUp != nil && *e.FollowUp != "" {
			a.FollowUps++
		}
	}
	return a
}

// FindGaps lists the stretches to decide: those of GapMinMinutes or more (measured from the earlier
// entry's end when it has one) and any the reviewer has already marked. A break with no end runs to the
// next entry, so it is never a gap by itself.
func FindGaps(s Session, entries []Entry) []Gap {
	var out []Gap
	lastOdo := s.StartOdometer
	undelivered := 0
	prevAt := -1 // the last entry that has a time
	for i, e := range entries {
		if e.TimeKnown() && prevAt >= 0 {
			prev := entries[prevAt]
			from := prev.OccurredAt
			if prev.EndedAt != nil {
				from = *prev.EndedAt
			}
			openBreak := prev.Action == ActionBreak && prev.EndedAt == nil
			mins := int(e.OccurredAt.Sub(from).Minutes())
			if mins > 0 && ((!openBreak && mins >= GapMinMinutes) || e.GapKind != nil) {
				g := Gap{Index: i, Prev: prev, Entry: e, Minutes: mins, Undelivered: undelivered}
				if e.Odometer != nil && lastOdo != nil && *e.Odometer > *lastOdo {
					g.Miles = round1(*e.Odometer - *lastOdo)
				}
				g.Guess = GuessGap(g)
				out = append(out, g)
			}
		}
		if e.TimeKnown() {
			prevAt = i
		}
		if e.Odometer != nil {
			lastOdo = e.Odometer
		}
		switch e.Action {
		case ActionPickup:
			undelivered++
		case ActionDelivery, ActionCancel:
			undelivered = max(undelivered-1, 0)
		}
	}
	return out
}

func round1(v float64) float64 { return float64(int(v*10+0.5)) / 10 }

// GuessGap suggests a kind for a gap from the pickups still undelivered, the miles driven and what the notes say.
func GuessGap(g Gap) GapGuess {
	text := strings.ToLower(deref(g.Prev.Note) + " " + deref(g.Entry.Note))
	closure := false
	for _, w := range []string{"shutdown", "shut down", "closed", "closure", "accident", "traffic", "stuck", "detour", "backed up", "construction", "roadwork", "road work"} {
		if strings.Contains(text, w) {
			closure = true
			break
		}
	}
	mi := fmt.Sprintf("%.1f mi", g.Miles)
	hm := fmt.Sprintf("%dh%02d", g.Minutes/60, g.Minutes%60)
	long := ""
	if g.Minutes >= 90 {
		long = "a long "
	}
	switch {
	case g.Undelivered > 0: // a job is in hand: picked up and not yet delivered
		switch {
		case closure:
			conf := 80
			if g.Minutes >= 90 {
				conf = 90
			}
			return GapGuess{"delay", conf, "a job in hand, and the notes mention a closure or traffic"}
		case g.Miles >= 10:
			return GapGuess{"worked", 60, "a job in hand and " + mi + " driven: probably a long drive to the delivery"}
		}
		return GapGuess{"delay", 50, "a job in hand but only " + mi + " in " + hm + ": stuck or waiting"}
	case g.Minutes >= 240 && g.Miles < 2:
		return GapGuess{GapOff, 45, long + "stretch with no job and almost no driving: maybe not working"}
	case g.Miles >= 8:
		return GapGuess{"relocating", 65, mi + " driven with no job in hand"}
	case g.Miles < 3:
		return GapGuess{"waiting", 70, "no job in hand and almost no driving"}
	}
	return GapGuess{"waiting", 50, "no job in hand and some driving (" + mi + "): waiting or relocating"}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func vendorKey(e Entry) string { return strings.ToLower(strings.TrimSpace(deref(e.Vendor))) }

// ExpenseTarget says which delivery an expense on the pickup at entries[i] belongs to, as an index, or -1 when
// it cannot be decided from the log. A pickup followed by exactly one delivery (before another pickup),
// or whose delivery has the same vendor, takes its expense there.
func ExpenseTarget(entries []Entry, i int) int {
	var after []int
	for j := i + 1; j < len(entries); j++ {
		if a := entries[j].Action; a == ActionPickup || a == ActionDelivery {
			after = append(after, j)
		}
	}
	if len(after) > 0 && entries[after[0]].Action == ActionDelivery && (len(after) < 2 || entries[after[1]].Action != ActionDelivery) {
		return after[0]
	}
	// Stacked pickups: the first later delivery for the same vendor, unless another pickup of that vendor comes first.
	v := vendorKey(entries[i])
	if v == "" {
		return -1
	}
	for _, j := range after {
		switch {
		case entries[j].Action == ActionPickup && vendorKey(entries[j]) == v:
			return -1
		case entries[j].Action == ActionDelivery && vendorKey(entries[j]) == v:
			return j
		}
	}
	return -1
}

// ExpenseOnPickup says the pickup at entries[i] has an expense (its own, or an expense entry that belongs
// to it). An expense belongs to the entry that caused the driving, almost always a delivery or a return, so
// one on a pickup is questionable: it should be moved to one of the gig's deliveries.
func ExpenseOnPickup(entries []Entry, i int) bool {
	e := entries[i]
	if e.Action != ActionPickup {
		return false
	}
	if e.ExpenseCents > 0 {
		return true
	}
	for _, x := range entries {
		if x.Action == ActionExpense && x.ExpenseCents > 0 && x.EntryID != nil && *x.EntryID == e.ID {
			return true
		}
	}
	return false
}

// returnFollows says a return comes after entries[i] before the next pickup.
func returnFollows(entries []Entry, i int) bool {
	for _, x := range entries[i+1:] {
		switch x.Action {
		case ActionReturn:
			return true
		case ActionPickup:
			return false
		}
	}
	return false
}

// Check applies the rules to a session's entries, in order.
func Check(s Session, entries []Entry) []Finding {
	var out []Finding
	add := func(i int, warn bool, text string) {
		f := Finding{Warning: warn, Text: text, Row: i + 1}
		if i >= 0 && i < len(entries) {
			f.EntryID = entries[i].ID
		}
		out = append(out, f)
	}
	hm := func(t time.Time) string { return t.In(time.Local).Format("15:04") }
	if s.StartFrom != nil && *s.StartFrom == FromFirstEntry {
		out = append(out, Finding{Warning: true, Text: "the page had no start: the shift starts at its first entry. Confirm it, or extend it from the page before"})
	}
	if s.EndFrom != nil && *s.EndFrom == FromLastEntry {
		out = append(out, Finding{Warning: true, Text: "the page had no end: the shift ends at its last entry. Confirm it, or extend it from the next page"})
	}
	last := s.StartedAt
	lastOdo := s.StartOdometer
	inHand := 0 // pickups not yet delivered or canceled
	for i, e := range entries {
		// What the scan left blank is not an error of the scan: it is a finding for analysis to suggest a value for.
		if !e.TimeKnown() {
			add(i, true, "the scan has no time here: "+suggestionText(entries, i, BlankTime))
		}
		if e.Action == "" {
			add(i, true, "the scan has no type here: "+suggestionText(entries, i, BlankAction))
		}
		carrier := e.Carrier
		if carrier == nil || *carrier == "" {
			carrier = s.Carrier
		}
		hasCarrier := carrier != nil && *carrier != ""
		// A pickup must have a carrier. A delivery should (it links the delivery to its pickup), but that is only
		// flagged until reports show whether to require it.
		if e.Action == ActionPickup && !hasCarrier {
			add(i, false, "a pickup needs a carrier")
		}
		if e.Action == ActionDelivery && !hasCarrier {
			add(i, true, "no carrier: it helps link this delivery to its pickup")
		}
		if ExpenseOnPickup(entries, i) && (e.FollowUp == nil || *e.FollowUp == "") {
			if to := ExpenseTarget(entries, i); to >= 0 {
				add(i, false, fmt.Sprintf("expense on a pickup: move it to its delivery (row %d) or set follow up", to+1))
			} else {
				add(i, false, "expense on a pickup with no single delivery: set follow up so it can be assigned later")
			}
		}
		switch e.Action {
		case ActionPickup:
			inHand++
		case ActionDelivery:
			inHand = max(inHand-1, 0)
		case ActionCancel:
			// A cancel after a pickup almost always means driving the item back. (DoorDash does not always
			// force it, so this is a warning.) A cancel before any pickup needs none.
			if inHand > 0 && !returnFollows(entries, i) {
				add(i, true, "a cancel with a pickup in hand: expected a return after it")
			}
			inHand = max(inHand-1, 0)
		}
		if e.TimeKnown() {
			if e.OccurredAt.Before(last) && i > 0 {
				add(i, false, fmt.Sprintf("time %s is before the row above", hm(e.OccurredAt)))
			}
			if e.OccurredAt.Before(s.StartedAt) {
				add(i, false, "before session start")
			}
			if s.EndedAt != nil && e.OccurredAt.After(*s.EndedAt) {
				add(i, false, "after session end")
			}
			last = e.OccurredAt
		}
		if e.Odometer == nil {
			if e.Action != ActionExpense {
				add(i, true, "no odometer")
			}
		} else {
			if lastOdo != nil && *e.Odometer < *lastOdo {
				add(i, false, fmt.Sprintf("odometer %.1f is below the row above (%.1f)", *e.Odometer, *lastOdo))
			}
			lastOdo = e.Odometer
		}
	}
	return out
}

// SuspectGaps are the indexes of the entries that follow a suspect gap: GapMinMinutes or more since the
// previous entry ended, no pickup in hand, and the previous entry is not a break with no end (that runs to
// the next entry, so it is never a gap by itself). With nothing in hand the stretch is unclear: the session
// may have gone on unrecorded or ended there. Analysis ends a session at one, and says so.
func SuspectGaps(entries []Entry) []int {
	var out []int
	inHand := 0
	prevAt := -1
	for i, e := range entries {
		if e.TimeKnown() && prevAt >= 0 && e.Action != ActionExpense {
			prev := entries[prevAt]
			from := prev.OccurredAt
			if prev.EndedAt != nil {
				from = *prev.EndedAt
			}
			openBreak := prev.Action == ActionBreak && prev.EndedAt == nil
			if !openBreak && inHand == 0 && int(e.OccurredAt.Sub(from).Minutes()) >= GapMinMinutes {
				out = append(out, i)
			}
		}
		if e.TimeKnown() {
			prevAt = i
		}
		switch e.Action {
		case ActionPickup:
			inHand++
		case ActionDelivery, ActionCancel:
			inHand = max(inHand-1, 0)
		}
	}
	return out
}
