// Import endpoints: GET /api/pages/{name}/import says what importing the saved draft would do, POST does it.
// The page saves its draft first, so what is checked and imported is what the reviewer sees.

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"triplog/core"
)

// importPlan builds the import of one saved draft: its check, the import file, and the plan against the store.
func (s *Server) importPlan(name string) (PageCheck, core.ImportFile, core.ImportPlan, error) {
	var f core.ImportFile
	var plan core.ImportPlan
	if s.Store == nil {
		return PageCheck{}, f, plan, errors.New("no database is open")
	}
	doc, err := s.readDraft(name)
	if err != nil {
		return PageCheck{}, f, plan, err
	}
	loc, err := time.LoadLocation(logZone)
	if err != nil {
		return PageCheck{}, f, plan, err
	}
	sess, check, err := exportPages(name, doc, loc)
	if err != nil || !check.Ready() {
		return check, f, plan, nil // not importable: the check says why
	}
	raw, err := json.Marshal(exportFile{Format: exportFormat, Sessions: sess})
	if err != nil {
		return check, f, plan, err
	}
	if f, err = core.ReadImport(bytes.NewReader(raw)); err != nil {
		return check, f, plan, err
	}
	plan, err = core.PlanImport(s.Store, f)
	return check, f, plan, err
}

func planJSON(check PageCheck, plan core.ImportPlan, f core.ImportFile) obj {
	return obj{"check": check, "ready": check.Ready(), "new": plan.Count("new"), "changed": plan.Count("changed"),
		"same": plan.Count("same"), "errors": plan.Errors, "report": plan.Report(), "sessions": len(f.Sessions)}
}

func (s *Server) importStatus(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !nameRe.MatchString(name) {
		fail(w, 400, errors.New("bad page name"))
		return
	}
	check, f, plan, err := s.importPlan(name)
	if err != nil {
		fail(w, 500, err)
		return
	}
	json.NewEncoder(w).Encode(planJSON(check, plan, f))
}

func (s *Server) importApply(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !nameRe.MatchString(name) {
		fail(w, 400, errors.New("bad page name"))
		return
	}
	check, f, plan, err := s.importPlan(name)
	if err != nil {
		fail(w, 500, err)
		return
	}
	if !check.Ready() {
		fail(w, 409, errors.New("the page cannot be imported yet: the blocking items must be fixed"))
		return
	}
	if err := core.ApplyImport(s.Store, f, plan); err != nil {
		fail(w, 409, err)
		return
	}
	ids := []string{}
	for _, x := range f.Sessions {
		ids = append(ids, x.ID)
	}
	detail := map[string]any{"session": f.Sessions[0].ID, "sessions": ids, "new": plan.Count("new"), "changed": plan.Count("changed"),
		"unchanged": plan.Count("same"), "questions": len(check.Questions)}
	if err := s.Store.AppendEvidence("import", name, detail); err != nil {
		fail(w, 500, err)
		return
	}
	json.NewEncoder(w).Encode(planJSON(check, plan, f))
}
