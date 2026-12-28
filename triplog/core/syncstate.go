// Sync state: the whole database as one snapshot (schema triplog-sync/1) and the merge of another device's
// snapshot into this one. The wire format, the encryption and GitHub are not here: the module reposync-go does
// those, and package syncadapter connects it to this file. This file only knows rows.
//
// What is shared: every shift, entry and gig, tombstones included. What is not: documents (scans), evidence (a
// chain per database), meta, and gigs.session_id (the link between a gig and a shift is local to a device).
//
// Names: the snapshot says "shift" for what this package still calls a Session (the glossary: a shift is the
// record, a session is a stretch of business inside one that analysis derives and nothing stores). The rename of
// the code and the tables is a separate job; the snapshot uses the settled name from the start, because a stored
// name is permanent. The tax facts, which the glossary puts on the shift, are "tax" on the shift row.
//
// Merge is per row: the row with the higher hlc (plain text comparison) wins, an equal hlc is the same write.
// Two devices that edit different fields of one row therefore lose one of the two edits. That is accepted.

package core

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// SyncSchema is the schema identifier this build writes. It is the first field of a snapshot.
const SyncSchema = "triplog-sync/1"

// syncSchemaPrefix and syncSchemaMax: a build reads triplog-sync/1 up to syncSchemaMax. Changing the schema takes
// two releases: first a build that reads the new one and still writes the old one, then one that writes the new one.
const (
	syncSchemaPrefix = "triplog-sync/"
	syncSchemaMax    = 1
)

// ErrSyncStateNewer says a snapshot comes from a newer version of the app than this build reads. Nothing was
// written. Any other error from MergeSyncState (not JSON, another app's schema, a bad row) is an ordinary one.
var ErrSyncStateNewer = errors.New("sync state is from a newer version of triplog")

// EvSyncMerged is the evidence kind for one merged snapshot that changed rows: the log shows that rows changed
// without a person acting, how many, and when. Counts only, never row content.
const EvSyncMerged = "sync.merged"

// syncCol maps a database column to a name in the snapshot.
type syncCol struct {
	db, js  string
	kind    byte // t text, f real, i integer, b boolean (stored 0/1), j JSON object (stored as text)
	notNull bool // the column cannot be NULL: a missing value becomes the zero value
}

type syncTable struct {
	name  string // database table
	cols  []syncCol
	local string // a column that stays local to the device and is not in the snapshot ("" for none)
}

var syncShifts = syncTable{name: "sessions", cols: []syncCol{
	{"id", "id", 't', true},
	{"started_at", "startedAt", 't', true},
	{"ended_at", "endedAt", 't', false},
	{"start_odometer", "startOdometer", 'f', false},
	{"end_odometer", "endOdometer", 'f', false},
	{"start_from", "startFrom", 't', false},
	{"end_from", "endFrom", 't', false},
	{"carrier", "carrier", 't', false},
	{"vehicle", "vehicle", 't', false},
	{"pay_cents", "payCents", 'i', true},
	{"tax", "tax", 'j', false},
	{"hlc", "hlc", 't', true},
	{"deleted", "deleted", 'b', true},
}}

var syncEntries = syncTable{name: "entries", cols: []syncCol{
	{"id", "id", 't', true},
	{"session_id", "shiftId", 't', true},
	{"occurred_at", "occurredAt", 't', true},
	{"odometer", "odometer", 'f', false},
	{"action", "action", 't', true},
	{"carrier", "carrier", 't', false},
	{"vendor", "vendor", 't', false},
	{"reason", "reason", 't', false},
	{"latitude", "latitude", 'f', false},
	{"longitude", "longitude", 'f', false},
	{"address", "address", 't', false},
	{"pay_cents", "payCents", 'i', true},
	{"expense_cents", "expenseCents", 'i', true},
	{"note", "note", 't', false},
	{"ended_at", "endedAt", 't', false},
	{"gap_kind", "gapKind", 't', false},
	{"expense_kind", "expenseKind", 't', false},
	{"follow_up", "followUp", 't', false},
	{"source", "source", 't', false},
	{"source_ref", "sourceRef", 't', false},
	{"read_confidence", "readConfidence", 'i', false},
	{"not_reimbursable", "notReimbursable", 'b', true},
	{"requested_at", "requestedAt", 't', false},
	{"reimbursed_at", "reimbursedAt", 't', false},
	{"reimbursed_cents", "reimbursedCents", 'i', true},
	{"entry_id", "entryId", 't', false},
	{"seq", "seq", 'i', true},
	{"blank", "blank", 't', false},
	{"hlc", "hlc", 't', true},
	{"deleted", "deleted", 'b', true},
}}

var syncGigs = syncTable{name: "gigs", local: "session_id", cols: []syncCol{
	{"id", "id", 't', true},
	{"accepted_at", "acceptedAt", 't', false},
	{"carrier", "carrier", 't', true},
	{"vendor", "vendor", 't', false},
	{"origin", "origin", 't', false},
	{"destination", "destination", 't', false},
	{"notes", "notes", 't', false},
	{"pay_cents", "payCents", 'i', true},
	{"miles", "miles", 'f', true},
	{"deliveries", "deliveries", 'i', true},
	{"source", "source", 't', false},
	{"hlc", "hlc", 't', true},
	{"deleted", "deleted", 'b', true},
}}

// syncRow is one row as the snapshot carries it, by snapshot name. encoding/json writes map keys sorted, so a
// row's text is the same every time.
type syncRow map[string]any

// syncState is the snapshot. Field order is the order in the file, so "schema" comes first.
type syncState struct {
	Schema  string    `json:"schema"`
	Shifts  []syncRow `json:"shifts"`
	Entries []syncRow `json:"entries"`
	Gigs    []syncRow `json:"gigs"`
}

func (t syncTable) columnList() string {
	names := make([]string, len(t.cols))
	for i, c := range t.cols {
		names[i] = c.db
	}
	return strings.Join(names, ", ")
}

// readRows reads every row of the table, tombstones included, ordered by id.
func (t syncTable) readRows(tx *sql.Tx) ([]syncRow, error) {
	rows, err := tx.Query(`SELECT ` + t.columnList() + ` FROM ` + t.name + ` ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []syncRow{}
	for rows.Next() {
		vals := make([]any, len(t.cols))
		ptrs := make([]any, len(vals))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := syncRow{}
		for i, c := range t.cols {
			v, err := fromDB(c, vals[i])
			if err != nil {
				return nil, fmt.Errorf("%s.%s: %w", t.name, c.db, err)
			}
			row[c.js] = v
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// fromDB turns a stored value into the value the snapshot carries, as stored (times stay the fixed-width text).
func fromDB(c syncCol, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	switch c.kind {
	case 't':
		switch x := v.(type) {
		case string:
			return x, nil
		case []byte:
			return string(x), nil
		}
	case 'f':
		switch x := v.(type) {
		case float64:
			return x, nil
		case int64:
			return float64(x), nil
		}
	case 'i':
		switch x := v.(type) {
		case int64:
			return x, nil
		case float64:
			if x == float64(int64(x)) {
				return int64(x), nil
			}
		}
	case 'b':
		if x, ok := v.(int64); ok {
			return x != 0, nil
		}
	case 'j':
		var s string
		switch x := v.(type) {
		case string:
			s = x
		case []byte:
			s = string(x)
		}
		if s == "" {
			return nil, nil
		}
		if !json.Valid([]byte(s)) {
			return nil, errors.New("stored JSON is not valid")
		}
		return json.RawMessage(s), nil
	}
	return nil, fmt.Errorf("unexpected stored value %T", v)
}

// toDB turns a value read from a snapshot into a database argument, or refuses it.
func toDB(c syncCol, v any) (any, error) {
	if v == nil {
		if !c.notNull {
			return nil, nil
		}
		switch c.kind {
		case 't':
			return "", nil
		case 'f':
			return 0.0, nil
		default: // i, b
			return int64(0), nil
		}
	}
	switch c.kind {
	case 't':
		if s, ok := v.(string); ok {
			return s, nil
		}
	case 'f':
		if n, ok := v.(json.Number); ok {
			if f, err := n.Float64(); err == nil {
				return f, nil
			}
		}
	case 'i':
		if n, ok := v.(json.Number); ok {
			if i, err := n.Int64(); err == nil {
				return i, nil
			}
			if f, err := n.Float64(); err == nil && f == float64(int64(f)) {
				return int64(f), nil
			}
		}
	case 'b':
		if b, ok := v.(bool); ok {
			if b {
				return int64(1), nil
			}
			return int64(0), nil
		}
	case 'j':
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		return string(raw), nil
	}
	return nil, fmt.Errorf("%q has the wrong type (%T)", c.js, v)
}

// EncodeSyncState is the whole database as one snapshot: every shift, entry and gig, tombstones included, in
// order of id, so two encodes of the same data are the same bytes (an idle round then writes nothing).
func (s *SQLiteStore) EncodeSyncState() ([]byte, error) {
	tx, err := s.db.Begin() // one transaction, so the three tables are read at one moment
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	st := syncState{Schema: SyncSchema}
	if st.Shifts, err = syncShifts.readRows(tx); err != nil {
		return nil, err
	}
	if st.Entries, err = syncEntries.readRows(tx); err != nil {
		return nil, err
	}
	if st.Gigs, err = syncGigs.readRows(tx); err != nil {
		return nil, err
	}
	return json.Marshal(st)
}

// SyncMergeCounts says what a merge changed: rows added and rows replaced by a later write, per kind.
type SyncMergeCounts struct {
	ShiftsAdded, ShiftsReplaced   int
	EntriesAdded, EntriesReplaced int
	GigsAdded, GigsReplaced       int
}

// Changed reports whether the merge changed any row.
func (c SyncMergeCounts) Changed() bool { return c != SyncMergeCounts{} }

// checkSyncSchema returns nil for a schema this build reads, ErrSyncStateNewer for triplog-sync/N above it, and an
// ordinary error for anything else.
func checkSyncSchema(schema string) error {
	rest, ok := strings.CutPrefix(schema, syncSchemaPrefix)
	if !ok {
		return fmt.Errorf("not a triplog sync state (schema %q)", schema)
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 1 {
		return fmt.Errorf("not a triplog sync state (schema %q)", schema)
	}
	if n > syncSchemaMax {
		return ErrSyncStateNewer
	}
	return nil
}

// MergeSyncState merges another device's snapshot into this database, in one transaction: a failure writes
// nothing. Per row, by id, the higher hlc wins and an equal one changes nothing; a tombstone with the higher hlc
// deletes, and a live row with the higher hlc brings a row back. Every stamp read reaches the clock and the
// stored newest stamp, so the next local stamp is above all of them. It never marks the data as edited (SyncDirty).
// Merging the same snapshot twice, or snapshots in any order, ends in the same rows.
func (s *SQLiteStore) MergeSyncState(data []byte) (SyncMergeCounts, error) {
	var head struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return SyncMergeCounts{}, fmt.Errorf("sync state: %w", err)
	}
	if err := checkSyncSchema(head.Schema); err != nil {
		return SyncMergeCounts{}, err
	}
	var in struct {
		Shifts  []map[string]any `json:"shifts"`
		Entries []map[string]any `json:"entries"`
		Gigs    []map[string]any `json:"gigs"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&in); err != nil {
		return SyncMergeCounts{}, fmt.Errorf("sync state: %w", err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return SyncMergeCounts{}, err
	}
	defer tx.Rollback()
	var counts SyncMergeCounts
	var seen []string // every stamp read, applied or not
	for _, p := range []struct {
		t             syncTable
		rows          []map[string]any
		added, replac *int
	}{
		{syncShifts, in.Shifts, &counts.ShiftsAdded, &counts.ShiftsReplaced},
		{syncEntries, in.Entries, &counts.EntriesAdded, &counts.EntriesReplaced},
		{syncGigs, in.Gigs, &counts.GigsAdded, &counts.GigsReplaced},
	} {
		for i, row := range p.rows {
			hlc, added, replaced, err := p.t.mergeRow(tx, row)
			if err != nil {
				return SyncMergeCounts{}, fmt.Errorf("%s row %d: %w", p.t.name, i, err)
			}
			seen = append(seen, hlc)
			if added {
				*p.added++
			}
			if replaced {
				*p.replac++
			}
		}
	}

	// The newest stamp read goes into the stored newest stamp, so another program (or a restart) also stays above it.
	newest := ""
	for _, h := range seen {
		if h > newest {
			newest = h
		}
	}
	var last string
	if err := tx.QueryRow(`SELECT value FROM meta WHERE key = 'last_hlc'`).Scan(&last); err != nil && err != sql.ErrNoRows {
		return SyncMergeCounts{}, err
	}
	if newest > last {
		if _, err := tx.Exec(`INSERT INTO meta (key, value) VALUES ('last_hlc', ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, newest); err != nil {
			return SyncMergeCounts{}, err
		}
	}
	if counts.Changed() {
		if err := s.appendEvidenceTx(tx, EvSyncMerged, "sync", map[string]any{
			"shifts_added": counts.ShiftsAdded, "shifts_replaced": counts.ShiftsReplaced,
			"entries_added": counts.EntriesAdded, "entries_replaced": counts.EntriesReplaced,
			"gigs_added": counts.GigsAdded, "gigs_replaced": counts.GigsReplaced,
		}); err != nil {
			return SyncMergeCounts{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return SyncMergeCounts{}, err
	}
	for _, h := range seen {
		s.clock.Observe(h)
	}
	return counts, nil
}

// mergeRow applies one incoming row and returns its hlc.
func (t syncTable) mergeRow(tx *sql.Tx, row map[string]any) (hlc string, added, replaced bool, err error) {
	vals := make([]any, len(t.cols))
	for i, c := range t.cols {
		if vals[i], err = toDB(c, row[c.js]); err != nil {
			return "", false, false, err
		}
	}
	id, _ := vals[0].(string)
	hlc = vals[len(vals)-2].(string) // hlc is the second to last column of every table
	if id == "" || hlc == "" {
		return "", false, false, errors.New("a row without an id or an hlc")
	}
	var have string
	switch err := tx.QueryRow(`SELECT hlc FROM `+t.name+` WHERE id = ?`, id).Scan(&have); {
	case err == sql.ErrNoRows:
		marks := strings.TrimSuffix(strings.Repeat("?, ", len(t.cols)), ", ")
		_, err = tx.Exec(`INSERT INTO `+t.name+` (`+t.columnList()+`) VALUES (`+marks+`)`, vals...)
		return hlc, err == nil, false, err
	case err != nil:
		return "", false, false, err
	}
	if hlc <= have {
		return hlc, false, false, nil // the same write, or an older one
	}
	sets := make([]string, 0, len(t.cols)-1)
	args := make([]any, 0, len(t.cols))
	for i, c := range t.cols[1:] { // the id stays; t.local is not among the columns, so it is not touched
		sets = append(sets, c.db+" = ?")
		args = append(args, vals[i+1])
	}
	args = append(args, id)
	_, err = tx.Exec(`UPDATE `+t.name+` SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	return hlc, false, err == nil, err
}
