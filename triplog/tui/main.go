// Entry point: picks the database file (default in the user config dir), opens the SQLite store
// and runs the Bubble Tea program, or with -import reads a file of reviewed sessions instead.

package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	_ "time/tzdata" // zone names work where the system has none (a container)
	"triplog/core"
)

func main() {
	dir := flag.String("dir", "", "data directory holding triplog.db and scanin/scans/ (default: $TRIPLOG_DIR, else <user config dir>/deliverd/triplog)")
	dbPath := flag.String("db", "", "path to the database file, overriding the data directory's triplog.db")
	yes := flag.Bool("yes", false, "create the data directory and database without asking when they do not exist yet")
	devFlag := flag.Bool("dev", false, "use development data (the default when run with go run; see -prod)")
	prod := flag.Bool("prod", false, "use real data even when run with go run")
	where := flag.Bool("where", false, "print the data directory, database and scans locations, and exit")
	obdxDB := flag.String("obdx-db", "", "obdx recorder database directory to read the odometer from (default ~/.local/share/obdx/db; \"off\" reads live only)")
	odoAge := flag.Duration("odo-age", 2*time.Minute, "oldest recorded odometer reading to use before reading live")
	obdx := flag.String("obdx", "", "obdx executable that reads the car's odometer (default: obdx on PATH or beside triplog; \"off\" disables)")
	suggestions := flag.Bool("suggestions", false, "print the hit rate of each blank-filling suggestion rule (from what you accepted or changed) and exit")
	importPath := flag.String("import", "", "import a file of reviewed sessions (from scanin) and print what it would do; add -apply to write it")
	apply := flag.Bool("apply", false, "with -import, -import-gigs or merge: write it (without it, only a dry run is shown)")
	gigs := flag.String("gigs", "", "the exchange file picr writes accepted gigs to (default: <user config dir>/deliverd/exchange/gigs.jsonl, but off with development data; \"off\" disables)")
	gigsImport := flag.Bool("import-gigs", false, "print what the exchange file's gigs would do and exit; add -apply to write it")
	seed := flag.Bool("seed", false, "fill the development database with sample sessions (current and history), and exit; asks before replacing sessions already there (-yes answers for you)")
	homeState := flag.String("home-state", envOr("TRIPLOG_HOME_STATE", "MD"), "your home state (two letters): left off places in History, so only places away from home show a state")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: triplog [flags] [sync <command> | merge FROM INTO | check [DATABASE ...]]")
		flag.PrintDefaults()
		fmt.Fprintln(os.Stderr, "\nsync: sync with the phone and other devices through a private GitHub repository (experimental). Put the flags before the word sync; `triplog sync help` lists the commands.\nmerge: move every entry of shift FROM into shift INTO (ids, or their first characters) and delete FROM; add -apply before the word merge to write it.\ncheck: print what a database holds (shifts, entries, money, ids) without changing it; with two databases, how they overlap. Run it before and after an upgrade or the first sync.")
	}
	flag.Parse()

	dev := core.DevMode(*devFlag, *prod)
	dataDir, err := core.DataDir(*dir, dev)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	path := *dbPath
	if path == "" {
		path = core.DBPath(dataDir)
	}
	if *where {
		printWhere(os.Stdout, dataDir, path, dev)
		return
	}
	if flag.Arg(0) == "sync" && (flag.NArg() == 1 || isHelpWord(flag.Arg(1))) { // help must not open (and so upgrade) the database
		fmt.Print(syncUsage)
		return
	}
	if flag.Arg(0) == "check" { // before the first-run prompt and the open: it must not create or change anything
		os.Exit(runCheck(flag.Args()[1:], path, os.Stdout, os.Stderr))
	}
	program := "triplog"
	if dev {
		program = "triplog (DEV data)"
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
	if dev {
		fmt.Fprintln(os.Stderr, "DEV database:", path, "(use -prod for real data)")
	}
	store, err := OpenSQLite(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open %s: %v\n", path, err)
		os.Exit(1)
	}
	defer store.Close()

	if flag.Arg(0) == "sync" {
		code := runSync(flag.Args()[1:], store, path, dev, newSyncIO(*yes))
		store.Close()
		os.Exit(code)
	}
	if flag.Arg(0) == "merge" {
		if flag.NArg() != 3 {
			fmt.Fprintln(os.Stderr, "usage: triplog [-apply] merge FROM INTO")
			os.Exit(2)
		}
		if *apply {
			syncNow(store, path, os.Stderr)
		}
		err := runMerge(store, flag.Arg(1), flag.Arg(2), *apply, os.Stdout)
		if err == nil && *apply {
			syncNow(store, path, os.Stderr)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			store.Close()
			os.Exit(1)
		}
		return
	}
	if *seed {
		if !dev {
			fmt.Fprintln(os.Stderr, "-seed only works with development data")
			os.Exit(1)
		}
		if err := seedDev(store, time.Now(), rand.New(rand.NewSource(time.Now().UnixNano())), os.Stdout, confirmReplace(os.Stdin, os.Stderr, path, *yes)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *suggestions {
		log, err := store.Evidence()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Print(core.SuggestionReport(log))
		return
	}
	if *importPath != "" {
		if err := runImport(store, *importPath, *apply, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	gigsPath := *gigs
	if gigsPath == "" && !dev {
		gigsPath, _ = DefaultGigsPath()
	}
	if gigsPath == "off" {
		gigsPath = ""
	}
	if *gigsImport {
		if gigsPath == "" {
			fmt.Fprintln(os.Stderr, "no gigs file: pass -gigs PATH")
			os.Exit(1)
		}
		if *apply {
			syncNow(store, path, os.Stderr) // so a gig can join a shift opened on another device
		}
		if err := runGigs(store, gigsPath, *apply, os.Stdout, time.Now); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	m := newModel(store, time.Now)
	m.gigsPath = gigsPath
	m.dev = dev
	m.dbPath, m.dataDir = path, dataDir
	m.homeState = strings.ToUpper(strings.TrimSpace(*homeState))
	// Sync through GitHub, only when this database was set up for it (`triplog sync setup`): nothing is created otherwise.
	if _, err := os.Stat(syncStatePath(path)); err == nil {
		release, err := startSync(&m, store, path, time.Now)
		if err != nil {
			m.fail(fmt.Errorf("sync is off: %w", err)) // on the screen: a line on stderr would be covered by it
		}
		defer release()
	}
	m.importGigs() // gigs accepted while triplog was closed (with sync on, this waits for the first round)
	exe, _ := os.Executable()
	var live OdoReader
	if p := findObdx(*obdx, filepath.Dir(exe)); p != "" {
		live = ObdxReader(p)
	}
	m.obd = live
	if dir := *obdxDB; dir != "off" && *obdx != "off" {
		if dir == "" {
			dir = defaultObdxDB()
		}
		if dir != "" {
			m.obdxDir = dir
			m.obd = RecorderReader(dir, *odoAge, live, time.Now) // the recorder's recent reading, else live
			m.boost = SocketBoost(dir)
		}
	}
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	finalSync(m.sync, os.Stderr) // edits made since the last round go out before the program ends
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
		fmt.Fprintln(w, "mode            DEV: development data, separate from your real records (-prod for real data)")
	}
	fmt.Fprintf(w, "data directory  %s %s\n", dataDir, exists(dataDir))
	fmt.Fprintf(w, "database        %s %s\n", dbPath, exists(dbPath))
	fmt.Fprintf(w, "scans           %s %s, %d pdf files\n", scans, exists(scans), len(pdfs))
}

// confirmReplace asks before seeding replaces the sessions already in a development database. -yes answers
// for you; with no terminal to answer on it says no.
func confirmReplace(in io.Reader, out io.Writer, path string, assumeYes bool) func(n int) bool {
	return func(n int) bool {
		fmt.Fprintf(out, "%s has %d session(s). Seeding will delete them and add sample data.\n", path, n)
		if assumeYes {
			fmt.Fprintln(out, "replacing them (-yes)")
			return true
		}
		if !core.IsTerminal(os.Stdin) {
			fmt.Fprintln(out, "no terminal to confirm on: run it from a terminal, or pass -yes")
			return false
		}
		fmt.Fprint(out, "Replace them? [y/N] ")
		line, _ := bufio.NewReader(in).ReadString('\n')
		return strings.EqualFold(strings.TrimSpace(line), "y") || strings.EqualFold(strings.TrimSpace(line), "yes")
	}
}

// envOr is the environment variable's value, or def when it is not set.
func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}
