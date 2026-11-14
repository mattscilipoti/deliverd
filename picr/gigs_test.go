// Tests for the gig exchange file: ids, the record's content and format, the HLC (monotonic across a clock
// that goes back and across a restart), tombstones and re-acceptance, no line when nothing changed, the
// TUI hooks and what they say, and the backfill.

package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// gigLines reads the exchange file back, one record per line.
func gigLines(t *testing.T, path string) []GigRecord {
	t.Helper()
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []GigRecord
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r GigRecord
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("a line that is not a record: %q", sc.Text())
		}
		out = append(out, r)
	}
	return out
}

// newGigLog is an exchange file in a temporary folder, with its clock kept beside it.
func newGigLog(t *testing.T) (*GigLog, string) {
	t.Helper()
	dir := t.TempDir()
	g, err := OpenGigLog(filepath.Join(dir, "exchange", "gigs.jsonl"), dir)
	if err != nil {
		t.Fatal(err)
	}
	return g, dir
}

var acceptedAt = time.Date(2026, 11, 2, 16, 10, 0, 0, time.UTC)

func acceptedRoute() Route {
	return Route{Fit: FitEasy, Pay: 45.5, Miles: 12.5, Duration: time.Hour, Deliveries: 3, Carrier: "Roadie", Vendor: "CVS",
		Origin: "Largo, MD", Destination: "Bowie, MD", Notes: "gate code 1234", PostedAt: posted, BidOfferedAt: acceptedAt.Add(-time.Minute), BidAcceptedAt: acceptedAt}
}

func TestEachNewUUIDIsV4AndDifferent(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		id := newUUID()
		if !re.MatchString(id) || seen[id] {
			t.Fatalf("id %q is not a new v4 UUID", id)
		}
		seen[id] = true
	}
}

func TestTheRecordIsBuiltFromTheRoute(t *testing.T) {
	ny := time.FixedZone("EST", -5*3600)
	for _, tc := range []struct {
		name  string
		edit  func(r *Route)
		check func(t *testing.T, rec GigRecord)
	}{
		{"cents are rounded", func(r *Route) { r.Pay = 19.999 }, func(t *testing.T, rec GigRecord) {
			if rec.PayCents != 2000 {
				t.Errorf("pay_cents = %d, want 2000", rec.PayCents)
			}
		}},
		{"float noise does not lose a cent", func(r *Route) { r.Pay = 40.1 }, func(t *testing.T, rec GigRecord) {
			if rec.PayCents != 4010 {
				t.Errorf("pay_cents = %d, want 4010", rec.PayCents)
			}
		}},
		{"whole dollars", func(r *Route) { r.Pay = 12 }, func(t *testing.T, rec GigRecord) {
			if rec.PayCents != 1200 {
				t.Errorf("pay_cents = %d", rec.PayCents)
			}
		}},
		{"the time is UTC", func(r *Route) { r.BidAcceptedAt = time.Date(2026, 11, 2, 11, 10, 0, 0, ny) }, func(t *testing.T, rec GigRecord) {
			if rec.AcceptedAt != "2026-11-02T16:10:00Z" {
				t.Errorf("accepted_at = %q", rec.AcceptedAt)
			}
		}},
		{"the fields come from the route", func(r *Route) {}, func(t *testing.T, rec GigRecord) {
			if rec.Carrier != "Roadie" || rec.Vendor != "CVS" || rec.Miles != 12.5 || rec.Deliveries != 3 ||
				rec.Origin != "Largo, MD" || rec.Destination != "Bowie, MD" || rec.Notes != "gate code 1234" || rec.Source != "picr" || rec.Deleted {
				t.Errorf("record = %+v", rec)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := acceptedRoute()
			r.ID = "id-1"
			tc.edit(&r)
			tc.check(t, GigRecordFor(r))
		})
	}
}

func TestTheRecordLineHasTheAgreedFieldsInOrder(t *testing.T) {
	r := acceptedRoute()
	r.ID = "7b1f0c9e-0000-4000-8000-000000000001"
	rec := GigRecordFor(r)
	rec.HLC = "1793635800000-0000-node"
	b, _ := json.Marshal(rec)
	want := `{"id":"7b1f0c9e-0000-4000-8000-000000000001","hlc":"1793635800000-0000-node","deleted":false,"accepted_at":"2026-11-02T16:10:00Z","carrier":"Roadie","vendor":"CVS","pay_cents":4550,"miles":12.5,"deliveries":3,"origin":"Largo, MD","destination":"Bowie, MD","notes":"gate code 1234","source":"picr"}`
	if string(b) != want {
		t.Errorf("line =\n%s\nwant\n%s", b, want)
	}
}

func TestOnlyAcceptedGigsMakeRecordsAndACarrierIsRequired(t *testing.T) {
	for _, tc := range []struct {
		name   string
		edit   func(r *Route)
		action GigAction
		lines  int
	}{
		{"accepted", func(r *Route) {}, GigRecorded, 1},
		{"offered only", func(r *Route) { r.BidAcceptedAt = time.Time{} }, GigNone, 0},
		{"denied", func(r *Route) { r.BidAcceptedAt, r.BidDeniedAt = time.Time{}, acceptedAt }, GigNone, 0},
		{"no carrier", func(r *Route) { r.Carrier = "  " }, GigSkipped, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, _ := newGigLog(t)
			r := acceptedRoute()
			tc.edit(&r)
			res := g.Sync(&r, acceptedAt)
			if res.Action != tc.action || res.Err != nil {
				t.Errorf("action %v err %v, want %v", res.Action, res.Err, tc.action)
			}
			if n := len(gigLines(t, g.Path)); n != tc.lines {
				t.Errorf("%d lines, want %d", n, tc.lines)
			}
			if tc.action == GigSkipped && !strings.Contains(g.Say(res), "carrier") {
				t.Errorf("the status line should say why: %q", g.Say(res))
			}
			if (tc.action == GigRecorded) != (r.ID != "") {
				t.Errorf("only a recorded gig is given an id: %q", r.ID)
			}
		})
	}
}

func TestTheClockIsMonotonicEvenWhenTheTimeGoesBackAndAcrossARestart(t *testing.T) {
	dir := t.TempDir()
	c, err := openHLCClock(dir)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.UnixMilli(1793635800000)
	var got []string
	next := func(c *hlcClock, at time.Time) {
		h, err := c.Next(at)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, h)
	}
	next(c, t0)                  // first
	next(c, t0)                  // same millisecond: counter + 1
	next(c, t0.Add(-time.Hour))  // the clock went back: keep the last wall time, counter + 1
	next(c, t0.Add(time.Second)) // forward again
	c2, err := openHLCClock(dir) // a restart
	if err != nil {
		t.Fatal(err)
	}
	next(c2, t0.Add(-24*time.Hour)) // and the time is far behind
	re := regexp.MustCompile(`^\d{13}-[0-9a-f]{4}-.+$`)
	for i, h := range got {
		if !re.MatchString(h) {
			t.Errorf("%q is not in the format %%013d-%%04x-node", h)
		}
		if i > 0 && h <= got[i-1] {
			t.Errorf("%q is not above %q", h, got[i-1])
		}
	}
	if c.node != c2.node || !strings.HasSuffix(got[0], "-"+c.node) {
		t.Errorf("the node id is made once: %q then %q", c.node, c2.node)
	}
	if !strings.HasPrefix(got[0], "1793635800000-0000-") || !strings.HasPrefix(got[1], "1793635800000-0001-") || !strings.HasPrefix(got[2], "1793635800000-0002-") {
		t.Errorf("same ms or a clock behind counts up: %v", got[:3])
	}
}

func TestTheClockCounterIsFourHexDigits(t *testing.T) {
	c, _ := openHLCClock("")
	c.node = "n"
	var last string
	for i := 0; i < 256; i++ {
		last, _ = c.Next(time.UnixMilli(5))
	}
	if last != "0000000000005-00ff-n" {
		t.Errorf("last = %q", last)
	}
}

func TestTheClockSurvivesALostStateFileBecauseItReadsItsOwnRecords(t *testing.T) {
	g, dir := newGigLog(t)
	r := acceptedRoute()
	g.Sync(&r, time.UnixMilli(1793635800000))
	os.Remove(filepath.Join(dir, gigsClockFile))
	g2, err := OpenGigLog(g.Path, dir)
	if err != nil {
		t.Fatal(err)
	}
	r.Pay = 50
	g2.Sync(&r, time.UnixMilli(1793635800000-5000)) // the state file is gone and the time is behind
	lines := gigLines(t, g.Path)
	if len(lines) != 2 || lines[1].HLC[:18] <= lines[0].HLC[:18] { // wall time and counter, before the node id
		t.Errorf("lines = %+v", lines)
	}
}

func TestTombstoneAndReacceptOrderingAndNoDuplicateLines(t *testing.T) {
	g, _ := newGigLog(t)
	r := acceptedRoute()
	now := acceptedAt
	step := func() time.Time { now = now.Add(time.Second); return now }
	if res := g.Sync(&r, step()); res.Action != GigRecorded {
		t.Fatalf("accept: %v", res)
	}
	id := r.ID
	if res := g.Sync(&r, step()); res.Action != GigNone { // nothing changed
		t.Errorf("an unchanged route wrote %v", res.Action)
	}
	r.Pay = 50 // edited
	if res := g.Sync(&r, step()); res.Action != GigUpdated {
		t.Errorf("an edit: %v", res.Action)
	}
	accepted := r.BidAcceptedAt
	r.BidAcceptedAt = time.Time{} // un-accepted
	if res := g.Sync(&r, step()); res.Action != GigRetracted {
		t.Errorf("un-accept: %v", res.Action)
	}
	if res := g.Sync(&r, step()); res.Action != GigNone { // not written twice
		t.Errorf("a second un-accept wrote %v", res.Action)
	}
	r.BidAcceptedAt = accepted.Add(time.Hour) // accepted again
	if res := g.Sync(&r, step()); res.Action != GigRecorded {
		t.Errorf("re-accept: %v", res.Action)
	}
	lines := gigLines(t, g.Path)
	wantDeleted := []bool{false, false, true, false}
	if len(lines) != len(wantDeleted) {
		t.Fatalf("%d lines, want %d: %+v", len(lines), len(wantDeleted), lines)
	}
	for i, l := range lines {
		if l.ID != id || l.Deleted != wantDeleted[i] || i > 0 && l.HLC <= lines[i-1].HLC {
			t.Errorf("line %d = id %q deleted %v hlc %q (previous %q)", i, l.ID, l.Deleted, l.HLC, lines[max(i-1, 0)].HLC)
		}
	}
	if lines[2].PayCents != 5000 || lines[2].AcceptedAt != "2026-11-02T16:10:00Z" {
		t.Errorf("the tombstone keeps what the gig was: %+v", lines[2])
	}
}

func TestAFileThatCannotBeWrittenIsReportedAndNothingIsHalfDone(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	os.WriteFile(blocker, []byte("x"), 0o644)
	clock, _ := openHLCClock("")
	g := &GigLog{Path: filepath.Join(blocker, "gigs.jsonl"), clock: clock, last: map[string]GigRecord{}}
	r := acceptedRoute()
	res := g.Sync(&r, acceptedAt)
	if res.Err == nil || !strings.Contains(g.Say(res), "NOT recorded") || !strings.Contains(g.Say(res), "acceptance itself is kept") {
		t.Errorf("result = %+v, says %q", res, g.Say(res))
	}
}

// gigModel is a table with one route that has a carrier, and a gig file.
func gigModel(t *testing.T) (model, string) {
	t.Helper()
	m := bidModel()
	m.routes[0].Carrier = "Roadie"
	dir := t.TempDir()
	g, err := OpenGigLog(filepath.Join(dir, "exchange", "gigs.jsonl"), dir)
	if err != nil {
		t.Fatal(err)
	}
	m.gigs = g
	m.store = Store{Dir: dir}
	return m, g.Path
}

func TestAcceptingWithBRecordsTheGigAndSaysSo(t *testing.T) {
	m, path := gigModel(t)
	clockAt(&m, 16, 10)
	m = typeInto(m, "B")
	m = press(m, tea.KeyEnter)
	if !m.routes[0].Accepted() || m.routes[0].ID == "" {
		t.Fatalf("the route is accepted and has an id: %+v", m.routes[0])
	}
	if !strings.Contains(m.status, "gig recorded for triplog") || !strings.Contains(m.status, "gigs.jsonl") {
		t.Errorf("status = %q", m.status)
	}
	lines := gigLines(t, path)
	if len(lines) != 1 || lines[0].ID != m.routes[0].ID || lines[0].Deleted {
		t.Fatalf("lines = %+v", lines)
	}
	// Un-accepting says the tombstone was written.
	m = typeInto(m, "B")
	m = typeInto(m, "y")
	if !strings.Contains(m.status, "tombstone") {
		t.Errorf("status = %q", m.status)
	}
	if lines = gigLines(t, path); len(lines) != 2 || !lines[1].Deleted || lines[1].ID != lines[0].ID {
		t.Errorf("lines = %+v", lines)
	}
}

func TestOfferingAndDenyingWriteNothingAndAcceptingWithoutACarrierSaysWhy(t *testing.T) {
	m, path := gigModel(t)
	clockAt(&m, 16, 10)
	m = typeInto(m, "b")
	m = press(m, tea.KeyEnter)
	m = typeInto(m, "z")
	m = press(m, tea.KeyEnter)
	if n := len(gigLines(t, path)); n != 0 {
		t.Errorf("offered and denied wrote %d lines", n)
	}
	m.routes[0].BidDeniedAt, m.routes[0].Carrier = time.Time{}, ""
	m = typeInto(m, "B")
	m = press(m, tea.KeyEnter)
	if !m.routes[0].Accepted() || !strings.Contains(m.status, "no gig record for triplog: no carrier") {
		t.Errorf("status = %q", m.status)
	}
	if n := len(gigLines(t, path)); n != 0 {
		t.Errorf("no carrier wrote %d lines", n)
	}
}

func TestAWriteFailureKeepsTheAcceptance(t *testing.T) {
	m, _ := gigModel(t)
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, []byte("x"), 0o644)
	m.gigs.Path = filepath.Join(blocker, "gigs.jsonl")
	clockAt(&m, 16, 10)
	m = typeInto(m, "B")
	m = press(m, tea.KeyEnter)
	if !m.routes[0].Accepted() || !strings.Contains(m.status, "NOT recorded") {
		t.Errorf("accepted %v, status %q", m.routes[0].Accepted(), m.status)
	}
}

func TestEditingAnAcceptedRouteKeepsItsIDAndWritesTheNewValues(t *testing.T) {
	m, path := gigModel(t)
	clockAt(&m, 16, 10)
	m = typeInto(m, "B")
	m = press(m, tea.KeyEnter)
	id := m.routes[0].ID
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fPay].SetValue("55")
	m.submit()
	if m.err != nil {
		t.Fatal(m.err)
	}
	if m.routes[0].ID != id || m.routes[0].Pay != 55 {
		t.Fatalf("route = %+v", m.routes[0])
	}
	lines := gigLines(t, path)
	if len(lines) != 2 || lines[1].PayCents != 5500 || lines[1].ID != id || lines[1].Deleted {
		t.Errorf("lines = %+v", lines)
	}
	// An edit that changes nothing in the record writes nothing.
	m.editing = 0
	m.loadForm(m.routes[0])
	m.submit()
	if n := len(gigLines(t, path)); n != 2 {
		t.Errorf("an unchanged edit wrote a line: %d", n)
	}
}

func TestTheIDSurvivesSaveAndLoadButNotACopy(t *testing.T) {
	m, path := gigModel(t)
	clockAt(&m, 16, 10)
	m = typeInto(m, "B")
	m = press(m, tea.KeyEnter)
	id := m.routes[0].ID
	if err := m.saveTo("day"); err != nil {
		t.Fatal(err)
	}
	loaded, err := m.store.Load("day")
	if err != nil || loaded[0].ID != id {
		t.Fatalf("loaded %+v, %v", loaded, err)
	}
	m = typeInto(m, "y") // copy
	m = typeInto(m, "P") // paste
	if len(m.routes) != 2 || m.routes[1].ID != "" || m.routes[0].ID != id {
		t.Fatalf("a copy is another gig: %q and %q", m.routes[0].ID, m.routes[1].ID)
	}
	// The copy is still accepted; it gets its own id (and record) when the set is saved.
	if err := m.saveTo("day"); err != nil {
		t.Fatal(err)
	}
	if m.routes[1].ID == "" || m.routes[1].ID == id {
		t.Errorf("the copy's id on first save: %q", m.routes[1].ID)
	}
	if n := len(gigLines(t, path)); n != 2 {
		t.Errorf("%d lines, want one for each gig", n)
	}
}

func TestDeletingOrCuttingAnAcceptedRouteWritesATombstone(t *testing.T) {
	for _, key := range []string{"d", "X"} {
		m, path := gigModel(t)
		clockAt(&m, 16, 10)
		m = typeInto(m, "B")
		m = press(m, tea.KeyEnter)
		m = typeInto(m, key)
		lines := gigLines(t, path)
		if len(m.routes) != 0 || len(lines) != 2 || !lines[1].Deleted {
			t.Errorf("%s: routes %d, lines %+v", key, len(m.routes), lines)
		}
		if !strings.Contains(m.status, "tombstone") {
			t.Errorf("%s: status %q", key, m.status)
		}
	}
}

func TestAnOffFileDoesNothing(t *testing.T) {
	m := bidModel()
	m.routes[0].Carrier = "Roadie"
	clockAt(&m, 16, 10)
	m = typeInto(m, "B")
	m = press(m, tea.KeyEnter)
	if !m.routes[0].Accepted() || strings.Contains(m.status, "gig") {
		t.Errorf("status = %q", m.status)
	}
}

func TestTheBackfillAssignsIDsWritesRecordsAndIsIdempotent(t *testing.T) {
	g, dir := newGigLog(t)
	store := Store{Dir: dir}
	ok := acceptedRoute()
	noCarrier := acceptedRoute()
	noCarrier.Carrier = ""
	offered := acceptedRoute()
	offered.BidAcceptedAt = time.Time{}
	if err := store.Save("day1", []Route{ok, noCarrier, offered}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save("sub/day2", []Route{ok}); err != nil {
		t.Fatal(err)
	}
	// Report first: nothing changes.
	ex, err := ExportGigs(store, g, acceptedAt, false)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(gigLines(t, g.Path)); n != 0 {
		t.Errorf("a report wrote %d lines", n)
	}
	if loaded, _ := store.Load("day1"); loaded[0].ID != "" {
		t.Errorf("a report gave an id")
	}
	var written, skipped int
	for _, e := range ex {
		written += e.Written
		skipped += e.NoCarrier
	}
	if written != 2 || skipped != 1 {
		t.Errorf("report: %d to write, %d without a carrier (%+v)", written, skipped, ex)
	}
	var out strings.Builder
	reportExport(&out, ex, g.Path, false)
	if !strings.Contains(out.String(), "Nothing was changed") {
		t.Errorf("report text: %s", out.String())
	}
	// Write it, then again: the second run writes nothing.
	if _, err := ExportGigs(store, g, acceptedAt, true); err != nil {
		t.Fatal(err)
	}
	first := gigLines(t, g.Path)
	if len(first) != 2 {
		t.Fatalf("%d lines after the backfill, want 2: %+v", len(first), first)
	}
	day1, _ := store.Load("day1")
	if day1[0].ID == "" || day1[1].ID != "" || day1[2].ID != "" {
		t.Errorf("only the recordable accepted route is given an id: %q %q %q", day1[0].ID, day1[1].ID, day1[2].ID)
	}
	g2, err := OpenGigLog(g.Path, dir) // a fresh run of the program
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ExportGigs(store, g2, acceptedAt.Add(time.Hour), true); err != nil {
		t.Fatal(err)
	}
	if again := gigLines(t, g.Path); len(again) != len(first) {
		t.Errorf("the second run wrote %d new lines", len(again)-len(first))
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, ".backup-*")); len(matches) != 1 {
		t.Errorf("changed sets are backed up once: %v", matches)
	}
}
