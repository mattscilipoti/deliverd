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

// Fill-in items (a required field is empty) are "auto": the app marks them done itself once the field
// holds a value, and keeps them listed as an audit trail. Only these fields count as fill-in; a doubt
// about anything else is a judgment the reviewer must tick.
var (
	autoFields   = map[string]string{"time": "time", "odometer": "odometer", "carrier": "carrier", "expense": "expense_cents"}
	missingKinds = map[string]string{"time_missing": "time", "odometer_missing": "odometer", "expense_missing": "expense"}
)

// allBlank reports whether every named field is a fill-in field that is empty on the row.
func allBlank(row obj, fields []string) bool {
	for _, f := range fields {
		key, ok := autoFields[f]
		if !ok {
			return false
		}
		switch v := row[key].(type) {
		case nil:
		case string:
			if v != "" {
				return false
			}
		case float64:
			if v != 0 {
				return false
			}
		default:
			return false
		}
	}
	return len(fields) > 0
}

// EnsureChecks gives every row an id and, if the draft has no checklist yet, builds one.
func EnsureChecks(doc obj) {
	rows, _ := doc["rows"].([]any)
	for i, r := range rows {
		if m, ok := r.(obj); ok && str(m, "id") == "" {
			m["id"] = fmt.Sprintf("r%d", i+1)
		}
	}
	if c, ok := doc["checks"].([]any); ok && len(c) > 0 {
		return // built already (an empty list means none was built: a reference written by hand has one)
	}
	checks := []any{}
	add := func(row, kind, text string, fields []string) obj {
		f := make([]any, len(fields))
		for i, s := range fields {
			f[i] = s
		}
		c := obj{"id": fmt.Sprintf("c%d", len(checks)+1), "row": row, "kind": kind,
			"text": text, "fields": f, "resolved": false, "answer": ""}
		checks = append(checks, c)
		return c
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
			// one check per field doubted, so each is ticked on its own
			seen := map[string]bool{}
			for _, f := range doubts {
				if seen[f] {
					continue // a reader may name a field twice: one box
				}
				seen[f] = true
				c := add(id, "doubt", text, []string{f})
				if allBlank(m, []string{f}) {
					c["auto"] = true
				}
			}
		}
		for _, f := range strList(m, "flags") {
			if f == "needs_review" && len(doubts) == 0 {
				add(id, "review", "Needs review", nil)
			} else if t, ok := flagText[f]; ok {
				if field, fill := missingKinds[f]; fill {
					add(id, f, t, []string{field})["auto"] = true
				} else {
					add(id, f, t, nil)
				}
			}
		}
	}
	// A page that was reviewed and verified has had its doubts looked at: its checks start ticked.
	if ref, _ := doc["reference"].(obj); ref != nil && ref["reviewed"] == true {
		byID := map[string]obj{}
		for _, r := range rows {
			if m, ok := r.(obj); ok {
				byID[str(m, "id")] = m
			}
		}
		for _, c := range checks {
			if m := byID[str(c.(obj), "row")]; m != nil && m["verified"] == true {
				c.(obj)["resolved"] = true
			}
		}
	}
	doc["checks"] = checks
}

// origFields are the values of a row that review can change; their first reading is kept as "orig".
var origFields = []string{"time", "ended_at", "odometer", "action", "carrier", "vendor", "pay_cents", "expense_cents", "expense_kind", "reason", "note"}

// EnsureOriginals records, once per row, what the row held when it was first opened, so a later edit can be
// told from a reading that was accepted as it stood. It does the same once for the page (date, start and end). Rows the reviewer added by hand ("added") have no
// original. It reports whether it changed anything.
func EnsureOriginals(doc obj) bool {
	changed := false
	if _, has := doc["orig_page"]; !has {
		sess, _ := doc["session"].(obj)
		o := obj{"date": doc["date"]}
		for _, f := range []string{"started_at", "start_odometer", "ended_at", "end_odometer"} {
			o[f] = sess[f]
		}
		doc["orig_page"] = o
		changed = true
	}
	rows, _ := doc["rows"].([]any)
	for _, r := range rows {
		m, ok := r.(obj)
		if !ok || m["added"] == true {
			continue
		}
		if _, has := m["orig"]; has {
			continue
		}
		o := obj{}
		for _, f := range origFields {
			o[f] = m[f] // nil when the row has no such value, which is itself the original
		}
		m["orig"] = o
		changed = true
	}
	return changed
}

// legacyKind maps the old true/false gap_before to a gap_kind: true was "not worked", false "worked".
func legacyKind(v any) (string, bool) {
	switch b := v.(type) {
	case bool:
		if b {
			return "off", true
		}
		return "worked", true
	}
	return "", false
}

// EnsureGapKinds converts any row's old gap_before to gap_kind. It reports whether it changed anything.
func EnsureGapKinds(doc obj) bool {
	changed := false
	rows, _ := doc["rows"].([]any)
	for _, r := range rows {
		m, ok := r.(obj)
		if !ok {
			continue
		}
		old, has := m["gap_before"]
		if !has {
			continue
		}
		if k, ok := legacyKind(old); ok && str(m, "gap_kind") == "" {
			m["gap_kind"] = k
		}
		delete(m, "gap_before")
		changed = true
	}
	return changed
}
