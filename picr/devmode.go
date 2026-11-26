// Development data: which data picr uses. A program built by build.sh (it passes -X main.release=true) uses the real
// saved sets, settings and gig file; everything else (go run, go test, a plain go build) uses development data in
// picr/devdata in the source tree (gitignored), so `go run .` never touches real records. --dev and --prod choose
// either way. A --dir given on the command line is used as given in both modes. The header shows a red DEV DATA bar
// whenever development data is in use.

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

// DevMode says whether to use development data: --dev forces it, --prod forces real data, else a development build.
func DevMode(devFlag, prodFlag bool) bool {
	switch {
	case devFlag:
		return true
	case prodFlag:
		return false
	}
	return !Release()
}

// DevStoreDir is where development sets live: picr/devdata in the source tree this was built from (found from the
// source path, so it works from any directory), else <user config dir>/deliverd/picr-dev for a program that was not
// built from the tree (a release binary run with --dev).
func DevStoreDir() (string, error) {
	if _, file, _, ok := runtime.Caller(0); ok {
		root := filepath.Dir(file) // .../picr (this file is picr/devmode.go)
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			return filepath.Join(root, "devdata"), nil
		}
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "deliverd", "picr-dev"), nil
}

// DevGigsPath is the gig exchange file for development data: inside the development directory, so test gigs never
// reach triplog's real exchange file.
func DevGigsPath(storeDir string) string { return filepath.Join(storeDir, "exchange", "gigs.jsonl") }

var devStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15")).Background(lipgloss.Color("1"))

// devBar is the red bar after the title that says picr is on development data ("" on real data).
func devBar(dev bool) string {
	if !dev {
		return ""
	}
	return "  " + devStyle.Render(" DEV DATA ")
}
