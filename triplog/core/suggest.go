// Suggestions for what a scan left blank. A blank time or type is stored as blank (Entry.Blank); analysis works out
// the likeliest value from the entries around it and says how sure it is. Nothing is filled in: a person verifies
// a suggestion in the Analysis tab, and only then does the value go into the entry.
//
// The confidences are first guesses, not measurements. Each suggestion names the Rule that made it, and every time a
// person fills a blank, RecordFilled logs what was suggested next to what they chose (evidence kind
// EvSuggestionDecided). SuggestionReport turns that log into the hit rate of each rule, so the guesses can be
// reviewed against what happened, periodically (see ../README.md).

package core

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// The rules that make suggestions. A rule's number in the report is its own hit rate.
const (
	RuleTimeMiles    = "time.miles"    // between its neighbours by odometer miles
	RuleTimeMidpoint = "time.midpoint" // the middle of the stretch between its neighbours
	RuleActionPay    = "action.pay"    // it has pay: a delivery
	RuleActionGas    = "action.gas"    // an expense with no entry to belong to: gas
	RuleActionPickup = "action.pickup" // a place is written and nothing is in hand: a pickup
)

// EvSuggestionDecided is the evidence kind of a person filling a blank: what was suggested and what they chose.
const EvSuggestionDecided = "suggestion.decided"

// Suggest proposes a value for each blank field that analysis can work out. Fields with no basis get none.
func Suggest(entries []Entry) []Suggestion {
	var out []Suggestion
	for i, e := range entries {
		if !e.TimeKnown() {
			if s, ok := SuggestTime(entries, i); ok {
				out = append(out, s)
			}
		}
		if e.Action == "" {
			if s, ok := SuggestAction(entries, i); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// suggestionText is what a finding says about the suggestion for one field of one entry.
func suggestionText(entries []Entry, i int, field string) string {
	var s Suggestion
	var ok bool
	if field == BlankTime {
		s, ok = SuggestTime(entries, i)
	} else {
		s, ok = SuggestAction(entries, i)
	}
	if !ok {
		return "nothing to suggest from the entries around it"
	}
	return fmt.Sprintf("suggest %s (%d%% sure: %s)", s.Value, s.Conf, s.Why)
}

// SuggestTime proposes a time for entry i from the nearest entries before and after it that have one. With
// odometer readings on both sides and its own between them, the time follows the miles; otherwise it is the middle
// of the stretch, which is only a guess. It needs a timed entry on both sides, and a stretch that runs forward.
func SuggestTime(entries []Entry, i int) (Suggestion, bool) {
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
		return Suggestion{}, false
	}
	from := entries[p].OccurredAt
	if entries[p].EndedAt != nil && entries[p].EndedAt.After(from) {
		from = *entries[p].EndedAt
	}
	to := entries[n].OccurredAt
	if !to.After(from) {
		return Suggestion{}, false
	}
	span := to.Sub(from)
	mk := func(t time.Time, conf int, why, rule string) (Suggestion, bool) {
		return Suggestion{EntryID: entries[i].ID, Row: i + 1, Field: BlankTime, Value: t.Truncate(time.Minute).In(time.Local).Format("15:04"), Conf: conf, Why: why, Rule: rule}, true
	}
	po, no, eo := entries[p].Odometer, entries[n].Odometer, entries[i].Odometer
	if po != nil && no != nil && eo != nil && *no > *po && *eo >= *po && *eo <= *no {
		f := (*eo - *po) / (*no - *po)
		conf := 70
		if span > time.Hour {
			conf = 55
		}
		return mk(from.Add(time.Duration(f*float64(span))), conf, fmt.Sprintf("by miles, between %.1f and %.1f", *po, *no), RuleTimeMiles)
	}
	conf := 40
	if span <= 20*time.Minute {
		conf = 60 // little room to be wrong
	}
	return mk(from.Add(span/2), conf, "the middle of the stretch between its neighbours", RuleTimeMidpoint)
}

// SuggestAction proposes a type for entry i: pay means a delivery; with nothing in hand a pickup is likelier. It
// says nothing when the entries around it do not decide.
func SuggestAction(entries []Entry, i int) (Suggestion, bool) {
	e := entries[i]
	inHand := 0
	for _, x := range entries[:i] {
		switch x.Action {
		case ActionPickup:
			inHand++
		case ActionDelivery, ActionCancel:
			inHand = max(inHand-1, 0)
		}
	}
	mk := func(a string, conf int, why, rule string) (Suggestion, bool) {
		return Suggestion{EntryID: e.ID, Row: i + 1, Field: BlankAction, Value: a, Conf: conf, Why: why, Rule: rule}, true
	}
	switch {
	case e.PayCents > 0:
		return mk(ActionDelivery, 75, "it has pay", RuleActionPay)
	case e.ExpenseCents > 0 && e.EntryID == nil:
		return mk(ActionGas, 40, "it has an expense and no delivery to belong to", RuleActionGas)
	case inHand == 0 && e.Vendor != nil && *e.Vendor != "":
		return mk(ActionPickup, 50, "a place is written and nothing is in hand", RuleActionPickup)
	}
	return Suggestion{}, false
}

// evidenceAppender is what a store that keeps the chain of evidence offers (the SQLite store does).
type evidenceAppender interface {
	AppendEvidence(kind, subject string, detail map[string]any) error
}

// RecordFilled logs, for each field the scan left blank that this save filled, what analysis suggested (from the
// session's entries as they were before the save) next to what the person chose. A store without an evidence log
// records nothing.
func RecordFilled(st Store, session []Entry, before, after Entry) error {
	ev, ok := st.(evidenceAppender)
	if !ok {
		return nil
	}
	at := -1
	for i, e := range session {
		if e.ID == before.ID {
			at = i
		}
	}
	if at < 0 {
		return nil
	}
	record := func(field string, s Suggestion, found bool, chosen string, off *int) error {
		d := map[string]any{"field": field, "chosen": chosen, "outcome": "no suggestion"}
		if found {
			d["rule"], d["suggested"], d["confidence"], d["why"] = s.Rule, s.Value, s.Conf, s.Why
			d["outcome"] = "changed"
			if s.Value == chosen {
				d["outcome"] = "accepted"
			}
			if off != nil {
				d["off_minutes"] = *off
			}
		}
		return ev.AppendEvidence(EvSuggestionDecided, before.ID, d)
	}
	if !before.TimeKnown() && after.TimeKnown() {
		s, found := SuggestTime(session, at)
		chosen := after.OccurredAt.In(time.Local).Format("15:04")
		var off *int
		if found {
			if t, err := time.ParseInLocation("15:04", s.Value, time.Local); err == nil {
				sug := time.Date(after.OccurredAt.Year(), after.OccurredAt.Month(), after.OccurredAt.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
				d := int(after.OccurredAt.In(time.Local).Truncate(time.Minute).Sub(sug).Minutes())
				off = &d
			}
		}
		if err := record(BlankTime, s, found, chosen, off); err != nil {
			return err
		}
	}
	if before.Action == "" && after.Action != "" {
		s, found := SuggestAction(session, at)
		if err := record(BlankAction, s, found, after.Action, nil); err != nil {
			return err
		}
	}
	return nil
}

// SuggestionReport is the hit rate of each rule, from the evidence log: how often what was suggested was what the
// person chose, next to the confidence the rule states, and for times how far off the suggestion was.
func SuggestionReport(log []EvidenceEntry) string {
	type tally struct {
		n, accepted, confSum int
		off                  []int
	}
	byRule := map[string]*tally{}
	none := map[string]int{}
	for _, e := range log {
		if e.Kind != EvSuggestionDecided {
			continue
		}
		var d struct {
			Field      string `json:"field"`
			Rule       string `json:"rule"`
			Outcome    string `json:"outcome"`
			Confidence int    `json:"confidence"`
			OffMinutes *int   `json:"off_minutes"`
		}
		if json.Unmarshal([]byte(e.Detail), &d) != nil {
			continue
		}
		if d.Rule == "" {
			none[d.Field]++
			continue
		}
		t := byRule[d.Rule]
		if t == nil {
			t = &tally{}
			byRule[d.Rule] = t
		}
		t.n++
		t.confSum += d.Confidence
		if d.Outcome == "accepted" {
			t.accepted++
		}
		if d.OffMinutes != nil {
			t.off = append(t.off, int(math.Abs(float64(*d.OffMinutes))))
		}
	}
	var b strings.Builder
	b.WriteString("Suggestion review: what was suggested for a blank, against what you chose\n")
	if len(byRule) == 0 && len(none) == 0 {
		b.WriteString("  nothing decided yet\n")
		return b.String()
	}
	rules := make([]string, 0, len(byRule))
	for r := range byRule {
		rules = append(rules, r)
	}
	sort.Strings(rules)
	fmt.Fprintf(&b, "  %-14s %8s %9s %9s  %s\n", "rule", "decided", "accepted", "stated", "median miss")
	for _, r := range rules {
		t := byRule[r]
		miss := ""
		if len(t.off) > 0 {
			sort.Ints(t.off)
			miss = fmt.Sprintf("%d min", t.off[len(t.off)/2])
		}
		fmt.Fprintf(&b, "  %-14s %8d %8d%% %8d%%  %s\n", r, t.n, 100*t.accepted/t.n, t.confSum/t.n, miss)
	}
	for f, n := range none {
		fmt.Fprintf(&b, "  no suggestion was possible for %d blank %s(s)\n", n, f)
	}
	b.WriteString("  A rule whose accepted rate is well below its stated confidence is overconfident; with under ~10 decisions it is only a hint.\n")
	return b.String()
}
