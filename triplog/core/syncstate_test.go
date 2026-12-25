// Tests for the sync state: encode is deterministic and complete (tombstones too), merge is per row by hlc,
// idempotent and independent of order, the schema is checked before anything is written, every stamp read reaches
// the clock, a gig's local link survives, and neither a merge nor a table sync does not carry raises the change notice.
// Every record here is made up.

package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func syncStoreAs(t *testing.T, program string) *SQLiteStore {
	t.Helper()
	s, err := OpenSQLiteAs(t.TempDir()+"/t.db", program)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func mustEncode(t *testing.T, s *SQLiteStore) []byte {
	t.Helper()
	b, err := s.EncodeSyncState()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustMerge(t *testing.T, s *SQLiteStore, b []byte) SyncMergeCounts {
	t.Helper()
	c, err := s.MergeSyncState(b)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// seedPhone puts one shift, two entries (one deleted) and a gig into s.
func seedPhone(t *testing.T, s *SQLiteStore) (shift Session, e1, e2 Entry) {
	t.Helper()
	shift = Session{ID: NewID(), StartedAt: t0, StartOdometer: f(100), Tax: &SessionTax{StartPlace: "home"}, PayCents: 1234}
	if err := s.PutSession(shift); err != nil {
		t.Fatal(err)
	}
	e1 = Entry{ID: NewID(), SessionID: shift.ID, OccurredAt: at(5), Action: "pickup", Vendor: sp("Test Store"), Odometer: f(101)}
	e2 = Entry{ID: NewID(), SessionID: shift.ID, OccurredAt: at(9), Action: "delivery", PayCents: 700, Blank: []string{BlankTime}}
	for _, e := range []Entry{e1, e2} {
		if err := s.PutEntry(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteEntry(e2.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.PutGig(Gig{ID: NewID(), HLC: "0000000000001-0000-picr", AcceptedAt: at(1), Carrier: "Roadie", PayCents: 900, Miles: 3.5}); err != nil {
		t.Fatal(err)
	}
	return shift, e1, e2
}

func TestSyncEncodeIsDeterministicAndStartsWithSchema(t *testing.T) {
	s := syncStoreAs(t, "tui")
	seedPhone(t, s)
	a, b := mustEncode(t, s), mustEncode(t, s)
	if !bytes.Equal(a, b) {
		t.Fatal("two encodes of the same data differ")
	}
	if !strings.HasPrefix(string(a), `{"schema":"triplog-sync/1",`) {
		t.Fatalf("schema is not the first field: %.60s", a)
	}
	var st struct {
		Shifts  []map[string]any
		Entries []map[string]any
		Gigs    []map[string]any
	}
	if err := json.Unmarshal(a, &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Shifts) != 1 || len(st.Entries) != 2 || len(st.Gigs) != 1 {
		t.Fatalf("shifts, entries, gigs = %d, %d, %d; want 1, 2, 1 (the deleted entry is kept as a tombstone)", len(st.Shifts), len(st.Entries), len(st.Gigs))
	}
	if _, ok := st.Entries[0]["shiftId"]; !ok {
		t.Error("an entry's link is shiftId")
	}
	if _, ok := st.Shifts[0]["tax"].(map[string]any); !ok {
		t.Errorf("tax is an object on the shift, got %T", st.Shifts[0]["tax"])
	}
	if _, ok := st.Gigs[0]["session_id"]; ok {
		t.Error("a gig's link to a shift is local and must not be in the snapshot")
	}
}

func TestSyncEmptyEncodeHasEmptyListsNotNull(t *testing.T) {
	b := mustEncode(t, syncStoreAs(t, "tui"))
	if !bytes.Contains(b, []byte(`"shifts":[]`)) || !bytes.Contains(b, []byte(`"entries":[]`)) || !bytes.Contains(b, []byte(`"gigs":[]`)) {
		t.Fatalf("empty database: %s", b)
	}
}

func TestSyncMergeCopiesEverythingAndIsIdempotent(t *testing.T) {
	a, b := syncStoreAs(t, "tui"), syncStoreAs(t, "phone")
	shift, e1, e2 := seedPhone(t, a)
	snap := mustEncode(t, a)

	c := mustMerge(t, b, snap)
	if c.ShiftsAdded != 1 || c.EntriesAdded != 2 || c.GigsAdded != 1 {
		t.Fatalf("counts = %+v", c)
	}
	if !bytes.Equal(mustEncode(t, b), snap) {
		t.Fatal("after one merge the second database does not encode to the same bytes")
	}
	if got, _ := b.Entries(shift.ID); len(got) != 1 || got[0].ID != e1.ID || got[0].Vendor == nil || *got[0].Vendor != "Test Store" {
		t.Fatalf("live entries = %+v (the tombstone %s must stay hidden)", got, e2.ID)
	}
	if c := mustMerge(t, b, snap); c.Changed() {
		t.Fatalf("merging the same snapshot again changed %+v", c)
	}
	evs, _ := b.Evidence()
	if len(evs) != 1 || evs[0].Kind != EvSyncMerged {
		t.Fatalf("evidence = %+v; want one %s record, from the first merge only", evs, EvSyncMerged)
	}
	if strings.Contains(evs[0].Detail, "Test Store") {
		t.Error("the evidence record holds row content; it must hold counts only")
	}
}

func TestSyncLaterHlcWinsPerRowInEitherOrder(t *testing.T) {
	a, b := syncStoreAs(t, "tui"), syncStoreAs(t, "phone")
	shift, e1, _ := seedPhone(t, a)
	mustMerge(t, b, mustEncode(t, a))

	// A edits the shift, then B edits the same shift later and deletes the entry.
	shift.PayCents = 1
	if err := a.PutSession(shift); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond) // an hlc starts with wall milliseconds; within one the node id breaks the tie
	later := shift
	later.PayCents = 2
	if err := b.PutSession(later); err != nil {
		t.Fatal(err)
	}
	if err := b.DeleteEntry(e1.ID); err != nil {
		t.Fatal(err)
	}
	sa, sb := mustEncode(t, a), mustEncode(t, b)

	a2, b2 := syncStoreAs(t, "x"), syncStoreAs(t, "y")
	mustMerge(t, a2, sa)
	mustMerge(t, a2, sb)
	mustMerge(t, b2, sb)
	mustMerge(t, b2, sa)
	if !bytes.Equal(mustEncode(t, a2), mustEncode(t, b2)) {
		t.Fatal("the order of the snapshots changed the result")
	}
	var pay int
	if err := a2.db.QueryRow(`SELECT pay_cents FROM sessions WHERE id = ?`, shift.ID).Scan(&pay); err != nil || pay != 2 {
		t.Fatalf("pay = %d, %v; the later write (pay 2) must win", pay, err)
	}
	if got, _ := a2.Entries(shift.ID); len(got) != 0 {
		t.Fatalf("the tombstone with the later hlc must delete the entry, got %+v", got)
	}
}

func TestSyncTombstoneSurvivesAndALaterLiveRowBringsTheRowBack(t *testing.T) {
	a, b := syncStoreAs(t, "tui"), syncStoreAs(t, "phone")
	shift, e1, _ := seedPhone(t, a)
	mustMerge(t, b, mustEncode(t, a))
	if err := a.DeleteEntry(e1.ID); err != nil {
		t.Fatal(err)
	}
	mustMerge(t, b, mustEncode(t, a))
	if e, _ := b.Entry(e1.ID); e != nil {
		t.Fatal("the delete did not reach b")
	}
	// An older live copy does not bring it back...
	old := syncStoreAs(t, "old")
	mustMerge(t, old, snapshotBefore(t, a, shift, e1))
	mustMerge(t, b, mustEncode(t, old))
	if e, _ := b.Entry(e1.ID); e != nil {
		t.Fatal("an older live copy brought a deleted entry back")
	}
	// ...but a later edit does.
	e1.Note = sp("again")
	if err := b.PutEntry(e1); err != nil {
		t.Fatal(err)
	}
	mustMerge(t, a, mustEncode(t, b))
	if e, _ := a.Entry(e1.ID); e == nil || e.Note == nil || *e.Note != "again" {
		t.Fatalf("a later live row must bring the entry back, got %+v", e)
	}
}

// snapshotBefore builds a store that holds the shift and entry as they were first written.
func snapshotBefore(t *testing.T, like *SQLiteStore, shift Session, e Entry) []byte {
	t.Helper()
	s := syncStoreAs(t, "before")
	// stamps below the ones a and b issued in this test (their wall time is now)
	if err := s.PutSession(shift); err != nil {
		t.Fatal(err)
	}
	if err := s.PutEntry(e); err != nil {
		t.Fatal(err)
	}
	raw := mustEncode(t, s)
	return bytes.ReplaceAll(raw, []byte(`"hlc":"`), []byte(`"hlc":"0000000000001-0000-`))
}

func TestSyncSchemaRefusals(t *testing.T) {
	s := syncStoreAs(t, "tui")
	seedPhone(t, s)
	before := mustEncode(t, s)
	evBefore, _ := s.Evidence()

	if _, err := s.MergeSyncState([]byte(`{"schema":"triplog-sync/2","shifts":[{"id":"x"}]}`)); !errors.Is(err, ErrSyncStateNewer) {
		t.Fatalf("newer schema: err = %v, want ErrSyncStateNewer", err)
	}
	for _, bad := range []string{
		`{"schema":"picr-sync/1"}`, `{"schema":"triplog-sync/x"}`, `{"schema":"triplog-sync/0"}`, `{}`, `not json`, ``,
	} {
		_, err := s.MergeSyncState([]byte(bad))
		if err == nil || errors.Is(err, ErrSyncStateNewer) {
			t.Errorf("%q: err = %v, want an ordinary error", bad, err)
		}
	}
	if !bytes.Equal(before, mustEncode(t, s)) {
		t.Fatal("a refused snapshot wrote something")
	}
	if evAfter, _ := s.Evidence(); len(evAfter) != len(evBefore) {
		t.Fatal("a refused snapshot wrote evidence")
	}
}

func TestSyncFailedMergeWritesNothing(t *testing.T) {
	s := syncStoreAs(t, "tui")
	before := mustEncode(t, s)
	// the first shift is fine, the second has no hlc: the whole merge fails and the first is not kept
	bad := `{"schema":"triplog-sync/1","shifts":[
		{"id":"a","startedAt":"2026-01-01T00:00:00.000Z","hlc":"0000000000009-0000-z","deleted":false},
		{"id":"b","startedAt":"2026-01-01T00:00:00.000Z"}]}`
	if _, err := s.MergeSyncState([]byte(bad)); err == nil {
		t.Fatal("a row without an hlc must fail the merge")
	}
	if !bytes.Equal(before, mustEncode(t, s)) {
		t.Fatal("a failed merge left rows behind")
	}
}

func TestSyncUnknownFieldsAreIgnored(t *testing.T) {
	s := syncStoreAs(t, "tui")
	in := `{"schema":"triplog-sync/1","future":1,"shifts":[
		{"id":"a","startedAt":"2026-01-01T00:00:00.000Z","hlc":"0000000000009-0000-z","deleted":false,"somethingNew":[1,2]}]}`
	if c := mustMerge(t, s, []byte(in)); c.ShiftsAdded != 1 {
		t.Fatalf("counts = %+v", c)
	}
}

func TestSyncEveryStampReadReachesTheClockAndTheStoredNewest(t *testing.T) {
	s := syncStoreAs(t, "tui")
	future := "9999999999999-0000-z"
	in := `{"schema":"triplog-sync/1","shifts":[{"id":"a","startedAt":"2026-01-01T00:00:00.000Z","hlc":"` + future + `","deleted":false}]}`
	mustMerge(t, s, []byte(in))

	// 1. the clock itself (not the stored value, which the write path also reads) is above the stamp read
	if h := s.clock.Next(s.now()); h <= future {
		t.Fatalf("the clock issues %s, not above the stamp read %s", h, future)
	}
	// 2. the stored newest stamp is, so another program, or this one after a restart, is also above it
	var last string
	if err := s.db.QueryRow(`SELECT value FROM meta WHERE key = 'last_hlc'`).Scan(&last); err != nil || last != future {
		t.Fatalf("stored last_hlc = %q, %v; want %q", last, err, future)
	}
	// 3. and the next local write is above it
	sess := Session{ID: NewID(), StartedAt: t0}
	if err := s.PutSession(sess); err != nil {
		t.Fatal(err)
	}
	var h string
	s.db.QueryRow(`SELECT hlc FROM sessions WHERE id = ?`, sess.ID).Scan(&h)
	if h <= future {
		t.Fatalf("the next local stamp %s is not above the stamp read %s", h, future)
	}
}

func TestSyncGigLocalLinkSurvivesAndNewGigsGetNone(t *testing.T) {
	a, b := syncStoreAs(t, "tui"), syncStoreAs(t, "phone")
	shift, _, _ := seedPhone(t, a)
	mustMerge(t, b, mustEncode(t, a))
	var gigID string
	a.db.QueryRow(`SELECT id FROM gigs`).Scan(&gigID)

	if g, _ := b.Gig(gigID); g == nil || g.SessionID != nil {
		t.Fatalf("a new gig must arrive with no local link, got %+v", g)
	}
	link := shift.ID
	if err := b.LinkGig(gigID, &link); err != nil {
		t.Fatal(err)
	}
	// a replaces the gig with a later write; b's link must stay
	g, _ := a.Gig(gigID)
	g.HLC = "9000000000000-0000-picr"
	g.PayCents = 1
	if err := a.PutGig(*g); err != nil {
		t.Fatal(err)
	}
	if c := mustMerge(t, b, mustEncode(t, a)); c.GigsReplaced != 1 {
		t.Fatalf("counts = %+v", c)
	}
	got, _ := b.Gig(gigID)
	if got.PayCents != 1 || got.SessionID == nil || *got.SessionID != link {
		t.Fatalf("gig = %+v; the later write must win and the local link must stay", got)
	}
}

func TestSyncTwoOpenShiftsAndOrphanEntriesAreKept(t *testing.T) {
	a, b := syncStoreAs(t, "tui"), syncStoreAs(t, "phone")
	if err := a.PutSession(Session{ID: NewID(), StartedAt: t0}); err != nil {
		t.Fatal(err)
	}
	if err := b.PutSession(Session{ID: NewID(), StartedAt: at(30)}); err != nil {
		t.Fatal(err)
	}
	orphan := Entry{ID: NewID(), SessionID: NewID(), OccurredAt: at(2), Action: "pickup"}
	if err := b.PutEntry(orphan); err != nil {
		t.Fatal(err)
	}
	mustMerge(t, a, mustEncode(t, b))
	open, _ := a.OpenSessions()
	if len(open) != 2 {
		t.Fatalf("open shifts = %d, want 2", len(open))
	}
	if e, _ := a.Entry(orphan.ID); e == nil {
		t.Fatal("an entry whose shift is missing must be kept, not dropped")
	}
}

func TestSyncChangeNotice(t *testing.T) {
	a, b := syncStoreAs(t, "tui"), syncStoreAs(t, "phone")
	n := 0
	b.SetOnChange(func() { n++ })
	shift, e1, _ := seedPhone(t, a)

	mustMerge(t, b, mustEncode(t, a))
	if n != 0 {
		t.Fatalf("a merge raised the change notice %d times", n)
	}
	if err := b.AppendEvidence("x", "y", map[string]any{}); err != nil || n != 0 {
		t.Fatalf("evidence is not synced, so it must not raise the notice (n=%d, %v)", n, err)
	}
	if _, _, err := b.RegisterDocument("scan.png", "scanin/scan.png", []byte("made up")); err != nil || n != 0 {
		t.Fatalf("a document is not synced, so it must not raise the notice (n=%d, %v)", n, err)
	}
	var gigID string
	b.db.QueryRow(`SELECT id FROM gigs`).Scan(&gigID)
	l := shift.ID
	if err := b.LinkGig(gigID, &l); err != nil || n != 0 {
		t.Fatalf("a gig's local link is not an edit (n=%d, %v)", n, err)
	}
	for i, edit := range []func() error{
		func() error { return b.PutSession(shift) },
		func() error { return b.PutEntry(e1) },
		func() error { return b.DeleteEntry(e1.ID) },
		func() error { return b.DeleteSession(shift.ID) },
		func() error { return b.PutGig(Gig{ID: NewID(), HLC: "0000000000002-0000-picr"}) },
	} {
		before := n
		if err := edit(); err != nil {
			t.Fatal(err)
		}
		if n != before+1 {
			t.Errorf("edit %d raised the change notice %d times, want once", i, n-before)
		}
	}
}

func TestSyncDirtyMarkSurvivesAReopenAndIsClearedOnlyForTheStampPublished(t *testing.T) {
	path := t.TempDir() + "/t.db"
	s, err := OpenSQLiteAs(path, "phone")
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := s.SyncDirty(); d != "" {
		t.Fatalf("a new database is marked dirty: %q", d)
	}
	sh := Session{ID: NewID(), StartedAt: t0}
	if err := s.PutSession(sh); err != nil {
		t.Fatal(err)
	}
	first, _ := s.SyncDirty()
	if first == "" {
		t.Fatal("an edit did not mark the data dirty")
	}
	s.Close()
	s, err = OpenSQLiteAs(path, "phone") // the app was closed with the edit unpublished
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if d, _ := s.SyncDirty(); d != first {
		t.Fatalf("the mark did not survive a reopen: %q, want %q", d, first)
	}
	// an edit made while the round ran has a newer stamp, so publishing the old one must not clear it
	if err := s.PutEntry(Entry{ID: NewID(), SessionID: sh.ID, OccurredAt: at(1), Action: "pickup"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SyncPublished(first); err != nil {
		t.Fatal(err)
	}
	second, _ := s.SyncDirty()
	if second == "" || second == first {
		t.Fatalf("an edit made after the stamp that was published lost its mark (%q)", second)
	}
	if err := s.SyncPublished(second); err != nil {
		t.Fatal(err)
	}
	if d, _ := s.SyncDirty(); d != "" {
		t.Fatalf("the mark is still set after publishing its stamp: %q", d)
	}
}

func TestSyncDirtyIsNotSetByAMergeOrByTablesSyncDoesNotCarry(t *testing.T) {
	a, b := syncStoreAs(t, "tui"), syncStoreAs(t, "phone")
	seedPhone(t, a)
	mustMerge(t, b, mustEncode(t, a))
	b.AppendEvidence("x", "y", map[string]any{})
	b.RegisterDocument("scan.png", "scanin/scan.png", []byte("made up"))
	if d, _ := b.SyncDirty(); d != "" {
		t.Fatalf("a merge, evidence or a document marked the data dirty: %q (that would publish after every merge, R8)", d)
	}
}

// ---- who wrote a row last

func TestWriterKindsFollowTheLatestWriterAcrossAMerge(t *testing.T) {
	phone, tui := syncStoreAs(t, "phone"), syncStoreAs(t, "tui")
	shift, e1, _ := seedPhone(t, phone)
	mustMerge(t, tui, mustEncode(t, phone))
	got, err := tui.WriterKinds()
	if err != nil {
		t.Fatal(err)
	}
	if got[shift.ID] != "phone" || got[e1.ID] != "phone" {
		t.Fatalf("rows the phone wrote, seen on the tui: %v", got)
	}
	time.Sleep(3 * time.Millisecond) // a later stamp, not the same millisecond
	e1.Note = sp("edited on the tui")
	if err := tui.PutEntry(e1); err != nil {
		t.Fatal(err)
	}
	got, _ = tui.WriterKinds()
	if got[e1.ID] != "tui" || got[shift.ID] != "phone" {
		t.Fatalf("after a tui edit of one entry: %v", got)
	}
	mustMerge(t, phone, mustEncode(t, tui)) // and the phone sees the same
	if back, _ := phone.WriterKinds(); back[e1.ID] != "tui" || back[shift.ID] != "phone" {
		t.Fatalf("seen on the phone: %v", back)
	}
	// A deleted row is not listed.
	if err := tui.DeleteEntry(e1.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ = tui.WriterKinds(); got[e1.ID] != "" {
		t.Fatalf("a deleted entry is listed: %v", got)
	}
}

func TestAnOlderNodeIdIsPrefixedAtOpenAndItsOldRowsStillResolveHere(t *testing.T) {
	path := t.TempDir() + "/t.db"
	old, err := OpenSQLiteAs(path, "tui")
	if err != nil {
		t.Fatal(err)
	}
	// Make the database look as one from before node ids carried the program: a bare id, and a row it stamped.
	oldRow := Session{ID: NewID(), StartedAt: t0}
	if err := old.PutSession(oldRow); err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.Exec(`UPDATE meta SET value = 'plain-old-node' WHERE key = 'node_id'`); err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.Exec(`UPDATE sessions SET hlc = '0000000000001-0000-plain-old-node' WHERE id = ?`, oldRow.ID); err != nil {
		t.Fatal(err)
	}
	old.Close()

	s, err := OpenSQLiteAs(path, "tui")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	newRow := Session{ID: NewID(), StartedAt: t0}
	if err := s.PutSession(newRow); err != nil {
		t.Fatal(err)
	}
	var hlc string
	if err := s.db.QueryRow(`SELECT hlc FROM sessions WHERE id = ?`, newRow.ID).Scan(&hlc); err != nil || !strings.HasSuffix(hlc, "-tui:plain-old-node") {
		t.Fatalf("a new stamp on an older database: %q (%v); other devices could not tell who wrote it", hlc, err)
	}
	got, _ := s.WriterKinds()
	if got[newRow.ID] != "tui" || got[oldRow.ID] != "tui" {
		t.Fatalf("new and old rows on the same database: %v", got)
	}
	// Another device's old stamp is unknown, and so is a stamp that does not parse.
	if _, err := s.db.Exec(`UPDATE sessions SET hlc = '0000000000001-0000-someone-else' WHERE id = ?`, oldRow.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.WriterKinds(); got[oldRow.ID] != "" {
		t.Fatalf("an unknown writer was given a kind: %v", got)
	}
	if stampKind("short", nil) != "" {
		t.Fatal("a short stamp has a kind")
	}
}
