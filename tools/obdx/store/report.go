package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Report describes the current month's file as plain text: size, sessions, rows per channel, the
// newest decoded value of each channel, and the latest markers. It opens the file read-only, so it
// is safe to run while the recorder is writing.
func Report(dir string, now time.Time) (string, error) {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs // the report names the file it read, whatever the caller's working directory
	}
	path := filepath.Join(dir, MonthFile(now))
	fi, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	db, err := sql.Open("sqlite", dsn(path, "ro"))
	if err != nil {
		return "", err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var b strings.Builder
	local := func(ms int64) string { return time.UnixMilli(ms).In(now.Location()).Format("01-02 15:04:05") }
	fmt.Fprintf(&b, "%s  %.1f MB\n", path, float64(fi.Size())/1e6)

	var n, open int
	db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(end_ts IS NULL),0) FROM sessions`).Scan(&n, &open)
	fmt.Fprintf(&b, "\nsessions: %d (%d still open)\n", n, open)
	rows, err := db.Query(`SELECT start_ts, end_ts, note FROM sessions ORDER BY start_ts DESC LIMIT 5`)
	if err == nil {
		for rows.Next() {
			var s int64
			var e sql.NullInt64
			var note sql.NullString
			rows.Scan(&s, &e, &note)
			end := "open"
			if e.Valid {
				end = local(e.Int64) + fmt.Sprintf(" (%s)", (time.Duration(e.Int64-s)*time.Millisecond).Round(time.Second))
			}
			fmt.Fprintf(&b, "  %s to %s  %s\n", local(s), end, note.String)
		}
		rows.Close()
	}

	fmt.Fprintf(&b, "\n%-15s %9s %9s  %-14s %s\n", "channel", "raw rows", "decoded", "newest", "value")
	rows, err = db.Query(`SELECT c.name,
		(SELECT COUNT(*) FROM raw WHERE ch=c.id), (SELECT COUNT(*) FROM decoded WHERE ch=c.id),
		COALESCE((SELECT MAX(ts) FROM raw WHERE ch=c.id), (SELECT MAX(ts) FROM decoded WHERE ch=c.id)), (SELECT value FROM decoded WHERE ch=c.id ORDER BY ts DESC LIMIT 1)
		FROM channels c ORDER BY c.id`)
	if err != nil {
		return b.String(), err
	}
	for rows.Next() {
		var name string
		var raw, dec int
		var ts sql.NullInt64
		var val sql.NullFloat64
		rows.Scan(&name, &raw, &dec, &ts, &val)
		if raw == 0 && dec == 0 { // derived channels have decoded rows only
			continue
		}
		v := ""
		if val.Valid {
			v = fmt.Sprintf("%g", val.Float64)
		}
		fmt.Fprintf(&b, "%-15s %9d %9d  %-14s %s\n", name, raw, dec, local(ts.Int64), v)
	}
	rows.Close()

	// Gaps in the fast series show whether the plan keeps up: the coolant channel should have a row every second.
	if id, ok := ChannelID("coolant"); ok {
		rows, err := db.Query(`SELECT ts FROM raw WHERE ch=? ORDER BY ts`, id)
		if err == nil {
			var prev int64
			var n, over int
			type gap struct{ at, ms int64 }
			var big []gap
			for rows.Next() {
				var ts int64
				rows.Scan(&ts)
				if prev != 0 {
					n++
					if d := ts - prev; d > 2500 {
						over++
						big = append(big, gap{prev, d})
					}
				}
				prev = ts
			}
			rows.Close()
			fmt.Fprintf(&b, "\ncoolant series: %d intervals, %d longer than 2.5 s", n, over)
			sort.Slice(big, func(i, j int) bool { return big[i].ms > big[j].ms })
			for i, g := range big {
				if i == 5 {
					break
				}
				fmt.Fprintf(&b, "\n  %s  %s gap", local(g.at), (time.Duration(g.ms) * time.Millisecond).Round(100*time.Millisecond))
			}
			fmt.Fprintln(&b)
		}
	}

	fmt.Fprintf(&b, "\nlatest markers:\n")
	rows, err = db.Query(`SELECT ts, kind, detail FROM markers ORDER BY ts DESC LIMIT 12`)
	if err == nil {
		for rows.Next() {
			var ts int64
			var kind string
			var detail sql.NullString
			rows.Scan(&ts, &kind, &detail)
			fmt.Fprintf(&b, "  %s  %-16s %s\n", local(ts), kind, detail.String)
		}
		rows.Close()
	}
	return b.String(), nil
}
