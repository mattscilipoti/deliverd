// Reader lab: what a reader writes on the wrong line is questioned, not lost. An amount belongs on a pickup line (that
// is where the driver writes it): one read on another line moves to the nearest pickup that has none, and with no such
// pickup stays on its own line as a note. A carrier is written on the pickup, so one read on another line that matches
// the pickup before it is the model copying it down (the raw value keeps it); one that differs stays, as a doubt.
// Either way the row says so in its note, and the field is a doubt for review. Safe to run again.

package main

import (
	"fmt"
	"regexp"
	"strings"
)

func addDoubt(row obj, field string) {
	var ds []string
	switch v := row["doubt"].(type) {
	case []string:
		ds = v
	case []any:
		for _, d := range v {
			if s, _ := d.(string); s != "" {
				ds = append(ds, s)
			}
		}
	}
	for _, d := range ds {
		if d == field {
			return
		}
	}
	row["doubt"] = append(ds, field)
}

// tidyNoteRe matches the sentences tidyDraft writes, so a draft rebuilt from its raw values does not keep the old ones
// (their line numbers may have changed) and then write them again.
var tidyNoteRe = regexp.MustCompile(`\$\d+\.\d{2} (was written on line r\d+ \([^)]*\)|read here moved to the pickup on line r\d+|read here, with no pickup to give it to)\.?`)

func stripTidyNotes(s string) string {
	return strings.Join(strings.Fields(tidyNoteRe.ReplaceAllString(s, "")), " ")
}

func addNote(row obj, text string) {
	cur, _ := row["note"].(string)
	if !strings.Contains(cur, text) {
		row["note"] = strings.TrimSpace(text + " " + cur)
	}
}

func tidyDraft(doc obj) {
	list, _ := doc["rows"].([]any)
	var rows []obj
	for _, r := range list {
		if row, ok := r.(obj); ok {
			rows = append(rows, row)
		}
	}
	isPickup := func(r obj) bool { return r["action"] == "pickup" }
	hasPay := func(r obj) bool {
		c, _ := r["pay_cents"].(int)
		f, _ := r["pay_cents"].(float64)
		return c > 0 || f > 0
	}
	dollars := func(r obj) string {
		c, _ := r["pay_cents"].(int)
		if f, ok := r["pay_cents"].(float64); ok {
			c = int(f)
		}
		return fmt.Sprintf("$%d.%02d", c/100, c%100)
	}
	for i, r := range rows {
		if !hasPay(r) || isPickup(r) {
			continue
		}
		amount := dollars(r)
		target := -1
		for d := 1; d < len(rows) && target < 0; d++ { // nearest first; the one before wins a tie
			for _, j := range []int{i - d, i + d} {
				if j >= 0 && j < len(rows) && isPickup(rows[j]) && !hasPay(rows[j]) {
					target = j
					break
				}
			}
		}
		if target >= 0 {
			rows[target]["pay_cents"] = r["pay_cents"]
			what, _ := r["action"].(string)
			if what == "" {
				what = "no action"
			}
			addNote(rows[target], fmt.Sprintf("%s was written on line %v (%s)", amount, r["id"], what))
			addDoubt(rows[target], "pay")
			delete(r, "pay_cents")
			addNote(r, amount+" read here moved to the pickup on line "+fmt.Sprint(rows[target]["id"]))
		} else {
			delete(r, "pay_cents")
			addNote(r, amount+" read here, with no pickup to give it to")
		}
		addDoubt(r, "pay")
	}
	lastPickup := ""
	for _, r := range rows {
		c, _ := r["carrier"].(string)
		if isPickup(r) {
			if c != "" {
				lastPickup = c
			}
			continue
		}
		if c == "" {
			continue
		}
		if c == lastPickup {
			delete(r, "carrier") // the pickup's carrier copied down; raw.carrier keeps what was read
		} else {
			addDoubt(r, "carrier")
		}
	}
}
