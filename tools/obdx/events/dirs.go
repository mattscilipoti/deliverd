// dirs.go: where obdx keeps its data, and the development/real split. A release build (made by build.sh,
// which sets release) uses the real folder, ~/.local/share/obdx. Everything else (go run, go test, a plain
// go build) uses development data in tools/obdx/devdata, gitignored and disposable, so working on the code
// never touches the real records. -dev and -prod (SetMode) override either way, and OBDX_DIR names a folder
// used in both modes.

package events

import (
	"os"
	"path/filepath"
	"runtime"
)

// release is "true" in the programs built by build.sh (it passes -X obdx/events.release=true).
var release string

// Release reports whether this is a release build.
func Release() bool { return release == "true" }

var dev = !Release() // set at start; SetMode applies the -dev and -prod flags

// SetMode applies -dev and -prod: -dev forces development data, -prod forces real data, and with neither a
// development build uses development data and a release build uses real data.
func SetMode(devFlag, prodFlag bool) {
	switch {
	case devFlag:
		dev = true
	case prodFlag:
		dev = false
	default:
		dev = !Release()
	}
}

// DevMode says whether development data is in use.
func DevMode() bool { return dev }

// DefaultDir is where obdx keeps its data: OBDX_DIR if set, else the development folder in dev mode, else
// ~/.local/share/obdx.
func DefaultDir() string {
	if d := os.Getenv("OBDX_DIR"); d != "" {
		if abs, err := filepath.Abs(d); err == nil {
			return abs
		}
		return d
	}
	if dev {
		return DevDataDir()
	}
	return realDir()
}

func realDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "obdx")
}

// DevDataDir is tools/obdx/devdata in the source tree this was built from (found from the source path, so it
// works from any directory). A program that was not built from the tree uses ~/.local/share/obdx-dev.
func DevDataDir() string {
	if _, file, _, ok := runtime.Caller(0); ok {
		root := filepath.Dir(filepath.Dir(file)) // .../tools/obdx (this file is tools/obdx/events/dirs.go)
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			return filepath.Join(root, "devdata")
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "obdx-dev")
}

// Banner is the line shown when development data is in use ("" for real data).
func Banner() string {
	if !dev {
		return ""
	}
	return "DEV data: " + DefaultDir() + " (-prod for the real data)"
}
