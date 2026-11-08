// Entry point: picks the database file (default in the user config dir), opens the SQLite store
// and runs the Bubble Tea program, or with -import reads a file of reviewed sessions instead.

package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	_ "time/tzdata" // zone names work where the system has none (a container)
)

// DefaultDBPath is triplog/triplog.db under the user config dir.
func DefaultDBPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "triplog", "triplog.db"), nil
}

func main() {
	dbPath := flag.String("db", "", "path to the database file (default: <user config dir>/triplog/triplog.db)")
	obdx := flag.String("obdx", "", "obdx executable that reads the car's odometer (default: obdx on PATH or beside triplog; \"off\" disables)")
	importPath := flag.String("import", "", "import a file of reviewed sessions (from scanin) and print what it would do; add -apply to write it")
	apply := flag.Bool("apply", false, "with -import: write the import (without it, only a dry run is shown)")
	flag.Parse()

	path := *dbPath
	if path == "" {
		var err error
		if path, err = DefaultDBPath(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	store, err := OpenSQLite(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open %s: %v\n", path, err)
		os.Exit(1)
	}
	defer store.Close()

	if *importPath != "" {
		if err := runImport(store, *importPath, *apply, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	m := newModel(store, time.Now)
	exe, _ := os.Executable()
	if p := findObdx(*obdx, filepath.Dir(exe)); p != "" {
		m.obd = ObdxReader(p)
	}
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
