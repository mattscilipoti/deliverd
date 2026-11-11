// Tests for importing reviewed sessions: the dry run, applying, re-importing, corrections and errors.

package main

import (
	"bytes"
	"os"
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

func readImportString(t *testing.T, s string) importFile {
	t.Helper()
	f, err := ReadImport(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestImportDryRunWritesNothingAndApplyDoes(t *testing.T) {
	st, _ := testStore(t)
	f := readImportString(t, importJSON(1000, "deliver"))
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
	f := readImportString(t, importJSON(1000, "deliver"))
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
	f := readImportString(t, importJSON(1000, "deliver"))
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
	f := readImportString(t, importJSON(1000, "deliver"))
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

func TestRunImportIsADryRunUntilApplied(t *testing.T) {
	st, _ := testStore(t)
	path := t.TempDir() + "/import.json"
	if err := writeFile(path, importJSON(1000, "deliver")); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runImport(st, path, false, &out); err != nil || !strings.Contains(out.String(), "dry run") || !strings.Contains(out.String(), "2 new") {
		t.Fatalf("dry run: %v\n%s", err, out.String())
	}
	if got, _ := st.Entries(impSession); len(got) != 0 {
		t.Fatal("a dry run wrote entries")
	}
	out.Reset()
	if err := runImport(st, path, true, &out); err != nil || !strings.Contains(out.String(), "imported 2 new") {
		t.Fatalf("apply: %v\n%s", err, out.String())
	}
	if got, _ := st.Entries(impSession); len(got) != 2 || !got[0].OccurredAt.Equal(time.Date(2026, 10, 29, 16, 18, 0, 0, time.UTC)) {
		t.Errorf("entries = %+v", got)
	}
}

func writeFile(path, s string) error { return os.WriteFile(path, []byte(s), 0o644) }
