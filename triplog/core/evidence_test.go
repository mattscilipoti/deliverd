// Tests for the chain of evidence: scans registered by hash, and a log that shows when it was tampered with.

package core

import (
	"strings"
	"testing"
)

func TestEvidenceChainVerifiesWhenUntouched(t *testing.T) {
	s, _ := testStore(t)
	if n, err := s.VerifyEvidence(); err != nil || n != 0 {
		t.Fatalf("empty log: %d, %v", n, err)
	}
	for i, kind := range []string{EvRowRead, EvRowChanged, EvRowVerified} {
		if err := s.AppendEvidence(kind, "20261029_log#r"+string(rune('2'+i)), map[string]any{"field": "time", "from": "12:18", "to": "12:10"}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.VerifyEvidence()
	if err != nil || n != 3 {
		t.Fatalf("verify = %d, %v; want 3 entries and no error", n, err)
	}
	all, _ := s.Evidence()
	if all[0].PrevHash != "" || all[1].PrevHash != all[0].Hash || all[2].PrevHash != all[1].Hash || all[0].Program != "tui" {
		t.Errorf("entries are not chained: %+v", all)
	}
}

func TestEvidenceChainShowsAChangedRemovedOrReorderedEntry(t *testing.T) {
	for name, tamper := range map[string]string{
		"changed":   `UPDATE evidence SET detail = '{"to":"09:99"}' WHERE seq = 2`,
		"removed":   `DELETE FROM evidence WHERE seq = 2`,
		"reordered": `UPDATE evidence SET seq = 99 WHERE seq = 2`,
	} {
		s, _ := testStore(t)
		for i := 0; i < 3; i++ {
			if err := s.AppendEvidence(EvRowChanged, "x", map[string]any{"n": i}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.db.Exec(tamper); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := s.VerifyEvidence(); err == nil {
			t.Errorf("%s: the tampering was not noticed", name)
		}
	}
}

func TestRegisteringAScanRecordsItsHashOnceAndLogsIt(t *testing.T) {
	s, _ := testStore(t)
	data := []byte("%PDF-1.4 a scanned page")
	doc, added, err := s.RegisterDocument("20261029_log.pdf", "scans/20261029_log.pdf", data)
	if err != nil || !added || len(doc.SHA256) != 64 || doc.Bytes != len(data) {
		t.Fatalf("first register: %+v added=%v err=%v", doc, added, err)
	}
	again, added, err := s.RegisterDocument("copy-of-it.pdf", "scans/copy-of-it.pdf", data)
	if err != nil || added || again.SHA256 != doc.SHA256 || again.Name != "20261029_log.pdf" {
		t.Errorf("the same bytes under another name must return the first record: %+v added=%v err=%v", again, added, err)
	}
	if _, added, _ := s.RegisterDocument("other.pdf", "scans/other.pdf", []byte("different page")); !added {
		t.Error("a different scan should be registered")
	}
	docs, _ := s.Documents()
	if len(docs) != 2 {
		t.Fatalf("documents = %+v", docs)
	}
	all, _ := s.Evidence()
	if len(all) != 2 || all[0].Kind != EvDocumentImported || all[0].Subject != doc.SHA256 || !strings.Contains(all[0].Detail, "20261029_log.pdf") {
		t.Errorf("each import is logged once: %+v", all)
	}
	if _, err := s.VerifyEvidence(); err != nil {
		t.Error(err)
	}
}

func TestTwoProgramsAppendOneChain(t *testing.T) {
	a, b := openTwo(t)
	for i := 0; i < 6; i++ {
		w := a
		if i%2 == 1 {
			w = b
		}
		if err := w.AppendEvidence(EvRowRead, "r", map[string]any{"i": i}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := a.VerifyEvidence()
	if err != nil || n != 6 {
		t.Fatalf("verify = %d, %v", n, err)
	}
	all, _ := a.Evidence()
	if all[0].Program != "tui" || all[1].Program != "daybook" {
		t.Errorf("the log records who wrote each entry: %s, %s", all[0].Program, all[1].Program)
	}
}
