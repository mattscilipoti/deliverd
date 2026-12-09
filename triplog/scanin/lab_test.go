// Tests for the reader lab: it makes its own directories, copies and never overwrites, never touches the
// database or the import drafts, scores readers per field, and its review server imports nothing.

package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func labTestPaths(t *testing.T) paths {
	t.Helper()
	d := t.TempDir()
	return paths{dev: true, dir: d, db: filepath.Join(d, "triplog.db"), scans: filepath.Join(d, "scanin", "scans"),
		drafts: filepath.Join(d, "scanin", "drafts"), pages: filepath.Join(d, "scanin", "cache", "pages")}
}

func TestLabInitCopiesScansAndReferenceDraftsAndTouchesNothingElse(t *testing.T) {
	p := labTestPaths(t)
	if err := os.MkdirAll(p.drafts, 0o755); err != nil {
		t.Fatal(err)
	}
	pdf := filepath.Join(t.TempDir(), "20261029_log.pdf")
	os.WriteFile(pdf, fakePDF(4, 2, []byte{0xE4, 0x1B}), 0o644)
	draft := `{"page":"20261029_log","rows":[{"id":"r1","time":"09:00","odometer":100,"action":"home"}]}`
	os.WriteFile(filepath.Join(p.drafts, "20261029_log.json"), []byte(draft), 0o644)
	var out bytes.Buffer
	if err := runLab(p, []string{"init", pdf}, &out); err != nil {
		t.Fatal(err)
	}
	l := labPathsOf(p)
	for _, f := range []string{filepath.Join(l.scans, "20261029_log.pdf"), filepath.Join(l.pages, "20261029_log.png"), filepath.Join(l.reference, "20261029_log.json")} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	ref, _ := readJSONObj(filepath.Join(l.reference, "20261029_log.json"))
	if r, _ := ref["reference"].(obj); r == nil || r["by"] != "claude" || r["reviewed"] != false {
		t.Errorf("reference stanza = %v", ref["reference"])
	}
	// the import side is untouched: no database, the draft as it was, no import page cache
	if _, err := os.Stat(p.db); err == nil {
		t.Error("the lab created the database")
	}
	if b, _ := os.ReadFile(filepath.Join(p.drafts, "20261029_log.json")); string(b) != draft {
		t.Error("the import draft changed")
	}
	if _, err := os.Stat(p.pages); err == nil {
		t.Error("the lab wrote the import's page cache")
	}
	// a second init keeps what a person has corrected
	os.WriteFile(filepath.Join(l.reference, "20261029_log.json"), []byte(`{"rows":[],"corrected":true}`), 0o644)
	out.Reset()
	if err := runLab(p, []string{"init", pdf}, &out); err != nil || !strings.Contains(out.String(), "kept") {
		t.Fatalf("second init: %v %s", err, out.String())
	}
	if b, _ := os.ReadFile(filepath.Join(l.reference, "20261029_log.json")); !strings.Contains(string(b), "corrected") {
		t.Error("init overwrote a corrected reference draft")
	}
}

func labRow(time string, odo float64, action string, extra obj) obj {
	r := obj{"time": time, "odometer": odo, "action": action}
	for k, v := range extra {
		r[k] = v
	}
	return r
}

func TestScoreCountsFieldsMissedInventedAndFlaggedDoubts(t *testing.T) {
	ref := []obj{
		labRow("09:00", 100, "home", nil),
		labRow("09:40", 112, "pickup", obj{"vendor": "Corner Deli", "pay_cents": 1840.0}),
		labRow("10:05", 118, "delivery", nil),
		labRow("10:30", 125, "pickup", obj{"pay_cents": 925.0}),
	}
	got := []obj{
		labRow("09:00", 100, "home", nil),
		labRow("09:40", 117, "pickup", obj{"vendor": "corner deli", "pay_cents": 1840.0, "doubt": []any{"odometer"}}), // wrong, flagged
		// the 10:05 delivery is missed
		labRow("10:30", 125, "pickup", obj{"pay_cents": 825.0}), // wrong, not flagged
		labRow("23:00", 999, "gas", nil),                        // invented
	}
	sc := newScore()
	sc.add(ref, got)
	if sc.refRows != 4 || sc.matched != 3 || sc.missed != 1 || sc.invented != 1 {
		t.Errorf("rows: %+v", sc)
	}
	if sc.exactRows != 1 {
		t.Errorf("exact rows = %d, want 1 (only the first)", sc.exactRows)
	}
	if o := sc.field["odometer"]; o.written != 3 || o.right != 2 {
		t.Errorf("odometer %+v", o)
	}
	if v := sc.field["vendor"]; v.written != 1 || v.right != 1 {
		t.Errorf("vendor compares ignoring case: %+v", v)
	}
	if sc.wrong != 2 || sc.flagged != 1 {
		t.Errorf("wrong %d flagged %d, want 2 and 1", sc.wrong, sc.flagged)
	}
}

func TestAMissedRowDoesNotShiftTheRowsAfterIt(t *testing.T) {
	ref := []obj{labRow("09:00", 100, "home", nil), labRow("09:10", 101, "pickup", nil), labRow("09:20", 102, "delivery", nil), labRow("09:30", 103, "delivery", nil)}
	got := []obj{labRow("09:00", 100, "home", nil), labRow("09:30", 103, "delivery", nil)}
	sc := newScore()
	sc.add(ref, got)
	if sc.matched != 2 || sc.missed != 2 || sc.exactRows != 2 || sc.invented != 0 {
		t.Errorf("%+v", sc)
	}
}

func TestLabScoreReportsEachReaderAndSeparatesUnreviewedReferences(t *testing.T) {
	p := labTestPaths(t)
	l := labPathsOf(p)
	for _, d := range []string{l.reference, filepath.Join(l.readers, "r1", "drafts")} {
		os.MkdirAll(d, 0o755)
	}
	doc := `{"reference":{"by":"claude","reviewed":false},"rows":[{"time":"09:00","odometer":100,"action":"home"}]}`
	os.WriteFile(filepath.Join(l.reference, "20261029_log.json"), []byte(doc), 0o644)
	os.WriteFile(filepath.Join(l.readers, "r1", "drafts", "20261029_log.json"), []byte(`{"rows":[{"time":"09:00","odometer":100,"action":"home"}]}`), 0o644)
	var out bytes.Buffer
	if err := runLab(p, []string{"score"}, &out); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	for _, want := range []string{"reader r1", "UNREVIEWED references", "every field right 100%"} {
		if !strings.Contains(s, want) {
			t.Errorf("score output is missing %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "against reviewed references") {
		t.Errorf("no reviewed reference exists:\n%s", s)
	}
	if m, _ := filepath.Glob(filepath.Join(l.reports, "score-*.txt")); len(m) != 1 {
		t.Errorf("reports: %v", m)
	}
	if _, err := os.Stat(p.db); err == nil {
		t.Error("scoring created the database")
	}
}

func TestTheLabServerImportsNothingAndSaysItIsTheLab(t *testing.T) {
	s := &Server{Lab: true, Drafts: t.TempDir(), Pages: t.TempDir(), Scans: t.TempDir()}
	h := s.Handler()
	for _, c := range [][2]string{{"POST", "/api/pages/20261029_log/import"}, {"POST", "/api/rescan"}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c[0], c[1], nil))
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s = %d, want 403 in the lab", c[0], c[1], w.Code)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/mode", nil))
	if !strings.Contains(w.Body.String(), `"lab":true`) {
		t.Errorf("mode = %s", w.Body.String())
	}
}

func TestTheFileListSaysWhetherEachFileIsReviewedOrAwaiting(t *testing.T) {
	pages, drafts := t.TempDir(), t.TempDir()
	for name, draft := range map[string]string{
		"20261029_log": `{"reference":{"by":"claude","reviewed":true},"rows":[]}`,
		"20261102_log": `{"reference":{"by":"claude","reviewed":false},"rows":[]}`,
	} {
		os.WriteFile(filepath.Join(pages, name+".json"), []byte(`{"w":1,"h":1}`), 0o644)
		os.WriteFile(filepath.Join(drafts, name+".json"), []byte(draft), 0o644)
	}
	h := (&Server{Lab: true, Drafts: drafts, Pages: pages, Scans: t.TempDir()}).Handler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/pages", nil))
	var list []obj
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list) != 2 {
		t.Fatalf("%v %s", err, w.Body.String())
	}
	got := map[string]string{}
	for _, p := range list {
		got[p["name"].(string)] = p["state"].(string)
	}
	if got["20261029_log"] != "reviewed" || got["20261102_log"] != "awaiting review" {
		t.Errorf("states %v", got)
	}
}

func TestAReferenceSetAsideIsLeftOutOfTheScore(t *testing.T) {
	p := labTestPaths(t)
	l := labPathsOf(p)
	for _, d := range []string{l.reference, filepath.Join(l.readers, "r1", "drafts")} {
		os.MkdirAll(d, 0o755)
	}
	doc := `{"reference":{"by":"claude","reviewed":true,"exclude_from_score":"messy log"},"rows":[{"time":"09:00","odometer":100,"action":"home"}]}`
	os.WriteFile(filepath.Join(l.reference, "20261104_log.json"), []byte(doc), 0o644)
	os.WriteFile(filepath.Join(l.readers, "r1", "drafts", "20261104_log.json"), []byte(`{"rows":[{"time":"09:00","odometer":100,"action":"home"}]}`), 0o644)
	var out bytes.Buffer
	if err := runLab(p, []string{"score"}, &out); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if !strings.Contains(s, "left out, 20261104_log: messy log") || strings.Contains(s, "against reviewed references") {
		t.Errorf("a set-aside reference must be named and not scored:\n%s", s)
	}
}
