// Data directory: where a triplog program keeps the database and the scans, outside the code repository.

package core

import (
	"fmt"
	"os"
	"path/filepath"
)

// DataDir resolves the data directory: the explicit value (a -dir flag) if given, else the TRIPLOG_DIR
// environment variable, else <user config dir>/triplog. The result is absolute.
func DataDir(explicit string) (string, error) {
	dir := explicit
	if dir == "" {
		dir = os.Getenv("TRIPLOG_DIR")
	}
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("no data directory: %w (set TRIPLOG_DIR)", err)
		}
		dir = filepath.Join(base, "triplog")
	}
	return filepath.Abs(dir)
}

// DevDir is the development data directory beside a real one: the same path with "-dev". A program run
// with -dev keeps its database, drafts and caches there, so development never touches real data, and
// reads the real scans (they are only ever read), so there is still one source of scans.
func DevDir(real string) string { return real + "-dev" }

// DBPath is the database file inside a data directory.
func DBPath(dir string) string { return filepath.Join(dir, "triplog.db") }

// ScansDir holds the original scanned pages. They are evidence: programs read them and never change them.
func ScansDir(dir string) string { return filepath.Join(dir, "scans") }
