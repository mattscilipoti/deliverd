// Store: the interface the TUI uses for local data. Writes are upserts by id and deletes are
// tombstones, so a later sync can merge rows without a migration.

package core

// Store holds sessions and entries. Implementations stamp each write with an HLC and never
// hard-delete.
type Store interface {
	// OpenSessions returns sessions with no end time, newest first. A device can end up with more
	// than one after a sync merge; the TUI surfaces that.
	OpenSessions() ([]Session, error)
	// EndedSessions returns finished sessions, newest first, for the review screen.
	EndedSessions() ([]Session, error)
	// PutSession inserts or replaces the session with s.ID.
	PutSession(s Session) error
	// DeleteSession tombstones a session; it stays in the database but is no longer listed.
	DeleteSession(id string) error
	// Entries returns a session's live entries ordered by time.
	Entries(sessionID string) ([]Entry, error)
	// Entry returns the live entry with this id, or nil.
	Entry(id string) (*Entry, error)
	// ExpenseEntries returns every live entry that has an expense, newest first, across all sessions.
	ExpenseEntries() ([]Entry, error)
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
	// Gig methods: accepted gigs that arrive from another program (see gigs.go).
	// PutGig stores a gig exactly as given, keeping its own hlc (a gig's stamp is the sender's).
	PutGig(g Gig) error
	// Gig returns the gig with this id, including a tombstone, or nil.
	Gig(id string) (*Gig, error)
	// SessionGigs lists the live gigs linked to a session, oldest first.
	SessionGigs(sessionID string) ([]Gig, error)
	// LinkGig sets (or with nil clears) the session a gig belongs to. That link is local to this device:
	// it does not change the gig's hlc.
	LinkGig(id string, sessionID *string) error
	// WriterKinds says which kind of program ("phone", "tui") last wrote each live shift and entry, by id; rows whose
	// writer is not known are left out.
	WriterKinds() (map[string]string, error)
	// ObserveHLC tells the clock about a stamp written elsewhere, so later local stamps are above it.
	ObserveHLC(hlc string)
	Close() error
}
