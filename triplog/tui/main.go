// Entry point: picks the database file (default in the user config dir), opens the SQLite store
// and runs the Bubble Tea program, or with -import reads a file of reviewed sessions instead.

package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	_ "time/tzdata" // zone names work where the system has none (a container)
	"triplog/core"
)

func main() {
	dir := flag.String("dir", "", "data directory holding triplog.db and scans/ (default: $TRIPLOG_DIR, else <user config dir>/triplog)")
	dbPath := flag.String("db", "", "path to the database file, overriding the data directory's triplog.db")
	yes := flag.Bool("yes", false, "create the data directory and database without asking when they do not exist yet")
	dev := flag.Bool("dev", false, "use the development database (<data directory>-dev), leaving the real one alone")
	where := flag.Bool("where", false, "print the data directory, database and scans locations, and exit")
	obdx := flag.String("obdx", "", "obdx executable that reads the car's odometer (default: obdx on PATH or beside triplog; \"off\" disables)")
	importPath := flag.String("import", "", "import a file of reviewed sessions (from scanin) and print what it would do; add -apply to write it")
	apply := flag.Bool("apply", false, "with -import: write the import (without it, only a dry run is shown)")
	flag.Parse()

	dataDir, err := core.DataDir(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	path := *dbPath
	if path == "" {
		if *dev {
			path = core.DBPath(core.DevDir(dataDir))
		} else {
			path = core.DBPath(dataDir)
		}
	}
	if *where {
		printWhere(os.Stdout, dataDir, path, *dev)
		return
	}
	program := "triplog"
	if *dev {
		program = "triplog (DEV database)"
	}
	// First run: say what is about to be created and wait for a yes.
	if missing := core.MissingItems([]core.SetupItem{
		{Path: filepath.Dir(path), Kind: "directory", Why: "holds the database"},
		{Path: path, Kind: "database", Why: "your trip log"},
	}); len(missing) > 0 {
		ok, err := core.ConfirmSetup(os.Stdin, os.Stderr, program, missing, *yes, core.IsTerminal(os.Stdin))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if !ok {
			fmt.Fprintln(os.Stderr, "nothing was created")
			os.Exit(1)
		}
		if err := core.CreateItems(missing); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if *dev {
		fmt.Fprintln(os.Stderr, "DEV database:", path)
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

// printWhere says where the data lives and what is there, so it can be moved or backed up.
func printWhere(w io.Writer, dataDir, dbPath string, dev bool) {
	exists := func(p string) string {
		if _, err := os.Stat(p); err != nil {
			return "(not there yet)"
		}
		return "(exists)"
	}
	scans := core.ScansDir(dataDir)
	pdfs, _ := filepath.Glob(filepath.Join(scans, "*.pdf"))
	if dev {
		fmt.Fprintln(w, "mode            DEV: the database is separate from the real one; the scans are the real ones")
	}
	fmt.Fprintf(w, "data directory  %s %s\n", dataDir, exists(dataDir))
	fmt.Fprintf(w, "database        %s %s\n", dbPath, exists(dbPath))
	fmt.Fprintf(w, "scans           %s %s, %d pdf files\n", scans, exists(scans), len(pdfs))
}
