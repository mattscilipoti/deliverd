// Tests for the -import command: a dry run writes nothing, and -apply imports.

package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"
)

const cliImport = `{"format":"triplog-import/1","sessions":[{"id":"0b5f1f4e-0000-5000-8000-000000000001","started_at":"2026-10-29T15:15:00Z",
"source_ref":"20261029_log","entries":[
 {"id":"0b5f1f4e-0000-5000-8000-000000000002","occurred_at":"2026-10-29T16:18:00Z","action":"pickup","pay_cents":1762,"source":"scan","source_ref":"20261029_log#r2"},
 {"id":"0b5f1f4e-0000-5000-8000-000000000003","occurred_at":"2026-10-29T16:44:00Z","action":"delivery","source":"scan","source_ref":"20261029_log#r3"}]}]}`

func TestRunImportIsADryRunUntilApplied(t *testing.T) {
	st, _ := testStore(t)
	path := t.TempDir() + "/import.json"
	if err := os.WriteFile(path, []byte(cliImport), 0o644); err != nil {
		t.Fatal(err)
	}
	const session = "0b5f1f4e-0000-5000-8000-000000000001"
	var out bytes.Buffer
	if err := runImport(st, path, false, &out); err != nil || !strings.Contains(out.String(), "dry run") || !strings.Contains(out.String(), "2 new") {
		t.Fatalf("dry run: %v\n%s", err, out.String())
	}
	if got, _ := st.Entries(session); len(got) != 0 {
		t.Fatal("a dry run wrote entries")
	}
	out.Reset()
	if err := runImport(st, path, true, &out); err != nil || !strings.Contains(out.String(), "imported 2 new") {
		t.Fatalf("apply: %v\n%s", err, out.String())
	}
	if got, _ := st.Entries(session); len(got) != 2 || !got[0].OccurredAt.Equal(time.Date(2026, 10, 29, 16, 18, 0, 0, time.UTC)) {
		t.Errorf("entries = %+v", got)
	}
}

func TestWhereSaysWhatIsInTheDataDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir+"/scanin/scans", 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a.pdf", "b.pdf", "notes.txt"} {
		if err := os.WriteFile(dir+"/scanin/scans/"+n, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	printWhere(&out, dir, dir+"/triplog.db", false)
	got := out.String()
	for _, want := range []string{dir + " (exists)", dir + "/triplog.db (not there yet)", "2 pdf files"} {
		if !strings.Contains(got, want) {
			t.Errorf("-where is missing %q:\n%s", want, got)
		}
	}
}

func TestWhereMarksADevDatabase(t *testing.T) {
	var out bytes.Buffer
	printWhere(&out, "/dev/data", "/dev/data/triplog.db", true)
	if !strings.Contains(out.String(), "DEV") || !strings.Contains(out.String(), "/dev/data/triplog.db") || !strings.Contains(out.String(), "/dev/data/scanin/scans") {
		t.Errorf("-where in dev mode:\n%s", out.String())
	}
}
