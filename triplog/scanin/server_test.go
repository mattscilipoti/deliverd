package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServerRoundTrip(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "pages"), 0o755)
	os.MkdirAll(filepath.Join(dir, "drafts"), 0o755)
	os.WriteFile(filepath.Join(dir, "pages", "p1.json"), []byte(`{"name":"p1"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "drafts", "p1.json"),
		[]byte(`{"status":"draft","mystery":7,"rows":[{"doubt":["time"],"doubt_note":"smudged"}]}`), 0o644)
	srv := httptest.NewServer((&Server{Scans: filepath.Join(dir, "scans"), Pages: filepath.Join(dir, "pages"), Drafts: filepath.Join(dir, "drafts")}).Handler())
	defer srv.Close()

	get := func(path string) (int, string) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := resp.Body.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		return resp.StatusCode, b.String()
	}

	code, body := get("/api/pages/p1")
	var doc obj
	if code != 200 || json.Unmarshal([]byte(body), &doc) != nil || len(doc["checks"].([]any)) != 1 {
		t.Fatalf("GET draft: %d %s", code, body)
	}
	if code, _ := get("/api/pages/..%2Fx"); code != 400 && code != 404 {
		t.Errorf("bad name gave %d", code)
	}
	doc["status"] = "reviewed"
	raw, _ := json.Marshal(doc)
	req, _ := http.NewRequest("PUT", srv.URL+"/api/pages/p1", strings.NewReader(string(raw)))
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 204 {
		t.Fatalf("PUT: %v %v", resp, err)
	}
	saved, _ := os.ReadFile(filepath.Join(dir, "drafts", "p1.json"))
	if !strings.Contains(string(saved), `"mystery": 7`) || !strings.Contains(string(saved), `"reviewed"`) {
		t.Errorf("saved draft lost data: %s", saved)
	}
	_, list := get("/api/pages")
	if !strings.Contains(list, `"open":1`) || !strings.Contains(list, `"reviewed"`) {
		t.Errorf("list %s", list)
	}
	req, _ = http.NewRequest("PUT", srv.URL+"/api/pages/p1", strings.NewReader(`{"nope":1}`))
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != 400 {
		t.Errorf("PUT without rows gave %d", resp.StatusCode)
	}
}

func TestVendors(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "drafts"), 0o755)
	write := func(name, body string) { os.WriteFile(filepath.Join(dir, "drafts", name+".json"), []byte(body), 0o644) }
	write("a", `{"rows":[{"vendor":"CVS ","carrier":"roadie"},{"vendor":"cvs","carrier":"roadie"},
	  {"vendor":"cvs","carrier":"doordash","inferred":["carrier"]},{"vendor":"Tractor"},{"carrier":"roadie"}]}`)
	write("b", `{"rows":[{"vendor":"CVS","carrier":"doordash"}]}`)
	write("skipme", `{"rows":[{"vendor":"CVS","carrier":"other"}]}`)
	srv := httptest.NewServer((&Server{Drafts: filepath.Join(dir, "drafts")}).Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/vendors?exclude=skipme")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got map[string]map[string]int
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["cvs"]["roadie"] != 2 || got["cvs"]["doordash"] != 1 || got["cvs"]["other"] != 0 {
		t.Errorf("vendors = %v", got)
	}
}

func TestNextStartIsTheNextDraftsStartOrNothing(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "drafts"), 0o755)
	write := func(name, body string) { os.WriteFile(filepath.Join(dir, "drafts", name+".json"), []byte(body), 0o644) }
	write("20261029_log", `{"date":"2026-10-29","session":{"started_at":"11:15","start_odometer":259291}}`)
	write("20261102_log", `{"date":"2026-11-02","session":{"started_at":"09:26","start_odometer":259859},"tax":{"start_place":"home"}}`)
	srv := httptest.NewServer((&Server{Drafts: filepath.Join(dir, "drafts")}).Handler())
	defer srv.Close()
	get := func(page string) map[string]any {
		resp, err := http.Get(srv.URL + "/api/next-start?page=" + page)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var m map[string]any
		json.NewDecoder(resp.Body).Decode(&m)
		return m
	}
	m := get("20261029_log")
	if m["page"] != "20261102_log" || m["odometer"] != float64(259859) || m["time"] != "09:26" || m["place"] != "home" || m["date"] != "2026-11-02" {
		t.Errorf("next after 10/29 = %v", m)
	}
	if m := get("20261102_log"); len(m) != 0 {
		t.Errorf("there is no day after the last: %v", m)
	}
	if resp, _ := http.Get(srv.URL + "/api/next-start?page=..%2Fx"); resp.StatusCode != 400 && resp.StatusCode != 404 {
		t.Errorf("a bad page name gave %d", resp.StatusCode)
	}
}

func TestListOpenCountSkipsDoubtsOfVerifiedEntries(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "pages"), 0o755)
	os.MkdirAll(filepath.Join(dir, "drafts"), 0o755)
	os.WriteFile(filepath.Join(dir, "pages", "p1.json"), []byte(`{"name":"p1"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "drafts", "p1.json"), []byte(`{"status":"draft","rows":[
	 {"id":"r1","verified":true,"doubt":["time"]},{"id":"r2","doubt":["time"]}]}`), 0o644)
	srv := httptest.NewServer((&Server{Scans: filepath.Join(dir, "scans"), Pages: filepath.Join(dir, "pages"), Drafts: filepath.Join(dir, "drafts")}).Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/pages")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var list []obj
	json.NewDecoder(resp.Body).Decode(&list)
	if len(list) != 1 || list[0]["open"] != float64(1) || list[0]["total"] != float64(2) {
		t.Fatalf("list = %v, want 1 open of 2 (the verified entry's doubt is closed)", list)
	}
}
