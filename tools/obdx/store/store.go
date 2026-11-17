// Package store is the recorder's database writer: one SQLite file per month
// (obdx-2026-11.db, UTC months) holding raw readings and, for channels with a
// verified decoding, decoded readings. See ../DATA-STORE.md for the design.
//
// The writer buffers readings with Add and writes them in one transaction per
// Flush (the recorder calls it once a second). Each raw row is decoded in that
// same transaction. A decoding failure never loses the raw row.
package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"obdx/decode"
	"obdx/sampling"

	_ "modernc.org/sqlite"
)

// SchemaVersion is stored in meta; raise it when the layout changes.
const SchemaVersion = "1"

const schema = `
CREATE TABLE IF NOT EXISTS meta(key TEXT PRIMARY KEY, value TEXT) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS channels(id INTEGER PRIMARY KEY, name TEXT UNIQUE, kind TEXT, header TEXT, request TEXT, decoder TEXT, decoder_version INTEGER);
CREATE TABLE IF NOT EXISTS sessions(id INTEGER PRIMARY KEY, start_ts INTEGER, end_ts INTEGER, trigger TEXT, note TEXT);
CREATE TABLE IF NOT EXISTS summaries(start_ts INTEGER PRIMARY KEY, json TEXT);
CREATE TABLE IF NOT EXISTS markers(ts INTEGER, kind TEXT, detail TEXT);
CREATE TABLE IF NOT EXISTS raw(ch INTEGER, ts INTEGER, payload BLOB, PRIMARY KEY(ch, ts)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS decoded(ch INTEGER, ts INTEGER, value REAL, PRIMARY KEY(ch, ts)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS details(ch INTEGER, ts INTEGER, text TEXT, PRIMARY KEY(ch, ts)) WITHOUT ROWID;
CREATE VIEW IF NOT EXISTS readings AS
  SELECT c.name AS name, d.ts AS ts, d.value AS value FROM decoded d JOIN channels c ON c.id = d.ch;
CREATE VIEW IF NOT EXISTS latest AS
  SELECT c.name AS name, d.ts AS ts, d.value AS value FROM channels c
  JOIN decoded d ON d.ch = c.id AND d.ts = (SELECT MAX(ts) FROM decoded WHERE ch = c.id);
`

// ChannelID is a channel's stable integer id: its position in sampling.Registry
// plus one. The registry is append-only (a test pins the order) so ids never change.
func ChannelID(name string) (int, bool) {
	for i, c := range sampling.Registry {
		if c.Name == name {
			return i + 1, true
		}
	}
	return 0, false
}

// MonthFile is the file name for the UTC month containing t.
func MonthFile(t time.Time) string { return "obdx-" + t.UTC().Format("2006-01") + ".db" }

func dsn(path, mode string) string {
	return "file:" + path + "?mode=" + mode + "&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
}

// syncChannels writes the channel dictionary: one row per registry channel, so a file made before a
// channel was added gains its row the next time it is opened.
func syncChannels(tx *sql.Tx) {
	for i, c := range sampling.Registry {
		dn, dv := "", 0
		if d, ok := decode.For(c.Name); ok {
			dn, dv = d.Name, d.Version
		}
		// Keep an older decoder_version until Redecode runs, so a file records what built its decoded rows.
		tx.Exec(`INSERT INTO channels(id,name,kind,header,request,decoder,decoder_version) VALUES(?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET name=excluded.name, kind=excluded.kind, header=excluded.header, request=excluded.request`,
			i+1, c.Name, c.Kind, c.Header, c.Request, dn, dv)
	}
}

// openFile opens or creates a monthly file with the schema and channel dictionary.
func openFile(path, month, version string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dsn(path, "rwc"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	tx, err := db.Begin()
	if err != nil {
		db.Close()
		return nil, err
	}
	for k, v := range map[string]string{"schema_version": SchemaVersion, "month": month, "recorder_version": version} {
		tx.Exec(`INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v)
	}
	syncChannels(tx)
	if err := tx.Commit(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

type reading struct {
	ts      time.Time
	ch      int
	name    string
	payload []byte
}

// Store is the writer.
type Store struct {
	dir     string
	version string
	db      *sql.DB
	month   string // "2006-01" of the open file
	pending []reading
	failed  map[string]bool // channels whose first decode error has been marked

	// DecodeErrors counts readings whose raw bytes could not be decoded, by channel.
	DecodeErrors map[string]int
}

// Open prepares a writer for dir (created if missing). version names the recorder build.
func Open(dir, version string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Store{dir: dir, version: version, failed: map[string]bool{}, DecodeErrors: map[string]int{}}, nil
}

// Dir is the folder the store writes to, as an absolute path.
func (s *Store) Dir() string {
	if abs, err := filepath.Abs(s.dir); err == nil {
		return abs
	}
	return s.dir
}

// Path is the file for the month containing t.
func (s *Store) Path(t time.Time) string { return filepath.Join(s.dir, MonthFile(t)) }

// use makes sure the file for t's month is the open one.
func (s *Store) use(t time.Time) error {
	m := t.UTC().Format("2006-01")
	if s.db != nil && s.month == m {
		return nil
	}
	if s.db != nil {
		s.db.Close()
		s.db = nil
	}
	db, err := openFile(s.Path(t), m, s.version)
	if err != nil {
		return err
	}
	s.db, s.month = db, m
	return nil
}

// Add buffers one raw reading. It does not touch the disk.
func (s *Store) Add(ts time.Time, channel string, payload []byte) error {
	id, ok := ChannelID(channel)
	if !ok {
		return fmt.Errorf("unknown channel %q", channel)
	}
	s.pending = append(s.pending, reading{ts, id, channel, append([]byte(nil), payload...)})
	return nil
}

// Pending is the number of buffered readings.
func (s *Store) Pending() int { return len(s.pending) }

// Flush writes the buffered readings, and their decoded values, in one transaction
// per month touched. On an error the readings stay buffered so the next Flush retries.
func (s *Store) Flush() error {
	for len(s.pending) > 0 {
		first := s.pending[0].ts
		n := 0
		for n < len(s.pending) && sameMonth(s.pending[n].ts, first) {
			n++
		}
		if err := s.use(first); err != nil {
			return err
		}
		if err := s.write(s.pending[:n]); err != nil {
			return err
		}
		s.pending = s.pending[n:]
	}
	s.pending = nil
	return nil
}

func sameMonth(a, b time.Time) bool {
	a, b = a.UTC(), b.UTC()
	return a.Year() == b.Year() && a.Month() == b.Month()
}

func (s *Store) write(rs []reading) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rawq, err := tx.Prepare(`INSERT OR REPLACE INTO raw(ch,ts,payload) VALUES(?,?,?)`)
	if err != nil {
		return err
	}
	defer rawq.Close()
	decq, err := tx.Prepare(`INSERT OR REPLACE INTO decoded(ch,ts,value) VALUES(?,?,?)`)
	if err != nil {
		return err
	}
	defer decq.Close()
	var marks []string // decode errors to mark after the readings
	var markTs []int64
	for _, r := range rs {
		ms := r.ts.UnixMilli()
		if _, err := rawq.Exec(r.ch, ms, r.payload); err != nil {
			return err
		}
		// Derived channels: one verified byte of a hybrid-ECU block, stored as its own decoded series.
		for _, dn := range decode.DerivedOf(r.name) {
			dd, _ := decode.For(dn)
			dres, derr := dd.Fn(r.payload)
			if derr != nil {
				s.DecodeErrors[dn]++
				if !s.failed[dn] {
					s.failed[dn] = true
					marks = append(marks, fmt.Sprintf("%s: %v (raw % X); later errors for this channel are only counted", dn, derr, r.payload))
					markTs = append(markTs, ms)
				}
				continue
			}
			did, _ := ChannelID(dn)
			if _, err := decq.Exec(did, ms, dres.Value); err != nil {
				return err
			}
		}
		d, ok := decode.For(r.name)
		if !ok {
			continue
		}
		res, err := d.Fn(r.payload)
		if err != nil {
			s.DecodeErrors[r.name]++
			if !s.failed[r.name] {
				s.failed[r.name] = true
				marks = append(marks, fmt.Sprintf("%s: %v (raw % X); later errors for this channel are only counted", r.name, err, r.payload))
				markTs = append(markTs, ms)
			}
			continue
		}
		if _, err := decq.Exec(r.ch, ms, res.Value); err != nil {
			return err
		}
		if res.Text != "" {
			if _, err := tx.Exec(`INSERT OR REPLACE INTO details(ch,ts,text) VALUES(?,?,?)`, r.ch, ms, res.Text); err != nil {
				return err
			}
		}
	}
	for i, m := range marks {
		if _, err := tx.Exec(`INSERT INTO markers(ts,kind,detail) VALUES(?,?,?)`, markTs[i], "decode-error", m); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Marker records an event that explains a gap or a change: recorder-start,
// recorder-stop, adapter-lost, adapter-regained, paused, resumed, and so on.
// It is written at once, after any buffered readings.
func (s *Store) Marker(ts time.Time, kind, detail string) error {
	if err := s.Flush(); err != nil {
		return err
	}
	if err := s.use(ts); err != nil {
		return err
	}
	_, err := s.db.Exec(`INSERT INTO markers(ts,kind,detail) VALUES(?,?,?)`, ts.UnixMilli(), kind, detail)
	return err
}

// StartSession records the start of an engine-ECU-awake period and returns its id.
// The session lives in the file of the month it started in.
func (s *Store) StartSession(ts time.Time, trigger, note string) (int64, error) {
	if err := s.Flush(); err != nil {
		return 0, err
	}
	if err := s.use(ts); err != nil {
		return 0, err
	}
	r, err := s.db.Exec(`INSERT INTO sessions(start_ts,trigger,note) VALUES(?,?,?)`, ts.UnixMilli(), trigger, note)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

// EndSession sets a session's end time. started is the time passed to StartSession,
// which says which monthly file holds it.
func (s *Store) EndSession(id int64, started, end time.Time) error {
	if err := s.Flush(); err != nil {
		return err
	}
	if err := s.use(started); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE sessions SET end_ts=? WHERE id=?`, end.UnixMilli(), id)
	return err
}

// PutSummary stores a session's summary (JSON) in the file of the month the session started in.
// Writing it again for the same start replaces it.
func (s *Store) PutSummary(started time.Time, js []byte) error {
	if err := s.Flush(); err != nil {
		return err
	}
	if err := s.use(started); err != nil {
		return err
	}
	_, err := s.db.Exec(`INSERT OR REPLACE INTO summaries(start_ts,json) VALUES(?,?)`, started.UnixMilli(), string(js))
	return err
}

// Close flushes and closes the open file.
func (s *Store) Close() error {
	err := s.Flush()
	if s.db != nil {
		if e := s.db.Close(); err == nil {
			err = e
		}
		s.db = nil
	}
	return err
}

// Redecode rebuilds the decoded rows (and details) of the named channels in one
// monthly file from its raw rows, with the decoders as they are now. Run it after
// a decoding is added or corrected. It returns rows decoded and rows that failed.
func Redecode(path string, channels ...string) (ok, failed int, err error) {
	db, err := sql.Open("sqlite", dsn(path, "rw"))
	if err != nil {
		return 0, 0, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	tx, err := db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	syncChannels(tx) // a file older than a new channel has no row for it yet
	for _, name := range channels {
		id, found := ChannelID(name)
		d, hasDec := decode.For(name)
		if !found || !hasDec {
			return 0, 0, fmt.Errorf("%q: not a channel with a decoder", name)
		}
		tx.Exec(`DELETE FROM decoded WHERE ch=?`, id)
		tx.Exec(`DELETE FROM details WHERE ch=?`, id)
		srcID := id // a derived channel is rebuilt from its block's raw rows
		if src, derived := decode.Source(name); derived {
			srcID, _ = ChannelID(src)
		}
		rows, err := tx.Query(`SELECT ts, payload FROM raw WHERE ch=? ORDER BY ts`, srcID)
		if err != nil {
			return 0, 0, err
		}
		type row struct {
			ts int64
			p  []byte
		}
		var all []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.ts, &r.p); err != nil {
				rows.Close()
				return 0, 0, err
			}
			all = append(all, r)
		}
		rows.Close()
		for _, r := range all {
			res, e := d.Fn(r.p)
			if e != nil {
				failed++
				continue
			}
			tx.Exec(`INSERT INTO decoded(ch,ts,value) VALUES(?,?,?)`, id, r.ts, res.Value)
			if res.Text != "" {
				tx.Exec(`INSERT INTO details(ch,ts,text) VALUES(?,?,?)`, id, r.ts, res.Text)
			}
			ok++
		}
		tx.Exec(`UPDATE channels SET decoder=?, decoder_version=? WHERE id=?`, d.Name, d.Version, id)
	}
	return ok, failed, tx.Commit()
}
