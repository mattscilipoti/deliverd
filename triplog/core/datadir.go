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
// <user config dir>/deliverd/triplog, with the other deliverd apps. The result is absolute.
//
// It refuses to go on while data is still where an earlier layout kept it (see CheckLayout), and says how to
// move it: programs never move records on their own.
func DataDir(explicit string, dev bool) (string, error) {
	dir := explicit
	if dir == "" {
		dir = os.Getenv("TRIPLOG_DIR")
	}
	if dir != "" {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", err
		}
		return abs, CheckLayout(abs)
	}
	if dev {
		d, err := DevDataDir()
		if err != nil {
			return "", err
		}
		return d, CheckLayout(d)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("no data directory: %w (set TRIPLOG_DIR)", err)
	}
	d := filepath.Join(base, "deliverd", "triplog")
	// Before 2026-11-21 the real data was in <user config dir>/triplog.
	if old := filepath.Join(base, "triplog"); exists(old) && !exists(d) {
		return "", fmt.Errorf("your triplog data is in the old place %s: move it with\n  mkdir -p %s && mv %s %s\nthen start again", old, filepath.Dir(d), old, d)
	}
	return d, CheckLayout(d)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// CheckLayout refuses a data directory whose scans are still in the old <dir>/scans (they now live in
// <dir>/scanin/scans) and says how to move them.
func CheckLayout(dir string) error {
	if old := filepath.Join(dir, "scans"); exists(old) && !exists(ScansDir(dir)) {
		return fmt.Errorf("the scans in %s belong in %s now: move them with\n  mkdir -p %s && mv %s %s\nthen start again",
			old, ScansDir(dir), filepath.Dir(ScansDir(dir)), old, ScansDir(dir))
	}
	return nil
}

// DevDataDir is where development data lives: triplog/devdata in the source tree this was built from (found
// from the source path, so it works from any directory), which is gitignored. A program that was not built
// from the tree, with -dev, uses <user config dir>/deliverd/triplog-dev.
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
	return filepath.Join(base, "deliverd", "triplog-dev"), nil
}

// DBPath is the database file inside a data directory.
func DBPath(dir string) string { return filepath.Join(dir, "triplog.db") }

// ScansDir holds the original scanned pages, under scanin because scanin is what receives them. They are
// evidence: programs read them and never change them.
func ScansDir(dir string) string { return filepath.Join(dir, "scanin", "scans") }
