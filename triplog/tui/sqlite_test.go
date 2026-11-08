// Tests for the SQLite store: round trips, idempotent puts, tombstones, prefill lookups, and an HLC
// that stays monotonic across a reopen.

package main

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testStore(t *testing.T) (*SQLiteStore, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "t.db")
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func sp(v string) *string { return &v }

func TestStoreSessionRoundTrip(t *testing.T) {
	s, _ := testStore(t)
	sess := Session{ID: NewID(), StartedAt: t0, StartOdometer: f(100)}
	if err := s.PutSession(sess); err != nil {
		t.Fatal(err)
	}
	open, err := s.OpenSessions()
	if err != nil || len(open) != 1 || !open[0].StartedAt.Equal(t0) || *open[0].StartOdometer != 100 {
		t.Fatalf("open = %+v, %v", open, err)
	}
	end := at(60)
	sess.EndedAt, sess.EndOdometer = &end, f(120)
	if err := s.PutSession(sess); err != nil {
		t.Fatal(err)
	}
	if open, _ := s.OpenSessions(); len(open) != 0 {
		t.Errorf("ended session still open: %+v", open)
	}
}

func TestStoreTwoOpenSessionsNewestFirst(t *testing.T) {
	s, _ := testStore(t)
	older := Session{ID: NewID(), StartedAt: t0}
	newer := Session{ID: NewID(), StartedAt: at(30)}
	s.PutSession(older)
	s.PutSession(newer)
	open, _ := s.OpenSessions()
	if len(open) != 2 || open[0].ID != newer.ID {
		t.Errorf("open = %+v", open)
	}
}

func TestStoreEntries(t *testing.T) {
	s, _ := testStore(t)
	sid := NewID()
	late := Entry{ID: NewID(), SessionID: sid, OccurredAt: at(20), Action: ActionDeliver, PayCents: 1500, Odometer: f(10), Carrier: sp("roadie"), Vendor: sp("Chipotle"), Note: sp("hi")}
	early := Entry{ID: NewID(), SessionID: sid, OccurredAt: at(10), Action: ActionPickup}
	other := Entry{ID: NewID(), SessionID: NewID(), OccurredAt: at(5), Action: ActionGas}
	for _, e := range []Entry{late, early, other} {
		if err := s.PutEntry(e); err != nil {
			t.Fatal(err)
		}
	}
	s.PutEntry(late) // retry is harmless
	got, err := s.Entries(sid)
	if err != nil || len(got) != 2 || got[0].ID != early.ID || got[1].ID != late.ID {
		t.Fatalf("entries = %+v, %v", got, err)
	}
	g := got[1]
	if g.PayCents != 1500 || *g.Odometer != 10 || *g.Carrier != "roadie" || *g.Vendor != "Chipotle" || *g.Note != "hi" || g.Address != nil {
		t.Errorf("round trip lost data: %+v", g)
	}
	if err := s.PutEntry(Entry{ID: "x"}); err == nil {
		t.Error("invalid entry accepted")
	}
}

func TestStoreDeleteIsTombstone(t *testing.T) {
	s, _ := testStore(t)
	e := Entry{ID: NewID(), SessionID: NewID(), OccurredAt: t0, Action: ActionPickup}
	s.PutEntry(e)
	if err := s.DeleteEntry(e.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Entries(e.SessionID); len(got) != 0 {
		t.Errorf("deleted entry listed: %+v", got)
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM entries WHERE id = ? AND deleted = 1`, e.ID).Scan(&n)
	if n != 1 {
		t.Error("row was hard-deleted")
	}
}

func TestStoreLastReadingAndCarrier(t *testing.T) {
	s, _ := testStore(t)
	if v, err := s.LastReading(); v != nil || err != nil {
		t.Errorf("empty store: %v %v", v, err)
	}
	if v, err := s.LastCarrier(); v != nil || err != nil {
		t.Errorf("empty store: %v %v", v, err)
	}
	sid := NewID()
	end := at(100)
	s.PutSession(Session{ID: sid, StartedAt: t0, StartOdometer: f(100), EndedAt: &end, EndOdometer: f(150)})
	s.PutEntry(Entry{ID: NewID(), SessionID: sid, OccurredAt: at(10), Action: ActionDeliver, Odometer: f(120), Carrier: sp("doordash"), Vendor: sp("Wendys")})
	s.PutEntry(Entry{ID: NewID(), SessionID: sid, OccurredAt: at(20), Action: ActionGas})
	if v, _ := s.LastReading(); v == nil || *v != 150 {
		t.Errorf("last reading = %v, want the session end 150", v)
	}
	if v, _ := s.LastCarrier(); v == nil || *v != "doordash" {
		t.Errorf("last carrier = %v", v)
	}
	if v, _ := s.Vendors(); len(v) != 1 || v[0] != "Wendys" {
		t.Errorf("vendors = %v", v)
	}
}

func TestStoreHLCSurvivesReopen(t *testing.T) {
	s, path := testStore(t)
	future := time.Now().Add(24 * time.Hour)
	s.now = func() time.Time { return future }
	s.PutEntry(Entry{ID: NewID(), SessionID: NewID(), OccurredAt: t0, Action: ActionGas})
	var before string
	s.db.QueryRow(`SELECT value FROM meta WHERE key = 'last_hlc'`).Scan(&before)
	s.Close()

	s2, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if got := s2.clock.Next(time.Now()); got <= before {
		t.Errorf("hlc %s not above %s after reopen", got, before)
	}
}

// A database made before the carrier/vendor split has the delivery company in entries.vendor.
func TestMigrateOldVendorColumnToCarrier(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(schema, "	carrier       TEXT,\n", "", 1)
	old = strings.Replace(old, "	reason        TEXT,\n", "", 1)
	if _, err := db.Exec(old); err != nil {
		t.Fatal(err)
	}
	id, sid := NewID(), NewID()
	if _, err := db.Exec(`INSERT INTO entries (id, session_id, occurred_at, action, vendor, hlc)
		VALUES (?, ?, '2026-10-30T09:00:00.000Z', 'pickup', 'roadie', 'h')`, id, sid); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Entries(sid)
	if err != nil || len(got) != 1 || got[0].Carrier == nil || *got[0].Carrier != "roadie" || got[0].Vendor != nil || got[0].Reason != nil {
		t.Errorf("entries = %+v, %v", got, err)
	}
}

func TestStoreCancelWithReason(t *testing.T) {
	s, _ := testStore(t)
	sid := NewID()
	e := Entry{ID: NewID(), SessionID: sid, OccurredAt: t0, Action: ActionCancel, Reason: sp("customer"), PayCents: 300}
	if err := s.PutEntry(e); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Entries(sid)
	if len(got) != 1 || got[0].Reason == nil || *got[0].Reason != "customer" || got[0].PayCents != 300 {
		t.Errorf("entries = %+v", got)
	}
}
