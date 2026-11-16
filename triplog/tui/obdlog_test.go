// Tests for reading the odometer from the recorder's database.

package main

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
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
