// Server: the local review app. Serves the page, the scan images and the draft JSON for each page.
// Drafts are stored as generic JSON so fields this code does not know about are never lost.

package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

//go:embed web
var webFS embed.FS

var nameRe = regexp.MustCompile(`^[0-9A-Za-z_-]+$`)

type Server struct{ Scans, Pages, Drafts string } // Scans holds the PDFs, Pages the images and meta, Drafts the reviewed JSON

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")
	mux.Handle("/", http.FileServerFS(sub))
	mux.HandleFunc("POST /api/rescan", s.rescan)
	mux.HandleFunc("GET /api/vendors", s.vendors)
	mux.HandleFunc("GET /api/next-start", s.nextStart)
	mux.HandleFunc("GET /api/pages", s.list)
	mux.HandleFunc("GET /api/pages/{name}", s.getDraft)
	mux.HandleFunc("PUT /api/pages/{name}", s.putDraft)
	mux.HandleFunc("GET /api/pages/{name}/image", s.image)
	return mux
}

func (s *Server) draftPath(name string) string { return filepath.Join(s.Drafts, name+".json") }

func (s *Server) readDraft(name string) (obj, error) {
	doc := obj{"page": name, "status": "draft", "session": obj{}, "rows": []any{}}
	raw, err := os.ReadFile(s.draftPath(name))
	if errors.Is(err, os.ErrNotExist) {
		return doc, nil
	}
	if err != nil {
		return nil, err
	}
	doc = obj{}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", s.draftPath(name), err)
	}
	return doc, nil
}

func (s *Server) writeDraft(name string, doc obj) error {
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.draftPath(name)), 0o755); err != nil {
		return err
	}
	tmp := s.draftPath(name) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.draftPath(name))
}

func fail(w http.ResponseWriter, code int, err error) { http.Error(w, err.Error(), code) }

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	metas, _ := filepath.Glob(filepath.Join(s.Pages, "*.json"))
	sort.Strings(metas)
	out := []obj{}
	for _, mp := range metas {
		name := filepath.Base(mp)
		name = name[:len(name)-len(".json")]
		doc, err := s.readDraft(name)
		if err != nil {
			fail(w, 500, err)
			return
		}
		EnsureChecks(doc) // deterministic, so the ids match what getDraft stores
		open, total := 0, 0
		cs, _ := doc["checks"].([]any)
		for _, c := range cs {
			total++
			if m, ok := c.(obj); ok && m["resolved"] != true {
				open++
			}
		}
		tax, _ := doc["tax"].(obj)
		out = append(out, obj{"name": name, "status": str(doc, "status"), "open": open, "total": total, "tax": str(tax, "status")})
	}
	json.NewEncoder(w).Encode(out)
}

func (s *Server) getDraft(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !nameRe.MatchString(name) {
		fail(w, 400, errors.New("bad page name"))
		return
	}
	doc, err := s.readDraft(name)
	if err != nil {
		fail(w, 500, err)
		return
	}
	_, hadChecks := doc["checks"]
	EnsureChecks(doc)
	origs := EnsureOriginals(doc)
	kinds := EnsureGapKinds(doc)
	if !hadChecks || origs || kinds {
		if _, err := os.Stat(s.draftPath(name)); err == nil {
			if err := s.writeDraft(name, doc); err != nil {
				fail(w, 500, err)
				return
			}
		}
	}
	json.NewEncoder(w).Encode(doc)
}

func (s *Server) putDraft(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !nameRe.MatchString(name) {
		fail(w, 400, errors.New("bad page name"))
		return
	}
	var doc obj
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&doc); err != nil {
		fail(w, 400, err)
		return
	}
	if _, ok := doc["rows"].([]any); !ok {
		fail(w, 400, errors.New("draft needs a rows array"))
		return
	}
	if err := s.writeDraft(name, doc); err != nil {
		fail(w, 500, err)
		return
	}
	w.WriteHeader(204)
}

func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !nameRe.MatchString(name) {
		fail(w, 400, errors.New("bad page name"))
		return
	}
	http.ServeFile(w, r, filepath.Join(s.Pages, name+".png"))
}

// rescan ingests any PDF in Scans that is not yet ingested, so a new scan needs no restart.
func (s *Server) rescan(w http.ResponseWriter, r *http.Request) {
	pdfs, _ := filepath.Glob(filepath.Join(s.Scans, "*.pdf"))
	if !ingestAll(pdfs) {
		fail(w, 500, errors.New("some scans failed to ingest; see the server output"))
		return
	}
	w.WriteHeader(204)
}

// vendors answers: for each vendor (lower-cased), how many entries on the saved drafts had each carrier.
// The page being edited is excluded (the page itself knows its live state). Entries whose carrier was
// itself inferred do not count, so a guess never reinforces itself.
func (s *Server) vendors(w http.ResponseWriter, r *http.Request) {
	skip := r.URL.Query().Get("exclude")
	files, _ := filepath.Glob(filepath.Join(s.Drafts, "*.json"))
	out := map[string]map[string]int{}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		if name == skip {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			fail(w, 500, err)
			return
		}
		var doc obj
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		rows, _ := doc["rows"].([]any)
		for _, rr := range rows {
			m, ok := rr.(obj)
			if !ok {
				continue
			}
			vendor := strings.ToLower(strings.TrimSpace(str(m, "vendor")))
			carrier := str(m, "carrier")
			if vendor == "" || carrier == "" || contains(strList(m, "inferred"), "carrier") {
				continue
			}
			if out[vendor] == nil {
				out[vendor] = map[string]int{}
			}
			out[vendor][carrier]++
		}
	}
	json.NewEncoder(w).Encode(out)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// nextStart answers: where the next logged day started, so the arrival home at the end of this one can be
// read from it (the car sat overnight). The next day is the next draft by name (names sort by date). The
// answer is empty when there is none. place is where that day's dash was started, if it has been said:
// "work area" means the car had moved, so its odometer is not last night's arrival.
func (s *Server) nextStart(w http.ResponseWriter, r *http.Request) {
	page := r.URL.Query().Get("page")
	if !nameRe.MatchString(page) {
		fail(w, 400, errors.New("bad page name"))
		return
	}
	files, _ := filepath.Glob(filepath.Join(s.Drafts, "*.json"))
	sort.Strings(files)
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		if name <= page {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			fail(w, 500, err)
			return
		}
		var doc obj
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		sess, _ := doc["session"].(obj)
		tax, _ := doc["tax"].(obj)
		json.NewEncoder(w).Encode(obj{"page": name, "date": str(doc, "date"), "time": str(sess, "started_at"),
			"odometer": numPtr(sess, "start_odometer"), "place": str(tax, "start_place")})
		return
	}
	json.NewEncoder(w).Encode(obj{})
}
