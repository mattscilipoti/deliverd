// Tests for the export to triplog's import file: only reviewed pages, stable ids, zones and rollover.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeDraft(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name+".json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const reviewedDraft = `{"status":"reviewed","date":"2026-10-29","session":{"started_at":"11:15","start_odometer":259291,"ended_at":"22:24","end_odometer":259530},
"rows":[
 {"id":"r1","time":"11:15","odometer":259291,"flags":["session_start"]},
 {"id":"r2","time":"12:18","odometer":259303,"action":"pickup","carrier":"roadie","vendor":"Omaha","pay_cents":1762,"confidence":70,"gap_kind":"delay"},
 {"id":"r3","time":"12:44","odometer":259327,"action":"deliver","carrier":"roadie","expense_cents":300,"expense_kind":"toll","follow_up":"receipt","ended_at":"12:50","note":"toll"}]}`

func TestExportOnlyIncludesReviewedPages(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "20261029_log", reviewedDraft)
	writeDraft(t, dir, "20261102_log", `{"status":"draft","date":"2026-11-02","session":{},"rows":[]}`)
	f, skipped, err := BuildExport(dir, time.UTC)
	if err != nil || len(f.Sessions) != 1 || len(skipped) != 1 || skipped[0] != "20261102_log" {
		t.Fatalf("export = %+v skipped %v, %v", f, skipped, err)
	}
	s := f.Sessions[0]
	if s.SourceRef != "20261029_log" || len(s.Entries) != 2 {
		t.Fatalf("session = %+v (the session start row is not an entry)", s)
	}
	p, d := s.Entries[0], s.Entries[1]
	if p.Action != "pickup" || p.PayCents != 1762 || *p.Carrier != "roadie" || *p.Vendor != "Omaha" || *p.ReadConfidence != 70 ||
		*p.Source != "scan" || *p.SourceRef != "20261029_log#r2" || p.GapKind == nil || *p.GapKind != "delay" {
		t.Errorf("pickup = %+v", p)
	}
	if *d.ExpenseKind != "toll" || d.ExpenseCents != 300 || *d.FollowUp != "receipt" || d.EndedAt == nil || d.EndedAt.Sub(d.OccurredAt) != 6*time.Minute {
		t.Errorf("delivery = %+v", d)
	}
}

func TestExportIdsAreStableAndDistinct(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "20261029_log", reviewedDraft)
	a, _, _ := BuildExport(dir, time.UTC)
	b, _, _ := BuildExport(dir, time.UTC)
	if a.Sessions[0].ID != b.Sessions[0].ID || a.Sessions[0].Entries[0].ID != b.Sessions[0].Entries[0].ID {
		t.Error("ids changed between exports")
	}
	seen := map[string]bool{a.Sessions[0].ID: true}
	for _, e := range a.Sessions[0].Entries {
		if seen[e.ID] {
			t.Errorf("duplicate id %s", e.ID)
		}
		seen[e.ID] = true
	}
	if got := stableID("x"); !uuidShape(got) || got[14] != '5' {
		t.Errorf("stableID = %q, want a version 5 uuid", got)
	}
}

func uuidShape(s string) bool {
	return len(s) == 36 && s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-'
}

// The logs were kept in New York time: 12:18 on 10/29 is daylight time (UTC-4); the clocks went back on 11/1,
// so 09:26 on 11/2 is standard time (UTC-5).
func TestExportConvertsTheLogZoneToUTCAcrossTheClockChange(t *testing.T) {
	loc, err := time.LoadLocation(logZone)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeDraft(t, dir, "20261029_log", reviewedDraft)
	writeDraft(t, dir, "20261102_log", `{"status":"reviewed","date":"2026-11-02","session":{"started_at":"09:26","ended_at":"23:40"},
	  "rows":[{"id":"r2","time":"09:26","action":"pickup"}]}`)
	f, _, err := BuildExport(dir, loc)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Sessions[0].Entries[0].OccurredAt; !got.Equal(time.Date(2026, 10, 29, 16, 18, 0, 0, time.UTC)) {
		t.Errorf("10/29 12:18 = %v, want 16:18Z", got)
	}
	if got := f.Sessions[1].Entries[0].OccurredAt; !got.Equal(time.Date(2026, 11, 2, 14, 26, 0, 0, time.UTC)) {
		t.Errorf("11/2 09:26 = %v, want 14:26Z", got)
	}
}

func TestExportSessionPastMidnightEndsTheNextDay(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "p", `{"status":"reviewed","date":"2026-10-29","session":{"started_at":"20:00","ended_at":"01:30"},"rows":[]}`)
	f, _, err := BuildExport(dir, time.UTC)
	if err != nil || f.Sessions[0].EndedAt == nil || f.Sessions[0].EndedAt.Day() != 30 {
		t.Errorf("end = %+v, %v; want the 30th", f.Sessions[0].EndedAt, err)
	}
}

func TestExportNamesThePageAndRowThatCannotBeExported(t *testing.T) {
	for name, row := range map[string]string{
		"no action": `{"id":"r2","time":"12:18"}`,
		"bad time":  `{"id":"r2","time":"noon","action":"pickup"}`,
	} {
		dir := t.TempDir()
		writeDraft(t, dir, "20261029_log", `{"status":"reviewed","date":"2026-10-29","session":{"started_at":"11:15"},"rows":[`+row+`]}`)
		_, _, err := BuildExport(dir, time.UTC)
		if err == nil {
			t.Fatalf("%s: exported", name)
		}
		if !strings.Contains(err.Error(), "20261029_log") || !strings.Contains(err.Error(), "r2") {
			t.Errorf("%s: error %q should name the page and row", name, err)
		}
	}
}

func TestExportMapsAnOldGapBeforeAndRefusesAnUnknownKind(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "a", `{"status":"reviewed","date":"2026-10-29","session":{"started_at":"09:00"},"rows":[
	  {"id":"r1","time":"09:30","action":"pickup","gap_before":true},{"id":"r2","time":"10:00","action":"deliver","gap_before":false}]}`)
	f, _, err := BuildExport(dir, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if *f.Sessions[0].Entries[0].GapKind != "off" || *f.Sessions[0].Entries[1].GapKind != "worked" {
		t.Errorf("kinds = %v / %v", *f.Sessions[0].Entries[0].GapKind, *f.Sessions[0].Entries[1].GapKind)
	}
	writeDraft(t, dir, "a", `{"status":"reviewed","date":"2026-10-29","session":{"started_at":"09:00"},"rows":[
	  {"id":"r1","time":"09:30","action":"pickup","gap_kind":"nap"}]}`)
	if _, _, err := BuildExport(dir, time.UTC); err == nil || !strings.Contains(err.Error(), "nap") {
		t.Errorf("err = %v, want one naming the unknown kind", err)
	}
}
