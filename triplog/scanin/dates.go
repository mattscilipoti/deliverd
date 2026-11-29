// dates.go: purpose — date lines on a scanned log. A line that holds only a date ("11/9/26", on its own line
// apart from the log lines) says "the rows below are on this date, from here on". It can start a new day or only a new
// shift on the same day: scanin does not decide which. It keeps each date line as a marker (draft["date_lines"],
// never an entry), and gives every row below it a "date" (YYYY-MM-DD) that its time continues from. The export
// stamps entries with that date; analysis decides what the lines mean for days and shifts.
package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var dateLineRe = regexp.MustCompile(`^\s*(\d{1,2})\s*[/\-.]\s*(\d{1,2})\s*[/\-.]\s*(\d{2}|\d{4})\s*$`)

// pageYear is the year the page's own date gives (the draft's date, or the page's file name, 20261108_log).
func pageYear(doc obj) (int, bool) {
	for _, s := range []string{str(doc, "date"), str(doc, "page")} {
		s = strings.ReplaceAll(s, "-", "")
		if len(s) >= 4 {
			if y, err := strconv.Atoi(s[:4]); err == nil && y > 2000 {
				return y, true
			}
		}
	}
	return 0, false
}

// parseDateLine reads a date written as a line of its own. The year is the page's year when what was written is more
// than a year away from it (a 7 read for a 2: "11/9/76" on a 2026 page); that is a doubt, not a fix.
func parseDateLine(s string, year int, haveYear bool) (iso string, doubt []string, ok bool) {
	m := dateLineRe.FindStringSubmatch(s)
	if m == nil {
		return "", nil, false
	}
	mo, _ := strconv.Atoi(m[1])
	d, _ := strconv.Atoi(m[2])
	y, _ := strconv.Atoi(m[3])
	if len(m[3]) == 2 {
		y += 2000
	}
	if mo < 1 || mo > 12 || d < 1 || d > 31 {
		return "", nil, false
	}
	if haveYear && (y < year-1 || y > year+1) {
		y = year
		doubt = append(doubt, "year")
	}
	return fmt.Sprintf("%04d-%02d-%02d", y, mo, d), doubt, true
}

// isDateLineRow is a row that holds only a date in the time column.
func isDateLineRow(row obj) bool {
	raw, _ := row["raw"].(obj)
	if raw == nil {
		return false
	}
	for _, k := range []string{"odo", "type", "carrier", "vendor", "pay"} {
		if v, _ := raw[k].(string); strings.TrimSpace(v) != "" {
			return false
		}
	}
	t, _ := raw["time"].(string)
	return dateLineRe.MatchString(t)
}

// extractDateLines moves the date lines out of the rows into draft["date_lines"] and stamps each row below one with its
// date. Calling it again changes nothing; restoreDateLines undoes it before the rows are rebuilt from what was read.
func extractDateLines(doc obj) {
	rows, _ := doc["rows"].([]any)
	year, haveYear := pageYear(doc)
	var kept []any
	var lines []any
	cur := ""
	for _, r := range rows {
		row, ok := r.(obj)
		if !ok {
			kept = append(kept, r)
			continue
		}
		if isDateLineRow(row) {
			raw, _ := row["raw"].(obj)
			t, _ := raw["time"].(string)
			iso, doubt, _ := parseDateLine(t, year, haveYear)
			cur = iso
			ds := []string{}
			ds = append(ds, doubt...)
			lines = append(lines, obj{"id": fmt.Sprintf("d%d", len(lines)+1), "y": row["y"], "date": iso, "raw": t, "doubt": ds})
			continue
		}
		if cur != "" {
			row["date"] = cur
		}
		kept = append(kept, row)
	}
	if kept == nil {
		kept = []any{}
	}
	doc["rows"] = kept
	if len(lines) > 0 {
		doc["date_lines"] = lines
	}
}

// restoreDateLines puts the date lines back among the rows, in the order of the page, as rows of what was written.
func restoreDateLines(doc obj) {
	lines, _ := doc["date_lines"].([]any)
	if len(lines) == 0 {
		return
	}
	rows, _ := doc["rows"].([]any)
	for _, l := range lines {
		m, ok := l.(obj)
		if !ok {
			continue
		}
		raw, _ := m["raw"].(string)
		rows = append(rows, obj{"y": m["y"], "raw": obj{"time": raw, "odo": "", "type": "", "carrier": "", "vendor": "", "pay": ""}})
	}
	sort.SliceStable(rows, func(i, j int) bool { return yOf(rows[i]) < yOf(rows[j]) })
	for _, r := range rows {
		if row, ok := r.(obj); ok {
			delete(row, "date")
		}
	}
	doc["rows"] = rows
	delete(doc, "date_lines")
}

// rowDate is the date a row's time is on: the date line above it, or else the page's date.
func rowDate(m obj, pageDate string) string {
	if d := str(m, "date"); d != "" {
		return d
	}
	return pageDate
}

// dayOffsetMin is how many minutes the row's date is after the page's date (0 on the page's own date). A date that
// cannot be read counts as the page's date.
func dayOffsetMin(date, pageDate string) int {
	a, err1 := time.Parse("2006-01-02", pageDate)
	b, err2 := time.Parse("2006-01-02", date)
	if err1 != nil || err2 != nil {
		return 0
	}
	return int(b.Sub(a).Hours()/24) * 24 * 60
}

// endDate is the date the page's end (the last entry flagged session_end) is on.
func endDate(doc obj) string {
	pageDate := str(doc, "date")
	rows, _ := doc["rows"].([]any)
	d := pageDate
	for _, r := range rows {
		if m, ok := r.(obj); ok && contains(strList(m, "flags"), "session_end") {
			d = rowDate(m, pageDate)
		}
	}
	return d
}

// pauseNote is the follow-up on the entry after an end entry that has more timed entries after it: the page goes on
// after an "end", so the shift may be two (or three). It says what the page shows; analysis decides.
func pauseNote(end obj) string {
	return fmt.Sprintf("scan: the page goes on after the end entry at %s (a pause?); this shift may be more than one: analysis may split it", str(end, "time"))
}

// dateLineQuestions are the doubts about the date lines, in order: a date before the one above it (the page's date to
// begin with), a jump of more than a day, or a year that was not what the page's date says. A line the reviewer
// verified against the scan raises none.
func dateLineQuestions(doc obj) []RowNote {
	lines, _ := doc["date_lines"].([]any)
	prev, err := time.Parse("2006-01-02", str(doc, "date"))
	havePrev := err == nil
	var out []RowNote
	for _, l := range lines {
		m, ok := l.(obj)
		if !ok {
			continue
		}
		d, err := time.Parse("2006-01-02", str(m, "date"))
		if err != nil || m["verified"] == true {
			continue
		}
		raw := str(m, "raw")
		ask := func(t string) { out = append(out, RowNote{"", fmt.Sprintf("date line %q: %s", raw, t)}) }
		if hasString(anyStrings(m["doubt"]), "year") {
			ask("the year is not the page's: misread?")
		}
		if havePrev {
			switch days := int(d.Sub(prev).Hours() / 24); {
			case days < 0:
				ask(fmt.Sprintf("the date goes back %d day(s) from the one above (%s): misread?", -days, prev.Format("2006-01-02")))
			case days > 1:
				ask(fmt.Sprintf("the date jumps %d days from the one above (%s): misread?", days, prev.Format("2006-01-02")))
			}
		}
		prev, havePrev = d, true
	}
	return out
}

func anyStrings(v any) []string {
	var out []string
	switch l := v.(type) {
	case []string:
		return l
	case []any:
		for _, x := range l {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// dayView is one date of a page: a draft of its own (the rows on that date, with that date's session and tax record),
// so everything that works on one page's draft works on it unchanged.
type dayView struct {
	Name string // the page's name for the first date, name@DATE for the others (the session's id and source reference come from it)
	Date string
	Doc  obj
}

// pageDateOf is the date of the page itself: the draft's date, or else the page's name (20261108_log).
func pageDateOf(name string, doc obj) string {
	if d := str(doc, "date"); d != "" {
		return d
	}
	if len(name) >= 8 {
		if t, err := time.Parse("20060102", name[:8]); err == nil {
			return t.Format("2006-01-02")
		}
	}
	return ""
}

// splitByDate gives a page with rows on more than one date one view per date, the page's own date first and the rest in
// date order; a page with one date comes back as it is. A date's session and tax record are the draft's `days` entry
// for it (the page's own date keeps the draft's `session` and `tax`). Only a written date starts a session: a new
// shift on the same date stays in it.
func splitByDate(name string, doc obj) []dayView {
	page := pageDateOf(name, doc)
	rows, _ := doc["rows"].([]any)
	dates := map[string]bool{}
	for _, r := range rows {
		if m, ok := r.(obj); ok {
			dates[rowDate(m, page)] = true
		}
	}
	if len(dates) <= 1 {
		return []dayView{{name, page, doc}}
	}
	var order []string
	for d := range dates {
		if d != page {
			order = append(order, d)
		}
	}
	sort.Strings(order)
	if dates[page] {
		order = append([]string{page}, order...)
	}
	days, _ := doc["days"].(obj)
	checks, _ := doc["checks"].([]any)
	var out []dayView
	for _, d := range order {
		sub := obj{}
		for k, v := range doc {
			sub[k] = v
		}
		delete(sub, "days")
		delete(sub, "date_lines")
		ids := map[string]bool{}
		var mine []any
		for _, r := range rows {
			if m, ok := r.(obj); ok && rowDate(m, page) == d {
				mine = append(mine, r)
				ids[str(m, "id")] = true
			}
		}
		sub["rows"] = mine
		var cs []any
		for _, c := range checks {
			if m, ok := c.(obj); ok && (ids[str(m, "row")] || str(m, "row") == "") {
				cs = append(cs, c)
			}
		}
		sub["checks"] = cs
		sub["date"] = d
		nm := name
		if d != page {
			day, _ := days[d].(obj)
			sub["session"], sub["tax"] = day["session"], day["tax"]
			if sub["session"] == nil {
				sub["session"] = obj{}
			}
			if sub["tax"] == nil {
				delete(sub, "tax")
			}
			nm = name + "@" + d
		}
		out = append(out, dayView{nm, d, sub})
	}
	return out
}
