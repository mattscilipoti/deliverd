// Tests for gigs in the TUI: a gig accepted in picr starting or joining a session with a clear banner and
// undo, the session's default carrier, and the -import-gigs command.

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const gigID = "0acd9223-7249-4039-8d8b-1d87b11cef47"

func gigLine(id string, ms int64, deleted bool, accepted time.Time, carrier string, pay int) string {
	return fmt.Sprintf(`{"id":%q,"hlc":"%013d-0000-node1","deleted":%v,"accepted_at":%q,"carrier":%q,"vendor":"CVS","pay_cents":%d,"miles":12.5,"deliveries":3,"origin":"Largo, MD","destination":"Bowie, MD","notes":"","source":"picr"}`+"\n",
		id, ms, deleted, accepted.UTC().Format(time.RFC3339), carrier, pay)
}

// withGigsFile points the session's model at a new exchange file with the given lines.
func (ss *session) withGigsFile(lines string) string {
	path := filepath.Join(ss.t.TempDir(), "exchange", "gigs.jsonl")
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(lines), 0o644); err != nil {
		ss.t.Fatal(err)
	}
	ss.m.gigsPath = path
	return path
}

func TestAcceptedGigStartsASessionAndSaysSo(t *testing.T) {
	ss := newSession(t)
	ss.at(60)
	ss.withGigsFile(gigLine(gigID, 1000, false, at(50), "Roadie", 4550))
	ss.m.importGigs()

	if ss.m.session == nil || ss.m.session.Carrier == nil || *ss.m.session.Carrier != "roadie" {
		t.Fatalf("session = %+v", ss.m.session)
	}
	v := ss.m.View()
	for _, want := range []string{"STARTED a new roadie session", "CVS", "$45.50 quoted", "12.5 mi", "Press u to undo", "u undo"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q:\n%s", want, v)
		}
	}
	if !strings.Contains(v, "Gig 09:50") && !strings.Contains(v, "quoted $45.50") {
		t.Errorf("the session should list its gig:\n%s", v)
	}
}

func TestUndoRemovesTheSessionTheGigStarted(t *testing.T) {
	ss := newSession(t)
	ss.at(60)
	path := ss.withGigsFile(gigLine(gigID, 1000, false, at(50), "Roadie", 4550))
	ss.m.importGigs()
	ss.press("u")
	if ss.m.session != nil || ss.m.undo != nil || !strings.Contains(ss.m.View(), "Undone") {
		t.Fatalf("not undone:\n%s", ss.m.View())
	}
	// The same file again, even touched, does not start it again.
	os.WriteFile(path, []byte(gigLine(gigID, 1000, false, at(50), "Roadie", 4550)+"\n"), 0o644)
	ss.m.importGigs()
	if ss.m.session != nil {
		t.Error("the undone gig started a session again")
	}
}

func TestGigJoinsTheOpenSessionAndEscKeepsIt(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "right", "enter") // start a roadie session
	ss.at(30)
	ss.withGigsFile(gigLine(gigID, 1000, false, at(20), "Roadie", 3000))
	ss.m.importGigs()
	v := ss.m.View()
	if strings.Contains(v, "STARTED") || !strings.Contains(v, "added to the open session") {
		t.Errorf("banner:\n%s", v)
	}
	ss.press("esc")
	if ss.m.notice != "" || ss.m.undo != nil || ss.m.session == nil {
		t.Errorf("esc: notice %q undo %v session %v", ss.m.notice, ss.m.undo, ss.m.session)
	}
}

func TestSavingAnEntryEndsTheUndoWindow(t *testing.T) {
	ss := newSession(t)
	ss.at(60)
	ss.withGigsFile(gigLine(gigID, 1000, false, at(50), "Roadie", 4550))
	ss.m.importGigs()
	ss.press("p", "enter")
	if ss.m.undo != nil || ss.m.notice != "" {
		t.Errorf("notice %q undo %v", ss.m.notice, ss.m.undo)
	}
}

func TestGigFileUnchangedIsNotReadAgain(t *testing.T) {
	ss := newSession(t)
	ss.at(60)
	path := ss.withGigsFile(gigLine(gigID, 1000, false, at(50), "Roadie", 1))
	ss.m.importGigs()
	ss.press("esc")
	stamp := ss.m.gigsStamp
	ss.m.importGigs()
	if ss.m.gigsStamp != stamp || ss.m.notice != "" {
		t.Error("an unchanged file was handled again")
	}
	os.Remove(path)
	ss.m.importGigs() // gone: nothing to import, no error
	if ss.m.statusIn {
		t.Errorf("status: %q", ss.m.status)
	}
}

func TestMissingGigsFileIsNotAnError(t *testing.T) {
	ss := newSession(t)
	ss.m.gigsPath = filepath.Join(t.TempDir(), "no", "gigs.jsonl")
	ss.m.importGigs()
	if ss.m.statusIn || ss.m.session != nil {
		t.Errorf("status %q session %v", ss.m.status, ss.m.session)
	}
}

func TestStartPromptSetsTheSessionCarrier(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "right", "right") // none -> roadie -> doordash
	if !strings.Contains(ss.m.View(), "[doordash]") {
		t.Fatalf("view:\n%s", ss.m.View())
	}
	ss.press("enter")
	if ss.m.session.Carrier == nil || *ss.m.session.Carrier != "doordash" {
		t.Fatalf("session = %+v", ss.m.session)
	}
	if !strings.Contains(ss.m.View(), "doordash") {
		t.Error("header should show the carrier")
	}
	ss.press("p")
	if ss.m.carrier != "doordash" {
		t.Errorf("entry carrier = %q, want the session's", ss.m.carrier)
	}
}

func TestEntryCarrierOverridesTheSessionDefault(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "right", "enter") // roadie
	ss.press("p", "tab", "right")   // carrier roadie -> doordash for this entry
	ss.press("enter")
	if got := ss.m.entries[0]; got.Carrier == nil || *got.Carrier != "doordash" {
		t.Errorf("entry = %+v", got)
	}
	if *ss.m.session.Carrier != "roadie" {
		t.Error("the session's carrier changed")
	}
}

func TestStartPromptDefaultsToTheLastCarrier(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "right", "enter", "p", "enter", "S", "enter") // a roadie session with one entry, ended
	ss.press("s")
	if ss.m.startCarrier != "roadie" {
		t.Errorf("start carrier = %q", ss.m.startCarrier)
	}
}

func TestRunGigsDryRunThenApply(t *testing.T) {
	ss := newSession(t)
	ss.at(60)
	path := ss.withGigsFile(gigLine(gigID, 1000, false, at(50), "Roadie", 4550))
	var out bytes.Buffer
	if err := runGigs(ss.s, path, false, &out, func() time.Time { return ss.cur }); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "starts a session") || !strings.Contains(out.String(), "dry run") {
		t.Errorf("output:\n%s", out.String())
	}
	if open, _ := ss.s.OpenSessions(); len(open) != 0 {
		t.Fatal("dry run wrote")
	}
	out.Reset()
	if err := runGigs(ss.s, path, true, &out, func() time.Time { return ss.cur }); err != nil {
		t.Fatal(err)
	}
	if open, _ := ss.s.OpenSessions(); len(open) != 1 || !strings.Contains(out.String(), "1 session(s) started") {
		t.Errorf("open %+v output:\n%s", open, out.String())
	}
}
