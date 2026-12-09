// Import check: is the handwriting translated correctly into data? Nothing about the work itself (carriers,
// tolls, gaps, order of events and the like belong to the trip log's analysis). It says
// (1) whether the page may be imported: every value is of the type it should be (a time
// is HH:MM, an odometer and an amount are numbers), so nothing is silently dropped; and
// (2) which readings are in doubt (the reader's doubts, low confidence): they are imported as read, with the
// question written into follow_up. It also turns the page's tax verification into the record the database
// keeps (core.SessionTax).

package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"triplog/core"
)

// RowNote is a sentence about a row (Row "" for the page or session).
type RowNote struct {
	Row  string `json:"row"`
	Text string `json:"text"`
}

// PageCheck is the import status of one page. The tax record is imported as it stands, verified or not:
// verifying all of it is the analysis step's job.
type PageCheck struct {
	TaxVerified   bool      `json:"tax_verified"`
	TripsVerified bool      `json:"trips_verified"`
	Blocking      []RowNote `json:"blocking"`  // must be fixed before the page can be imported
	Questions     []RowNote `json:"questions"` // imported flagged for later: not blocking
}

// Ready says whether the page can be imported now.
func (c PageCheck) Ready() bool { return len(c.Blocking) == 0 }

// lowConfidence is the reading confidence below which a row is flagged for a later look.
const lowConfidence = 65

// A trip (one reading to the next) faster than maxMph, or farther than maxHop miles, suggests a misread digit or a
// missing entry. The page applies the same limits.
const (
	maxMph = 80.0
	maxHop = 60.0
)

// hhmm parses "HH:MM" into minutes after midnight.
func hhmm(s string) (int, bool) {
	h, m, ok := strings.Cut(s, ":")
	if !ok {
		return 0, false
	}
	hh, e1 := strconv.Atoi(h)
	mm, e2 := strconv.Atoi(m)
	if e1 != nil || e2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, false
	}
	return hh*60 + mm, true
}

// numberedRow is a row with its position on the page (1-based, counting the session start row), the number
// the review page shows.
type numberedRow struct {
	N int
	M obj
}

func dataRows(doc obj) []numberedRow {
	var out []numberedRow
	rows, _ := doc["rows"].([]any)
	for i, r := range rows {
		if m, ok := r.(obj); ok && !contains(strList(m, "flags"), "session_start") {
			out = append(out, numberedRow{i + 1, m})
		}
	}
	return out
}

// CheckPage works out the import status of a draft. It changes nothing (it may add the checklist the
// draft would get anyway when it is opened).
func CheckPage(doc obj) PageCheck {
	EnsureChecks(doc)
	tax, _ := doc["tax"].(obj)
	c := PageCheck{TaxVerified: str(tax, "status") == "verified"}
	sess, _ := doc["session"].(obj)
	hasTimedEntry := false
	for _, nr := range dataRows(doc) {
		if _, ok := hhmm(str(nr.M, "time")); ok {
			hasTimedEntry = true
		}
	}
	if str(sess, "started_at") == "" && hasTimedEntry {
		c.Questions = append(c.Questions, RowNote{"", "the page has no start: the shift will start at the first entry, flagged"})
	} else if _, ok := hhmm(str(sess, "started_at")); !ok {
		c.Blocking = append(c.Blocking, RowNote{"", "the session start time is missing or not HH:MM"})
	}
	if str(sess, "ended_at") == "" && hasTimedEntry {
		c.Questions = append(c.Questions, RowNote{"", "the page has no end: the shift will end at the last entry, flagged"})
	}
	if e := str(sess, "ended_at"); e != "" {
		if _, ok := hhmm(e); !ok {
			c.Blocking = append(c.Blocking, RowNote{"", "the session end time is not HH:MM"})
		}
	}
	if _, err := time.Parse("2006-01-02", str(doc, "date")); err != nil {
		c.Blocking = append(c.Blocking, RowNote{"", "the page date is missing"})
	}
	sMin, sOK := hhmm(str(sess, "started_at"))
	pageDate := str(doc, "date")
	eMin, hasEnd := hhmm(str(sess, "ended_at"))
	eMin += dayOffsetMin(endDate(doc), pageDate) // a date line may have moved the end to a later day
	lastT, lastO := -1, -1.0
	prevT, prevO, prevOK := sMin, 0.0, false // the row above that has a time and a reading: the session start to begin with
	if so, ok := sess["start_odometer"].(float64); ok && sOK {
		prevO, prevOK = so, true
	}
	for _, nr := range dataRows(doc) {
		m := nr.M
		id := str(m, "id")
		n := fmt.Sprintf("row %d: ", nr.N)
		block := func(t string) { c.Blocking = append(c.Blocking, RowNote{id, n + t}) }
		// Verify means the reviewer checked this reading against the scan, which answers the suspicions below.
		ask := func(t string) {
			if m["verified"] != true {
				c.Questions = append(c.Questions, RowNote{id, n + t})
			}
		}
		// The import checks that the reading matches the scan: a blank on the scan is a fact, not an error. It is
		// asked about (Verify confirms it is blank there) and imported as blank; analysis suggests a value.
		if str(m, "action") == "" {
			ask("no action: is the scan blank there? (verify it)")
		}
		if str(m, "action") == "pickup" && str(m, "vendor") == "" { // 55 of 57 pickups in the reference logs have one
			ask("no vendor on a pickup: is the scan blank there? (verify it)")
		}
		t, ok := hhmm(str(m, "time"))
		okTime := ok && str(m, "time") != ""
		off := dayOffsetMin(rowDate(m, pageDate), pageDate) // minutes the row's date is after the page's: the clock continues past a date line
		t += off
		switch {
		case str(m, "time") == "":
			ask("no time: is the scan blank there? (verify it)")
		case !ok:
			block("the time is not HH:MM")
		default:
			// Sanity checks: these cannot prove a misreading, but they are what a misread digit looks like.
			switch {
			case lastT >= 0 && t < lastT:
				ask(fmt.Sprintf("the time %s is before the row above: misread?", str(m, "time")))
			case t < sMin:
				ask("the time is before the session start: misread?")
			case hasEnd && t > eMin:
				ask("the time is after the session end: misread?")
			}
			lastT = t
			if e, ok := hhmm(str(m, "ended_at")); ok && e+off < t {
				ask("ended at is before the time: misread?")
			}
		}
		if v := str(m, "ended_at"); v != "" {
			if _, ok := hhmm(v); !ok {
				block("ended_at is not HH:MM")
			}
		}
		if k := str(m, "gap_kind"); k != "" && !contains(gapKinds, k) {
			block(fmt.Sprintf("gap kind %q is not one of %s", k, strings.Join(gapKinds, ", ")))
		}
		for _, f := range []string{"odometer", "pay_cents", "expense_cents"} { // a number was expected
			if v, has := m[f]; has && v != nil {
				if _, ok := v.(float64); !ok {
					block(fmt.Sprintf("%s was read as %q but must be a number: correct it, or clear it if it was not written", strings.TrimSuffix(f, "_cents"), fmt.Sprint(v)))
				}
			}
		}
		if o, ok := m["odometer"].(float64); ok && okTime && prevOK { // a trip too fast or too far for a delivery drive
			if mins := t - prevT; mins > 0 && o >= prevO {
				if mph := (o - prevO) / (float64(mins) / 60); mph > maxMph {
					ask(fmt.Sprintf("%.0f mph from the row above is faster than a delivery drive: misread?", mph))
				} else if o-prevO > maxHop {
					ask(fmt.Sprintf("%.0f miles from the row above in one hop: a missing entry?", o-prevO))
				}
			} else if mins == 0 && o == prevO {
				ask("the same time and odometer as the row above: a duplicate?")
			}
		}
		if o, ok := m["odometer"].(float64); ok {
			if lastO >= 0 && o < lastO {
				ask(fmt.Sprintf("the odometer %v is below the row above: misread?", o))
			}
			lastO = o
		}
		if o, ok := m["odometer"].(float64); ok && okTime {
			prevT, prevO, prevOK = t, o, true
		}
		if cf, ok := m["confidence"].(float64); ok && cf < lowConfidence {
			ask(fmt.Sprintf("low confidence reading (%d)", int(cf)))
		}
	}
	c.Questions = append(c.Questions, dateLineQuestions(doc)...)
	// Doubts the reviewer has not resolved. A fill-in the app resolved on its own is not a question.
	rowNum := map[string]int{}
	for _, nr := range dataRows(doc) {
		rowNum[str(nr.M, "id")] = nr.N
	}
	cs, _ := doc["checks"].([]any)
	for _, x := range cs {
		ck, ok := x.(obj)
		if !ok || ck["resolved"] == true || !readingKinds[str(ck, "kind")] {
			continue
		}
		row := str(ck, "row")
		text := str(ck, "text")
		if n, ok := rowNum[row]; ok {
			text = fmt.Sprintf("row %d: %s", n, text)
		}
		c.Questions = append(c.Questions, RowNote{row, text})
	}
	return c
}

// readingKinds are the checklist items that are about reading the handwriting. The others (a toll, an X, a
// cancel, a delayed pickup) are about what the work meant, which the trip log's analysis decides.
var readingKinds = map[string]bool{"doubt": true, "review": true, "date": true, "legend": true,
	"time_missing": true, "odometer_missing": true, "expense_missing": true}

// questionsFor is a row's questions as one sentence for follow_up, "" when it has none.
func (c PageCheck) questionsFor(row string) string {
	var parts []string
	for _, q := range c.Questions {
		if q.Row == row {
			text := q.Text
			if strings.HasPrefix(text, "row ") {
				_, text, _ = strings.Cut(text, ": ")
			}
			parts = append(parts, text)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "scan question: " + strings.Join(parts, "; ")
}

// taxRecord turns the page's tax facts (in the draft) into what the database keeps: where the day started and
// ended, the readings outside the log, and when they were verified. What a mile counts as for tax is not here:
// analysis decides it.
func taxRecord(page string, doc obj, loc *time.Location) (*core.SessionTax, error) {
	tax, _ := doc["tax"].(obj)
	if len(tax) == 0 {
		return nil, nil
	}
	date := str(doc, "date")
	out := &core.SessionTax{StartPlace: str(tax, "start_place"), EndPlace: str(tax, "end_place"),
		LeftHomeUnknown: tax["left_home_unknown"] == true, HomeAgainUnknown: tax["home_again_unknown"] == true}
	reading := func(key string) (*core.Reading, error) {
		m, _ := tax[key].(obj)
		if m == nil {
			return nil, nil
		}
		r := &core.Reading{Odometer: numPtr(m, "odometer")}
		if t := str(m, "time"); t != "" {
			at, err := atLocal(date, t, loc)
			if err != nil {
				return nil, fmt.Errorf("tax %s: %w", key, err)
			}
			r.Time = &at
		}
		if r.Time == nil && r.Odometer == nil {
			return nil, nil
		}
		return r, nil
	}
	var err error
	if out.LeftHome, err = reading("left_home"); err != nil {
		return nil, err
	}
	if out.HomeAgain, err = reading("home_again"); err != nil {
		return nil, err
	}
	if v := str(tax, "verified_at"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			t = t.UTC()
			out.VerifiedAt = &t
		}
	}
	return out, out.Validate()
}
