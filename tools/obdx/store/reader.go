package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Reading is one decoded value.
type Reading struct {
	Name  string
	Time  time.Time
	Value float64
}

// Reader gives apps read-only access to the current month, with the previous
// month attached so a query across a month boundary still works.
type Reader struct {
	db   *sql.DB
	prev bool
}

// OpenReader opens the month containing now, read only. The file must exist.
func OpenReader(dir string, now time.Time) (*Reader, error) {
	cur := filepath.Join(dir, MonthFile(now))
	if _, err := os.Stat(cur); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn(cur, "ro"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	r := &Reader{db: db}
	prev := filepath.Join(dir, MonthFile(now.UTC().AddDate(0, -1, 0)))
	if _, err := os.Stat(prev); err == nil {
		if _, err := db.Exec(`ATTACH DATABASE ? AS prev`, dsn(prev, "ro")); err == nil {
			r.prev = true
		}
	}
	return r, nil
}

// Close closes the reader.
func (r *Reader) Close() error { return r.db.Close() }

// Latest is the newest decoded value of each channel in the current month.
func (r *Reader) Latest() (map[string]Reading, error) {
	rows, err := r.db.Query(`SELECT name, ts, value FROM latest`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Reading{}
	for rows.Next() {
		var x Reading
		var ms int64
		if err := rows.Scan(&x.Name, &ms, &x.Value); err != nil {
			return nil, err
		}
		x.Time = time.UnixMilli(ms)
		out[x.Name] = x
	}
	return out, rows.Err()
}

// Series is one channel's decoded values from since onward, oldest first,
// spanning the previous month when it is attached.
func (r *Reader) Series(name string, since time.Time) ([]Reading, error) {
	q := `SELECT ts, value FROM readings WHERE name=?1 AND ts>=?2`
	if r.prev {
		q = `SELECT ts, value FROM (SELECT d.ts, d.value FROM prev.decoded d JOIN channels c ON c.id=d.ch WHERE c.name=?1 AND d.ts>=?2
			UNION ALL SELECT ts, value FROM readings WHERE name=?1 AND ts>=?2)`
	}
	rows, err := r.db.Query(q+` ORDER BY ts`, name, since.UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("series %s: %w", name, err)
	}
	defer rows.Close()
	var out []Reading
	for rows.Next() {
		x := Reading{Name: name}
		var ms int64
		if err := rows.Scan(&ms, &x.Value); err != nil {
			return nil, err
		}
		x.Time = time.UnixMilli(ms)
		out = append(out, x)
	}
	return out, rows.Err()
}

// Detail is the text stored beside a reading (for the trouble-code channels: the codes, only when there are some).
type Detail struct {
	Time time.Time
	Text string
}

// Details is one channel's detail texts from since onward, oldest first, spanning the previous month when attached.
func (r *Reader) Details(name string, since time.Time) ([]Detail, error) {
	q := `SELECT d.ts, d.text FROM details d JOIN channels c ON c.id=d.ch WHERE c.name=?1 AND d.ts>=?2`
	if r.prev {
		q = `SELECT ts, text FROM (SELECT d.ts, d.text FROM prev.details d JOIN prev.channels c ON c.id=d.ch WHERE c.name=?1 AND d.ts>=?2
			UNION ALL SELECT d.ts, d.text FROM details d JOIN channels c ON c.id=d.ch WHERE c.name=?1 AND d.ts>=?2)`
	}
	rows, err := r.db.Query(q+` ORDER BY ts`, name, since.UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("details %s: %w", name, err)
	}
	defer rows.Close()
	var out []Detail
	for rows.Next() {
		var ms int64
		var x Detail
		if err := rows.Scan(&ms, &x.Text); err != nil {
			return nil, err
		}
		x.Time = time.UnixMilli(ms)
		out = append(out, x)
	}
	return out, rows.Err()
}

// SessionInfo is one engine-ECU-awake period.
type SessionInfo struct {
	Start, End time.Time // End is zero while the session is open
	Open       bool
	Note       string
}

// RecentSessions returns up to n sessions, newest first (this month and the previous one).
func (r *Reader) RecentSessions(n int) ([]SessionInfo, error) {
	q := `SELECT start_ts, end_ts, note FROM sessions`
	if r.prev {
		q = `SELECT start_ts, end_ts, note FROM (SELECT start_ts, end_ts, note FROM prev.sessions UNION ALL SELECT start_ts, end_ts, note FROM sessions)`
	}
	rows, err := r.db.Query(q+` ORDER BY start_ts DESC LIMIT ?`, n)
	if err != nil {
		return nil, fmt.Errorf("sessions: %w", err)
	}
	defer rows.Close()
	var out []SessionInfo
	for rows.Next() {
		var s int64
		var e sql.NullInt64
		var note sql.NullString
		if err := rows.Scan(&s, &e, &note); err != nil {
			return nil, err
		}
		x := SessionInfo{Start: time.UnixMilli(s), Open: !e.Valid, Note: note.String}
		if e.Valid {
			x.End = time.UnixMilli(e.Int64)
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// MarkerInfo is one event that explains a gap or a change.
type MarkerInfo struct {
	At           time.Time
	Kind, Detail string
}

// RecentMarkers returns up to n markers, newest first (this month and the previous one).
func (r *Reader) RecentMarkers(n int) ([]MarkerInfo, error) {
	q := `SELECT ts, kind, detail FROM markers`
	if r.prev {
		q = `SELECT ts, kind, detail FROM (SELECT ts, kind, detail FROM prev.markers UNION ALL SELECT ts, kind, detail FROM markers)`
	}
	rows, err := r.db.Query(q+` ORDER BY ts DESC LIMIT ?`, n)
	if err != nil {
		return nil, fmt.Errorf("markers: %w", err)
	}
	defer rows.Close()
	var out []MarkerInfo
	for rows.Next() {
		var ms int64
		var x MarkerInfo
		var d sql.NullString
		if err := rows.Scan(&ms, &x.Kind, &d); err != nil {
			return nil, err
		}
		x.At, x.Detail = time.UnixMilli(ms), d.String
		out = append(out, x)
	}
	return out, rows.Err()
}

// Summaries returns up to n stored session summaries as JSON, newest first (this month and the previous one).
// A file made before summaries existed has no table, which reads as none.
func (r *Reader) Summaries(n int) ([][]byte, error) {
	q := `SELECT json FROM summaries`
	if r.prev {
		q = `SELECT json FROM (SELECT start_ts, json FROM prev.summaries UNION ALL SELECT start_ts, json FROM summaries)`
	}
	rows, err := r.db.Query(q+` ORDER BY start_ts DESC LIMIT ?`, n)
	if err != nil { // the previous month's file may predate the table: use this month alone
		rows, err = r.db.Query(`SELECT json FROM summaries ORDER BY start_ts DESC LIMIT ?`, n)
	}
	if err != nil {
		return nil, nil // no table yet
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var js string
		if err := rows.Scan(&js); err != nil {
			return nil, err
		}
		out = append(out, []byte(js))
	}
	return out, rows.Err()
}
