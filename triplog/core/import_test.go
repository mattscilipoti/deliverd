// Tests for importing reviewed sessions: the dry run, applying, re-importing, corrections and errors.

package core

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	impSession = "0b5f1f4e-0000-5000-8000-000000000001"
	impPickup  = "0b5f1f4e-0000-5000-8000-000000000002"
	impDeliver = "0b5f1f4e-0000-5000-8000-000000000003"
)

func importJSON(pay int, action string) string {
	return `{"format":"triplog-import/1","sessions":[{"id":"` + impSession + `","started_at":"2026-10-29T15:15:00.000Z",
	"ended_at":"2026-10-30T02:24:00.000Z","start_odometer":259291,"end_odometer":259530,"source_ref":"20261029_log","entries":[
	{"id":"` + impPickup + `","occurred_at":"2026-10-29T16:18:00.000Z","odometer":259303,"action":"pickup","carrier":"roadie","vendor":"Omaha",
	 "pay_cents":` + string(rune('0'+pay/1000)) + `762,"source":"scan","source_ref":"20261029_log#r2","read_confidence":70},
	{"id":"` + impDeliver + `","occurred_at":"2026-10-29T16:44:00.000Z","odometer":259327,"action":"` + action + `","expense_cents":300,
	 "expense_kind":"toll","follow_up":"receipt","gap_kind":"worked","source":"scan","source_ref":"20261029_log#r3","read_confidence":65}]}]}`
}

func readImportString(t *testing.T, s string) ImportFile {
	t.Helper()
	f, err := ReadImport(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestImportDryRunWritesNothingAndApplyDoes(t *testing.T) {
	st, _ := testStore(t)
	f := readImportString(t, importJSON(1000, "delivery"))
	p, err := PlanImport(st, f)
	if err != nil || p.Count("new") != 2 || p.Count("changed") != 0 || len(p.Errors) != 0 {
		t.Fatalf("plan = %+v, %v", p, err)
	}
	if got, _ := st.Entries(impSession); len(got) != 0 {
		t.Fatalf("planning wrote %d entries", len(got))
	}
	if err := ApplyImport(st, f, p); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Entries(impSession)
	if len(got) != 2 || got[1].ExpenseKind == nil || *got[1].ExpenseKind != "toll" || *got[1].FollowUp != "receipt" ||
		got[1].GapKind == nil || *got[1].GapKind != "worked" || *got[0].ReadConfidence != 70 || *got[0].SourceRef != "20261029_log#r2" {
		t.Errorf("stored entries = %+v", got)
	}
}

func TestImportingTheSameFileAgainChangesNothing(t *testing.T) {
	st, _ := testStore(t)
	f := readImportString(t, importJSON(1000, "delivery"))
	p, _ := PlanImport(st, f)
	if err := ApplyImport(st, f, p); err != nil {
		t.Fatal(err)
	}
	p, _ = PlanImport(st, f)
	if p.Count("same") != 2 || p.Count("new") != 0 || p.Count("changed") != 0 {
		t.Errorf("second plan = %+v", p.Changes)
	}
}

func TestACorrectedRowIsUpdatedInPlaceAndNamesTheFieldsChanged(t *testing.T) {
	st, _ := testStore(t)
	f := readImportString(t, importJSON(1000, "delivery"))
	p, _ := PlanImport(st, f)
	ApplyImport(st, f, p)
	f2 := readImportString(t, importJSON(1000, "cancel"))
	p, _ = PlanImport(st, f2)
	if p.Count("changed") != 1 || p.Count("same") != 1 {
		t.Fatalf("plan = %+v", p.Changes)
	}
	for _, c := range p.Changes {
		if c.Kind == "changed" && (len(c.Fields) != 1 || c.Fields[0] != "action") {
			t.Errorf("changed fields = %v, want just action", c.Fields)
		}
	}
	ApplyImport(st, f2, p)
	if got, _ := st.Entries(impSession); len(got) != 2 || got[1].Action != "cancel" {
		t.Errorf("entries = %+v", got)
	}
}

func TestAFileWithAnErrorImportsNothing(t *testing.T) {
	st, _ := testStore(t)
	f := readImportString(t, importJSON(1000, "teleport"))
	p, err := PlanImport(st, f)
	if err != nil || len(p.Errors) != 1 || !strings.Contains(p.Errors[0], "20261029_log#r3") || !strings.Contains(p.Errors[0], "action") {
		t.Fatalf("plan errors = %v, %v", p.Errors, err)
	}
	if err := ApplyImport(st, f, p); err == nil {
		t.Error("applied a plan with errors")
	}
	if got, _ := st.Entries(impSession); len(got) != 0 {
		t.Errorf("a refused import wrote %d entries", len(got))
	}
}

func TestStoredEntriesTheFileDroppedAreKeptAndReported(t *testing.T) {
	st, _ := testStore(t)
	f := readImportString(t, importJSON(1000, "delivery"))
	p, _ := PlanImport(st, f)
	ApplyImport(st, f, p)
	f.Sessions[0].Entries = f.Sessions[0].Entries[:1] // the delivery was deleted in review
	p, _ = PlanImport(st, f)
	if len(p.Missing) != 1 || p.Missing[0].ID != impDeliver || !strings.Contains(p.Report(), "kept") {
		t.Errorf("missing = %+v\n%s", p.Missing, p.Report())
	}
	ApplyImport(st, f, p)
	if got, _ := st.Entries(impSession); len(got) != 2 {
		t.Errorf("a dropped entry was deleted: %d left", len(got))
	}
}

func TestReadImportRefusesAnotherFormatAndUnknownFields(t *testing.T) {
	for name, src := range map[string]string{
		"format":  `{"format":"other/9","sessions":[]}`,
		"unknown": `{"format":"triplog-import/1","sessions":[],"extra":1}`,
		"entry":   `{"format":"triplog-import/1","sessions":[{"id":"x","entries":[{"mystery":1}]}]}`,
	} {
		if _, err := ReadImport(strings.NewReader(src)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestImportCarriesTheTaxRecordAndRejectsABadOne(t *testing.T) {
	st, _ := testStore(t)
	body := strings.Replace(importJSON(1000, "delivery"), `"source_ref":"20261029_log","entries"`,
		`"source_ref":"20261029_log","tax":{"start_place":"home","end_place":"work area","categories":{"to_work":"commute"},"verified_at":"2026-11-19T15:00:00Z"},"entries"`, 1)
	f := readImportString(t, body)
	p, err := PlanImport(st, f)
	if err != nil || p.TaxSessions != 1 || len(p.Errors) != 0 {
		t.Fatalf("plan = %+v, %v", p, err)
	}
	if err := ApplyImport(st, f, p); err != nil {
		t.Fatal(err)
	}
	ended, err := st.EndedSessions()
	if err != nil || len(ended) != 1 || ended[0].Tax == nil || ended[0].Tax.Categories["to_work"] != "commute" ||
		ended[0].Tax.EndPlace != "work area" || ended[0].Tax.VerifiedAt == nil {
		t.Fatalf("stored session = %+v, %v", ended, err)
	}
	bad := readImportString(t, strings.Replace(body, `"to_work":"commute"`, `"to_work":"fun"`, 1))
	if p, _ := PlanImport(st, bad); len(p.Errors) != 1 {
		t.Errorf("a class outside commute/business/personal should be an error: %+v", p.Errors)
	}
}

func TestAnImportedShiftKeepsWhereItsStartAndEndCameFromAndRefusesOtherValues(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id := NewID()
	end := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	f := ImportFile{Format: ImportFormat, Sessions: []ImportSession{{ID: id, StartedAt: time.Date(2026, 10, 29, 9, 0, 0, 0, time.UTC), EndedAt: &end, SourceRef: "p",
		StartFrom: aS(FromFirstEntry), EndFrom: aS(FromLastEntry)}}}
	plan, err := PlanImport(st, f)
	if err != nil || len(plan.Errors) != 0 {
		t.Fatalf("%v %v", err, plan.Errors)
	}
	if err := ApplyImport(st, f, plan); err != nil {
		t.Fatal(err)
	}
	ended, _ := st.EndedSessions()
	if len(ended) != 1 || ended[0].StartFrom == nil || *ended[0].StartFrom != FromFirstEntry || ended[0].EndFrom == nil || *ended[0].EndFrom != FromLastEntry {
		t.Errorf("stored = %+v", ended)
	}
	f.Sessions[0].EndFrom = aS("somewhere")
	if plan, _ := PlanImport(st, f); len(plan.Errors) == 0 {
		t.Error("an unknown end_from should be refused")
	}
}
