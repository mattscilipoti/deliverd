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

	"triplog/core"
)

//go:embed web
var webFS embed.FS

var nameRe = regexp.MustCompile(`^[0-9A-Za-z_-]+$`)

// Server serves the review app. Scans holds the PDFs, Pages the images and meta, Drafts the reviewed JSON.
type Server struct {
	Scans, Pages, Drafts string
	Store                *core.SQLiteStore // the database imports go to; nil in tests that do not import
	Dev                  bool              // running on development data: the page says so in red
	Dir                  string            // the data directory, shown with the warning
	// Lab is the reader lab's review of the reference drafts: the same page with no import and no rescan (the lab has
	// no database, and its images are made by scanin lab init).
	Lab bool
	// WebDir, with Dev, serves the page from this folder instead of the copy built into the program, so an
	// edit to the page shows on reload with no restart. (Go code is compiled in: that still needs one.)
	WebDir string
}

// noLab refuses a call that would import or ingest when this is the reader lab.
func (s *Server) noLab(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Lab {
			fail(w, 403, errors.New("the reader lab imports nothing"))
			return
		}
		h(w, r)
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")
	files := http.FileServerFS(sub)
	if s.Dev && s.WebDir != "" {
		if _, err := os.Stat(filepath.Join(s.WebDir, "index.html")); err == nil {
			disk := http.FileServer(http.Dir(s.WebDir))
			files = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				disk.ServeHTTP(w, r)
			})
		}
	}
	mux.Handle("/", files)
	mux.HandleFunc("POST /api/rescan", s.noLab(s.rescan))
	mux.HandleFunc("GET /api/mode", s.mode)
	mux.HandleFunc("GET /api/vendors", s.vendors)
	mux.HandleFunc("GET /api/next-start", s.nextStart)
	mux.HandleFunc("GET /api/pages", s.list)
	mux.HandleFunc("GET /api/pages/{name}", s.getDraft)
	mux.HandleFunc("PUT /api/pages/{name}", s.putDraft)
	mux.HandleFunc("GET /api/pages/{name}/image", s.image)
	mux.HandleFunc("GET /api/pages/{name}/import", s.importStatus)
	mux.HandleFunc("POST /api/pages/{name}/import", s.noLab(s.importApply))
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
	renameActions(doc)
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
		verified := map[string]bool{} // Verify says the entry was checked against the scan: its doubts are closed
		rows, _ := doc["rows"].([]any)
		for _, r := range rows {
			if m, ok := r.(obj); ok && m["verified"] == true {
				verified[str(m, "id")] = true
			}
		}
		for _, c := range cs {
			total++
			// Only doubts about reading the handwriting count: a toll or a cancel is for analysis, and the page
			// does not list it, so nothing here could tick it off. Same rule as the review page (checkOpen).
			if m, ok := c.(obj); ok && m["resolved"] != true && readingKinds[str(m, "kind")] && !verified[str(m, "row")] {
				open++
			}
		}
		tax, _ := doc["tax"].(obj)
		taxStatus := str(tax, "status")
		if days, ok := doc["days"].(obj); ok { // a page with several dates is verified when each date's Overview is
			for _, d := range days {
				dm, _ := d.(obj)
				dt, _ := dm["tax"].(obj)
				if str(dt, "status") != "verified" {
					taxStatus = ""
				}
			}
		}
		// reviewed: in the lab, the reference is marked checked against the scan; on the import, the Overview is
		// verified and no doubt about the reading is left open. Anything else is awaiting review.
		state := "awaiting review"
		if ref, _ := doc["reference"].(obj); s.Lab {
			if ref != nil && ref["reviewed"] == true {
				state = "reviewed"
			}
		} else if taxStatus == "verified" && open == 0 {
			state = "reviewed"
		}
		out = append(out, obj{"name": name, "status": str(doc, "status"), "state": state, "open": open, "total": total, "tax": taxStatus})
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
	// What the person changed since the last save goes into the chain of evidence.
	var changes []Change
	if _, err := os.Stat(s.draftPath(name)); err == nil {
		if old, err := s.readDraft(name); err == nil {
			changes = DiffDrafts(name, old, doc)
		}
	}
	if err := s.writeDraft(name, doc); err != nil {
		fail(w, 500, err)
		return
	}
	if err := s.recordChanges(name, changes); err != nil {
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
// mode tells the page whether it is on development data, so it can say so.
func (s *Server) mode(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"dev": s.Dev, "dir": s.Dir, "lab": s.Lab})
}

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
