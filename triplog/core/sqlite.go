// SQLite: the Store backed by a local SQLite file (modernc.org/sqlite, pure Go). Every row carries
// a client uuid, an HLC and a deleted flag; times are stored as fixed-width UTC text.

package core

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const timeLayout = "2006-01-02T15:04:05.000Z" // fixed width, so text order is time order

const schema = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS sessions (
	id             TEXT PRIMARY KEY,
	started_at     TEXT NOT NULL,
	ended_at       TEXT,
	start_odometer REAL,
	end_odometer   REAL,
	carrier        TEXT,
	tax            TEXT,
	start_from     TEXT,
	end_from       TEXT,
	pay_cents      INTEGER NOT NULL DEFAULT 0,
	hlc            TEXT NOT NULL,
	deleted        INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS entries (
	id            TEXT PRIMARY KEY,
	session_id    TEXT NOT NULL,
	occurred_at   TEXT NOT NULL,
	odometer      REAL,
	action        TEXT NOT NULL,
	carrier       TEXT,
	vendor        TEXT,
	reason        TEXT,
	latitude      REAL,
	longitude     REAL,
	address       TEXT,
	pay_cents     INTEGER NOT NULL DEFAULT 0,
	expense_cents INTEGER NOT NULL DEFAULT 0,
	note          TEXT,
	ended_at        TEXT,
	gap_kind        TEXT,
	expense_kind    TEXT,
	follow_up       TEXT,
	source          TEXT,
	source_ref      TEXT,
	read_confidence INTEGER,
	hlc           TEXT NOT NULL,
	deleted       INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS gigs (
	id          TEXT PRIMARY KEY,
	accepted_at TEXT,
	carrier     TEXT NOT NULL DEFAULT '',
	vendor      TEXT,
	origin      TEXT,
	destination TEXT,
	notes       TEXT,
	pay_cents   INTEGER NOT NULL DEFAULT 0,
	miles       REAL NOT NULL DEFAULT 0,
	deliveries  INTEGER NOT NULL DEFAULT 0,
	source      TEXT,
	session_id  TEXT,
	hlc         TEXT NOT NULL,
	deleted     INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS documents (
	sha256      TEXT PRIMARY KEY,
	name        TEXT NOT NULL,
	bytes       INTEGER NOT NULL,
	relpath     TEXT NOT NULL,
	imported_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS evidence (
	seq       INTEGER PRIMARY KEY AUTOINCREMENT,
	at        TEXT NOT NULL,
	program   TEXT NOT NULL,
	kind      TEXT NOT NULL,
	subject   TEXT NOT NULL,
	detail    TEXT NOT NULL,
	prev_hash TEXT NOT NULL,
	hash      TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS entries_by_session ON entries (session_id, occurred_at);
`

// SQLiteStore is a Store on one SQLite database.
type SQLiteStore struct {
	db    *sql.DB
	clock *Clock
	now   func() time.Time
	// program is who is writing, recorded in the evidence log.
	program string
}

// OpenSQLite opens (creating if needed) the database at path and its parent directory, as the TUI.
func OpenSQLite(path string) (*SQLiteStore, error) { return OpenSQLiteAs(path, "tui") }

// OpenSQLiteAs opens the database as a named program. Several programs (the TUI, scanin, the review app)
// may open one file at once: each has its own node id, so no two ever issue the same HLC, and every write
// takes the database's write lock first and reads the newest stamp inside it, so a stamp is always above
// the one before it, whichever program wrote that. The "tui" program keeps the node_id an older database
// already has.
func OpenSQLiteAs(path, program string) (*SQLiteStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; keeps a single connection's pragmas in force
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	nodeKey := "node_id"
	if program != "tui" {
		nodeKey = "node_id:" + program
	}
	// A new node id starts with the program ("tui:", "phone:"), so any stamp says which kind of device wrote it (see
	// WriterKinds). A node id made before that has no prefix: it keeps working, and its program is remembered beside it.
	node, err := metaValue(db, nodeKey, func() string { return program + nodeSep + NewID() })
	if err != nil {
		db.Close()
		return nil, err
	}
	if !strings.Contains(node, nodeSep) {
		// An id from before ids carried the program: remember what its old stamps mean, then stamp new writes with the
		// program in front of the same id (still unique), so other devices can tell who wrote them too.
		if node, err = prefixNodeID(db, nodeKey, node, program); err != nil {
			db.Close()
			return nil, err
		}
	}
	last, err := metaValue(db, "last_hlc", func() string { return "" })
	if err != nil {
		db.Close()
		return nil, err
	}
	return &SQLiteStore{db: db, clock: NewClock(node, last), now: time.Now, program: program}, nil
}

// prefixNodeID rewrites a stored node id that has no program in front ("old" becomes "program:old"), and remembers what
// the old id's stamps mean. It is one transaction, and the rewrite only applies to the id it read: if another open of the
// same database got there first (or this one died half way and ran again), the stored id is used as it now stands, so a
// prefix is never added twice.
func prefixNodeID(db *sql.DB, nodeKey, old, program string) (string, error) {
	tx, err := db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT OR IGNORE INTO meta (key, value) VALUES (?, ?)`, nodeKindPrefix+old, program); err != nil {
		return "", err
	}
	res, err := tx.Exec(`UPDATE meta SET value = ? WHERE key = ? AND value = ?`, program+nodeSep+old, nodeKey, old)
	if err != nil {
		return "", err
	}
	node := program + nodeSep + old
	if n, _ := res.RowsAffected(); n == 0 {
		if err := tx.QueryRow(`SELECT value FROM meta WHERE key = ?`, nodeKey).Scan(&node); err != nil {
			return "", err
		}
	}
	return node, tx.Commit()
}

// migrate creates the tables, first renaming the old entries.vendor column (which held the
// delivery company) to carrier, so the new vendor column can hold the store.
func migrate(db *sql.DB) error {
	var oldVendor, hasCarrier int
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('entries') WHERE name = 'vendor'`).Scan(&oldVendor)
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('entries') WHERE name = 'carrier'`).Scan(&hasCarrier)
	if oldVendor > 0 && hasCarrier == 0 {
		if _, err := db.Exec(`ALTER TABLE entries RENAME COLUMN vendor TO carrier`); err != nil {
			return fmt.Errorf("rename vendor to carrier: %w", err)
		}
		if _, err := db.Exec(`ALTER TABLE entries ADD COLUMN vendor TEXT`); err != nil {
			return fmt.Errorf("add vendor: %w", err)
		}
	}
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	// An expense's link was called trip_id: it names the entry the expense belongs to.
	var hasOldLink, hasNewLink int
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('entries') WHERE name = 'trip_id'`).Scan(&hasOldLink)
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('entries') WHERE name = 'entry_id'`).Scan(&hasNewLink)
	if hasOldLink == 1 && hasNewLink == 0 {
		if _, err := db.Exec(`ALTER TABLE entries RENAME COLUMN trip_id TO entry_id`); err != nil {
			return fmt.Errorf("rename entries.trip_id: %w", err)
		}
	}
	// Columns added after the first release: each is added to a database that lacks it.
	for _, c := range []struct{ name, typ string }{
		{"reason", "TEXT"}, {"ended_at", "TEXT"}, {"gap_kind", "TEXT"}, {"expense_kind", "TEXT"},
		{"follow_up", "TEXT"}, {"source", "TEXT"}, {"source_ref", "TEXT"}, {"read_confidence", "INTEGER"},
		{"not_reimbursable", "INTEGER NOT NULL DEFAULT 0"}, {"requested_at", "TEXT"}, {"reimbursed_at", "TEXT"},
		{"reimbursed_cents", "INTEGER NOT NULL DEFAULT 0"}, {"entry_id", "TEXT"},
		{"seq", "INTEGER NOT NULL DEFAULT 0"}, {"blank", "TEXT"},
	} {
		var has int
		db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('entries') WHERE name = ?`, c.name).Scan(&has)
		if has == 0 {
			if _, err := db.Exec(`ALTER TABLE entries ADD COLUMN ` + c.name + ` ` + c.typ); err != nil {
				return fmt.Errorf("add %s: %w", c.name, err)
			}
		}
	}
	var hasTax int
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sessions') WHERE name = 'tax'`).Scan(&hasTax)
	if hasTax == 0 {
		if _, err := db.Exec(`ALTER TABLE sessions ADD COLUMN tax TEXT`); err != nil {
			return fmt.Errorf("add sessions.tax: %w", err)
		}
	}
	var hasCarrier2 int
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sessions') WHERE name = 'carrier'`).Scan(&hasCarrier2)
	if hasCarrier2 == 0 {
		if _, err := db.Exec(`ALTER TABLE sessions ADD COLUMN carrier TEXT`); err != nil {
			return fmt.Errorf("add sessions.carrier: %w", err)
		}
	}
	for _, col := range []string{"start_from", "end_from", "vehicle"} {
		var has int
		db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sessions') WHERE name = ?`, col).Scan(&has)
		if has == 0 {
			if _, err := db.Exec(`ALTER TABLE sessions ADD COLUMN ` + col + ` TEXT`); err != nil {
				return fmt.Errorf("add sessions.%s: %w", col, err)
			}
		}
	}
	var hasPay int
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sessions') WHERE name = 'pay_cents'`).Scan(&hasPay)
	if hasPay == 0 {
		if _, err := db.Exec(`ALTER TABLE sessions ADD COLUMN pay_cents INTEGER NOT NULL DEFAULT 0`); err != nil {
			return fmt.Errorf("add sessions.pay_cents: %w", err)
		}
	}
	// Terms were settled on 2026-11-19: "review" became "unknown", and a tax record's "classes" became "categories".
	db.Exec(`UPDATE entries SET gap_kind = 'unknown' WHERE gap_kind = 'review'`)
	// Settled on 2026-11-22: the action "deliver" became "delivery", and "offer" became "accepted" (Accepted Bid).
	db.Exec(`UPDATE entries SET action = 'delivery' WHERE action = 'deliver'`)
	db.Exec(`UPDATE entries SET action = 'accepted' WHERE action = 'offer'`)
	db.Exec(`UPDATE sessions SET tax = REPLACE(REPLACE(tax, '"classes"', '"categories"'), 'needs_review', 'unknown') WHERE tax LIKE '%"classes"%'`)
	return nil
}

// metaValue reads a meta key, storing and returning def() when it is missing.
func metaValue(db *sql.DB, key string, def func() string) (string, error) {
	var v string
	err := db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		v = def()
		_, err = db.Exec(`INSERT INTO meta (key, value) VALUES (?, ?)`, key, v)
	}
	return v, err
}

func (s *SQLiteStore) Close() error { return s.db.Close() }

// stamp returns a new HLC and records it as the newest issued, so a restart resumes above it. It first reads
// the newest stamp in the database (inside the write transaction), which another program may have written.
func (s *SQLiteStore) stamp(tx *sql.Tx) (string, error) {
	var last string
	if err := tx.QueryRow(`SELECT value FROM meta WHERE key = 'last_hlc'`).Scan(&last); err != nil && err != sql.ErrNoRows {
		return "", err
	}
	s.clock.Observe(last)
	h := s.clock.Next(s.now())
	_, err := tx.Exec(`INSERT INTO meta (key, value) VALUES ('last_hlc', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, h)
	return h, err
}

// write runs fn in one transaction with a new stamp, marks the data as edited since the last publish (SyncDirty,
// inside the same transaction, so the mark and the edit stand or fall together). A merge from sync does not come
// through here, and writes to tables that sync does not carry (evidence, documents) use writeQuiet, so none of them
// can mark the data as edited (R8).
func (s *SQLiteStore) write(fn func(tx *sql.Tx, hlc string) error) error {
	if err := s.writeQuiet(func(tx *sql.Tx, hlc string) error {
		if err := fn(tx, hlc); err != nil {
			return err
		}
		return markDirty(tx, hlc)
	}); err != nil {
		return err
	}
	return nil
}

// markDirty records, in the database, that shifts, entries or gigs were edited at stamp.
func markDirty(tx *sql.Tx, stamp string) error {
	_, err := tx.Exec(`INSERT INTO meta (key, value) VALUES ('sync_dirty', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, stamp)
	return err
}

// writeQuiet is write without the mark and the notice.
func (s *SQLiteStore) writeQuiet(fn func(tx *sql.Tx, hlc string) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	h, err := s.stamp(tx)
	if err != nil {
		return err
	}
	if err := fn(tx, h); err != nil {
		return err
	}
	return tx.Commit()
}

// SyncDirty is the stamp of the newest edit this database has had since it was last acknowledged as published, or
// "" when there is none. It lives in the database, so an edit made offline is still published after a restart.
// A merge never sets it; edits by any program writing the file do (scanin too), through write.
func (s *SQLiteStore) SyncDirty() (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key = 'sync_dirty'`).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

// SyncPublished clears the mark if it is still stamp: the round that published the data read before this stamp
// worked. An edit made since has a newer stamp, so it stays marked and goes out with the next round.
func (s *SQLiteStore) SyncPublished(stamp string) error {
	_, err := s.db.Exec(`DELETE FROM meta WHERE key = 'sync_dirty' AND value = ?`, stamp)
	return err
}

func fmtTime(t time.Time) string { return t.UTC().Format(timeLayout) }

// fmtEntryTime is an entry's time as stored: empty when the scan was blank (the column cannot be null).
func fmtEntryTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return fmtTime(t)
}

func fmtTimePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return fmtTime(*t)
}

func parseTime(s string) (time.Time, error) { return time.Parse(timeLayout, s) }

func joinBlank(b []string) any {
	if len(b) == 0 {
		return nil
	}
	return strings.Join(b, ",")
}

func (s *SQLiteStore) PutSession(x Session) error {
	return s.write(func(tx *sql.Tx, hlc string) error {
		var tax *string
		if x.Tax != nil {
			raw, err := json.Marshal(x.Tax)
			if err != nil {
				return err
			}
			t := string(raw)
			tax = &t
		}
		_, err := tx.Exec(`INSERT INTO sessions (id, started_at, ended_at, start_odometer, end_odometer, carrier, tax, start_from, end_from, vehicle, pay_cents, hlc, deleted)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
			ON CONFLICT(id) DO UPDATE SET started_at = excluded.started_at, ended_at = excluded.ended_at,
				start_odometer = excluded.start_odometer, end_odometer = excluded.end_odometer,
				carrier = excluded.carrier, tax = excluded.tax, start_from = excluded.start_from, end_from = excluded.end_from, vehicle = excluded.vehicle,
				pay_cents = excluded.pay_cents, hlc = excluded.hlc, deleted = 0`,
			x.ID, fmtTime(x.StartedAt), fmtTimePtr(x.EndedAt), x.StartOdometer, x.EndOdometer, x.Carrier, tax, x.StartFrom, x.EndFrom, x.Vehicle, x.PayCents, hlc)
		return err
	})
}

// parseTax decodes a stored tax record; an empty column is no record.
func parseTax(col sql.NullString) (*SessionTax, error) {
	if !col.Valid || col.String == "" {
		return nil, nil
	}
	var t SessionTax
	if err := json.Unmarshal([]byte(col.String), &t); err != nil {
		return nil, fmt.Errorf("session tax record: %w", err)
	}
	return &t, nil
}

func (s *SQLiteStore) DeleteSession(id string) error {
	return s.write(func(tx *sql.Tx, hlc string) error {
		_, err := tx.Exec(`UPDATE sessions SET deleted = 1, hlc = ? WHERE id = ?`, hlc, id)
		return err
	})
}

func (s *SQLiteStore) EndedSessions() ([]Session, error) {
	rows, err := s.db.Query(`SELECT id, started_at, ended_at, start_odometer, end_odometer, carrier, tax, start_from, end_from, vehicle, pay_cents FROM sessions
		WHERE ended_at IS NOT NULL AND deleted = 0 ORDER BY started_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var x Session
		var started string
		var ended sql.NullString
		var start, end sql.NullFloat64
		var carrier, tax, startFrom, endFrom, vehicle sql.NullString
		if err := rows.Scan(&x.ID, &started, &ended, &start, &end, &carrier, &tax, &startFrom, &endFrom, &vehicle, &x.PayCents); err != nil {
			return nil, err
		}
		if x.StartedAt, err = parseTime(started); err != nil {
			return nil, err
		}
		if ended.Valid {
			t, err := parseTime(ended.String)
			if err != nil {
				return nil, err
			}
			x.EndedAt = &t
		}
		x.StartOdometer, x.EndOdometer = floatPtr(start), floatPtr(end)
		x.StartFrom, x.EndFrom = stringPtr(startFrom), stringPtr(endFrom)
		x.Carrier, x.Vehicle = stringPtr(carrier), stringPtr(vehicle)
		if x.Tax, err = parseTax(tax); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) OpenSessions() ([]Session, error) {
	rows, err := s.db.Query(`SELECT id, started_at, start_odometer, carrier, tax, start_from, vehicle FROM sessions
		WHERE ended_at IS NULL AND deleted = 0 ORDER BY started_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var x Session
		var started string
		var start sql.NullFloat64
		var carrier, tax, startFrom, vehicle sql.NullString
		if err := rows.Scan(&x.ID, &started, &start, &carrier, &tax, &startFrom, &vehicle); err != nil {
			return nil, err
		}
		if x.StartedAt, err = parseTime(started); err != nil {
			return nil, err
		}
		x.StartOdometer = floatPtr(start)
		x.StartFrom = stringPtr(startFrom)
		x.Carrier, x.Vehicle = stringPtr(carrier), stringPtr(vehicle)
		if x.Tax, err = parseTax(tax); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) PutEntry(e Entry) error {
	if err := ValidateEntry(e); err != nil {
		return err
	}
	return s.write(func(tx *sql.Tx, hlc string) error {
		_, err := tx.Exec(`INSERT INTO entries (id, session_id, occurred_at, odometer, action, carrier, vendor, reason,
				latitude, longitude, address, pay_cents, expense_cents, note,
				ended_at, gap_kind, expense_kind, follow_up, source, source_ref, read_confidence,
				not_reimbursable, requested_at, reimbursed_at, reimbursed_cents, entry_id, seq, blank, hlc, deleted)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
			ON CONFLICT(id) DO UPDATE SET session_id = excluded.session_id, occurred_at = excluded.occurred_at,
				odometer = excluded.odometer, action = excluded.action, carrier = excluded.carrier, vendor = excluded.vendor,
				reason = excluded.reason,
				latitude = excluded.latitude, longitude = excluded.longitude, address = excluded.address,
				pay_cents = excluded.pay_cents, expense_cents = excluded.expense_cents, note = excluded.note,
				ended_at = excluded.ended_at, gap_kind = excluded.gap_kind, expense_kind = excluded.expense_kind,
				follow_up = excluded.follow_up, source = excluded.source, source_ref = excluded.source_ref,
				read_confidence = excluded.read_confidence,
				not_reimbursable = excluded.not_reimbursable, requested_at = excluded.requested_at,
				reimbursed_at = excluded.reimbursed_at, reimbursed_cents = excluded.reimbursed_cents,
				entry_id = excluded.entry_id, seq = excluded.seq, blank = excluded.blank,
				hlc = excluded.hlc, deleted = 0`,
			e.ID, e.SessionID, fmtEntryTime(e.OccurredAt), e.Odometer, e.Action, e.Carrier, e.Vendor, e.Reason,
			e.Latitude, e.Longitude, e.Address, e.PayCents, e.ExpenseCents, e.Note,
			fmtTimePtr(e.EndedAt), e.GapKind, e.ExpenseKind, e.FollowUp, e.Source, e.SourceRef, e.ReadConfidence,
			e.NotReimbursable, fmtTimePtr(e.RequestedAt), fmtTimePtr(e.ReimbursedAt), e.ReimbursedCents, e.EntryID, e.Seq, joinBlank(e.Blank), hlc)
		return err
	})
}

// entryColumns are the columns scanEntries reads, in order.
const entryColumns = `id, session_id, occurred_at, odometer, action, carrier, vendor, reason, latitude, longitude,
	address, pay_cents, expense_cents, note, ended_at, gap_kind, expense_kind, follow_up, source, source_ref, read_confidence,
	not_reimbursable, requested_at, reimbursed_at, reimbursed_cents, entry_id, seq, blank`

func (s *SQLiteStore) Entries(sessionID string) ([]Entry, error) {
	rows, err := s.db.Query(`SELECT `+entryColumns+` FROM entries WHERE session_id = ? AND deleted = 0
		ORDER BY occurred_at, action = 'expense', hlc`, sessionID)
	if err != nil {
		return nil, err
	}
	es, err := scanEntries(rows)
	return OrderEntries(es), err
}

// Entry returns the live entry with this id, or nil.
func (s *SQLiteStore) Entry(id string) (*Entry, error) {
	rows, err := s.db.Query(`SELECT `+entryColumns+` FROM entries WHERE id = ? AND deleted = 0`, id)
	if err != nil {
		return nil, err
	}
	es, err := scanEntries(rows)
	if err != nil || len(es) == 0 {
		return nil, err
	}
	return &es[0], nil
}

// ExpenseEntries returns every live entry that has an expense, newest first, across all sessions.
func (s *SQLiteStore) ExpenseEntries() ([]Entry, error) {
	rows, err := s.db.Query(`SELECT ` + entryColumns + ` FROM entries WHERE expense_cents > 0 AND deleted = 0 ORDER BY occurred_at DESC, hlc DESC`)
	if err != nil {
		return nil, err
	}
	return scanEntries(rows)
}

func scanEntries(rows *sql.Rows) ([]Entry, error) {
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		var at string
		var odo, lat, lon sql.NullFloat64
		var carrier, vendor, reason, addr, note, endedAt, gapKind, expKind, followUp, source, sourceRef, requestedAt, reimbursedAt, entryID, blank sql.NullString
		var conf sql.NullInt64
		var err error
		if err := rows.Scan(&e.ID, &e.SessionID, &at, &odo, &e.Action, &carrier, &vendor, &reason, &lat, &lon,
			&addr, &e.PayCents, &e.ExpenseCents, &note, &endedAt, &gapKind, &expKind, &followUp, &source, &sourceRef, &conf,
			&e.NotReimbursable, &requestedAt, &reimbursedAt, &e.ReimbursedCents, &entryID, &e.Seq, &blank); err != nil {
			return nil, err
		}
		for _, x := range []struct {
			in  sql.NullString
			out **time.Time
		}{{endedAt, &e.EndedAt}, {requestedAt, &e.RequestedAt}, {reimbursedAt, &e.ReimbursedAt}} {
			if x.in.Valid {
				t, err := parseTime(x.in.String)
				if err != nil {
					return nil, err
				}
				*x.out = &t
			}
		}
		if conf.Valid {
			n := int(conf.Int64)
			e.ReadConfidence = &n
		}
		e.GapKind, e.ExpenseKind, e.FollowUp, e.Source, e.SourceRef = stringPtr(gapKind), stringPtr(expKind), stringPtr(followUp), stringPtr(source), stringPtr(sourceRef)
		if at != "" {
			if e.OccurredAt, err = parseTime(at); err != nil {
				return nil, err
			}
		}
		if blank.Valid && blank.String != "" {
			e.Blank = strings.Split(blank.String, ",")
		}
		e.Odometer, e.Latitude, e.Longitude = floatPtr(odo), floatPtr(lat), floatPtr(lon)
		e.Carrier, e.Vendor, e.Reason = stringPtr(carrier), stringPtr(vendor), stringPtr(reason)
		e.Address, e.Note, e.EntryID = stringPtr(addr), stringPtr(note), stringPtr(entryID)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) DeleteEntry(id string) error {
	return s.write(func(tx *sql.Tx, hlc string) error {
		_, err := tx.Exec(`UPDATE entries SET deleted = 1, hlc = ? WHERE id = ?`, hlc, id)
		return err
	})
}

func (s *SQLiteStore) LastReading() (*float64, error) {
	var v sql.NullFloat64
	err := s.db.QueryRow(`SELECT v FROM (
			SELECT occurred_at AS t, odometer AS v FROM entries WHERE deleted = 0 AND odometer IS NOT NULL
			UNION ALL SELECT ended_at, end_odometer FROM sessions WHERE deleted = 0 AND end_odometer IS NOT NULL
			UNION ALL SELECT started_at, start_odometer FROM sessions WHERE deleted = 0 AND start_odometer IS NOT NULL
		) ORDER BY t DESC LIMIT 1`).Scan(&v)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return floatPtr(v), err
}

func (s *SQLiteStore) LastCarrier() (*string, error) {
	var v sql.NullString
	err := s.db.QueryRow(`SELECT carrier FROM entries WHERE deleted = 0 AND carrier IS NOT NULL
		ORDER BY occurred_at DESC LIMIT 1`).Scan(&v)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return stringPtr(v), err
}

func (s *SQLiteStore) Vendors() ([]string, error) {
	rows, err := s.db.Query(`SELECT vendor FROM entries WHERE deleted = 0 AND vendor IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// GigVendors lists the vendor of every live gig picr recorded, repeats kept, so a program can suggest a vendor
// before it has logged one itself. (Not on Store: only this implementation holds gigs.)
func (s *SQLiteStore) GigVendors() ([]string, error) {
	rows, err := s.db.Query(`SELECT vendor FROM gigs WHERE deleted = 0 AND vendor IS NOT NULL AND vendor <> ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func floatPtr(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	return &n.Float64
}

func stringPtr(n sql.NullString) *string {
	if !n.Valid {
		return nil
	}
	return &n.String
}

func (s *SQLiteStore) ObserveHLC(hlc string) { s.clock.Observe(hlc) }

// PutGig stores a gig as given. Its hlc is the sender's, so it is not stamped here; it is also recorded as
// the newest stamp seen, so a later local stamp is above it.
func (s *SQLiteStore) PutGig(g Gig) error {
	s.clock.Observe(g.HLC)
	var accepted any
	if !g.AcceptedAt.IsZero() {
		accepted = fmtTime(g.AcceptedAt)
	}
	// Through write: the gig's own hlc is the sender's and is kept, but the arrival is an edit of this device's data.
	// (Its link to a shift, LinkGig, is not.)
	return s.write(func(tx *sql.Tx, _ string) error {
		_, err := tx.Exec(`INSERT INTO gigs (id, accepted_at, carrier, vendor, origin, destination, notes, pay_cents, miles,
			deliveries, source, session_id, hlc, deleted)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET accepted_at = excluded.accepted_at, carrier = excluded.carrier, vendor = excluded.vendor,
			origin = excluded.origin, destination = excluded.destination, notes = excluded.notes,
			pay_cents = excluded.pay_cents, miles = excluded.miles, deliveries = excluded.deliveries,
			source = excluded.source, session_id = excluded.session_id, hlc = excluded.hlc, deleted = excluded.deleted`,
			g.ID, accepted, g.Carrier, g.Vendor, g.Origin, g.Destination, g.Notes, g.PayCents, g.Miles,
			g.Deliveries, g.Source, g.SessionID, g.HLC, g.Deleted)
		return err
	})
}

const gigColumns = `id, accepted_at, carrier, vendor, origin, destination, notes, pay_cents, miles, deliveries, source, session_id, hlc, deleted`

func scanGig(row interface{ Scan(...any) error }) (Gig, error) {
	var g Gig
	var accepted, vendor, origin, dest, notes, source, session sql.NullString
	if err := row.Scan(&g.ID, &accepted, &g.Carrier, &vendor, &origin, &dest, &notes, &g.PayCents, &g.Miles,
		&g.Deliveries, &source, &session, &g.HLC, &g.Deleted); err != nil {
		return g, err
	}
	if accepted.Valid {
		t, err := parseTime(accepted.String)
		if err != nil {
			return g, err
		}
		g.AcceptedAt = t
	}
	g.Vendor, g.Origin, g.Destination, g.Notes, g.Source = vendor.String, origin.String, dest.String, notes.String, source.String
	g.SessionID = stringPtr(session)
	return g, nil
}

func (s *SQLiteStore) Gig(id string) (*Gig, error) {
	g, err := scanGig(s.db.QueryRow(`SELECT `+gigColumns+` FROM gigs WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func (s *SQLiteStore) SessionGigs(sessionID string) ([]Gig, error) {
	rows, err := s.db.Query(`SELECT `+gigColumns+` FROM gigs WHERE session_id = ? AND deleted = 0 ORDER BY accepted_at, id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Gig
	for rows.Next() {
		g, err := scanGig(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) LinkGig(id string, sessionID *string) error {
	_, err := s.db.Exec(`UPDATE gigs SET session_id = ? WHERE id = ?`, sessionID, id)
	return err
}

// nodeSep ends the program in a node id made by this version: "phone:<uuid>".
const nodeSep = ":"

// nodeKindPrefix is the meta key that remembers the program of a node id made before ids carried it.
const nodeKindPrefix = "node_kind:"

// stampLen is the length of an HLC up to its node id: 13 digits, "-", 4 hex digits, "-".
const stampLen = 19

// WriterKinds says, for every live shift and entry by id, which kind of program wrote its latest version: "phone", "tui",
// "scanin"... A row whose writer is not known (written by another device before node ids carried the program, or a
// stamp that does not parse) is left out. It reads the stamps already on the rows; nothing is stored for it.
func (s *SQLiteStore) WriterKinds() (map[string]string, error) {
	known := map[string]string{}
	rows, err := s.db.Query(`SELECT key, value FROM meta WHERE key LIKE ?`, nodeKindPrefix+"%")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return nil, err
		}
		known[strings.TrimPrefix(k, nodeKindPrefix)] = v
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	out := map[string]string{}
	for _, table := range []string{"sessions", "entries"} {
		rows, err := s.db.Query(`SELECT id, hlc FROM ` + table + ` WHERE deleted = 0`)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, hlc string
			if err := rows.Scan(&id, &hlc); err != nil {
				rows.Close()
				return nil, err
			}
			if k := stampKind(hlc, known); k != "" {
				out[id] = k
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

// stampKind is the program in an HLC's node id: the part before the separator, or what known remembers for an older id.
func stampKind(hlc string, known map[string]string) string {
	if len(hlc) <= stampLen {
		return ""
	}
	node := hlc[stampLen:]
	if i := strings.Index(node, nodeSep); i > 0 {
		return node[:i]
	}
	return known[node]
}
