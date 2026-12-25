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
	"os"
	"sort"
	"strings"
)

// CheckReport is what CheckDatabase found. The id lists are kept so two reports can be compared; they are not printed.
type CheckReport struct {
	Path string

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
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return r, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	has := func(table, col string) bool {
		var n int
		if col == "" {
			db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n)
		} else {
			db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, col).Scan(&n)
		}
		return n > 0
	}
	// deleted is 0 on a database from before tombstones existed.
	live := func(table string) string {
		if has(table, "deleted") {
			return "deleted = 0"
		}
		return "1 = 1"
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
		db.QueryRow(`SELECT COUNT(*) FROM gigs WHERE ` + live("gigs")).Scan(&r.GigsLive)
		r.GigsDeleted = countAll(db, "gigs") - r.GigsLive
	}
	return r, nil
}

func deletedExpr(has bool) string {
	if has {
		return "deleted"
	}
	return "0"
}

func countAll(db *sql.DB, table string) int {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n)
	return n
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
