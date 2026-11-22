// scanin: reads scanned handwritten trip logs into data for the rest of triplog.
//
// Usage: scanin [-dir DIR] [-dev|-prod] [-yes] ingest <file.pdf>...   page images from the given scans, registered as evidence
//        scanin [-dir DIR] serve [-open] [addr]   ingests any new scans, then the reading/review page
//                                                 on http://127.0.0.1:8099 (default)
//        scanin [-dir DIR] export [file]          reviewed pages as a file for `triplog -import`
//        scanin [-dir DIR] verify                 re-checks the scans and the chain of evidence
//        scanin [-dir DIR] where                  prints where everything is
//        scanin [-dir DIR] files                  table: each page's scan, evidence, page-image cache and draft
//        scanin [-dir DIR] lab init|serve|score   (dev or real data) the reader lab: compare ways of reading, apart from the import
//        scanin [-dir DIR] seed                   (dev only) fake scans and their drafts, to try things on
//
// Everything lives in the data directory (-dir, else $TRIPLOG_DIR, else <user config dir>/deliverd/triplog).

package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"triplog/core"
)

// paths are where scanin keeps things, all inside the data directory.
type paths struct {
	dev    bool   // development data: separate from your real records, with fake scans
	dir    string // the data directory
	db     string // triplog.db
	scans  string // the original scanned PDFs: evidence, never changed
	drafts string // the transcriptions and review state (until staging tables replace them)
	pages  string // page images made from the scans: a cache, safe to delete
	export string // the default export file
}

func resolvePaths(dir string, dev bool) (paths, error) {
	d, err := core.DataDir(dir, dev)
	if err != nil {
		return paths{}, err
	}
	return paths{dev: dev, dir: d, db: core.DBPath(d), scans: core.ScansDir(d), drafts: filepath.Join(d, "scanin", "drafts"),
		pages: filepath.Join(d, "scanin", "cache", "pages"), export: filepath.Join(d, "scanin", "export", "import.json")}, nil
}

var (
	P        paths             // set by main
	evidence *core.SQLiteStore // the database; nil where nothing needs it (tests)
)

func die(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

func main() {
	args := os.Args[1:]
	dir, devFlag, prod, yes := "", false, false, false
	for len(args) >= 1 {
		if len(args) >= 2 && args[0] == "-dir" {
			dir, args = args[1], args[2:]
		} else if args[0] == "-dev" {
			devFlag, args = true, args[1:]
		} else if args[0] == "-prod" {
			prod, args = true, args[1:]
		} else if args[0] == "-yes" {
			yes, args = true, args[1:]
		} else {
			break
		}
	}
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: scanin [-dir DIR] ingest <file.pdf>... | serve [addr] | export [file] | verify | where | files | seed [-reset] | reset | lab ...")
		os.Exit(2)
	}
	var err error
	if P, err = resolvePaths(dir, core.DevMode(devFlag, prod)); err != nil {
		die(err)
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "where":
		printWhere(os.Stdout)
		return
	case "export":
		path := P.export
		if len(rest) > 0 {
			path = rest[0]
		}
		if err := runExport(P.drafts, path); err != nil {
			die(err)
		}
		return
	case "files":
		var docs []core.Document
		haveDB := fileExists(P.db)
		if haveDB {
			st, err := core.OpenSQLiteAs(P.db, "scanin")
			if err != nil {
				die(fmt.Errorf("open %s: %w", P.db, err))
			}
			docs, _ = st.Documents()
			st.Close()
		}
		runFiles(os.Stdout, P, docs, haveDB)
		return
	case "lab": // before the database is opened: the lab never touches it
		if err := runLab(P, rest, os.Stdout); err != nil {
			die(err)
		}
		return
	case "serve", "ingest", "verify", "seed", "reset":
	default:
		fmt.Fprintln(os.Stderr, "usage: scanin [-dir DIR] ingest <file.pdf>... | serve [addr] | export [file] | verify | where | files | seed [-reset] | reset | lab ...")
		os.Exit(2)
	}
	if cmd == "reset" || (cmd == "seed" && len(rest) > 0 && rest[0] == "-reset") { // before the database is opened
		if err := runReset(P, os.Stdin, os.Stdout, yes, core.IsTerminal(os.Stdin)); err != nil {
			die(err)
		}
		if cmd == "reset" {
			return
		}
	}
	if err := firstRun(yes); err != nil {
		die(err)
	}
	if evidence, err = core.OpenSQLiteAs(P.db, "scanin"); err != nil {
		die(fmt.Errorf("open %s: %w", P.db, err))
	}
	defer evidence.Close()
	if P.dev {
		fmt.Fprintf(os.Stderr, "DEV data in %s (-prod for real data; scanin seed makes fake scans and drafts)\n", P.dir)
	}

	switch cmd {
	case "seed":
		if err := runSeed(P, os.Stdout); err != nil {
			die(err)
		}
	case "verify":
		if err := runVerify(evidence, P.dir, P.scans, os.Stdout); err != nil {
			die(err)
		}
	case "ingest":
		if len(rest) == 0 {
			fmt.Fprintln(os.Stderr, "usage: scanin ingest <file.pdf>...")
			os.Exit(2)
		}
		if !ingestAll(rest) {
			os.Exit(1)
		}
	case "serve":
		addr, open := "127.0.0.1:8099", false
		for _, a := range rest {
			if a == "-open" {
				open = true
			} else {
				addr = a
			}
		}
		ingestAll(globScans())
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			die(err)
		}
		url := "http://" + ln.Addr().String()
		fmt.Println("review app on " + url + "  (data directory " + P.dir + ")")
		if open {
			if err := openBrowser(url); err != nil {
				fmt.Fprintln(os.Stderr, "could not open a browser ("+err.Error()+"): open "+url+" yourself")
			}
		}
		if err := http.Serve(ln, (&Server{Scans: P.scans, Pages: P.pages, Drafts: P.drafts, Store: evidence, Dev: P.dev, Dir: P.dir, WebDir: sourceWebDir()}).Handler()); err != nil {
			die(err)
		}
	}
}

// firstRun says what is about to be created when the data directory, the database or the scans folder does
// not exist yet, and waits for a yes.
func firstRun(yes bool) error {
	items := []core.SetupItem{
		{Path: P.dir, Kind: "directory", Why: "holds the database, drafts and caches"},
		{Path: P.db, Kind: "database", Why: "the trip log and the evidence log"},
	}
	items = append(items, core.SetupItem{Path: P.scans, Kind: "directory", Why: "the original scanned pages: put new scans here"})
	program := "scanin"
	if P.dev {
		program = "scanin (DEV)"
	}
	missing := core.MissingItems(items)
	ok, err := core.ConfirmSetup(os.Stdin, os.Stderr, program, missing, yes, core.IsTerminal(os.Stdin))
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("nothing was created")
	}
	if err := core.CreateItems(missing); err != nil {
		return err
	}
	return nil
}

func printWhere(w *os.File) {
	count := func(glob string) int { m, _ := filepath.Glob(glob); return len(m) }
	exists := func(p string) string {
		if _, err := os.Stat(p); err != nil {
			return "(not there yet)"
		}
		return "(exists)"
	}
	if P.dev {
		fmt.Fprintln(w, "mode            DEV: development data, separate from your real records (-prod for real data)")
	}
	fmt.Fprintf(w, "data directory  %s %s\n", P.dir, exists(P.dir))
	fmt.Fprintf(w, "database        %s %s\n", P.db, exists(P.db))
	fmt.Fprintf(w, "scans           %s %s, %d pdf files\n", P.scans, exists(P.scans), count(filepath.Join(P.scans, "*.pdf")))
	fmt.Fprintf(w, "drafts          %s %s, %d pages\n", P.drafts, exists(P.drafts), count(filepath.Join(P.drafts, "*.json")))
	fmt.Fprintf(w, "page images     %s %s (a cache)\n", P.pages, exists(P.pages))
}

func globScans() []string {
	pdfs, _ := filepath.Glob(filepath.Join(P.scans, "*.pdf"))
	return pdfs
}

// relToDataDir is a path as stored in the evidence registry: relative to the data directory when inside it.
func relToDataDir(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	if rel, err := filepath.Rel(P.dir, abs); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return abs
}

// ingestAll ingests each PDF into the page cache, then registers it as evidence (by SHA-256), printing one
// line each. A scan whose name was ingested with different bytes is refused before anything is registered.
// It reports whether all succeeded.
func ingestAll(pdfs []string) bool {
	ok := true
	for _, p := range pdfs {
		meta, added, err := Ingest(p, P.pages)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			ok = false
			continue
		}
		if added {
			fmt.Printf("ingested %s (%dx%d)\n", meta.Name, meta.Width, meta.Height)
		} else {
			fmt.Printf("skipped %s (already ingested)\n", meta.Name)
		}
		if evidence == nil {
			continue
		}
		data, err := os.ReadFile(p)
		if err == nil {
			var doc core.Document
			var isNew bool
			if doc, isNew, err = evidence.RegisterDocument(filepath.Base(p), relToDataDir(p), data); err == nil && isNew {
				fmt.Printf("registered %s as evidence (sha256 %s)\n", meta.Name, doc.SHA256[:12])
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "error: registering", p+":", err)
			ok = false
		}
	}
	return ok
}

// sourceWebDir is the page's folder in the source tree, where this program was built from ("" when it is not
// there, as with a binary copied to another machine). In dev mode the page is served from it.
func sourceWebDir() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return ""
	}
	return filepath.Join(filepath.Dir(file), "web")
}

// openBrowser opens the page in the person's browser: xdg-open on Linux, open on macOS, start on Windows.
func openBrowser(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	}
	return exec.Command("xdg-open", url).Start()
}
