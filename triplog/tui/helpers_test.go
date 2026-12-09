// Helpers shared by the TUI's tests: a fixed start time, time and pointer shorthands, and a store in a
// temporary directory.

package main

import (
	"path/filepath"
	"testing"
	"time"

	"triplog/core"
)

var t0 = time.Date(2026, 10, 30, 9, 0, 0, 0, time.UTC)

func at(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }
func f(v float64) *float64 { return &v }
func sp(v string) *string  { return &v }

// testStore opens a store in a temporary directory, closed when the test ends.
func testStore(t *testing.T) (*SQLiteStore, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "t.db")
	s, err := core.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}
