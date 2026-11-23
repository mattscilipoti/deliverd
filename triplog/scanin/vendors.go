// Vendor memory for the reader lab: the names the driver has confirmed (and the abbreviations they write), kept in
// <data dir>/scanin/vendors.json. A written vendor is split into the known name and the rest, which is a note for
// review ("CVS Annap" is CVS with the note "Annap"). A name that is not known keeps its first word as the vendor, the
// rest as a note, and is marked as new for review. The text as written stays in the row's raw values.

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type vendorBook struct {
	Names   []string          `json:"names"`   // vendors, as they should be stored
	Aliases map[string]string `json:"aliases"` // what the driver writes for one ("HD" is Home Depot)
}

func vendorBookPath(l labPaths) string { return filepath.Join(filepath.Dir(l.dir), "vendors.json") }

// loadVendorBook reads the book; a missing file is an empty book.
func loadVendorBook(path string) (*vendorBook, error) {
	b := &vendorBook{}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, b); err != nil {
		return nil, err
	}
	sort.Slice(b.Names, func(i, j int) bool { return len(b.Names[i]) > len(b.Names[j]) }) // longest first
	return b, nil
}

func words(s string) []string {
	var out []string
	for _, w := range strings.Fields(s) {
		if w = strings.Trim(w, ",.;:"); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// within1 says two words are equal ignoring case, or (when long enough) one letter apart.
func within1(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	if a == b {
		return true
	}
	if len(a) < 4 || len(b) < 4 || len(a)-len(b) > 1 || len(b)-len(a) > 1 {
		return false
	}
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	switch {
	case len(a) == len(b):
		return a[i+1:] == b[i+1:]
	case len(a) > len(b):
		return a[i+1:] == b[i:]
	}
	return a[i:] == b[i+1:]
}

// split returns the vendor, the rest of what was written (a note), and whether the vendor is one the book knows.
func (b *vendorBook) split(written string) (vendor, note string, known bool) {
	ws := words(written)
	if len(ws) == 0 {
		return "", "", true
	}
	rest := func(n int) string { return strings.Join(ws[n:], " ") }
	for abbr, full := range b.Aliases {
		if strings.EqualFold(abbr, ws[0]) {
			return full, rest(1), true
		}
	}
	for _, name := range b.Names {
		nw := words(name)
		if len(nw) > len(ws) {
			continue
		}
		ok := true
		for i, w := range nw {
			if !within1(w, ws[i]) {
				ok = false
				break
			}
		}
		if ok {
			return name, rest(len(nw)), true
		}
	}
	return ws[0], rest(1), false
}

// refineDraft sets each row's vendor and note from the vendor as written (raw.vendor), so it can be run again on an
// old draft. A vendor the book does not know is a doubt, for review.
func refineDraft(doc obj, b *vendorBook) {
	defer tidyDraft(doc)
	dropInvented(doc)
	rebuildFromRaw(doc)
	rows, _ := doc["rows"].([]any)
	for _, r := range rows {
		row, ok := r.(obj)
		if !ok {
			continue
		}
		raw, _ := row["raw"].(obj)
		w, _ := raw["vendor"].(string)
		if w == "" || (row["time"] == nil && row["odometer"] == nil && row["action"] == nil) {
			continue // a note entry keeps all its text in the note
		}
		v, n, known := b.split(w)
		row["vendor"] = v
		if n != "" {
			if cur, _ := row["note"].(string); !strings.Contains(cur, n) {
				row["note"] = strings.TrimSpace(n + " " + cur)
			}
		}
		if !known {
			ds, _ := row["doubt"].([]string)
			if da, ok := row["doubt"].([]any); ok {
				for _, d := range da {
					if s, _ := d.(string); s != "" {
						ds = append(ds, s)
					}
				}
			}
			has := false
			for _, d := range ds {
				has = has || d == "vendor"
			}
			if !has {
				ds = append(ds, "vendor")
			}
			row["doubt"] = ds
		}
	}
}

// dropInvented is withoutInvented for a draft already written: more than two rows at one y (they came from one line's
// crop) or a sample name or counting-sequence odometer in the raw reading. The same rule, so an old draft can be tidied
// without reading the page again.
func dropInvented(doc obj) {
	rows, _ := doc["rows"].([]any)
	perY := map[float64]int{}
	for _, r := range rows {
		if row, ok := r.(obj); ok {
			y, _ := row["y"].(float64)
			perY[y]++
		}
	}
	keep := []any{}
	for _, r := range rows {
		row, ok := r.(obj)
		if !ok {
			keep = append(keep, r)
			continue
		}
		y, _ := row["y"].(float64)
		raw, _ := row["raw"].(obj)
		v, _ := raw["vendor"].(string)
		o, _ := raw["odo"].(string)
		o = strings.TrimSpace(o)
		if perY[y] > 2 || placeholderNames[strings.ToLower(strings.TrimSpace(v))] || len(o) >= 5 && strings.HasPrefix("1234567890", o) {
			continue
		}
		keep = append(keep, r)
	}
	doc["rows"] = keep
}

// rebuildFromRaw reads the draft's rows again from the values as written (raw), so a fix to the reading rules (columns
// that slipped, 12-hour times, odometers, note entries) reaches a draft that is already made. A doubt the reader marked
// is kept by row place; the model is not run.
func rebuildFromRaw(doc obj) {
	rows, _ := doc["rows"].([]any)
	var in []pageRow
	oldDoubt := map[int][]string{}
	for _, r := range rows {
		row, ok := r.(obj)
		if !ok {
			continue
		}
		raw, _ := row["raw"].(obj)
		s := func(k string) string { v, _ := raw[k].(string); return v }
		y, _ := row["y"].(float64)
		note, _ := row["note"].(string)
		if row["time"] == nil && row["odometer"] == nil && row["action"] == nil {
			note = "" // a note entry is rebuilt from what was written, so its note is not added to itself
		}
		in = append(in, pageRow{bandRow{Time: s("time"), Odo: s("odo"), Type: s("type"), Carrier: s("carrier"), Vendor: s("vendor"), Pay: s("pay"), Note: note}, int(y)})
		if da, ok := row["doubt"].([]any); ok {
			for _, d := range da {
				if t, _ := d.(string); t != "" {
					oldDoubt[int(y)] = append(oldDoubt[int(y)], t)
				}
			}
		}
	}
	start := 0.0
	if sess, ok := doc["session"].(obj); ok {
		start, _ = sess["start_odometer"].(float64)
	}
	for i := range in {
		in[i] = realign(in[i])
	}
	out := []any{}
	for _, r := range draftRowsFrom(in, start) {
		y, _ := r["y"].(int)
		ds, _ := r["doubt"].([]string)
		for _, d := range oldDoubt[y] {
			isNote := r["time"] == nil && r["odometer"] == nil && r["action"] == nil
			if !isNote && !hasString(ds, d) {
				ds = append(ds, d)
			}
		}
		r["doubt"] = ds
		out = append(out, r)
	}
	doc["rows"] = out
}

func hasString(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
