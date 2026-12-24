// Tests for the adapter: the newer-schema mapping, the ordinary refusals, the encode fallback, and a round of
// Encode and Merge between two stores in both directions. Every record is made up.

package syncadapter

import (
	"bytes"
	"errors"
	"testing"
	"time"

	reposync "github.com/mattscilipoti/local-first-repo-sync/reposync-go"

	"triplog/core"
)

func openStore(t *testing.T, program string) *core.SQLiteStore {
	t.Helper()
	s, err := core.OpenSQLiteAs(t.TempDir()+"/t.db", program)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestMergeNewerSchemaIsErrStateFromNewerAppAndWritesNothing(t *testing.T) {
	a := &App{Store: openStore(t, "phone")}
	before := a.Encode()
	err := a.Merge([]byte(`{"schema":"triplog-sync/2","shifts":[]}`))
	if !errors.Is(err, reposync.ErrStateFromNewerApp) {
		t.Fatalf("err = %v, want ErrStateFromNewerApp", err)
	}
	if !bytes.Equal(before, a.Encode()) {
		t.Fatal("a refused state wrote something")
	}
}

func TestMergeForeignSchemaIsAnOrdinaryError(t *testing.T) {
	a := &App{Store: openStore(t, "phone")}
	for _, in := range []string{`{"schema":"picr-sync/1","routes":[]}`, `garbage`} {
		err := a.Merge([]byte(in))
		if err == nil || errors.Is(err, reposync.ErrStateFromNewerApp) {
			t.Errorf("%q: err = %v, want an ordinary error", in, err)
		}
	}
}

func TestEncodeFallsBackToTheEmptySnapshotWhenTheDatabaseCannotBeRead(t *testing.T) {
	s, err := core.OpenSQLiteAs(t.TempDir()+"/t.db", "phone")
	if err != nil {
		t.Fatal(err)
	}
	a := &App{Store: s}
	s.Close()
	got := a.Encode()
	if a.EncodeError() == nil {
		t.Fatal("the failure must be kept for EncodeError")
	}
	if Schema(got) != core.SyncSchema {
		t.Fatalf("fallback = %q; it must be a valid snapshot, not nothing", got)
	}
	// and merging it anywhere changes nothing
	other := openStore(t, "tui")
	if c, err := other.MergeSyncState(got); err != nil || c.Changed() {
		t.Fatalf("merging the fallback: %+v, %v", c, err)
	}
}

func TestTwoDevicesConvergeThroughEncodeAndMerge(t *testing.T) {
	phone, tui := openStore(t, "phone"), openStore(t, "tui")
	pa, ta := &App{Store: phone}, &App{Store: tui}
	t0 := time.Date(2026, 10, 30, 9, 0, 0, 0, time.UTC)
	sh := core.Session{ID: core.NewID(), StartedAt: t0}
	if err := phone.PutSession(sh); err != nil {
		t.Fatal(err)
	}
	e := core.Entry{ID: core.NewID(), SessionID: sh.ID, OccurredAt: t0.Add(time.Minute), Action: "pickup"}
	if err := phone.PutEntry(e); err != nil {
		t.Fatal(err)
	}
	// the TUI works on the same shift too, and ends it
	if err := ta.Merge(pa.Encode()); err != nil {
		t.Fatal(err)
	}
	end := t0.Add(time.Hour)
	sh.EndedAt, sh.EndOdometer = &end, new(float64)
	if err := tui.PutSession(sh); err != nil {
		t.Fatal(err)
	}
	e2 := core.Entry{ID: core.NewID(), SessionID: sh.ID, OccurredAt: t0.Add(2 * time.Minute), Action: "delivery"}
	if err := phone.PutEntry(e2); err != nil {
		t.Fatal(err)
	}
	if err := ta.Merge(pa.Encode()); err != nil {
		t.Fatal(err)
	}
	if err := pa.Merge(ta.Encode()); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pa.Encode(), ta.Encode()) {
		t.Fatal("the two devices did not end the same")
	}
	if open, _ := phone.OpenSessions(); len(open) != 0 {
		t.Fatalf("the shift the TUI ended is still open on the phone: %+v", open)
	}
}
