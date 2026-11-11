// Tests for registering scans as evidence on import, and for scanin verify.

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"triplog/core"
)

// withDataDir points scanin at an empty data directory with an open database, and restores the globals.
func withDataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	oldP, oldE := P, evidence
	var err error
	if P, err = resolvePaths(dir, false); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(P.scans, 0o755); err != nil {
		t.Fatal(err)
	}
	if evidence, err = core.OpenSQLiteAs(P.db, "scanin"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { evidence.Close(); P, evidence = oldP, oldE })
	return dir
}

func putScan(t *testing.T, name string, rows []byte) string {
	t.Helper()
	p := filepath.Join(P.scans, name)
	if err := os.WriteFile(p, fakePDF(4, 2, rows), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestIngestRegistersEachScanOnceAndVerifyPasses(t *testing.T) {
	dir := withDataDir(t)
	putScan(t, "20261029_log.pdf", []byte{0xE4, 0x1B})
	if !ingestAll(globScans()) {
		t.Fatal("ingest failed")
	}
	if !ingestAll(globScans()) {
		t.Fatal("a second ingest failed")
	}
	docs, _ := evidence.Documents()
	log, _ := evidence.Evidence()
	if len(docs) != 1 || len(log) != 1 || log[0].Kind != core.EvDocumentImported || log[0].Program != "scanin" {
		t.Fatalf("documents %+v, evidence %+v; want one of each however often it is ingested", docs, log)
	}
	if docs[0].RelPath != filepath.Join("scans", "20261029_log.pdf") {
		t.Errorf("registered path %q is not relative to the data directory", docs[0].RelPath)
	}
	var out bytes.Buffer
	if err := runVerify(evidence, dir, P.scans, &out); err != nil || !strings.Contains(out.String(), "chain intact") || !strings.Contains(out.String(), "ok: scans") {
		t.Errorf("verify = %v\n%s", err, out.String())
	}
}

func TestVerifyReportsAChangedMissingOrUnregisteredScan(t *testing.T) {
	dir := withDataDir(t)
	a := putScan(t, "a.pdf", []byte{0xE4, 0x1B})
	b := putScan(t, "b.pdf", []byte{0x00, 0xFF})
	if !ingestAll(globScans()) {
		t.Fatal("ingest failed")
	}
	if err := os.WriteFile(a, fakePDF(4, 2, []byte{0xAA, 0x55}), 0o644); err != nil { // someone edits a registered scan
		t.Fatal(err)
	}
	if err := os.Remove(b); err != nil { // and another goes missing
		t.Fatal(err)
	}
	putScan(t, "c.pdf", []byte{0x11, 0x22}) // and one was never ingested
	var out bytes.Buffer
	err := runVerify(evidence, dir, P.scans, &out)
	if err == nil {
		t.Fatal("verify passed with a changed, a missing and an unregistered scan")
	}
	for _, want := range []string{"CHANGED: scans/a.pdf", "MISSING: scans/b.pdf", "NOT REGISTERED", "c.pdf", "3 problems"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("verify output is missing %q:\n%s", want, out.String())
		}
	}
}

func TestADifferentScanUnderAnIngestedNameIsRefusedAndNotRegistered(t *testing.T) {
	withDataDir(t)
	putScan(t, "20261029_log.pdf", []byte{0xE4, 0x1B})
	if !ingestAll(globScans()) {
		t.Fatal("ingest failed")
	}
	putScan(t, "20261029_log.pdf", []byte{0x00, 0xFF}) // same name, different page
	if ingestAll(globScans()) {
		t.Error("a different scan under an ingested name was accepted")
	}
	if docs, _ := evidence.Documents(); len(docs) != 1 {
		t.Errorf("%d documents registered; the refused scan must not be among them", len(docs))
	}
}

func TestDevKeepsItsOwnDatabaseAndDraftsButReadsTheRealScans(t *testing.T) {
	real := t.TempDir()
	p, err := resolvePaths(real, true)
	if err != nil {
		t.Fatal(err)
	}
	if p.scans != core.ScansDir(real) {
		t.Errorf("dev scans = %q, want the real scans folder %q", p.scans, core.ScansDir(real))
	}
	for name, got := range map[string]string{"db": p.db, "drafts": p.drafts, "pages": p.pages, "export": p.export} {
		if !strings.HasPrefix(got, core.DevDir(real)) {
			t.Errorf("dev %s = %q, want it inside %s", name, got, core.DevDir(real))
		}
	}
	prod, _ := resolvePaths(real, false)
	if prod.db == p.db || prod.drafts == p.drafts {
		t.Error("dev and real must not share a database or drafts")
	}
}
