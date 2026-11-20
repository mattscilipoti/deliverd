// Changes: what a person did to a page, recorded in the chain of evidence. When the review page saves a draft,
// it is compared with the draft already on disk, and each correction (a value changed, a row added or deleted)
// and each verification (a row, a doubt, the tax record) becomes an evidence entry saying what, from what, to
// what. Things the app did on its own (filling in an empty field) are not the person's and are not recorded.

package main

import (
	"fmt"
	"reflect"
	"sort"
)

// Change is one thing a person did, ready for the evidence log.
type Change struct {
	Kind    string // "correction", "verification" or "tax"
	Subject string // page#row, or the page
	Detail  map[string]any
}

var sessionFields = []string{"started_at", "start_odometer", "ended_at", "end_odometer"}

// same treats a missing value and an empty one alike (the page writes null for a cleared field).
func same(a, b any) bool {
	empty := func(v any) bool { return v == nil || v == "" }
	if empty(a) && empty(b) {
		return true
	}
	return reflect.DeepEqual(a, b)
}

func rowMap(doc obj) (map[string]obj, []string) {
	out := map[string]obj{}
	var order []string
	rows, _ := doc["rows"].([]any)
	for _, r := range rows {
		if m, ok := r.(obj); ok {
			out[str(m, "id")] = m
			order = append(order, str(m, "id"))
		}
	}
	return out, order
}

// DiffDrafts lists what a person changed between two saves of a page.
func DiffDrafts(page string, old, cur obj) []Change {
	var out []Change
	field := func(subject, f string, from, to any) {
		out = append(out, Change{"correction", subject, map[string]any{"field": f, "from": from, "to": to}})
	}
	if !same(old["date"], cur["date"]) {
		field(page, "date", old["date"], cur["date"])
	}
	os, _ := old["session"].(obj)
	cs, _ := cur["session"].(obj)
	for _, f := range sessionFields {
		if !same(os[f], cs[f]) {
			field(page+"#session", f, os[f], cs[f])
		}
	}
	oldRows, _ := rowMap(old)
	curRows, order := rowMap(cur)
	for _, id := range order {
		subject := page + "#" + id
		n, was := curRows[id], oldRows[id]
		if was == nil {
			out = append(out, Change{"correction", subject, map[string]any{"field": "row", "from": nil, "to": "added"}})
			continue
		}
		for _, f := range origFields {
			if !same(was[f], n[f]) {
				field(subject, f, was[f], n[f])
			}
		}
		if (was["verified"] == true) != (n["verified"] == true) {
			out = append(out, Change{"verification", subject, map[string]any{"what": "row", "verified": n["verified"] == true}})
		}
	}
	var gone []string
	for id := range oldRows {
		if curRows[id] == nil {
			gone = append(gone, id)
		}
	}
	sort.Strings(gone)
	for _, id := range gone {
		out = append(out, Change{"correction", page + "#" + id, map[string]any{"field": "row", "from": "present", "to": "deleted"}})
	}
	// Doubts a person ticked, or unticked. resolved_by "auto" is the app filling a field in, not a person.
	oldChecks := map[string]obj{}
	list, _ := old["checks"].([]any)
	for _, c := range list {
		if m, ok := c.(obj); ok {
			oldChecks[str(m, "id")] = m
		}
	}
	list, _ = cur["checks"].([]any)
	for _, c := range list {
		m, ok := c.(obj)
		if !ok || str(m, "resolved_by") == "auto" {
			continue
		}
		was := oldChecks[str(m, "id")]
		if was != nil && ((was["resolved"] == true) != (m["resolved"] == true) || !same(was["answer"], m["answer"])) {
			out = append(out, Change{"verification", page + "#" + str(m, "row"), map[string]any{"what": "doubt", "check": str(m, "id"),
				"text": str(m, "text"), "resolved": m["resolved"] == true, "answer": m["answer"]}})
		}
	}
	// The tax record: verification, places, readings and categories.
	ot, _ := old["tax"].(obj)
	ct, _ := cur["tax"].(obj)
	if str(ot, "status") != str(ct, "status") {
		out = append(out, Change{"tax", page, map[string]any{"what": "tax verified", "verified": str(ct, "status") == "verified"}})
	}
	for _, f := range []string{"start_place", "end_place", "left_home", "home_again", "left_home_unknown", "home_again_unknown"} {
		if !same(ot[f], ct[f]) {
			out = append(out, Change{"tax", page, map[string]any{"field": f, "from": ot[f], "to": ct[f]}})
		}
	}
	oc, _ := ot["category"].(obj)
	cc, _ := ct["category"].(obj)
	keys := map[string]bool{}
	for k := range oc {
		keys[k] = true
	}
	for k := range cc {
		keys[k] = true
	}
	var sorted []string
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		if !same(oc[k], cc[k]) {
			out = append(out, Change{"tax", page, map[string]any{"field": "category of " + k, "from": oc[k], "to": cc[k]}})
		}
	}
	return out
}

// recordChanges appends each change to the chain of evidence; the first failure stops it.
func (s *Server) recordChanges(page string, changes []Change) error {
	if s.Store == nil {
		return nil
	}
	for _, c := range changes {
		d := map[string]any{"by": "user", "page": page}
		for k, v := range c.Detail {
			d[k] = v
		}
		if err := s.Store.AppendEvidence(c.Kind, c.Subject, d); err != nil {
			return fmt.Errorf("record %s: %w", c.Kind, err)
		}
	}
	return nil
}
