// Tests for reading the odometer from the recorder's database.

package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func recorderDB(t *testing.T, now time.Time, ago time.Duration, miles float64) string {
	t.Helper()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "obdx-"+now.UTC().Format("2006-01")+".db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE channels (id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE decoded (ch INTEGER, ts INTEGER, value REAL)`,
		`INSERT INTO channels VALUES (1, 'odometer'), (2, 'rpm')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Exec(`INSERT INTO decoded VALUES (1, ?, ?)`, now.Add(-ago-time.Hour).UnixMilli(), miles-5)
	db.Exec(`INSERT INTO decoded VALUES (1, ?, ?)`, now.Add(-ago).UnixMilli(), miles)
	db.Exec(`INSERT INTO decoded VALUES (2, ?, 900)`, now.UnixMilli())
	return dir
}

func TestRecorderReaderUsesAFreshReadingAndFallsBackWhenOld(t *testing.T) {
	now := time.Now()
	live := func(context.Context) (float64, error) { return 999, nil }
	fresh := recorderDB(t, now, 30*time.Second, 262800)
	if v, err := RecorderReader(fresh, 2*time.Minute, live, func() time.Time { return now })(context.Background()); err != nil || v != 262800 {
		t.Errorf("fresh: %v, %v", v, err)
	}
	old := recorderDB(t, now, 10*time.Minute, 262800)
	if v, _ := RecorderReader(old, 2*time.Minute, live, func() time.Time { return now })(context.Background()); v != 999 {
		t.Errorf("old reading should fall back to live, got %v", v)
	}
	if _, err := RecorderReader(old, 2*time.Minute, nil, func() time.Time { return now })(context.Background()); err == nil {
		t.Error("old reading with no live reader should be an error")
	}
	failing := func(context.Context) (float64, error) { return 0, errors.New("no adapter") }
	if _, err := RecorderReader(t.TempDir(), time.Minute, failing, func() time.Time { return now })(context.Background()); err == nil || err.Error() != "no adapter" {
		t.Errorf("no database falls back to live: %v", err)
	}
}

func TestBoostFollowsTheSession(t *testing.T) {
	var calls []bool
	now := time.Now()
	m := model{now: func() time.Time { return now }, boost: func(on bool) error { calls = append(calls, on); return nil }}
	run := func(c func() tea.Msg) {
		if c != nil {
			c()
		}
	}
	run(m.syncBoost()) // no session: nothing to do
	m.session = &Session{}
	run(m.syncBoost())
	run(m.syncBoost()) // already asked
	now = now.Add(boostRenew + time.Second)
	run(m.syncBoost()) // renewed
	m.session = nil
	run(m.syncBoost()) // session over: back to normal
	run(m.syncBoost())
	want := []bool{true, true, false}
	if len(calls) != len(want) || calls[0] != want[0] || calls[1] != want[1] || calls[2] != want[2] {
		t.Errorf("calls = %v, want %v", calls, want)
	}
}

func TestSocketBoostSpeaksTheControlProtocol(t *testing.T) {
	dir := t.TempDir()
	ln, err := net.Listen("unix", filepath.Join(dir, "obdx.sock"))
	if err != nil {
		t.Skip(err)
	}
	defer ln.Close()
	got := make(chan string, 2)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(c).ReadString('\n')
			got <- strings.TrimSpace(line)
			c.Write([]byte(`{"ok":true}` + "\n"))
			c.Close()
		}
	}()
	b := SocketBoost(dir)
	if err := b(true); err != nil {
		t.Fatal(err)
	}
	if l := <-got; l != `{"ms":90000,"op":"odo-fast","ttl_s":1800}` {
		t.Errorf("on sent %s", l)
	}
	if err := b(false); err != nil {
		t.Fatal(err)
	}
	if l := <-got; l != `{"op":"odo-normal"}` {
		t.Errorf("off sent %s", l)
	}
	if err := SocketBoost(t.TempDir())(true); err == nil {
		t.Error("no recorder should be an error")
	}
}
