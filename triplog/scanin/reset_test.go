package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func resetFixture(t *testing.T, dev bool) paths {
	t.Helper()
	dir := t.TempDir()
	p := paths{dev: dev, dir: dir, db: filepath.Join(dir, "triplog.db"), scans: filepath.Join(dir, "scans"),
		drafts: filepath.Join(dir, "scanin", "drafts"), pages: filepath.Join(dir, "cache", "pages"), export: filepath.Join(dir, "export", "import.json")}
	for _, f := range []string{p.db, p.db + "-wal", p.db + "-shm", filepath.Join(p.scans, "20261029_log.pdf"), filepath.Join(p.drafts, "20261029_log.json"),
		filepath.Join(p.pages, "20261029_log-1.png"), p.export} {
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte("x"), 0o644)
	}
	return p
}

func TestResetDeletesTheDatabaseDraftsAndCacheButKeepsTheScans(t *testing.T) {
	p := resetFixture(t, true)
	var out strings.Builder
	if err := runReset(p, strings.NewReader(""), &out, true, false); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{p.db, p.db + "-wal", p.db + "-shm", filepath.Join(p.drafts, "20261029_log.json"), filepath.Join(p.pages, "20261029_log-1.png"), p.export} {
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%s should be gone", gone)
		}
	}
	if _, err := os.Stat(filepath.Join(p.scans, "20261029_log.pdf")); err != nil {
		t.Error("the scanned originals must be kept")
	}
}

func TestResetRefusesRealDataAndNeedsAConfirmation(t *testing.T) {
	if err := runReset(resetFixture(t, false), strings.NewReader("y\n"), &strings.Builder{}, true, true); err == nil {
		t.Error("real data must not be reset")
	}
	p := resetFixture(t, true)
	if err := runReset(p, strings.NewReader(""), &strings.Builder{}, false, false); err == nil {
		t.Error("with no terminal and no -yes it must refuse")
	}
	if err := runReset(p, strings.NewReader("n\n"), &strings.Builder{}, false, true); err == nil {
		t.Error("an answer of no must delete nothing")
	}
	if _, err := os.Stat(p.db); err != nil {
		t.Error("nothing should have been deleted")
	}
	if err := runReset(p, strings.NewReader("y\n"), &strings.Builder{}, false, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.db); err == nil {
		t.Error("an answer of yes should delete")
	}
}

func TestResetNeverDeletesOutsideTheDataDirectory(t *testing.T) {
	p := resetFixture(t, true)
	p.drafts = t.TempDir() // somewhere else entirely
	os.WriteFile(filepath.Join(p.drafts, "keep.json"), []byte("x"), 0o644)
	if err := runReset(p, strings.NewReader(""), &strings.Builder{}, true, false); err == nil {
		t.Fatal("a folder outside the data directory must be refused")
	}
	if _, err := os.Stat(filepath.Join(p.drafts, "keep.json")); err != nil {
		t.Error("the outside file must survive")
	}
}
