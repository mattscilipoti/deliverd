// Export: turns the reviewed drafts into the file `triplog -import` reads. Ids are derived from the page and
// row (a version 5 UUID), so exporting again after a correction updates the same entries instead of adding
// new ones. Times are written in the zone the logs were kept in, converted to UTC.

package main

import (
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // zone names work where the system has none (a container)
	"triplog/core"
)

const (
	exportFormat = "triplog-import/1" // the layout triplog's -import expects
	logZone      = "America/New_York" // where the logs were kept; daylight saving matters for the UTC conversion
)

// gapKinds are what the stretch before an entry can be; only "off" is left out of triplog's rates, and
// "unknown" says the use is unknown and analysis must look at it. scanin never sets one: gaps are analysis.
var gapKinds = []string{"worked", "waiting", "relocating", "delay", "off", "unknown"}

// scaninNamespace is the fixed namespace for the version 5 ids; never change it, or every id changes.
var scaninNamespace = [16]byte{0xb4, 0xa1, 0xb9, 0xc2, 0x6e, 0x6f, 0x5a, 0x3e, 0x9c, 0x3b, 0x5b, 0x9d, 0x0f, 0x6a, 0x7c, 0x11}

// stableID is the same UUID for the same name, always.
func stableID(name string) string {
	h := sha1.New()
	h.Write(scaninNamespace[:])
	h.Write([]byte(name))
	b := h.Sum(nil)[:16]
	b[6] = b[6]&0x0f | 0x50
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// The file layout, field for field what triplog's import reads (it refuses unknown fields).
type exportFile struct {
	Format   string          `json:"format"`
	Sessions []exportSession `json:"sessions"`
}

type exportSession struct {
	ID            string           `json:"id"`
	StartedAt     time.Time        `json:"started_at"`
	EndedAt       *time.Time       `json:"ended_at"`
	StartOdometer *float64         `json:"start_odometer"`
	EndOdometer   *float64         `json:"end_odometer"`
	SourceRef     string           `json:"source_ref"`
	Tax           *core.SessionTax `json:"tax"`
	StartFrom     *string          `json:"start_from"`
	EndFrom       *string          `json:"end_from"`
	Vehicle       *string          `json:"vehicle"`
	Entries       []exportEntry    `json:"entries"`
}

type exportEntry struct {
	ID             string     `json:"id"`
	OccurredAt     time.Time  `json:"occurred_at"`
	EndedAt        *time.Time `json:"ended_at"`
	Odometer       *float64   `json:"odometer"`
	Action         string     `json:"action"`
	Carrier        *string    `json:"carrier"`
	Vendor         *string    `json:"vendor"`
	Reason         *string    `json:"reason"`
	PayCents       int        `json:"pay_cents"`
	ExpenseCents   int        `json:"expense_cents"`
	ExpenseKind    *string    `json:"expense_kind"`
	Note           *string    `json:"note"`
	FollowUp       *string    `json:"follow_up"`
	GapKind        *string    `json:"gap_kind"`
	Source         *string    `json:"source"`
	SourceRef      *string    `json:"source_ref"`
	ReadConfidence *int       `json:"read_confidence"`
	Seq            int        `json:"seq,omitempty"`
	Blank          []string   `json:"blank,omitempty"` // what the scan left blank (the value is then empty)
}

func strp(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func numPtr(m obj, k string) *float64 {
	if v, ok := m[k].(float64); ok {
		return &v
	}
	return nil
}

// atLocal is a date and an "HH:MM" in the log's zone, as an instant.
func atLocal(date, hhmm string, loc *time.Location) (time.Time, error) {
	t, err := time.ParseInLocation("2006-01-02 15:04", date+" "+hhmm, loc)
	if err != nil {
		return t, fmt.Errorf("%q on %s is not a date and HH:MM", hhmm, date)
	}
	return t.UTC(), nil
}

// Skipped is a page left out of an export, and why.
type Skipped struct {
	Page string
	Why  string
}

// BuildExport reads every draft in dir. A page goes into the file when every row has
// what a stored entry needs; its reading questions do not stop it (they travel as follow_up). Any other page
// comes back as skipped with the reason.
func BuildExport(dir string, loc *time.Location) (exportFile, []Skipped, error) {
	out := exportFile{Format: exportFormat, Sessions: []exportSession{}}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	sort.Strings(files)
	var skipped []Skipped
	for _, f := range files {
		page := strings.TrimSuffix(filepath.Base(f), ".json")
		raw, err := os.ReadFile(f)
		if err != nil {
			return out, nil, err
		}
		var doc obj
		if err := json.Unmarshal(raw, &doc); err != nil {
			return out, nil, fmt.Errorf("%s: %w", page, err)
		}
		renameActions(doc)
		ss, _, err := exportPages(page, doc, loc)
		switch {
		case err != nil:
			skipped = append(skipped, Skipped{page, err.Error()})
		default:
			out.Sessions = append(out.Sessions, ss...)
		}
	}
	return out, skipped, nil
}

// exportPage turns a draft into a session and says how it checked. The error names the first thing that
// stops the page being stored (the check lists them all). A page with more than one date gives one session per date
// (exportPages); this is the first.
func exportPage(page string, doc obj, loc *time.Location) (exportSession, PageCheck, error) {
	ss, check, err := exportPages(page, doc, loc)
	if err != nil || len(ss) == 0 {
		return exportSession{}, check, err
	}
	return ss[0], check, nil
}

// exportPages is exportPage for every date on the page: one session per date, checked and joined into one result. The
// questions say which date they are about when there is more than one.
func exportPages(page string, doc obj, loc *time.Location) ([]exportSession, PageCheck, error) {
	days := splitByDate(page, doc)
	var out []exportSession
	var all PageCheck
	all.TaxVerified, all.TripsVerified = true, true
	for _, d := range days {
		check := CheckPage(d.Doc)
		all.TaxVerified = all.TaxVerified && check.TaxVerified
		all.TripsVerified = all.TripsVerified && check.TripsVerified
		tag := func(ns []RowNote) []RowNote {
			if len(days) > 1 {
				for i := range ns {
					ns[i].Text = d.Date + ": " + ns[i].Text
				}
			}
			return ns
		}
		all.Blocking = append(all.Blocking, tag(check.Blocking)...)
		all.Questions = append(all.Questions, tag(check.Questions)...)
		if len(check.Blocking) > 0 {
			continue
		}
		s, err := exportSessionOf(d.Name, d.Doc, loc, check)
		if err != nil {
			return nil, all, err
		}
		out = append(out, s)
	}
	if len(days) > 1 { // the date lines belong to the page, not to one date
		all.Questions = append(all.Questions, dateLineQuestions(doc)...)
	}
	if len(all.Blocking) > 0 {
		return nil, all, fmt.Errorf("%s: %s", page, all.Blocking[0].Text)
	}
	return out, all, nil
}

func exportSessionOf(page string, doc obj, loc *time.Location, check PageCheck) (exportSession, error) {
	date := str(doc, "date")
	sess, _ := doc["session"].(obj)
	s := exportSession{ID: stableID(page + "#session"), SourceRef: page,
		StartOdometer: numPtr(sess, "start_odometer"), EndOdometer: numPtr(sess, "end_odometer"), Vehicle: strp(str(sess, "vehicle")), Entries: []exportEntry{}}
	var err error
	if s.Tax, err = taxRecord(page, doc, loc); err != nil {
		return s, err
	}
	hasStart := str(sess, "started_at") != ""
	if hasStart {
		if s.StartedAt, err = atLocal(date, str(sess, "started_at"), loc); err != nil {
			return s, fmt.Errorf("session start: %w", err)
		}
	}
	if e := str(sess, "ended_at"); e != "" {
		end, err := atLocal(endDate(doc), e, loc) // on the date of the end entry (a date line may have moved it on)
		if err != nil {
			return s, fmt.Errorf("session end: %w", err)
		}
		if hasStart && end.Before(s.StartedAt) && endDate(doc) == date {
			end = end.Add(24 * time.Hour) // the shift ran past midnight
		}
		s.EndedAt = &end
	}
	rows, _ := doc["rows"].([]any)
	var pauseAt obj // an end entry with timed entries after it: the next entry says so
	for i, r := range rows {
		m, ok := r.(obj)
		if !ok {
			continue
		}
		if contains(strList(m, "flags"), "session_start") {
			continue // the session's own start, not an entry
		}
		rdate := rowDate(m, date)
		ref := fmt.Sprintf("%s#%s", page, str(m, "id"))
		e := exportEntry{ID: stableID(ref), Action: str(m, "action"), Odometer: numPtr(m, "odometer"),
			Carrier: strp(str(m, "carrier")), Vendor: strp(str(m, "vendor")), Reason: strp(str(m, "reason")),
			ExpenseKind: strp(str(m, "expense_kind")), Note: strp(str(m, "note")), FollowUp: strp(str(m, "follow_up")),
			Source: strp(sourceOf(m)), SourceRef: &ref}
		// What the scan left blank is imported as blank, not filled in: analysis suggests values and a person verifies them.
		e.Seq = i + 1
		if e.Action == "" {
			e.Blank = append(e.Blank, core.BlankAction)
		}
		if str(m, "time") == "" {
			e.Blank = append(e.Blank, core.BlankTime)
		} else if e.OccurredAt, err = atLocal(rdate, str(m, "time"), loc); err != nil {
			return s, fmt.Errorf("row %d (%s): %w", i+1, ref, err)
		}
		if v := str(m, "ended_at"); v != "" {
			end, err := atLocal(rdate, v, loc)
			if err != nil {
				return s, fmt.Errorf("row %d (%s) ended_at: %w", i+1, ref, err)
			}
			e.EndedAt = &end
		}
		if v, ok := m["pay_cents"].(float64); ok {
			e.PayCents = int(v)
		}
		if v, ok := m["expense_cents"].(float64); ok {
			e.ExpenseCents = int(v)
		}
		kind := str(m, "gap_kind")
		if kind == "" {
			kind, _ = legacyKind(m["gap_before"]) // a draft that was never reopened since the change
		}
		if kind != "" && !contains(gapKinds, kind) {
			return s, fmt.Errorf("row %d (%s): gap kind %q is not one of %s", i+1, ref, kind, strings.Join(gapKinds, ", "))
		}
		e.GapKind = strp(kind)
		if q := check.questionsFor(str(m, "id")); q != "" { // a questionable reading goes in, flagged for later
			if e.FollowUp != nil {
				q = *e.FollowUp + "; " + q
			}
			e.FollowUp = &q
		}
		if v, ok := m["confidence"].(float64); ok {
			n := int(v)
			e.ReadConfidence = &n
		}
		if pauseAt != nil {
			q := pauseNote(pauseAt)
			if e.FollowUp != nil {
				q = *e.FollowUp + "; " + q
			}
			e.FollowUp = &q
			pauseAt = nil
		}
		if contains(strList(m, "flags"), "session_end") && hasTimedAfter(rows, i) {
			pauseAt = m
		}
		s.Entries = append(s.Entries, e)
	}
	fillMissingEnds(&s, hasStart)
	return s, nil
}

// sourceOf says where an entry came from: the scan, or the person reviewing it (an entry added by hand).
func sourceOf(row obj) string {
	if row["added"] == true {
		return "user"
	}
	return "scan"
}

// fillMissingEnds gives a shift with no start or no end on its page one from its entries, so a scanned page is
// never left open (an open shift is measured up to now, and looks like the live session). The first entry starts
// it and the last one ends it, even a pickup. Each says so in its follow_up; analysis may extend or correct it.
func fillMissingEnds(s *exportSession, hasStart bool) {
	var timed []*exportEntry // an entry the scan left without a time cannot start or end the shift
	for i := range s.Entries {
		if !s.Entries[i].OccurredAt.IsZero() {
			timed = append(timed, &s.Entries[i])
		}
	}
	if len(timed) == 0 {
		return
	}
	flag := func(e *exportEntry, text string) {
		if e.FollowUp != nil && *e.FollowUp != "" {
			text = *e.FollowUp + "; " + text
		}
		e.FollowUp = &text
	}
	if !hasStart {
		first := timed[0]
		for _, e := range timed {
			if e.OccurredAt.Before(first.OccurredAt) {
				first = e
			}
		}
		s.StartedAt = first.OccurredAt
		s.StartFrom = strp(core.FromFirstEntry)
		if s.StartOdometer == nil {
			s.StartOdometer = first.Odometer
		}
		flag(first, "scan: the page has no start; the shift was started at this entry: analysis may extend it")
	}
	if s.EndedAt == nil {
		last := timed[0]
		endOf := func(e exportEntry) time.Time {
			if e.EndedAt != nil {
				return *e.EndedAt
			}
			return e.OccurredAt
		}
		for _, e := range timed {
			if endOf(*e).After(endOf(*last)) {
				last = e
			}
		}
		end := endOf(*last)
		s.EndedAt = &end
		s.EndFrom = strp(core.FromLastEntry)
		if s.EndOdometer == nil {
			s.EndOdometer = last.Odometer
		}
		flag(last, "scan: the page has no end; the shift was ended at this entry: analysis may extend it")
	}
}

// runExport writes the import file and says what went in and what was left out.
func runExport(draftsDir, path string) error {
	loc, err := time.LoadLocation(logZone)
	if err != nil {
		return err
	}
	f, skipped, err := BuildExport(draftsDir, loc)
	if err != nil {
		return err
	}
	if len(f.Sessions) == 0 {
		return fmt.Errorf("no page can be exported yet: %s", skippedText(skipped))
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return err
	}
	n := 0
	for _, s := range f.Sessions {
		n += len(s.Entries)
	}
	fmt.Printf("wrote %s: %d sessions, %d entries\n", path, len(f.Sessions), n)
	if len(skipped) > 0 {
		fmt.Printf("left out: %s\n", skippedText(skipped))
	}
	return nil
}

func skippedText(sk []Skipped) string {
	parts := make([]string, len(sk))
	for i, x := range sk {
		parts[i] = x.Page + " (" + x.Why + ")"
	}
	return strings.Join(parts, ", ")
}

// hasTimedAfter says whether a row after position i has a time.
func hasTimedAfter(rows []any, i int) bool {
	for _, r := range rows[i+1:] {
		if m, ok := r.(obj); ok && str(m, "time") != "" {
			return true
		}
	}
	return false
}
