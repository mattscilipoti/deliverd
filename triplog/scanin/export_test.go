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

const reviewedDraft = `{"status":"reviewed","tax":{"status":"verified"},"date":"2026-10-29","session":{"started_at":"11:15","start_odometer":259291,"ended_at":"22:24","end_odometer":259530},
"rows":[
 {"id":"r1","time":"11:15","odometer":259291,"flags":["session_start"]},
 {"id":"r2","time":"12:18","odometer":259303,"action":"pickup","carrier":"roadie","vendor":"Omaha","pay_cents":1762,"confidence":70,"gap_kind":"delay"},
 {"id":"r3","time":"12:44","odometer":259327,"action":"delivery","carrier":"roadie","expense_cents":300,"expense_kind":"toll","follow_up":"receipt","ended_at":"12:50","note":"toll"}]}`

func TestExportIncludesEveryPageWhetherOrNotItsTaxIsVerified(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "20261029_log", reviewedDraft)
	writeDraft(t, dir, "20261102_log", `{"status":"reviewed","date":"2026-11-02","session":{"started_at":"09:00"},"rows":[]}`) // no tax information at all: it is still translated
	f, skipped, err := BuildExport(dir, time.UTC)
	if err != nil || len(f.Sessions) != 2 || len(skipped) != 0 || f.Sessions[1].Tax != nil {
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
	writeDraft(t, dir, "20261102_log", `{"status":"reviewed","tax":{"status":"verified"},"date":"2026-11-02","session":{"started_at":"09:26","ended_at":"23:40"},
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
	writeDraft(t, dir, "p", `{"status":"reviewed","tax":{"status":"verified"},"date":"2026-10-29","session":{"started_at":"20:00","ended_at":"01:30"},"rows":[]}`)
	f, _, err := BuildExport(dir, time.UTC)
	if err != nil || f.Sessions[0].EndedAt == nil || f.Sessions[0].EndedAt.Day() != 30 {
		t.Errorf("end = %+v, %v; want the 30th", f.Sessions[0].EndedAt, err)
	}
}

func TestAPageThatCannotBeStoredIsSkippedWithTheRowNamed(t *testing.T) {
	for name, row := range map[string]string{
		"bad time": `{"id":"r2","time":"noon","action":"pickup"}`,
	} {
		dir := t.TempDir()
		writeDraft(t, dir, "20261029_log", `{"status":"reviewed","tax":{"status":"verified"},"date":"2026-10-29","session":{"started_at":"11:15"},"rows":[`+row+`]}`)
		writeDraft(t, dir, "20261030_log", reviewedDraft) // the other page still goes in
		f, skipped, err := BuildExport(dir, time.UTC)
		if err != nil || len(f.Sessions) != 1 || len(skipped) != 1 {
			t.Fatalf("%s: export = %d sessions, skipped %v, %v", name, len(f.Sessions), skipped, err)
		}
		if skipped[0].Page != "20261029_log" || !strings.Contains(skipped[0].Why, "row 1") {
			t.Errorf("%s: skipped %+v should name the page and row", name, skipped[0])
		}
	}
}

func TestQuestionableRowsGoInFlaggedForLater(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "p", `{"status":"draft","tax":{"status":"verified"},"date":"2026-10-29","session":{"started_at":"09:00"},"rows":[
	  {"id":"r1","time":"09:30","action":"pickup","carrier":"roadie","confidence":40,"doubt":["odometer"],"doubt_note":"7 or 2?"},
	  {"id":"r2","time":"09:10","action":"delivery","confidence":95,"follow_up":"receipt"}]}`) // out of order: a misread suspect, so it is asked about
	f, skipped, err := BuildExport(dir, time.UTC)
	if err != nil || len(skipped) != 0 || len(f.Sessions) != 1 {
		t.Fatalf("export = %+v, skipped %v, %v", f, skipped, err)
	}
	e := f.Sessions[0].Entries
	if e[0].FollowUp == nil || !strings.Contains(*e[0].FollowUp, "7 or 2?") || !strings.Contains(*e[0].FollowUp, "low confidence reading (40)") {
		t.Errorf("row 1 follow up = %v", e[0].FollowUp)
	}
	if e[1].FollowUp == nil || !strings.HasPrefix(*e[1].FollowUp, "receipt; scan question:") || !strings.Contains(*e[1].FollowUp, "before the row above") {
		t.Errorf("row 2 follow up = %v", e[1].FollowUp)
	}
}

func TestTheTaxFactsTravelWithTheSessionButNotWhatAMileCountsAs(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "p", `{"date":"2026-10-29","session":{"started_at":"09:00"},"tax":{"status":"verified","verified_at":"2026-11-19T15:00:00Z",
	 "start_place":"work area","end_place":"home","left_home":{"time":"08:40","odometer":100} ,"category":{"to_work":"commute"}},
	 "rows":[{"id":"r1","time":"09:30","action":"pickup","carrier":"roadie"},{"id":"r2","time":"10:00","action":"delivery","carrier":"roadie"}]}`)
	f, _, err := BuildExport(dir, time.UTC)
	if err != nil || len(f.Sessions) != 1 {
		t.Fatalf("%v %+v", err, f)
	}
	tx := f.Sessions[0].Tax
	if tx == nil || tx.StartPlace != "work area" || len(tx.Categories) != 0 || tx.LeftHome == nil || *tx.LeftHome.Odometer != 100 || tx.LeftHome.Time.Hour() != 8 ||
		tx.VerifiedAt == nil {
		t.Errorf("tax = %+v", tx)
	}
}

func TestExportMapsAnOldGapBeforeAndRefusesAnUnknownKind(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "a", `{"status":"reviewed","tax":{"status":"verified"},"date":"2026-10-29","session":{"started_at":"09:00"},"rows":[
	  {"id":"r1","time":"09:30","action":"pickup","gap_before":true},{"id":"r2","time":"10:00","action":"delivery","gap_before":false}]}`)
	f, _, err := BuildExport(dir, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if *f.Sessions[0].Entries[0].GapKind != "off" || *f.Sessions[0].Entries[1].GapKind != "worked" {
		t.Errorf("kinds = %v / %v", *f.Sessions[0].Entries[0].GapKind, *f.Sessions[0].Entries[1].GapKind)
	}
	writeDraft(t, dir, "a", `{"status":"reviewed","tax":{"status":"verified"},"date":"2026-10-29","session":{"started_at":"09:00"},"rows":[
	  {"id":"r1","time":"09:30","action":"pickup","gap_kind":"nap"}]}`)
	if _, skipped, _ := BuildExport(dir, time.UTC); len(skipped) != 1 || !strings.Contains(skipped[0].Why, "nap") {
		t.Errorf("skipped = %v, want one naming the unknown kind", skipped)
	}
}

func TestANumberThatWasReadAsTextBlocksTheRowInsteadOfBeingDropped(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "p", `{"tax":{"status":"verified"},"date":"2026-10-29","session":{"started_at":"09:00"},"rows":[
	  {"id":"r1","time":"09:30","action":"pickup","odometer":"2593o3","pay_cents":"12.50"}]}`)
	_, skipped, _ := BuildExport(dir, time.UTC)
	if len(skipped) != 1 || !strings.Contains(skipped[0].Why, "odometer was read as") {
		t.Fatalf("skipped = %+v", skipped)
	}
	c := CheckPage(obj{"tax": obj{"status": "verified"}, "date": "2026-10-29", "session": obj{"started_at": "09:00", "ended_at": "23:00"}, "rows": []any{
		obj{"id": "r1", "time": "09:30", "action": "pickup", "odometer": "2593o3", "pay_cents": "12.50"}}})
	if len(c.Blocking) != 2 {
		t.Errorf("blocking = %+v, want the odometer and the amount", c.Blocking)
	}
}

func TestMeaningIsNotQuestionedButMisreadSuspectsAre(t *testing.T) {
	// An X, a toll and a missing carrier are for the trip log's analysis: no question here.
	c := CheckPage(obj{"tax": obj{"status": "verified"}, "date": "2026-10-29", "session": obj{"started_at": "09:00", "ended_at": "23:00"}, "rows": []any{
		obj{"id": "r1", "time": "10:00", "action": "pickup", "vendor": "V", "flags": []any{"x", "toll"}, "expense_cents": 300.0}}})
	if len(c.Questions) != 0 || len(c.Blocking) != 0 {
		t.Errorf("questions %+v blocking %+v, want none", c.Questions, c.Blocking)
	}
	// A time or odometer out of order looks like a misread digit: asked, not blocking.
	c = CheckPage(obj{"tax": obj{"status": "verified"}, "date": "2026-10-29", "session": obj{"started_at": "09:00", "ended_at": "12:00"}, "rows": []any{
		obj{"id": "r1", "time": "10:00", "action": "pickup", "vendor": "V", "odometer": 500.0},
		obj{"id": "r2", "time": "09:30", "action": "delivery", "odometer": 100.0},
		obj{"id": "r3", "time": "13:00", "action": "delivery"}}})
	want := []string{"before the row above: misread?", "odometer 100 is below the row above: misread?", "after the session end: misread?"}
	if len(c.Blocking) != 0 || len(c.Questions) != 3 {
		t.Fatalf("questions %+v blocking %+v", c.Questions, c.Blocking)
	}
	for i, w := range want {
		if !strings.Contains(strings.ReplaceAll(c.Questions[i].Text, "the odometer 100", "odometer 100"), w) {
			t.Errorf("question %d = %q, want it to contain %q", i, c.Questions[i].Text, w)
		}
	}
}

func TestUnverifiedTaxTravelsAsDataWithoutAVerificationTime(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "p", `{"date":"2026-10-29","session":{"started_at":"09:00"},"tax":{"status":"open","start_place":"home"},
	 "rows":[{"id":"r1","time":"09:30","action":"pickup"}]}`)
	f, skipped, err := BuildExport(dir, time.UTC)
	if err != nil || len(skipped) != 0 || len(f.Sessions) != 1 {
		t.Fatalf("%v %v", err, skipped)
	}
	tx := f.Sessions[0].Tax
	if tx == nil || tx.VerifiedAt != nil || tx.StartPlace != "home" {
		t.Errorf("tax = %+v", tx)
	}
}

func TestAPageWithNoEndOrStartGetsThemFromItsEntriesAndSaysSo(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "p", `{"date":"2026-10-29","session":{},
	 "rows":[{"id":"r1","time":"09:30","odometer":105,"action":"pickup","carrier":"roadie"},
	         {"id":"r2","time":"10:00","odometer":112,"action":"delivery","carrier":"roadie","ended_at":"10:05"},
	         {"id":"r3","time":"11:00","odometer":120,"action":"pickup","carrier":"roadie"}]}`)
	f, skipped, err := BuildExport(dir, time.UTC)
	if err != nil || len(skipped) != 0 || len(f.Sessions) != 1 {
		t.Fatalf("%v %v", err, skipped)
	}
	s := f.Sessions[0]
	if s.EndedAt == nil || s.EndedAt.Hour() != 11 || s.EndOdometer == nil || *s.EndOdometer != 120 {
		t.Errorf("the shift should end at the last entry (a pickup is fine): %+v", s)
	}
	if s.StartedAt.Hour() != 9 || s.StartedAt.Minute() != 30 || s.StartOdometer == nil || *s.StartOdometer != 105 {
		t.Errorf("the shift should start at the first entry: %v %v", s.StartedAt, s.StartOdometer)
	}
	first, last := s.Entries[0], s.Entries[2]
	if first.FollowUp == nil || !strings.Contains(*first.FollowUp, "no start") || last.FollowUp == nil || !strings.Contains(*last.FollowUp, "no end") {
		t.Errorf("both should be flagged: %v / %v", first.FollowUp, last.FollowUp)
	}
	if s.Entries[1].FollowUp != nil {
		t.Errorf("the middle entry has nothing to say: %v", s.Entries[1].FollowUp)
	}
	if c := CheckPage(obj{"date": "2026-10-29", "session": obj{}, "rows": []any{obj{"id": "r1", "time": "09:30", "action": "pickup", "vendor": "V"}}}); len(c.Blocking) != 0 || len(c.Questions) != 2 {
		t.Errorf("a missing start and end are questions, not blocks: %+v %+v", c.Blocking, c.Questions)
	}
	// A page with no entries and no start still cannot be imported.
	if c := CheckPage(obj{"date": "2026-10-29", "session": obj{}, "rows": []any{}}); len(c.Blocking) == 0 {
		t.Error("nothing to start the shift from: blocked")
	}
}

func TestAnEntryAddedByHandSaysItCameFromTheUserNotTheScan(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "p", `{"date":"2026-10-29","session":{"started_at":"09:00","ended_at":"12:00"},
	 "rows":[{"id":"r1","time":"09:30","action":"pickup","carrier":"roadie"},{"id":"r2","time":"10:00","action":"delivery","carrier":"roadie","added":true}]}`)
	f, _, err := BuildExport(dir, time.UTC)
	if err != nil || len(f.Sessions) != 1 {
		t.Fatalf("%v", err)
	}
	a, b := f.Sessions[0].Entries[0], f.Sessions[0].Entries[1]
	if *a.Source != "scan" || *b.Source != "user" {
		t.Errorf("sources = %q and %q", *a.Source, *b.Source)
	}
}

func TestTheShiftSaysWhereItsStartAndEndCameFromWhenThePageHadNone(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "p", `{"date":"2026-10-29","session":{},"rows":[{"id":"r1","time":"09:30","action":"pickup"},{"id":"r2","time":"10:00","action":"delivery"}]}`)
	writeDraft(t, dir, "q", `{"date":"2026-10-30","session":{"started_at":"09:00","ended_at":"11:00"},"rows":[{"id":"r1","time":"09:30","action":"pickup"}]}`)
	f, _, err := BuildExport(dir, time.UTC)
	if err != nil || len(f.Sessions) != 2 {
		t.Fatalf("%v %+v", err, f)
	}
	p, q := f.Sessions[0], f.Sessions[1]
	if p.StartFrom == nil || *p.StartFrom != "first entry" || p.EndFrom == nil || *p.EndFrom != "last entry" {
		t.Errorf("a page with neither: %v %v", p.StartFrom, p.EndFrom)
	}
	if q.StartFrom != nil || q.EndFrom != nil {
		t.Errorf("a page with both says nothing: %v %v", q.StartFrom, q.EndFrom)
	}
}

func TestAnEntryTheScanLeftBlankIsExportedAsBlankWithItsPlaceInTheLog(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "p", `{"status":"reviewed","tax":{"status":"verified"},"date":"2026-10-29","session":{"started_at":"09:00","ended_at":"12:00"},"rows":[
	  {"id":"r1","time":"09:30","action":"pickup","carrier":"roadie"},
	  {"id":"r2","time":"","action":"delivery","odometer":110,"verified":true},
	  {"id":"r3","time":"10:30","action":"","pay_cents":700,"verified":true}]}`)
	f, skipped, err := BuildExport(dir, time.UTC)
	if err != nil || len(skipped) != 0 || len(f.Sessions) != 1 {
		t.Fatalf("%v %v", skipped, err)
	}
	es := f.Sessions[0].Entries
	if len(es) != 3 || !es[1].OccurredAt.IsZero() || es[1].Blank[0] != "time" || es[1].Seq != 2 || es[2].Action != "" || es[2].Blank[0] != "action" {
		t.Errorf("entries %+v", es)
	}
}

func TestAPageWhoseOnlyEntriesHaveNoTimeStillNeedsAStart(t *testing.T) {
	dir := t.TempDir()
	writeDraft(t, dir, "p", `{"status":"reviewed","tax":{"status":"verified"},"date":"2026-10-29","session":{},"rows":[{"id":"r1","time":"","action":"pickup"}]}`)
	if _, skipped, _ := BuildExport(dir, time.UTC); len(skipped) != 1 {
		t.Errorf("skipped %v", skipped)
	}
}
