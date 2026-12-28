// Sync commands: `triplog sync setup | join | now | status | link | record | token | stop | replace`. They sync this database
// through a private GitHub repository, with the phone and any other device, using the shared Runner in
// triplog/core/syncadapter (the wire format and the GitHub calls are the module reposync-go). Experimental and not
// independently security-reviewed: trip data holds places and odometer readings, so do not treat it as safe for
// sensitive data. Put global flags before the word sync (`triplog -prod sync now`).
//
// Which repository and token: development data (go run, -dev) uses REPO_NAME_REPOSYNC_DATA_DEV and
// REPO_TOKEN_REPOSYNC_DATA_DEV; real data (-prod, a release build) uses ..._DELIVERD. A token is never taken from
// an argument (it would show in process lists): from that variable, else a hidden prompt. The secret and the token
// are kept in <database file>.sync.json beside the database (mode 0600, outside the repository); see README.md for what that
// protects against.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"triplog/core"
	"triplog/core/syncadapter"
)

// syncTransport carries the requests to GitHub; nil is the network. Tests put a fake here.
var syncTransport http.RoundTripper

// syncEnvNames are the environment variables for this mode: development data uses DEV, real data DELIVERD.
func syncEnvNames(dev bool) (repoVar, tokenVar string) {
	which := "DELIVERD"
	if dev {
		which = "DEV"
	}
	return "REPO_NAME_REPOSYNC_DATA_" + which, "REPO_TOKEN_REPOSYNC_DATA_" + which
}

// syncStatePath is the file that keeps the connection (secret and token), device id and counters: beside the database
// and named for it, so each database file has its own connection, also two in one folder.
func syncStatePath(dbPath string) string { return dbPath + ".sync.json" }

// syncIO is where the commands read answers and write messages.
type syncIO struct {
	in          *bufio.Reader
	out, errOut io.Writer
	terminal    bool // stdin is a terminal: prompts work, and a token can be typed hidden
	outTerminal bool // stdout is a terminal: only then does setup print the link (it carries the key); a pipe or a log file never gets it
	stdinFd     int
	yes         bool // -yes: do not ask for the confirmations
}

func (s syncIO) line(prompt string) (string, error) {
	fmt.Fprint(s.errOut, prompt)
	l, err := s.in.ReadString('\n')
	if err != nil && l == "" {
		return "", err
	}
	return strings.TrimSpace(l), nil
}

func (s syncIO) confirm(question string) bool {
	if s.yes {
		fmt.Fprintln(s.errOut, question, "yes (-yes)")
		return true
	}
	if !s.terminal {
		fmt.Fprintln(s.errOut, question, "no terminal to answer on: run it from a terminal, or pass -yes")
		return false
	}
	a, _ := s.line(question + " [y/N] ")
	return strings.EqualFold(a, "y") || strings.EqualFold(a, "yes")
}

// recordSaved is what is said after a recovery record was written to a file.
const recordSaved = "saved %s (mode 0600). It holds the key to your trip data: keep it OUTSIDE this machine and the repository, like a password.\n"

// saveRecord writes the recovery record to a new file, readable by its owner only.
func saveRecord(r *syncadapter.Runner, path string) error {
	rec := r.RecordJSON("triplog://sync", time.Now())
	if rec == "" {
		return errors.New(syncadapter.Words("not-set-up"))
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // never over an existing file
	if err != nil {
		return fmt.Errorf("%w (an existing file is never overwritten)", err)
	}
	_, werr := f.WriteString(rec + "\n")
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// confirmReplaceKey asks before a link replaces this machine's connection: it warns that the key held now may be saved
// nowhere else, offers to save a recovery record of it, then asks. With -yes nothing is offered. False means keep
// the connection (also when the record could not be saved).
func (s syncIO) confirmReplaceKey(r *syncadapter.Runner) bool {
	fmt.Fprintf(s.errOut, "This machine already syncs with %s, and the link would replace its connection. The key it holds now may not be saved anywhere else; without it, files written with it cannot be read.\n", r.Status().Repo)
	if s.terminal && !s.yes {
		file, err := s.line("Save a recovery record of the current key first? File name (empty to skip): ")
		if err != nil {
			return false
		}
		if file != "" {
			if err := saveRecord(r, file); err != nil {
				fmt.Fprintln(s.errOut, err)
				return false
			}
			fmt.Fprintf(s.errOut, recordSaved, file)
		}
	}
	return s.confirm("Replace this machine's connection with the link's?")
}

// secretToken is the token for this mode: the environment variable, else a hidden prompt. Never an argument.
func (s syncIO) secretToken(tokenVar string) (string, error) {
	if v := strings.TrimSpace(os.Getenv(tokenVar)); v != "" {
		fmt.Fprintf(s.errOut, "using the token in $%s (not shown)\n", tokenVar)
		return v, nil
	}
	if !s.terminal {
		return "", fmt.Errorf("no token: set $%s, or run from a terminal to type it", tokenVar)
	}
	fmt.Fprintf(s.errOut, "GitHub token (fine-grained, this repository only, Contents: Read and write; hidden; or set $%s): ", tokenVar)
	b, err := term.ReadPassword(s.stdinFd)
	fmt.Fprintln(s.errOut)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

const syncUsage = `usage: triplog [-dev|-prod] sync <command>

  setup [owner/name]     start syncing on the FIRST device: makes the secret key (asks first). The repository comes from
                         the argument, else $REPO_NAME_REPOSYNC_DATA_DEV (development data) or ..._DELIVERD (real data), else a prompt.
  join [LINK|-]          join a sync another device started: LINK is what its "link" command prints ("-" reads it from stdin; the
                         link carries the key, so keep it out of shell history where you can). A link for another key asks
                         first and offers to save a recovery record of the current one (-yes: replaces it, saves none)
  token                  give this machine a new token for the repository it syncs with (after one expires); the key stays
  now                    run one round now: publish this database's changes, then merge the other devices'
  status                 show the sync state (no network)
  link                   print the link for another device (it carries the key)
  record save FILE       save the recovery record (the key, not the token) to FILE, mode 0600: keep it OUTSIDE this machine
  record restore FILE    restore the connection from a recovery record; add -replace to replace one that already exists
  stop                   forget the repository, key and token on this machine (the data and the device id stay)
  replace                publish this machine's data over its own unreadable file (only when status says it can)

Experimental, and not independently security-reviewed. Trip data holds places and odometer readings: not for sensitive data.
`

// runSync runs one sync command and returns the process exit code. dev says which environment variables apply.
func isHelpWord(a string) bool { return a == "help" || a == "-h" || a == "--help" }

func runSync(args []string, store *SQLiteStore, dbPath string, dev bool, io_ syncIO) int {
	errf := func(format string, a ...any) int { fmt.Fprintf(io_.errOut, format+"\n", a...); return 1 }
	if len(args) == 0 || isHelpWord(args[0]) {
		fmt.Fprint(io_.out, syncUsage)
		return 0
	}
	repoVar, tokenVar := syncEnvNames(dev)
	open := openViewer
	if syncWrites(args) {
		open = openRunner
	}
	r, release, err := open(store, dbPath)
	if err != nil {
		return errf("%v", err)
	}
	defer release()
	where := "real data"
	if dev {
		where = "DEV data"
	}
	report := func(res syncadapter.Result) int {
		if res.OK {
			return 0
		}
		fmt.Fprintf(io_.errOut, "failed: %s", syncadapter.Words(res.Code))
		if res.Detail != "" {
			fmt.Fprintf(io_.errOut, " (%s)", res.Detail)
		}
		fmt.Fprintln(io_.errOut)
		return 1
	}
	switch cmd, rest := args[0], args[1:]; cmd {
	case "status":
		st := r.Status()
		if st.Code == "syncing" { // no round has run in this process: the module says "syncing" until one has worked
			st.Code = "not-checked"
		}
		printSyncStatus(io_.out, r, st, where)
		return 0

	case "setup":
		repo := ""
		if len(rest) > 0 {
			repo = rest[0]
		} else if v := strings.TrimSpace(os.Getenv(repoVar)); v != "" {
			repo = v
			fmt.Fprintf(io_.errOut, "using the repository in $%s: %s\n", repoVar, repo)
		} else if io_.terminal {
			if repo, err = io_.line("Repository (owner/name): "); err != nil {
				return errf("%v", err)
			}
		} else {
			return errf("no repository: pass owner/name, or set $%s", repoVar)
		}
		if s := r.Status(); s.Repo != "" {
			return errf("this database already syncs with %s: `sync now` runs a round, `sync token` gives it a new token. Only to start over, `sync stop` first (it forgets the key)", s.Repo)
		}
		token, err := io_.secretToken(tokenVar)
		if err != nil {
			return errf("%v", err)
		}
		if !io_.confirm(fmt.Sprintf("Start a NEW sync for %s (%s)? This makes a new secret key. Use it only on the first device; to add this machine to a sync that exists, answer no and use `sync join`.", repo, where)) {
			fmt.Fprintln(io_.errOut, "nothing was done")
			return 1
		}
		res := r.Setup(repo, token)
		if code := report(res); code != 0 {
			return code
		}
		if res.WarnPublic {
			fmt.Fprintln(io_.errOut, "WARNING: this repository is public. The contents are encrypted, but anyone can see the file names, sizes and times. A private repository is better.")
		}
		printSyncStatus(io_.out, r, r.Status(), where)
		if io_.outTerminal {
			fmt.Fprintf(io_.out, "\nLink for the other devices (it carries the KEY: anyone with it who can read the repository can decrypt your trip data; it does not carry the token):\n  %s\n", r.Link("triplog://sync"))
		} else {
			// Output that is piped or logged (sync-log.sh, tee, a file) must not hold the key.
			fmt.Fprintln(io_.out, "\nThe link for the other devices carries the KEY, so it is not printed here (this output is not a terminal). Print it on its own in a terminal:  triplog sync link")
		}
		fmt.Fprintln(io_.out, "Also save a recovery record somewhere outside this machine:  triplog sync record save FILE")
		return 0

	case "join":
		link := ""
		if len(rest) > 0 {
			link = rest[0]
		}
		if link == "-" || link == "" {
			if link == "" && !io_.terminal {
				return errf("no link: pass it as an argument, or - to read it from stdin")
			}
			if link, err = io_.line("Link from the other device: "); err != nil {
				return errf("%v", err)
			}
		}
		token, err := io_.secretToken(tokenVar)
		if err != nil {
			return errf("%v", err)
		}
		res := r.Join(link, token, false)
		if res.Code == "link-replaces-connection" {
			if !io_.confirmReplaceKey(r) {
				fmt.Fprintln(io_.errOut, "nothing was done")
				return 1
			}
			res = r.Join(link, token, true)
		}
		if code := report(res); code != 0 {
			return code
		}
		printSyncStatus(io_.out, r, r.Status(), where)
		return 0

	case "now":
		st := r.Round()
		printSyncStatus(io_.out, r, st, where)
		if st.Merged > 0 {
			fmt.Fprintf(io_.out, "merged %d row(s) from other devices\n", st.Merged)
		}
		if st.State == "ok" {
			return 0
		}
		return 1

	case "link":
		l := r.Link("triplog://sync")
		if l == "" {
			return errf("%s", syncadapter.Words("not-set-up"))
		}
		fmt.Fprintln(io_.errOut, "This link carries the KEY to your trip data. Open it only on your own devices. It does not carry the token.")
		fmt.Fprintln(io_.out, l)
		return 0

	case "record":
		if len(rest) == 0 {
			return errf("usage: sync record save FILE | sync record restore FILE [-replace]")
		}
		switch rest[0] {
		case "save":
			if len(rest) != 2 {
				return errf("usage: sync record save FILE")
			}
			if err := saveRecord(r, rest[1]); err != nil {
				return errf("%v", err)
			}
			fmt.Fprintf(io_.out, recordSaved, rest[1])
			return 0
		case "restore":
			fs := flag.NewFlagSet("record restore", flag.ContinueOnError)
			fs.SetOutput(io_.errOut)
			replace := fs.Bool("replace", false, "replace a connection that already exists")
			// the file may come before or after -replace
			var file string
			for _, a := range rest[1:] {
				if a == "-replace" || a == "--replace" {
					*replace = true
				} else if file == "" {
					file = a
				}
			}
			if file == "" {
				return errf("usage: sync record restore FILE [-replace]")
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				return errf("%v", err)
			}
			res := r.Restore(raw, *replace)
			if res.Code == "record-replaces-connection" && io_.confirm("This machine already syncs with another key. Replace its connection with the record's?") {
				res = r.Restore(raw, true)
			}
			if code := report(res); code != 0 {
				return code
			}
			fmt.Fprintln(io_.out, "restored the connection (a recovery record holds the key, not the token).")
			if st := r.Status(); st.Code == "needs-token" {
				token, err := io_.secretToken(tokenVar)
				if err != nil {
					return errf("%v (the connection is restored; give the token later)", err)
				}
				if code := report(r.UpdateToken(token)); code != 0 {
					return code
				}
			}
			printSyncStatus(io_.out, r, r.Status(), where)
			return 0
		}
		return errf("usage: sync record save FILE | sync record restore FILE [-replace]")

	case "token":
		if r.Status().Repo == "" {
			return errf("%s", syncadapter.Words("not-set-up"))
		}
		token, err := io_.secretToken(tokenVar)
		if err != nil {
			return errf("%v", err)
		}
		if code := report(r.UpdateToken(token)); code != 0 {
			return code
		}
		printSyncStatus(io_.out, r, r.Status(), where)
		return 0

	case "stop":
		if r.Status().Repo == "" {
			return errf("%s", syncadapter.Words("not-set-up"))
		}
		if !io_.confirm("Forget the repository, key and token on this machine? (Your data stays; to sync again you need the link or a recovery record.)") {
			return 1
		}
		r.Stop()
		fmt.Fprintln(io_.out, "stopped: this machine no longer syncs")
		return 0

	case "replace":
		if !r.Status().CanReplace {
			return errf("not needed: this machine's file in the repository is not unreadable (see `sync status`)")
		}
		if !io_.confirm("This machine's file in the repository cannot be read. Publish this machine's data over it? What the old file held is lost from the repository, not from this machine or the others.") {
			return 1
		}
		printSyncStatus(io_.out, r, r.ReplaceOwnFile(), where)
		return 0
	}
	fmt.Fprint(io_.errOut, syncUsage)
	return 2
}

// printSyncStatus is the state in words, plus where it points and what is waiting.
func printSyncStatus(w io.Writer, r *syncadapter.Runner, st syncadapter.Status, where string) {
	words := syncadapter.Words(st.Code)
	if st.Code == "not-checked" {
		words = "Set up. Not checked in this run (status makes no network call): `triplog sync now` runs a round."
	}
	fmt.Fprintf(w, "sync (%s): %s  [%s]\n", where, words, st.Code)
	if st.Repo != "" {
		fmt.Fprintf(w, "  repository %s, project %s, device %s\n", st.Repo, st.Project, short(st.DeviceID))
		fmt.Fprintf(w, "  last synced: %s; last round in this run: %s\n", lastSyncText(st.LastSync, time.Now()), roundText(st.LastRoundMillis, st.LastRoundRequests))
	}
	if st.RetryAt != "" {
		fmt.Fprintf(w, "  waiting until %s\n", localTime(st.RetryAt))
	}
	if len(st.Names) > 0 {
		fmt.Fprintf(w, "  files: %s\n", strings.Join(st.Names, ", "))
	}
	if st.Detail != "" {
		fmt.Fprintf(w, "  detail: %s\n", st.Detail)
	}
	if st.Repo != "" {
		fmt.Fprintf(w, "  unpublished edits: %s; this machine's copy is %s\n", yesNo(st.Unpublished), sizeText(max(r.SnapshotBytes(), 0)))
	}
	if st.StorageFailed {
		fmt.Fprintln(w, "  warning: the sync settings could not be saved; a restart may forget them")
	}
	if st.CanReplace {
		fmt.Fprintln(w, "  this machine's file can be replaced: `triplog sync replace`")
	}
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// newSyncIO is the real terminal.
func newSyncIO(yes bool) syncIO {
	return syncIO{in: bufio.NewReader(os.Stdin), out: os.Stdout, errOut: os.Stderr, terminal: core.IsTerminal(os.Stdin), outTerminal: core.IsTerminal(os.Stdout), stdinFd: int(os.Stdin.Fd()), yes: yes}
}
