// Entry point: reads flags, picks the directory for saved sets, builds the model with the OSM
// travel lookup, and runs the Bubble Tea program.

package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	_ "time/tzdata" // zone names work where the system has none (a container)
)

func main() {
	dir := flag.String("dir", "", "directory for saved sets (default: user config dir)")
	fill := flag.Bool("fill-posted", false, "give routes with no Posted time the day in their set's file name, then exit")
	write := flag.Bool("write", false, "with -fill-posted, change the files (otherwise only report)")
	flag.Parse()

	storeDir := *dir
	if storeDir == "" {
		// An error leaves storeDir empty, which disables saving with a message in the TUI.
		storeDir, _ = DefaultStoreDir()
	}
	if *fill {
		fills, err := FillPosted(Store{Dir: storeDir}, time.Now(), *write)
		reportFill(os.Stdout, fills, *write)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	m := newModel(Store{Dir: storeDir})
	if err := ApplyTimezone(m.settings.Timezone); err != nil {
		m.status = err.Error()
	}
	SetClock(m.settings.TimeFormat)
	m.periodicOn = true
	m.travel = NewGeo(storeDir)
	eia := NewEIA()
	eia.Lookup = func() string { v, _ := m.store.SecretValue(EIAKey); return v }
	m.gas = eia
	exe, _ := os.Executable()
	m.noCtrlP = devInVSCode(os.Getenv("TERM_PROGRAM"), exe)
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// devInVSCode is true when picr was started with go run from VS Code's terminal,
// which keeps Ctrl+P for its own file picker: the palette is then only on ":".
// A go run binary is built under a temporary go-build directory.
func devInVSCode(termProgram, exe string) bool {
	return termProgram == "vscode" && strings.Contains(filepath.ToSlash(exe), "/go-build")
}
