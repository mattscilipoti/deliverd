// Data directory: where a triplog program keeps the database and the scans. Real data lives outside the code
// repository; development data lives in the source tree, apart from it.

package core

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// release is "true" in the programs built by build.sh (it passes -X triplog/core.release=true). Everything
// else (go run, go test, a plain go build) is a development build.
var release string

// Release reports whether this is a release build.
func Release() bool { return release == "true" }

// DevMode says whether to use development data. -dev forces it and -prod forces real data; otherwise a
// development build uses development data and a release build uses real data, so `go run .` never touches
// your real records.
func DevMode(devFlag, prodFlag bool) bool {
	switch {
	case devFlag:
		return true
	case prodFlag:
		return false
	}
	return !Release()
}

// DataDir resolves the data directory. An explicit value (a -dir flag), or else the TRIPLOG_DIR environment
// variable, is used as given in either mode. Otherwise development data goes in DevDataDir and real data in
// <user config dir>/triplog. The result is absolute.
func DataDir(explicit string, dev bool) (string, error) {
	dir := explicit
	if dir == "" {
		dir = os.Getenv("TRIPLOG_DIR")
	}
	if dir != "" {
		return filepath.Abs(dir)
	}
	if dev {
		return DevDataDir()
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("no data directory: %w (set TRIPLOG_DIR)", err)
	}
	return filepath.Join(base, "triplog"), nil
}

// DevDataDir is where development data lives: triplog/devdata in the source tree this was built from (found
// from the source path, so it works from any directory), which is gitignored. A program that was not built
// from the tree, with -dev, uses <user config dir>/triplog-dev.
func DevDataDir() (string, error) {
	if _, file, _, ok := runtime.Caller(0); ok {
		root := filepath.Dir(filepath.Dir(file)) // .../triplog (this file is triplog/core/datadir.go)
		if _, err := os.Stat(filepath.Join(root, "go.work")); err == nil {
			return filepath.Join(root, "devdata"), nil
		}
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("no data directory: %w (set TRIPLOG_DIR)", err)
	}
	return filepath.Join(base, "triplog-dev"), nil
}

// DBPath is the database file inside a data directory.
func DBPath(dir string) string { return filepath.Join(dir, "triplog.db") }

// ScansDir holds the original scanned pages. They are evidence: programs read them and never change them.
func ScansDir(dir string) string { return filepath.Join(dir, "scans") }
