// Suggestions for what a scan left blank. A blank time or type is stored as blank (Entry.Blank); analysis works out
// the likeliest value from the entries around it and says how sure it is. Nothing is filled in: a person verifies
// a suggestion in the Analysis tab, and only then does the value go into the entry.

package core

import (
	"fmt"
	"time"
)

// Suggest proposes a value for each blank field that analysis can work out. Fields with no basis get none.
func Suggest(entries []Entry) []Suggestion {
	var out []Suggestion
	for i, e := range entries {
		if !e.TimeKnown() {
			if t, conf, why, ok := SuggestTime(entries, i); ok {
				out = append(out, Suggestion{EntryID: e.ID, Row: i + 1, Field: BlankTime, Value: t.In(time.Local).Format("15:04"), Conf: conf, Why: why})
			}
		}
		if e.Action == "" {
			if a, conf, why, ok := SuggestAction(entries, i); ok {
				out = append(out, Suggestion{EntryID: e.ID, Row: i + 1, Field: BlankAction, Value: a, Conf: conf, Why: why})
			}
		}
	}
	return out
}

// suggestionText is what a finding says about the suggestion for one field of one entry.
func suggestionText(entries []Entry, i int, field string) string {
	switch field {
	case BlankTime:
		if t, conf, why, ok := SuggestTime(entries, i); ok {
			return fmt.Sprintf("suggest %s (%d%% sure: %s)", t.In(time.Local).Format("15:04"), conf, why)
		}
	case BlankAction:
		if a, conf, why, ok := SuggestAction(entries, i); ok {
			return fmt.Sprintf("suggest %s (%d%% sure: %s)", a, conf, why)
		}
	}
	return "nothing to suggest from the entries around it"
}

// SuggestTime proposes a time for entry i from the nearest entries before and after it that have one. With
// odometer readings on both sides and its own between them, the time follows the miles; otherwise it is the middle
// of the stretch, which is only a guess. It needs a timed entry on both sides, and a stretch that runs forward.
func SuggestTime(entries []Entry, i int) (time.Time, int, string, bool) {
	p, n := -1, -1
	for j := i - 1; j >= 0; j-- {
		if entries[j].TimeKnown() {
			p = j
			break
		}
	}
	for j := i + 1; j < len(entries); j++ {
		if entries[j].TimeKnown() {
			n = j
			break
		}
	}
	if p < 0 || n < 0 {
		return time.Time{}, 0, "", false
	}
	from := entries[p].OccurredAt
	if entries[p].EndedAt != nil && entries[p].EndedAt.After(from) {
		from = *entries[p].EndedAt
	}
	to := entries[n].OccurredAt
	if !to.After(from) {
		return time.Time{}, 0, "", false
	}
	span := to.Sub(from)
	po, no, eo := entries[p].Odometer, entries[n].Odometer, entries[i].Odometer
	if po != nil && no != nil && eo != nil && *no > *po && *eo >= *po && *eo <= *no {
		f := (*eo - *po) / (*no - *po)
		conf := 70
		if span > time.Hour {
			conf = 55
		}
		return from.Add(time.Duration(f * float64(span))).Truncate(time.Minute), conf,
			fmt.Sprintf("by miles, between %.1f and %.1f", *po, *no), true
	}
	conf := 40
	if span <= 20*time.Minute {
		conf = 60 // little room to be wrong
	}
	return from.Add(span / 2).Truncate(time.Minute), conf, "the middle of the stretch between its neighbours", true
}

// SuggestAction proposes a type for entry i: pay means a delivery; with nothing in hand a pickup is likelier. It
// says nothing when the entries around it do not decide.
func SuggestAction(entries []Entry, i int) (string, int, string, bool) {
	e := entries[i]
	inHand := 0
	for _, x := range entries[:i] {
		switch x.Action {
		case ActionPickup:
			inHand++
		case ActionDeliver, ActionCancel:
			inHand = max(inHand-1, 0)
		}
	}
	switch {
	case e.PayCents > 0:
		return ActionDeliver, 75, "it has pay", true
	case e.ExpenseCents > 0 && e.EntryID == nil:
		return ActionGas, 40, "it has an expense and no delivery to belong to", true
	case inHand == 0 && e.Vendor != nil && *e.Vendor != "":
		return ActionPickup, 50, "a place is written and nothing is in hand", true
	}
	return "", 0, "", false
}
