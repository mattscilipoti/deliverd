// Scoring for the reader lab: how well one reader's drafts match the reference drafts. Rows are lined up by
// sequence alignment (so a missed or invented row does not shift every row after it), then each field is compared
// exactly: a time or an odometer reading that is nearly right is wrong. It also counts how many of the wrong values
// the reader had flagged as doubts, because that is what decides whether a person reviewing the draft would find the
// mistakes. Nothing here reads the database or the import path.

package main

import (
	"fmt"
	"io"
	"strings"
)

// scoredFields are the values compared, with the name the draft's doubt list uses for each.
var scoredFields = []struct{ key, doubt string }{
	{"time", "time"}, {"odometer", "odometer"}, {"action", "action"},
	{"carrier", "carrier"}, {"vendor", "vendor"}, {"pay_cents", "pay"},
}

// score is what one reader got across some reference logs.
type score struct {
	pages          int
	refRows        int // reference rows
	matched        int // reference rows the reader has a row for
	missed         int // reference rows with no row from the reader
	invented       int // reader rows with no reference row
	exactRows      int // matched rows with every scored field equal
	field          map[string]*fieldScore
	wrong, flagged int      // wrong values on matched rows, and how many of those the reader had marked as a doubt
	page           string   // the log being added: it names the misses
	misses         []string // wrong values the reader did not flag, one line each (shown by lab score -misses)
}

type fieldScore struct {
	written int // matched rows whose reference has a value in this field
	right   int // of those, the reader's value is the same
	extra   int // matched rows where the reference is empty and the reader wrote something
}

func newScore() *score { return &score{field: map[string]*fieldScore{}} }

// sameValue compares two draft values exactly (numbers as numbers, text ignoring case and outer spaces); empty equals empty.
func sameValue(a, b any) bool {
	if isEmpty(a) || isEmpty(b) {
		return isEmpty(a) && isEmpty(b)
	}
	if x, ok := a.(float64); ok {
		y, ok := b.(float64)
		return ok && x == y
	}
	return strings.EqualFold(strings.TrimSpace(fmt.Sprint(a)), strings.TrimSpace(fmt.Sprint(b)))
}

func isEmpty(v any) bool {
	if v == nil {
		return true
	}
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) == ""
}

// similarity counts the key fields two rows agree on (and have a value in): how much they look like the same entry.
func similarity(a, b obj) int {
	n := 0
	for _, k := range []string{"time", "odometer", "action", "vendor", "pay_cents"} {
		if !isEmpty(a[k]) && sameValue(a[k], b[k]) {
			n++
		}
	}
	return n
}

// align pairs reference rows with reader rows in order, maximising total similarity; a pair needs at least one
// field in common. It returns, for each reference row, the index of its reader row or -1.
func align(ref, got []obj) []int {
	n, m := len(ref), len(got)
	best := make([][]int, n+1)
	for i := range best {
		best[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			v := best[i+1][j]
			if w := best[i][j+1]; w > v {
				v = w
			}
			if s := similarity(ref[i], got[j]); s > 0 && s+best[i+1][j+1] > v {
				v = s + best[i+1][j+1]
			}
			best[i][j] = v
		}
	}
	pair := make([]int, n)
	for i := range pair {
		pair[i] = -1
	}
	for i, j := 0, 0; i < n && j < m; {
		if s := similarity(ref[i], got[j]); s > 0 && s+best[i+1][j+1] == best[i][j] {
			pair[i] = j
			i, j = i+1, j+1
		} else if best[i+1][j] == best[i][j] {
			i++
		} else {
			j++
		}
	}
	return pair
}

// add scores one log: the reference rows against the reader's rows.
func (sc *score) add(ref, got []obj) {
	ref, got = withoutNoteEntries(ref), withoutNoteEntries(got)
	pair := align(ref, got)
	used := map[int]bool{}
	for i, r := range ref {
		sc.refRows++
		j := pair[i]
		if j < 0 {
			sc.missed++
			continue
		}
		used[j] = true
		sc.matched++
		g := got[j]
		exact := true
		for _, f := range scoredFields {
			fs := sc.field[f.key]
			if fs == nil {
				fs = &fieldScore{}
				sc.field[f.key] = fs
			}
			if isEmpty(r[f.key]) {
				if !isEmpty(g[f.key]) {
					fs.extra++
					exact = false
				}
				continue
			}
			fs.written++
			if sameValue(r[f.key], g[f.key]) {
				fs.right++
				continue
			}
			exact = false
			sc.wrong++
			if flaggedAsDoubt(g, f.doubt) {
				sc.flagged++
			} else {
				conf := "-"
				if c, ok := g["confidence"].(float64); ok {
					conf = fmt.Sprint(int(c))
				}
				sc.misses = append(sc.misses, fmt.Sprintf("%s row %s %s: reference %v, read %v (confidence %s)", sc.page, str(r, "id"), f.key, r[f.key], g[f.key], conf))
			}
		}
		if exact {
			sc.exactRows++
		}
	}
	sc.invented += len(got) - len(used)
}

// flaggedAsDoubt says whether the reader marked this field (or the whole row, by a low confidence) as uncertain.
func flaggedAsDoubt(row obj, field string) bool {
	if c, ok := row["confidence"].(float64); ok && c < 65 {
		return true
	}
	ds, _ := row["doubt"].([]any)
	for _, d := range ds {
		if s, _ := d.(string); s == field {
			return true
		}
	}
	return false
}

func pct(a, b int) string {
	if b == 0 {
		return "   -"
	}
	return fmt.Sprintf("%3.0f%%", 100*float64(a)/float64(b))
}

func (sc *score) write(w io.Writer, title string) {
	if sc.pages == 0 {
		return
	}
	fmt.Fprintf(w, "  %s: %d log(s), %d reference rows\n", title, sc.pages, sc.refRows)
	fmt.Fprintf(w, "    rows found %s (%d of %d), missed %d, invented %d, every field right %s (%d)\n",
		pct(sc.matched, sc.refRows), sc.matched, sc.refRows, sc.missed, sc.invented, pct(sc.exactRows, sc.refRows), sc.exactRows)
	for _, f := range scoredFields {
		if fs := sc.field[f.key]; fs != nil {
			fmt.Fprintf(w, "    %-10s right %s (%d of %d)", f.key, pct(fs.right, fs.written), fs.right, fs.written)
			if fs.extra > 0 {
				fmt.Fprintf(w, ", %d written where the reference has nothing", fs.extra)
			}
			fmt.Fprintln(w)
		}
	}
	fmt.Fprintf(w, "    wrong values the reader had flagged as a doubt: %d of %d\n", sc.flagged, sc.wrong)
}

// withoutNoteEntries leaves out the rows that are only a note (no time, odometer or action): they keep a written note
// at its place, and are not entries to find, miss or invent.
func withoutNoteEntries(rows []obj) []obj {
	var out []obj
	for _, r := range rows {
		if r["time"] == nil && r["odometer"] == nil && r["action"] == nil {
			continue
		}
		out = append(out, r)
	}
	return out
}
