// Tests for sync commands and the screen around things that can lose a key or move the selection. Made-up data only.

package main

import (
	"bufio"
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEachDatabaseFileHasItsOwnConnection(t *testing.T) {
	dir := t.TempDir()
	if a, b := syncStatePath(filepath.Join(dir, "triplog.db")), syncStatePath(filepath.Join(dir, "test.db")); a == b {
		t.Fatalf("both use %s", a)
	}
}

func TestJoinAsksBeforeReplacingAConnection(t *testing.T) {
	useFake(t)
	d := newSyncDev(t)
	_, out, _ := d.run(true, "setup")
	link := linkIn(t, out)
	var errOut bytes.Buffer
	io_ := syncIO{in: bufio.NewReader(strings.NewReader("")), out: &bytes.Buffer{}, errOut: &errOut} // no terminal, no -yes
	other := "triplog://sync#repo=owner/other&secret=BBBBBBBBBBBBBBBBBBBBBB"
	if code := runSync([]string{"join", other}, d.store, d.dbPath, true, io_); code == 0 || !strings.Contains(errOut.String(), "already syncs") {
		t.Fatalf("join over a connection: %d %q", code, errOut.String())
	}
	if _, now, _ := d.run(true, "link"); strings.TrimSpace(now) != link {
		t.Fatal("the connection changed without a yes")
	}
}

func TestTheSyncSettingsAreOpenedForWritingOnceAtATime(t *testing.T) {
	useFake(t)
	d := newSyncDev(t)
	d.run(true, "setup")
	_, release, err := openRunner(d.store, d.dbPath) // what an open TUI holds
	if err != nil {
		t.Fatal(err)
	}
	if _, again, err := openRunner(d.store, d.dbPath); !errors.Is(err, errSyncBusy) {
		again()
		t.Fatalf("a second open: %v", err)
	}
	for _, args := range [][]string{{"stop"}, {"now"}, {"join", "x"}, {"token"}, {"record", "restore", "x"}} {
		if code, _, e := d.run(true, args...); code == 0 || !strings.Contains(e, "another triplog") {
			t.Errorf("%v: %d %q", args, code, e)
		}
	}
	release()
	if code, _, e := d.run(true, "stop"); code != 0 {
		t.Fatalf("after the release: %q", e)
	}
}

// folder is every file beside the database that belongs to sync, with its contents.
func folder(t *testing.T, dbPath string) map[string]string {
	t.Helper()
	paths, err := filepath.Glob(syncStatePath(dbPath) + "*")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out[p] = string(b)
	}
	return out
}

func TestCommandsThatOnlyLookWorkWhileTheAppIsOpenAndWriteNothing(t *testing.T) {
	useFake(t)
	d := newSyncDev(t)
	if code, _, e := d.run(true, "status"); code != 0 || len(folder(t, d.dbPath)) != 0 {
		t.Fatalf("status before setup made %v (%q)", folder(t, d.dbPath), e)
	}
	d.run(true, "setup")
	_, release, err := openRunner(d.store, d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := d.store.PutSession(Session{ID: "7a7f0a0e-0b5c-4e53-9a53-777777777777", StartedAt: t0}); err != nil {
		t.Fatal(err)
	}
	before := folder(t, d.dbPath)
	code, out, e := d.run(true, "status")
	if code != 0 || !strings.Contains(out, testRepo) || !strings.Contains(out, "unpublished edits: yes") || strings.Contains(out, "[syncing]") || strings.Contains(out, "could not be saved") {
		t.Errorf("status: %d %q %q", code, out, e)
	}
	if code, _, e := d.run(true, "link"); code != 0 {
		t.Errorf("link: %q", e)
	}
	if code, _, e := d.run(true, "record", "save", filepath.Join(t.TempDir(), "r.json")); code != 0 {
		t.Errorf("record save: %q", e)
	}
	if after := folder(t, d.dbPath); !maps.Equal(before, after) {
		t.Error("a command that only looks changed the sync files")
	}
}

// At a terminal, replacing a key warns, offers a recovery record of the current one, then asks.
func TestJoinOffersARecoveryRecordBeforeReplacingTheKey(t *testing.T) {
	useFake(t)
	d := newSyncDev(t)
	_, out, _ := d.run(true, "setup")
	link := linkIn(t, out)
	record := filepath.Join(t.TempDir(), "old.json")
	other := "triplog://sync#repo=owner/data&secret=BBBBBBBBBBBBBBBBBBBBBB&project=triplog"
	join := func(answers string) (int, string) {
		var errOut bytes.Buffer
		io_ := syncIO{in: bufio.NewReader(strings.NewReader(answers)), out: &bytes.Buffer{}, errOut: &errOut, terminal: true, stdinFd: -1}
		return runSync([]string{"join", other}, d.store, d.dbPath, true, io_), errOut.String()
	}
	if code, e := join(record + "\nn\n"); code == 0 || !strings.Contains(e, "may not be saved anywhere else") {
		t.Fatalf("a no: %d %q", code, e)
	}
	if raw, err := os.ReadFile(record); err != nil || !strings.Contains(string(raw), "local-first-recovery") {
		t.Fatalf("no record of the current key: %v", err)
	}
	if _, now, _ := d.run(true, "link"); strings.TrimSpace(now) != link {
		t.Fatal("the connection changed without a yes")
	}
	// the record exists now, so saving over it fails and the key is kept
	if code, _ := join(record + "\ny\n"); code == 0 {
		t.Fatal("replaced the key although the record was not saved")
	}
	if _, now, _ := d.run(true, "link"); strings.TrimSpace(now) != link {
		t.Fatal("the connection changed")
	}
	join("\ny\n")
	if _, now, _ := d.run(true, "link"); !strings.Contains(now, "BBBBBBBBBBBBBBBBBBBBBB") {
		t.Fatalf("a yes did not replace the key: %q", now)
	}
}

func TestSyncTokenGivesANewTokenAndKeepsTheKey(t *testing.T) {
	useFake(t)
	d := newSyncDev(t)
	_, out, _ := d.run(true, "setup")
	link := linkIn(t, out)
	if code, _, e := d.run(true, "token"); code != 0 {
		t.Fatalf("token: %q", e)
	}
	if _, now, _ := d.run(true, "link"); strings.TrimSpace(now) != link {
		t.Fatal("the key changed")
	}
}

func TestStartSyncShowsWhoWroteTheRowsAlreadyListed(t *testing.T) {
	useFake(t)
	d := newSyncDev(t)
	d.run(true, "setup")
	if err := d.store.PutSession(Session{ID: "7a7f0a0e-0b5c-4e53-9a53-333333333333", StartedAt: t0}); err != nil {
		t.Fatal(err)
	}
	m := newModel(d.store, func() time.Time { return t0 })
	release, err := startSync(&m, d.store, d.dbPath, m.now)
	if err != nil || m.sync == nil {
		t.Fatalf("sync not started: %v", err)
	}
	if _, again, err := openRunner(d.store, d.dbPath); !errors.Is(err, errSyncBusy) {
		again()
		t.Errorf("a second open while the screen holds the settings: %v", err)
	}
	release()
	if _, again, err := openRunner(d.store, d.dbPath); err != nil {
		t.Errorf("after the release: %v", err)
	} else {
		again()
	}
	if len(m.writers) == 0 {
		t.Fatal("no writers read")
	}
}

func TestABackgroundReloadKeepsTheSelectedEntry(t *testing.T) {
	s, _ := testStore(t)
	sh := Session{ID: "7a7f0a0e-0b5c-4e53-9a53-444444444444", StartedAt: t0}
	if err := s.PutSession(sh); err != nil {
		t.Fatal(err)
	}
	put := func(id string, min int) {
		if err := s.PutEntry(Entry{ID: id, SessionID: sh.ID, OccurredAt: t0.Add(time.Duration(min) * time.Minute), Action: ActionPickup}); err != nil {
			t.Fatal(err)
		}
	}
	a, b, c := NewID(), NewID(), NewID()
	put(a, 1)
	put(b, 2)
	m := newModel(s, func() time.Time { return t0 })
	m.cursor = 0
	put(c, 0) // arrives ahead of the selected one
	m.reloadKeepingSelection()
	if m.entries[m.cursor].ID != a {
		t.Fatalf("selected %s, want %s", m.entries[m.cursor].ID, a)
	}
}
