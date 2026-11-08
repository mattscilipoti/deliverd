// Checks: turns the doubts and flags a draft carries into a checklist the reviewer resolves in the
// app. Generated once per draft (when it has no "checks" key) and stored in the draft itself.

package main

import (
	"fmt"
	"sort"
	"strings"
)

type obj = map[string]any

func str(m obj, k string) string { s, _ := m[k].(string); return s }

func strList(m obj, k string) []string {
	var out []string
	l, _ := m[k].([]any)
	for _, v := range l {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// flagText is the question asked for each flag worth a human look. Other flags (session_start,
// session_end, break) are structure, not doubt.
var flagText = map[string]string{
	"x":                "X entry: a cancellation, or something else (such as a delayed pickup)?",
	"cancel":           "Cancelled job: how many, and does an entry belong here?",
	"toll":             "Toll on this entry: it belongs on the delivery that needed it; receipt needed later.",
	"time_missing":     "No time written: give an estimate.",
	"expense_missing":  "No amount written.",
	"odometer_missing": "No odometer written: give an estimate.",
	"delayed_pickup":   "Delayed pickup (assigned earlier, store closed): link or annotate the related rows.",
}

// EnsureChecks gives every row an id and, if the draft has no checklist yet, builds one.
func EnsureChecks(doc obj) {
	rows, _ := doc["rows"].([]any)
	for i, r := range rows {
		if m, ok := r.(obj); ok && str(m, "id") == "" {
			m["id"] = fmt.Sprintf("r%d", i+1)
		}
	}
	if _, ok := doc["checks"]; ok {
		return
	}
	checks := []any{}
	add := func(row, kind, text string, fields []string) {
		f := make([]any, len(fields))
		for i, s := range fields {
			f[i] = s
		}
		checks = append(checks, obj{"id": fmt.Sprintf("c%d", len(checks)+1), "row": row, "kind": kind,
			"text": text, "fields": f, "resolved": false, "answer": ""})
	}
	if s := str(doc, "date_doubt"); s != "" {
		add("", "date", "Date: "+s, nil)
	}
	if lg, ok := doc["legend_guess"].(obj); ok && len(lg) > 0 {
		keys := make([]string, 0, len(lg))
		for k := range lg {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = fmt.Sprintf("%s = %v", k, lg[k])
		}
		add("", "legend", "Confirm abbreviations: "+strings.Join(parts, ", "), nil)
	}
	for _, r := range rows {
		m, ok := r.(obj)
		if !ok {
			continue
		}
		id := str(m, "id")
		doubts := strList(m, "doubt")
		if len(doubts) > 0 {
			text := str(m, "doubt_note")
			if text == "" {
				text = "Check " + strings.Join(doubts, ", ")
			}
			add(id, "doubt", text, doubts)
		}
		for _, f := range strList(m, "flags") {
			if f == "needs_review" && len(doubts) == 0 {
				add(id, "review", "Needs review", nil)
			} else if t, ok := flagText[f]; ok {
				add(id, f, t, nil)
			}
		}
	}
	doc["checks"] = checks
}
