// Store: the interface the TUI uses for local data. Writes are upserts by id and deletes are
// tombstones, so a later sync can merge rows without a migration.

package core

// Store holds sessions and entries. Implementations stamp each write with an HLC and never
// hard-delete.
type Store interface {
	// OpenSessions returns sessions with no end time, newest first. A device can end up with more
	// than one after a sync merge; the TUI surfaces that.
	OpenSessions() ([]Session, error)
	// PutSession inserts or replaces the session with s.ID.
	PutSession(s Session) error
	// Entries returns a session's live entries ordered by time.
	Entries(sessionID string) ([]Entry, error)
	// PutEntry inserts or replaces the entry with e.ID, so retrying a save is harmless.
	PutEntry(e Entry) error
	// DeleteEntry tombstones an entry; it stays in the database but is no longer listed.
	DeleteEntry(id string) error
	// LastReading is the most recent odometer reading anywhere (entry or session), or nil.
	LastReading() (*float64, error)
	// LastCarrier is the carrier of the most recent entry that had one, or nil.
	LastCarrier() (*string, error)
	// Vendors lists the vendor of every live entry that has one, for suggestions (repeats kept).
	Vendors() ([]string, error)
	Close() error
}
