// Tests for Check: the counts are right, an old database that lacks newer columns and tables is read, the file is
// never changed (and a missing one never created), and the comparison counts shared and one-sided ids. All data is made up.

package core

import (
	"crypto/sha256"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"
)

func fileHash(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(b)
	return string(h[:])
}

func TestCheckCountsWhatTheDatabaseHolds(t *testing.T) {
	path := t.TempDir() + "/t.db"
	s, err := OpenSQLiteAs(path, "tui")
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 10, 30, 9, 0, 0, 0, time.UTC)
	end := t0.Add(time.Hour)
	done := Session{ID: NewID(), StartedAt: t0, EndedAt: &end}
	open := Session{ID: NewID(), StartedAt: t0.Add(24 * time.Hour)}
	gone := Session{ID: NewID(), StartedAt: t0.Add(48 * time.Hour)}
	for _, x := range []Session{done, open, gone} {
		if err := s.PutSession(x); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteSession(gone.ID); err != nil {
		t.Fatal(err)
	}
	put := func(e Entry) {
		t.Helper()
		if err := s.PutEntry(e); err != nil {
			t.Fatal(err)
		}
	}
	put(Entry{ID: NewID(), SessionID: done.ID, OccurredAt: t0, Action: "delivery", PayCents: 700})
	put(Entry{ID: NewID(), SessionID: done.ID, OccurredAt: t0, Action: "delivery", PayCents: 550, ExpenseCents: 125})
	put(Entry{ID: NewID(), SessionID: open.ID, OccurredAt: t0, Action: "pickup"})
	del := Entry{ID: NewID(), SessionID: done.ID, OccurredAt: t0, Action: "gas", ExpenseCents: 9999}
	put(del)
	if err := s.DeleteEntry(del.ID); err != nil {
		t.Fatal(err)
	}
	put(Entry{ID: NewID(), SessionID: gone.ID, OccurredAt: t0, Action: "pickup"}) // its shift is deleted
	s.Close()

	r, err := CheckDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	if r.ShiftsLive != 2 || r.ShiftsEnded != 1 || r.ShiftsOpen != 1 || r.ShiftsDeleted != 1 {
		t.Errorf("shifts: %+v", r)
	}
	if r.EntriesLive != 4 || r.EntriesDeleted != 1 || r.EntriesByAction["delivery"] != 2 || r.EntriesByAction["pickup"] != 2 || r.EntriesByAction["gas"] != 0 {
		t.Errorf("entries: %+v", r)
	}
	if r.PayCents != 1250 || r.ExpenseCents != 125 {
		t.Errorf("money: pay %d expenses %d (a deleted entry must not count)", r.PayCents, r.ExpenseCents)
	}
	if r.OrphanEntries != 1 {
		t.Errorf("orphans = %d, want the one whose shift is deleted", r.OrphanEntries)
	}
	if r.FirstShift == "" || r.FirstShift >= r.LastShift {
		t.Errorf("first %q last %q", r.FirstShift, r.LastShift)
	}
	for _, want := range []string{"2 live (1 ended, 1 open), 1 deleted", "pay $12.50, expenses $1.25", "1 live entries have no live shift"} {
		if !strings.Contains(r.Text(), want) {
			t.Errorf("text lacks %q:\n%s", want, r.Text())
		}
	}
}

func TestCheckNeverChangesTheFileAndNeverCreatesOne(t *testing.T) {
	path := t.TempDir() + "/t.db"
	s, err := OpenSQLiteAs(path, "tui")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PutSession(Session{ID: NewID(), StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	s.Close() // checkpoints the write-ahead log into the file
	before := fileHash(t, path)
	if _, err := CheckDatabase(path); err != nil {
		t.Fatal(err)
	}
	if fileHash(t, path) != before {
		t.Fatal("check changed the database file")
	}
	missing := t.TempDir() + "/nope.db"
	if _, err := CheckDatabase(missing); err == nil {
		t.Fatal("a missing database was not an error")
	}
	if _, err := os.Stat(missing); err == nil {
		t.Fatal("check created a database")
	}
}

func TestCheckReadsAnOldDatabaseWithoutNewerColumnsOrTables(t *testing.T) {
	path := t.TempDir() + "/old.db"
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE sessions (id TEXT PRIMARY KEY, started_at TEXT NOT NULL, ended_at TEXT)`,
		`CREATE TABLE entries (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, action TEXT NOT NULL)`,
		`INSERT INTO sessions VALUES ('s1', '2025-01-01T09:00:00Z', '2025-01-01T10:00:00Z')`,
		`INSERT INTO entries VALUES ('e1', 's1', 'delivery')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	r, err := CheckDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	if r.ShiftsLive != 1 || r.ShiftsEnded != 1 || r.EntriesLive != 1 || r.GigsLive != 0 || r.OrphanEntries != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestCheckCompareCountsSharedAndOneSidedIds(t *testing.T) {
	a := CheckReport{ShiftIDs: []string{"s1", "s2", "s3"}, EntryIDs: []string{"e1", "e2"}}
	b := CheckReport{ShiftIDs: []string{"s3", "s4"}, EntryIDs: []string{"e1", "e2"}}
	got := CheckCompare(a, b)
	for _, want := range []string{"shifts   1 in both, 2 only in the first, 1 only in the second; merged: 4 live", "entries  2 in both, 0 only in the first, 0 only in the second; merged: 2 live"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if digest([]string{"a", "b"}) == digest([]string{"a", "c"}) || digest([]string{"a"}) != digest([]string{"a"}) {
		t.Error("digest")
	}
}
