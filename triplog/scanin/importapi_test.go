package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func importServer(t *testing.T, draft string) (*httptest.Server, *Server) {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "drafts"), 0o755)
	os.WriteFile(filepath.Join(dir, "drafts", "p1.json"), []byte(draft), 0o644)
	st, err := openForTest(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := &Server{Scans: filepath.Join(dir, "scans"), Pages: filepath.Join(dir, "pages"), Drafts: filepath.Join(dir, "drafts"), Store: st}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return srv, s
}

func call(t *testing.T, method, url string) (int, obj) {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := obj{}
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

const importable = `{"date":"2026-10-29","session":{"started_at":"09:00","start_odometer":100,"ended_at":"12:00","end_odometer":130},
"tax":{"status":"verified","start_place":"home","end_place":"home","category":{"to_work":"commute"},"auto":["to_work"]},
"rows":[{"id":"r1","time":"09:30","odometer":105,"action":"pickup","carrier":"roadie","confidence":50},
        {"id":"r2","time":"10:00","odometer":110,"action":"deliver","carrier":"roadie","pay_cents":800}]}`

func TestImportDoesNotWaitForTaxAndStoresTheRestWithItsQuestions(t *testing.T) {
	srv, s := importServer(t, strings.Replace(importable, `"status":"verified"`, `"status":"open"`, 1))
	code, st := call(t, "GET", srv.URL+"/api/pages/p1/import")
	if code != 200 || st["ready"] != true || st["new"].(float64) != 2 || st["check"].(map[string]any)["tax_verified"] != false {
		t.Fatalf("page with unverified tax: %d %+v", code, st)
	}

	srv, s = importServer(t, importable)
	code, st = call(t, "GET", srv.URL+"/api/pages/p1/import")
	if code != 200 || st["ready"] != true || st["new"].(float64) != 2 {
		t.Fatalf("preview: %d %+v", code, st)
	}
	if ended, _ := s.Store.EndedSessions(); len(ended) != 0 {
		t.Fatal("the preview wrote")
	}
	if code, st = call(t, "POST", srv.URL+"/api/pages/p1/import"); code != 200 || st["new"].(float64) != 2 {
		t.Fatalf("import: %d %+v", code, st)
	}
	ended, _ := s.Store.EndedSessions()
	if len(ended) != 1 || ended[0].Tax == nil || ended[0].Tax.Categories["to_work"] != "commute" {
		t.Fatalf("session = %+v", ended)
	}
	es, _ := s.Store.Entries(ended[0].ID)
	if len(es) != 2 || es[0].FollowUp == nil || !strings.Contains(*es[0].FollowUp, "low confidence") || es[1].PayCents != 800 {
		t.Errorf("entries = %+v", es)
	}
	// Importing again changes nothing, and the log of evidence records both imports.
	if _, st = call(t, "POST", srv.URL+"/api/pages/p1/import"); st["new"].(float64) != 0 || st["same"].(float64) != 2 {
		t.Errorf("second import = %+v", st)
	}
	log, _ := s.Store.Evidence()
	n := 0
	for _, e := range log {
		if e.Kind == "import" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d import entries in the evidence log, want 2", n)
	}
	if _, err := s.Store.VerifyEvidence(); err != nil {
		t.Errorf("chain: %v", err)
	}
}

func TestImportIsBlockedByWhatCannotBeStored(t *testing.T) {
	srv, _ := importServer(t, strings.Replace(importable, `"action":"deliver"`, `"action":""`, 1))
	_, st := call(t, "GET", srv.URL+"/api/pages/p1/import")
	chk := st["check"].(map[string]any)
	if st["ready"] != false || len(chk["blocking"].([]any)) != 1 {
		t.Errorf("status = %+v", st)
	}
}

func TestSavingRecordsAPersonsCorrectionsInTheChainOfEvidence(t *testing.T) {
	srv, s := importServer(t, importable)
	var doc obj
	json.Unmarshal([]byte(importable), &doc)
	doc["rows"].([]any)[0].(obj)["odometer"] = 106.0
	doc["rows"].([]any)[0].(obj)["verified"] = true
	raw, _ := json.Marshal(doc)
	req, _ := http.NewRequest("PUT", srv.URL+"/api/pages/p1", strings.NewReader(string(raw)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 204 {
		t.Fatalf("PUT = %v, %v", resp, err)
	}
	log, _ := s.Store.Evidence()
	var kinds []string
	for _, e := range log {
		kinds = append(kinds, e.Kind+" "+e.Subject)
	}
	all := strings.Join(kinds, "|")
	if !strings.Contains(all, "correction p1#r1") || !strings.Contains(all, "verification p1#r1") {
		t.Errorf("evidence = %s", all)
	}
	if _, err := s.Store.VerifyEvidence(); err != nil {
		t.Errorf("chain: %v", err)
	}
}

func TestModeTellsThePageWhetherItIsOnDevData(t *testing.T) {
	srv, s := importServer(t, importable)
	if _, m := call(t, "GET", srv.URL+"/api/mode"); m["dev"] != false {
		t.Errorf("mode = %+v", m)
	}
	s.Dev = true
	if _, m := call(t, "GET", srv.URL+"/api/mode"); m["dev"] != true {
		t.Errorf("mode = %+v", m)
	}
}

func TestDevServesThePageFromDiskSoEditsShowWithoutARestart(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("from disk"), 0o644)
	get := func(s *Server) string {
		srv := httptest.NewServer(s.Handler())
		defer srv.Close()
		r, err := http.Get(srv.URL + "/")
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return string(b)
	}
	if got := get(&Server{Dev: true, WebDir: dir}); got != "from disk" {
		t.Errorf("dev should serve the folder, got %.40q", got)
	}
	if got := get(&Server{Dev: false, WebDir: dir}); got == "from disk" {
		t.Error("real data must use the page built into the program")
	}
}

func TestThePageListCountsOnlyDoubtsAboutReadingTheHandwriting(t *testing.T) {
	srv, s := importServer(t, `{"date":"2026-10-29","session":{"started_at":"09:00"},"rows":[
	 {"id":"r1","time":"09:30","action":"pickup","flags":["toll"]},
	 {"id":"r2","time":"10:00","action":"deliver","doubt":["time"],"doubt_note":"smudged"}]}`)
	os.MkdirAll(s.Pages, 0o755)
	os.WriteFile(filepath.Join(s.Pages, "p1.json"), []byte(`{}`), 0o644)
	resp, err := http.Get(srv.URL + "/api/pages")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var list []map[string]any
	json.NewDecoder(resp.Body).Decode(&list)
	if len(list) != 1 || list[0]["open"].(float64) != 1 {
		t.Errorf("list = %+v: the toll is for analysis, so only the smudged time is an open doubt", list)
	}
}
