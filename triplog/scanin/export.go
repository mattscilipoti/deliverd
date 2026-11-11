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
)

const (
	exportFormat = "triplog-import/1" // the layout triplog's -import expects
	logZone      = "America/New_York" // where the logs were kept; daylight saving matters for the UTC conversion
)

// gapKinds are what the stretch before an entry can be; only "off" is left out of triplog's rates.
var gapKinds = []string{"worked", "waiting", "relocating", "delay", "off"}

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
	ID            string        `json:"id"`
	StartedAt     time.Time     `json:"started_at"`
	EndedAt       *time.Time    `json:"ended_at"`
	StartOdometer *float64      `json:"start_odometer"`
	EndOdometer   *float64      `json:"end_odometer"`
	SourceRef     string        `json:"source_ref"`
	Entries       []exportEntry `json:"entries"`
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

// BuildExport reads every draft in dir. Reviewed pages go into the file; the names of the others come back
// as skipped. A reviewed page that cannot be exported is an error, naming the page and row.
func BuildExport(dir string, loc *time.Location) (exportFile, []string, error) {
	out := exportFile{Format: exportFormat, Sessions: []exportSession{}}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	sort.Strings(files)
	var skipped []string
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
		if str(doc, "status") != "reviewed" {
			skipped = append(skipped, page)
			continue
		}
		s, err := exportPage(page, doc, loc)
		if err != nil {
			return out, nil, fmt.Errorf("%s: %w", page, err)
		}
		out.Sessions = append(out.Sessions, s)
	}
	return out, skipped, nil
}

func exportPage(page string, doc obj, loc *time.Location) (exportSession, error) {
	date := str(doc, "date")
	sess, _ := doc["session"].(obj)
	s := exportSession{ID: stableID(page + "#session"), SourceRef: page,
		StartOdometer: numPtr(sess, "start_odometer"), EndOdometer: numPtr(sess, "end_odometer"), Entries: []exportEntry{}}
	var err error
	if s.StartedAt, err = atLocal(date, str(sess, "started_at"), loc); err != nil {
		return s, fmt.Errorf("session start: %w", err)
	}
	if e := str(sess, "ended_at"); e != "" {
		end, err := atLocal(date, e, loc)
		if err != nil {
			return s, fmt.Errorf("session end: %w", err)
		}
		if end.Before(s.StartedAt) {
			end = end.Add(24 * time.Hour) // the shift ran past midnight
		}
		s.EndedAt = &end
	}
	rows, _ := doc["rows"].([]any)
	for i, r := range rows {
		m, ok := r.(obj)
		if !ok {
			continue
		}
		if contains(strList(m, "flags"), "session_start") {
			continue // the session's own start, not an entry
		}
		ref := fmt.Sprintf("%s#%s", page, str(m, "id"))
		e := exportEntry{ID: stableID(ref), Action: str(m, "action"), Odometer: numPtr(m, "odometer"),
			Carrier: strp(str(m, "carrier")), Vendor: strp(str(m, "vendor")), Reason: strp(str(m, "reason")),
			ExpenseKind: strp(str(m, "expense_kind")), Note: strp(str(m, "note")), FollowUp: strp(str(m, "follow_up")),
			Source: strp("scan"), SourceRef: &ref}
		if e.Action == "" {
			return s, fmt.Errorf("row %d (%s) has no action", i+1, ref)
		}
		if e.OccurredAt, err = atLocal(date, str(m, "time"), loc); err != nil {
			return s, fmt.Errorf("row %d (%s): %w", i+1, ref, err)
		}
		if v := str(m, "ended_at"); v != "" {
			end, err := atLocal(date, v, loc)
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
		if v, ok := m["confidence"].(float64); ok {
			n := int(v)
			e.ReadConfidence = &n
		}
		s.Entries = append(s.Entries, e)
	}
	return s, nil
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
		return fmt.Errorf("no reviewed pages to export (not reviewed: %s)", strings.Join(skipped, ", "))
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
		fmt.Printf("not reviewed, left out: %s\n", strings.Join(skipped, ", "))
	}
	return nil
}
