// Development data: which saved loads loadcheck uses. A program built by build.sh (it passes -X main.release=true)
// uses the real saved loads (<config dir>/deliverd/loads); everything else (go run, go test, a plain go build) uses
// development data in loadcheck/devdata in the source tree (gitignored), so `go run .` never touches real saves.
// -dev and -prod choose either way. A -dir given on the command line is used as given in both modes. The main
// screen shows a red DEV DATA bar after the title whenever development data is in use.

package main

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/charmbracelet/lipgloss"
)

// release is "true" in the programs built by build.sh.
var release string

// Release reports whether this is a release build.
func Release() bool { return release == "true" }

// DevMode says whether to use development data: -dev forces it, -prod forces real data, else a development build.
func DevMode(devFlag, prodFlag bool) bool {
	switch {
	case devFlag:
		return true
	case prodFlag:
		return false
	}
	return !Release()
}

// DevStoreDir is where development saves live: loadcheck/devdata in the source tree this was built from (found from
// the source path, so it works from any directory), else <user config dir>/deliverd/loadcheck-dev for a program that
// was not built from the tree (a release binary run with -dev).
func DevStoreDir() (string, error) {
	if _, file, _, ok := runtime.Caller(0); ok {
		root := filepath.Dir(file) // .../loadcheck (this file is loadcheck/devmode.go)
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			return filepath.Join(root, "devdata"), nil
		}
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "deliverd", "loadcheck-dev"), nil
}

var devStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15")).Background(lipgloss.Color("1"))

// devBar is the red bar after the title that says loadcheck is on development data ("" on real data).
func devBar(dev bool) string {
	if !dev {
		return ""
	}
	return "  " + devStyle.Render(" DEV DATA ")
}
