// Tests for sync commands and the screen around things that can lose a key or move the selection. Made-up data only.

package main

import (
	"bufio"
	"bytes"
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

func TestSyncCommandsThatWriteAreRefusedWhileAnotherHasTheSettings(t *testing.T) {
	useFake(t)
	d := newSyncDev(t)
	d.run(true, "setup")
	release, err := lockSync(d.dbPath) // what an open TUI holds
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"stop"}, {"now"}, {"join", "x"}, {"token"}, {"record", "restore", "x"}} {
		if code, _, e := d.run(true, args...); code == 0 || !strings.Contains(e, "another triplog") {
			t.Errorf("%v: %d %q", args, code, e)
		}
	}
	if code, out, _ := d.run(true, "status"); code != 0 || !strings.Contains(out, testRepo) {
		t.Errorf("status only reads: %d %q", code, out)
	}
	release()
	if code, _, e := d.run(true, "stop"); code != 0 {
		t.Fatalf("after the release: %q", e)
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
	defer release()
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
