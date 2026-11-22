package main

import (
	"os"
	"path/filepath"
	"testing"

	"triplog/core"
)

func TestListFiles(t *testing.T) {
	d := t.TempDir()
	scans, pages, drafts := filepath.Join(d, "s"), filepath.Join(d, "p"), filepath.Join(d, "d")
	for _, x := range []string{scans, pages, drafts} {
		os.MkdirAll(x, 0o755)
	}
	w := func(p, s string) { os.WriteFile(p, []byte(s), 0o644) }
	w(filepath.Join(scans, "a_log.pdf"), "A")  // registered, cached, drafted
	w(filepath.Join(scans, "b_log.pdf"), "B")  // nothing yet
	w(filepath.Join(scans, "c_log.pdf"), "C2") // cache made from other bytes
	w(filepath.Join(pages, "a_log.json"), `{"sha256":"`+sha([]byte("A"))+`"}`)
	w(filepath.Join(pages, "a_log.png"), "x")
	w(filepath.Join(pages, "c_log.json"), `{"sha256":"`+sha([]byte("C"))+`"}`)
	w(filepath.Join(pages, "c_log.png"), "x")
	w(filepath.Join(pages, "z_log.json"), `{"sha256":"zz"}`) // scan gone
	w(filepath.Join(drafts, "a_log.json"), `{"status":"reviewed"}`)
	docs := []core.Document{{Name: "a_log.pdf", SHA256: sha([]byte("A"))}, {Name: "y_log.pdf", SHA256: "q"}}

	got := map[string]FileRow{}
	for _, r := range listFiles(scans, pages, drafts, docs) {
		got[r.Name] = r
	}
	want := map[string]FileRow{
		"a_log": {"a_log", true, "yes", "yes", "reviewed"},
		"b_log": {"b_log", true, "no", "no", "no"},
		"c_log": {"c_log", true, "no", "STALE", "no"},
		"y_log": {"y_log", false, "MISSING", "no", "no"},
		"z_log": {"z_log", false, "no", "orphan", "no"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows: %v", len(got), got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %+v want %+v", k, got[k], v)
		}
	}
}
