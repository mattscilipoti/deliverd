// Package syncadapter connects triplog's database (core.SQLiteStore) to the reposync module's App interface:
// Encode is the whole database as one snapshot (core's triplog-sync/1), Merge folds another device's snapshot in.
// It holds no network code; the module does the rounds.
//
// What it relies on:
//   - One goroutine at a time. reposync.Device has no lock, so the app keeps one lock around Sync, its own edits
//     and Status. The store itself is safe to share with other programs: SQLite is opened with a busy timeout and
//     immediate write transactions (core.OpenSQLiteAs), so Encode and Merge wait for another program's write
//     instead of failing, and each is one transaction.
//   - Every edit marks the database (meta.sync_dirty, see core.SQLiteStore.SyncDirty) and the Runner calls
//     Device.MarkChanged when it opens for writing and at the start of a round that finds the mark. A merge never marks, so a round that only
//     merged writes nothing (R8). The mark lives in the database, so an edit made by a second program writing the
//     same file (scanin, the review app), or offline, or before a restart, is published by the next round.
package syncadapter

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	reposync "github.com/mattscilipoti/local-first-repo-sync/reposync-go"

	"triplog/core"
)

// AppID is the app id in the sync key. It is permanent: changing it orphans every file already written.
const AppID = "triplog"

// App is a reposync.App over a store.
type App struct {
	Store *core.SQLiteStore

	// encodeState reads the snapshot; nil means the store's own. A test sets it to make the read fail.
	encodeState func() ([]byte, error)

	mu     sync.Mutex
	merged core.SyncMergeCounts
}

var _ reposync.App = (*App)(nil)

// Encode is the whole database as a snapshot. When the database cannot be read (locked past the busy timeout, failing
// disk, a row that will not marshal) it returns that error and nothing else: the round then writes nothing, reports
// "unexpected" with the text in its detail, and leaves the change pending, so the next round tries again. It never
// returns an empty or partial snapshot in place of an error: that would be sealed, published and merged by other devices.
func (a *App) Encode() ([]byte, error) {
	read := a.Store.EncodeSyncState
	if a.encodeState != nil {
		read = a.encodeState
	}
	b, err := read()
	if err != nil {
		return nil, fmt.Errorf("reading the database for a snapshot: %w", err)
	}
	return b, nil
}

// Merge folds a snapshot in, writing nothing on any error. A schema newer than this build reads comes back as
// reposync.ErrStateFromNewerApp (the file is skipped and reported "update the app"); a schema that is not
// triplog's at all, or a bad row, is an ordinary error that fails the round, which is tried again.
func (a *App) Merge(state []byte) error {
	counts, err := a.Store.MergeSyncState(state)
	a.mu.Lock()
	a.merged = addCounts(a.merged, counts)
	a.mu.Unlock()
	if errors.Is(err, core.ErrSyncStateNewer) {
		return fmt.Errorf("%w: %w", reposync.ErrStateFromNewerApp, err)
	}
	if err != nil {
		return err
	}
	return nil
}

// TakeMerged returns what merges changed since the last call, and starts counting again. The screen uses it to
// know whether to redraw after a round.
func (a *App) TakeMerged() core.SyncMergeCounts {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.merged
	a.merged = core.SyncMergeCounts{}
	return c
}

func addCounts(a, b core.SyncMergeCounts) core.SyncMergeCounts {
	a.ShiftsAdded += b.ShiftsAdded
	a.ShiftsReplaced += b.ShiftsReplaced
	a.EntriesAdded += b.EntriesAdded
	a.EntriesReplaced += b.EntriesReplaced
	a.GigsAdded += b.GigsAdded
	a.GigsReplaced += b.GigsReplaced
	return a
}

// Schema returns the schema identifier at the head of a snapshot, for a log line or a test.
func Schema(state []byte) string {
	var h struct {
		Schema string `json:"schema"`
	}
	json.Unmarshal(state, &h)
	return h.Schema
}
