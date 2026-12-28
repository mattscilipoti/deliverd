// Evidence: the chain that shows where every number came from. Each scanned page is registered by its
// SHA-256 when it is imported, and what happens to the data afterwards (read from a page, changed by a
// person, published) is appended to a log that is never edited. Each entry carries the hash of the one
// before it, so a changed, removed or reordered entry breaks every hash after it and VerifyEvidence says
// where. This is a record kept for the owner; it does not stop someone who can rewrite the whole file.

package core

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// Evidence kinds. Others may be added; the log does not interpret them.
const (
	EvDocumentImported = "document.imported" // a scan was registered
	EvRowRead          = "row.read"          // a row was read from a page (what was written, how sure)
	EvRowChanged       = "row.changed"       // a person changed a value (field, from, to)
	EvRowVerified      = "row.verified"
	EvRowPublished     = "row.published" // a verified row was written to the real tables
)

// EvidenceEntry is one line of the log.
type EvidenceEntry struct {
	Seq      int64
	At       time.Time
	Program  string
	Kind     string
	Subject  string // what it is about: a scan's SHA-256, a row's source_ref, an entry id
	Detail   string // JSON, exactly as hashed
	PrevHash string
	Hash     string
}

// Document is a registered scan.
type Document struct {
	SHA256     string
	Name       string // the file name it was imported as
	Bytes      int
	RelPath    string // where it lives under the data directory
	ImportedAt time.Time
}

func evidenceHash(prev string, at time.Time, program, kind, subject, detail string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n%s\n%s\n%s\n%s", prev, fmtTime(at), program, kind, subject, detail)
	return hex.EncodeToString(h.Sum(nil))
}

// appendEvidenceTx adds one entry inside a write transaction, after the newest one.
func (s *SQLiteStore) appendEvidenceTx(tx *sql.Tx, kind, subject string, detail map[string]any) error {
	raw, err := json.Marshal(detail) // map keys are sorted, so the text is the same every time
	if err != nil {
		return err
	}
	var prev string
	if err := tx.QueryRow(`SELECT hash FROM evidence ORDER BY seq DESC LIMIT 1`).Scan(&prev); err != nil && err != sql.ErrNoRows {
		return err
	}
	at := s.now().UTC()
	_, err = tx.Exec(`INSERT INTO evidence (at, program, kind, subject, detail, prev_hash, hash) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		fmtTime(at), s.program, kind, subject, string(raw), prev, evidenceHash(prev, at, s.program, kind, subject, string(raw)))
	return err
}

// AppendEvidence adds one entry to the log.
func (s *SQLiteStore) AppendEvidence(kind, subject string, detail map[string]any) error {
	return s.writeQuiet(func(tx *sql.Tx, _ string) error { return s.appendEvidenceTx(tx, kind, subject, detail) })
}

// Evidence returns the whole log in order.
func (s *SQLiteStore) Evidence() ([]EvidenceEntry, error) {
	rows, err := s.db.Query(`SELECT seq, at, program, kind, subject, detail, prev_hash, hash FROM evidence ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EvidenceEntry
	for rows.Next() {
		var e EvidenceEntry
		var at string
		if err := rows.Scan(&e.Seq, &at, &e.Program, &e.Kind, &e.Subject, &e.Detail, &e.PrevHash, &e.Hash); err != nil {
			return nil, err
		}
		if e.At, err = parseTime(at); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// VerifyEvidence checks the whole chain. It returns how many entries it checked, and an error naming the
// first entry that does not fit (changed, or one before it removed or reordered).
func (s *SQLiteStore) VerifyEvidence() (int, error) {
	all, err := s.Evidence()
	if err != nil {
		return 0, err
	}
	prev := ""
	for i, e := range all {
		if e.PrevHash != prev {
			return i, fmt.Errorf("evidence entry %d does not follow the one before it: an entry was removed or reordered", e.Seq)
		}
		if want := evidenceHash(e.PrevHash, e.At, e.Program, e.Kind, e.Subject, e.Detail); e.Hash != want {
			return i, fmt.Errorf("evidence entry %d (%s %s) was changed after it was written", e.Seq, e.Kind, e.Subject)
		}
		prev = e.Hash
	}
	return len(all), nil
}

// RegisterDocument records a scan by its SHA-256 and logs that it was imported, in one transaction. A scan
// already registered (same bytes) is returned as it was, with added false, and nothing is logged.
func (s *SQLiteStore) RegisterDocument(name, relPath string, data []byte) (Document, bool, error) {
	sum := sha256.Sum256(data)
	doc := Document{SHA256: hex.EncodeToString(sum[:]), Name: name, Bytes: len(data), RelPath: relPath}
	added := false
	err := s.writeQuiet(func(tx *sql.Tx, _ string) error {
		var at string
		err := tx.QueryRow(`SELECT name, bytes, relpath, imported_at FROM documents WHERE sha256 = ?`, doc.SHA256).
			Scan(&doc.Name, &doc.Bytes, &doc.RelPath, &at)
		if err == nil {
			doc.ImportedAt, err = parseTime(at)
			return err
		}
		if err != sql.ErrNoRows {
			return err
		}
		doc.ImportedAt = s.now().UTC()
		if _, err := tx.Exec(`INSERT INTO documents (sha256, name, bytes, relpath, imported_at) VALUES (?, ?, ?, ?, ?)`,
			doc.SHA256, doc.Name, doc.Bytes, doc.RelPath, fmtTime(doc.ImportedAt)); err != nil {
			return err
		}
		added = true
		return s.appendEvidenceTx(tx, EvDocumentImported, doc.SHA256, map[string]any{"name": name, "bytes": len(data), "path": relPath})
	})
	return doc, added, err
}

// Documents lists the registered scans, oldest first.
func (s *SQLiteStore) Documents() ([]Document, error) {
	rows, err := s.db.Query(`SELECT sha256, name, bytes, relpath, imported_at FROM documents ORDER BY imported_at, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Document
	for rows.Next() {
		var d Document
		var at string
		if err := rows.Scan(&d.SHA256, &d.Name, &d.Bytes, &d.RelPath, &at); err != nil {
			return nil, err
		}
		if d.ImportedAt, err = parseTime(at); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
