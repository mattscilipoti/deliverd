// Check: a read-only count of what a database holds (shifts, entries, gigs, money, ids), and a comparison of two
// databases by id. It is for the moment before and after a change that must not lose data (an upgrade, the first
// sync): write the numbers down, change, read them again. It opens the file read-only, so it never creates, migrates
// or stamps anything, and it reads old databases that lack newer columns or tables.

package core

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// CheckReport is what CheckDatabase found. The id lists are kept so two reports can be compared; they are not printed.
type CheckReport struct {
	Path string

	// What opening this database with triplog would do (read from the meta table; nothing is changed here).
	HasMeta         bool     // false on a database too old to have a meta table
	OldNodeIDs      []string // programs ("tui", "phone", "scanin") whose node id has no prefix yet: each rewrites only its own
	SyncUnpublished bool     // edits no successful sync round has published yet

	ShiftsLive, ShiftsOpen, ShiftsEnded, ShiftsDeleted int
	FirstShift, LastShift                              string // started_at of the earliest and latest live shift

	EntriesLive, EntriesDeleted int
	EntriesByAction             map[string]int
	PayCents, ExpenseCents      int64 // added up over live entries
	OrphanEntries               int   // live entries whose shift is missing or deleted

	GigsLive, GigsDeleted int

	ShiftIDs, EntryIDs []string // live ids, sorted
}

// CheckDatabase reads path without changing it. It fails when the file does not exist (it never creates one).
func CheckDatabase(path string) (CheckReport, error) {
	r := CheckReport{Path: path, EntriesByAction: map[string]int{}}
	if _, err := os.Stat(path); err != nil {
		return r, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return r, err
	}
	// A real file URI, so a path with ?, # or % is read as the path and mode=ro cannot be overridden by its text.
	u := url.URL{Scheme: "file", Path: abs, RawQuery: "mode=ro&_pragma=busy_timeout(5000)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return r, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	// A file that is not a readable SQLite database (corrupt, truncated, encrypted, the wrong file, a -wal copy without its
	// -shm) must fail here, not print a report of zeros that looks like an empty log.
	var probe int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master`).Scan(&probe); err != nil {
		return r, fmt.Errorf("%s is not a readable SQLite database (a damaged or incomplete copy?): %w", path, err)
	}

	// Every later probe's first failure is kept and returned: a failed probe must not read as "nothing there".
	var probeErr error
	has := func(table, col string) bool {
		var n int
		var err error
		if col == "" {
			err = db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n)
		} else {
			err = db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, col).Scan(&n)
		}
		if err != nil && probeErr == nil {
			probeErr = fmt.Errorf("checking %s %s: %w", table, col, err)
		}
		return n > 0
	}
	if !has("sessions", "") && !has("entries", "") {
		if probeErr != nil {
			return r, probeErr
		}
		return r, fmt.Errorf("%s has no shifts or entries tables: it is not a triplog database", path)
	}
	// deleted is 0 on a database from before tombstones existed.
	live := func(table string) string {
		if has(table, "deleted") {
			return "deleted = 0"
		}
		return "1 = 1"
	}

	if has("meta", "") {
		r.HasMeta = true
		// Each program keeps its own node id: node_id (the TUI) or node_id:<program> (the phone).
		rows, err := db.Query(`SELECT key FROM meta WHERE (key = 'node_id' OR key LIKE 'node\_id:%' ESCAPE '\') AND instr(value, ?) = 0 ORDER BY key`, nodeSep)
		if err != nil {
			return r, fmt.Errorf("reading the node id: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var key string
			if err := rows.Scan(&key); err != nil {
				return r, fmt.Errorf("reading the node id: %w", err)
			}
			program, ok := strings.CutPrefix(key, "node_id:")
			if !ok {
				program = "tui"
			}
			r.OldNodeIDs = append(r.OldNodeIDs, program)
		}
		if err := rows.Err(); err != nil {
			return r, fmt.Errorf("reading the node id: %w", err)
		}
		if err := rows.Close(); err != nil { // one connection: free it for the next query
			return r, err
		}
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM meta WHERE key = 'sync_dirty'`).Scan(&n); err != nil {
			return r, fmt.Errorf("reading the unpublished mark: %w", err)
		}
		r.SyncUnpublished = n > 0
	}

	shiftLive := map[string]bool{}
	if has("sessions", "") {
		rows, err := db.Query(`SELECT id, started_at, ended_at, ` + deletedExpr(has("sessions", "deleted")) + ` FROM sessions ORDER BY started_at`)
		if err != nil {
			return r, err
		}
		for rows.Next() {
			var id, started string
			var ended sql.NullString
			var del int
			if err := rows.Scan(&id, &started, &ended, &del); err != nil {
				rows.Close()
				return r, err
			}
			if del != 0 {
				r.ShiftsDeleted++
				continue
			}
			r.ShiftsLive++
			if ended.Valid && ended.String != "" {
				r.ShiftsEnded++
			} else {
				r.ShiftsOpen++
			}
			if r.FirstShift == "" {
				r.FirstShift = started
			}
			r.LastShift = started
			r.ShiftIDs = append(r.ShiftIDs, id)
			shiftLive[id] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return r, err
		}
		rows.Close()
		sort.Strings(r.ShiftIDs)
	}
	if has("entries", "") {
		pay, exp := "0", "0"
		if has("entries", "pay_cents") {
			pay = "pay_cents"
		}
		if has("entries", "expense_cents") {
			exp = "expense_cents"
		}
		rows, err := db.Query(`SELECT id, session_id, action, ` + pay + `, ` + exp + `, ` + deletedExpr(has("entries", "deleted")) + ` FROM entries`)
		if err != nil {
			return r, err
		}
		for rows.Next() {
			var id, session, action string
			var p, e int64
			var del int
			if err := rows.Scan(&id, &session, &action, &p, &e, &del); err != nil {
				rows.Close()
				return r, err
			}
			if del != 0 {
				r.EntriesDeleted++
				continue
			}
			r.EntriesLive++
			r.EntriesByAction[action]++
			r.PayCents += p
			r.ExpenseCents += e
			if !shiftLive[session] {
				r.OrphanEntries++
			}
			r.EntryIDs = append(r.EntryIDs, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return r, err
		}
		rows.Close()
		sort.Strings(r.EntryIDs)
	}
	if has("gigs", "") {
		if err := db.QueryRow(`SELECT COUNT(*) FROM gigs WHERE ` + live("gigs")).Scan(&r.GigsLive); err != nil {
			return r, fmt.Errorf("counting gigs: %w", err)
		}
		all, err := countAll(db, "gigs")
		if err != nil {
			return r, fmt.Errorf("counting gigs: %w", err)
		}
		r.GigsDeleted = all - r.GigsLive
	}
	return r, probeErr
}

func deletedExpr(has bool) string {
	if has {
		return "deleted"
	}
	return "0"
}

func countAll(db *sql.DB, table string) (int, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n)
	return n, err
}

// digest is a short fingerprint of a sorted id list: equal lists, equal digests.
func digest(ids []string) string {
	h := sha256.Sum256([]byte(strings.Join(ids, "\n")))
	return hex.EncodeToString(h[:6])
}

// Text is the report as lines for a person to write down.
func (r CheckReport) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", r.Path)
	fmt.Fprintf(&b, "  shifts   %d live (%d ended, %d open), %d deleted", r.ShiftsLive, r.ShiftsEnded, r.ShiftsOpen, r.ShiftsDeleted)
	if r.ShiftsLive > 0 {
		fmt.Fprintf(&b, "; first %s, last %s", r.FirstShift, r.LastShift)
	}
	fmt.Fprintf(&b, "\n  entries  %d live, %d deleted", r.EntriesLive, r.EntriesDeleted)
	if r.OrphanEntries > 0 {
		fmt.Fprintf(&b, "; %d live entries have no live shift", r.OrphanEntries)
	}
	fmt.Fprintln(&b)
	actions := make([]string, 0, len(r.EntriesByAction))
	for a := range r.EntriesByAction {
		actions = append(actions, a)
	}
	sort.Strings(actions)
	for _, a := range actions {
		fmt.Fprintf(&b, "           %-12s %d\n", a, r.EntriesByAction[a])
	}
	fmt.Fprintf(&b, "  money    pay %s, expenses %s (entries added up)\n", checkMoney(r.PayCents), checkMoney(r.ExpenseCents))
	fmt.Fprintf(&b, "  gigs     %d live, %d deleted\n", r.GigsLive, r.GigsDeleted)
	switch {
	case !r.HasMeta:
		fmt.Fprintf(&b, "  opening  an older database: the first open by triplog upgrades it in place (adds tables and columns; keep a copy first)\n")
	case len(r.OldNodeIDs) > 0:
		fmt.Fprintf(&b, "  opening  node id without a program prefix for: %s. Each program rewrites its node id the next time it opens this database, and may add tables or columns; keep a copy first\n", strings.Join(r.OldNodeIDs, ", "))
	default:
		fmt.Fprintf(&b, "  opening  already upgraded; unpublished sync edits: %s\n", map[bool]string{true: "yes", false: "no"}[r.SyncUnpublished])
	}
	fmt.Fprintf(&b, "  ids      shifts %s, entries %s (equal lists give equal codes)\n", digest(r.ShiftIDs), digest(r.EntryIDs))
	return b.String()
}

func checkMoney(c int64) string { return fmt.Sprintf("$%d.%02d", c/100, c%100) }

// CheckCompare says how two databases overlap by id and what holding both would come to once merged (the union of the
// live ids; a row live on one and deleted on the other is decided by the later write, which this does not know).
func CheckCompare(a, b CheckReport) string {
	shared := func(x, y []string) (both, onlyX, onlyY int) {
		in := map[string]bool{}
		for _, id := range y {
			in[id] = true
		}
		for _, id := range x {
			if in[id] {
				both++
			} else {
				onlyX++
			}
		}
		onlyY = len(y) - both
		return
	}
	var out strings.Builder
	for _, k := range []struct {
		name string
		x, y []string
	}{{"shifts", a.ShiftIDs, b.ShiftIDs}, {"entries", a.EntryIDs, b.EntryIDs}} {
		both, ox, oy := shared(k.x, k.y)
		fmt.Fprintf(&out, "  %-8s %d in both, %d only in the first, %d only in the second; merged: %d live\n", k.name, both, ox, oy, both+ox+oy)
	}
	return out.String()
}
