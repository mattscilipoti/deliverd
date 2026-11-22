// Tests for the SQLite store: round trips, idempotent puts, tombstones, prefill lookups, and an HLC
// that stays monotonic across a reopen.

package core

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
	late := Entry{ID: NewID(), SessionID: sid, OccurredAt: at(20), Action: ActionDelivery, PayCents: 1500, Odometer: f(10), Carrier: sp("roadie"), Vendor: sp("Chipotle"), Note: sp("hi")}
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
	s.PutEntry(Entry{ID: NewID(), SessionID: sid, OccurredAt: at(10), Action: ActionDelivery, Odometer: f(120), Carrier: sp("doordash"), Vendor: sp("Wendys")})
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

func TestStoreKeepsTheOptionalEntryFields(t *testing.T) {
	s, _ := testStore(t)
	sid := NewID()
	end, off, conf := at(40), GapOff, 35
	e := Entry{ID: NewID(), SessionID: sid, OccurredAt: at(10), Action: ActionDelivery, ExpenseCents: 300,
		EndedAt: &end, GapKind: &off, ExpenseKind: sp("toll"), FollowUp: sp("assign the toll to a delivery"),
		Source: sp("scan"), SourceRef: sp("20261029_log#r3"), ReadConfidence: &conf}
	if err := s.PutEntry(e); err != nil {
		t.Fatal(err)
	}
	plain := Entry{ID: NewID(), SessionID: sid, OccurredAt: at(20), Action: ActionPickup}
	if err := s.PutEntry(plain); err != nil {
		t.Fatal(err)
	}
	got, err := s.Entries(sid)
	if err != nil || len(got) != 2 {
		t.Fatalf("entries = %+v, %v", got, err)
	}
	g := got[0]
	if g.EndedAt == nil || !g.EndedAt.Equal(end) || g.GapKind == nil || *g.GapKind != GapOff || *g.ExpenseKind != "toll" ||
		*g.FollowUp != "assign the toll to a delivery" || *g.Source != "scan" || *g.SourceRef != "20261029_log#r3" || *g.ReadConfidence != 35 {
		t.Errorf("optional fields lost: %+v", g)
	}
	p := got[1]
	if p.EndedAt != nil || p.GapKind != nil || p.ExpenseKind != nil || p.FollowUp != nil || p.Source != nil || p.SourceRef != nil || p.ReadConfidence != nil {
		t.Errorf("an entry logged live should have none of them: %+v", p)
	}
	// A gap confirmed as worked is different from none (undecided).
	worked := "worked"
	e.GapKind = &worked
	if err := s.PutEntry(e); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Entries(sid)
	if got[0].GapKind == nil || *got[0].GapKind != "worked" {
		t.Errorf("gap_kind = %v, want worked", got[0].GapKind)
	}
}

func TestMigrateAddsTheOptionalEntryColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	// The entries table as it was before ended_at, gap_kind, expense_kind, follow_up and the source fields.
	if _, err := db.Exec(`CREATE TABLE entries (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, occurred_at TEXT NOT NULL,
		odometer REAL, action TEXT NOT NULL, carrier TEXT, vendor TEXT, reason TEXT, latitude REAL, longitude REAL, address TEXT,
		pay_cents INTEGER NOT NULL DEFAULT 0, expense_cents INTEGER NOT NULL DEFAULT 0, note TEXT, hlc TEXT NOT NULL,
		deleted INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	id, sid := NewID(), NewID()
	if _, err := db.Exec(`INSERT INTO entries (id, session_id, occurred_at, action, hlc) VALUES (?, ?, '2026-10-30T09:00:00.000Z', 'pickup', 'h')`, id, sid); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Entries(sid)
	if err != nil || len(got) != 1 || got[0].EndedAt != nil || got[0].Source != nil {
		t.Fatalf("old entry after migrating = %+v, %v", got, err)
	}
	conf := 80
	if err := s.PutEntry(Entry{ID: id, SessionID: sid, OccurredAt: t0, Action: ActionPickup, Source: sp("scan"), ReadConfidence: &conf}); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.Entries(sid); got[0].ReadConfidence == nil || *got[0].ReadConfidence != 80 {
		t.Errorf("new columns do not work after migrating: %+v", got[0])
	}
}

func TestValidateRejectsBadOptionalFields(t *testing.T) {
	base := Entry{ID: NewID(), SessionID: NewID(), OccurredAt: t0, Action: ActionDelivery}
	bad, early := 101, t0.Add(-time.Minute)
	for name, mut := range map[string]func(*Entry){
		"expense kind": func(e *Entry) { e.ExpenseKind = sp("meal") },
		"source":       func(e *Entry) { e.Source = sp("phone") },
		"confidence":   func(e *Entry) { e.ReadConfidence = &bad },
		"ended before": func(e *Entry) { e.EndedAt = &early },
	} {
		e := base
		mut(&e)
		if ValidateEntry(e) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := base
	ok.ExpenseKind, ok.Source = sp("toll"), sp("scan")
	if err := ValidateEntry(ok); err != nil {
		t.Errorf("valid optional fields rejected: %v", err)
	}
}

func openTwo(t *testing.T) (*SQLiteStore, *SQLiteStore) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shared.db")
	a, err := OpenSQLiteAs(path, "tui")
	if err != nil {
		t.Fatal(err)
	}
	b, err := OpenSQLiteAs(path, "daybook")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, b
}

func allHLCs(t *testing.T, s *SQLiteStore) []string {
	t.Helper()
	rows, err := s.db.Query(`SELECT hlc FROM entries ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			t.Fatal(err)
		}
		out = append(out, h)
	}
	return out
}

// Two programs on one file, with the clock standing still: every write must still get a stamp above the
// one before it, whichever program made it.
func TestTwoProgramsOnOneFileNeverIssueTheSameOrAnOlderStamp(t *testing.T) {
	a, b := openTwo(t)
	frozen := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	a.now, b.now = func() time.Time { return frozen }, func() time.Time { return frozen }
	sid := NewID()
	for i := 0; i < 6; i++ {
		w := a
		if i%2 == 1 {
			w = b
		}
		if err := w.PutEntry(Entry{ID: NewID(), SessionID: sid, OccurredAt: at(i), Action: ActionPickup}); err != nil {
			t.Fatal(err)
		}
	}
	hs := allHLCs(t, a)
	if len(hs) != 6 {
		t.Fatalf("%d stamps", len(hs))
	}
	for i := 1; i < len(hs); i++ {
		if hs[i] <= hs[i-1] {
			t.Errorf("stamp %d (%s) is not above stamp %d (%s)", i+1, hs[i], i, hs[i-1])
		}
	}
}

func TestEachProgramHasItsOwnNodeIdAndTheFirstKeepsTheOldOne(t *testing.T) {
	a, b := openTwo(t)
	var tui, daybook string
	if err := a.db.QueryRow(`SELECT value FROM meta WHERE key = 'node_id'`).Scan(&tui); err != nil {
		t.Fatalf("the tui keeps the node_id key: %v", err)
	}
	if err := b.db.QueryRow(`SELECT value FROM meta WHERE key = 'node_id:daybook'`).Scan(&daybook); err != nil {
		t.Fatalf("another program gets its own: %v", err)
	}
	if tui == daybook || tui == "" || daybook == "" {
		t.Errorf("node ids %q and %q must be different", tui, daybook)
	}
	if !strings.HasSuffix(a.clock.Next(time.Now()), tui) || !strings.HasSuffix(b.clock.Next(time.Now()), daybook) {
		t.Error("each program's stamps carry its own node id")
	}
}

func TestTwoProgramsWritingAtOnceLoseNothingAndNeverCollide(t *testing.T) {
	a, b := openTwo(t)
	sid := NewID()
	done := make(chan error, 2)
	for _, s := range []*SQLiteStore{a, b} {
		go func(s *SQLiteStore) {
			for i := 0; i < 40; i++ {
				if err := s.PutEntry(Entry{ID: NewID(), SessionID: sid, OccurredAt: at(i), Action: ActionPickup}); err != nil {
					done <- err
					return
				}
			}
			done <- nil
		}(s)
	}
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	hs := allHLCs(t, a)
	if len(hs) != 80 {
		t.Fatalf("%d rows written, want 80", len(hs))
	}
	seen := map[string]bool{}
	for i, h := range hs {
		if seen[h] {
			t.Errorf("stamp %s was issued twice", h)
		}
		seen[h] = true
		if i > 0 && h <= hs[i-1] {
			t.Errorf("row %d's stamp %s is not above the one before it (%s)", i+1, h, hs[i-1])
		}
	}
}

func TestSessionCarrierRoundTripAndMigration(t *testing.T) {
	s, path := testStore(t)
	sess := Session{ID: NewID(), StartedAt: t0, Carrier: sp("roadie")}
	if err := s.PutSession(sess); err != nil {
		t.Fatal(err)
	}
	if open, _ := s.OpenSessions(); len(open) != 1 || open[0].Carrier == nil || *open[0].Carrier != "roadie" {
		t.Fatalf("open = %+v", open)
	}
	s.Close()

	// A database from before sessions had a carrier gets the column.
	db, _ := sql.Open("sqlite", "file:"+path)
	db.Exec(`ALTER TABLE sessions DROP COLUMN carrier`)
	db.Close()
	s2, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if open, err := s2.OpenSessions(); err != nil || len(open) != 1 || open[0].Carrier != nil {
		t.Errorf("open = %+v, %v", open, err)
	}
}

func TestDeleteSessionIsTombstone(t *testing.T) {
	s, _ := testStore(t)
	sess := Session{ID: NewID(), StartedAt: t0}
	s.PutSession(sess)
	if err := s.DeleteSession(sess.ID); err != nil {
		t.Fatal(err)
	}
	if open, _ := s.OpenSessions(); len(open) != 0 {
		t.Errorf("open = %+v", open)
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE id = ? AND deleted = 1`, sess.ID).Scan(&n)
	if n != 1 {
		t.Error("row was hard-deleted")
	}
}

func TestAnOldDatabaseKeepsItsExpenseLinksWhenTripIDBecomesEntryID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	st, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	raw, _ := sql.Open("sqlite", path)
	if _, err := raw.Exec(`ALTER TABLE entries RENAME COLUMN entry_id TO trip_id`); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	st, err = OpenSQLite(path) // opening migrates it
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var n int
	st.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('entries') WHERE name IN ('entry_id')`).Scan(&n)
	if n != 1 {
		t.Errorf("entry_id columns = %d, want 1", n)
	}
}

// Two programs share one file (the TUI and scanin): a write that finds the other one mid-write waits for it
// instead of failing with "database is locked".
func TestAWriteWaitsForAnotherProgramsWriteInsteadOfFailing(t *testing.T) {
	a, path := testStore(t)
	b, err := OpenSQLiteAs(path, "scanin")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	tx, err := a.db.Begin() // takes the write lock at once
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- b.PutSession(Session{ID: NewID(), StartedAt: t0, StartOdometer: f(1)}) }()
	select {
	case err := <-done:
		t.Fatalf("the write did not wait for the lock (err = %v)", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("after the lock was released: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the waiting write never finished")
	}
}
