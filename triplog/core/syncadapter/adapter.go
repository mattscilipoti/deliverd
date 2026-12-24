// Package syncadapter connects triplog's database (core.SQLiteStore) to the reposync module's App interface:
// Encode is the whole database as one snapshot (core's triplog-sync/1), Merge folds another device's snapshot in.
// It holds no network code; the module does the rounds.
//
// What it relies on:
//   - One goroutine at a time. reposync.Device has no lock, so the app keeps one lock around Sync, its own edits
//     and Status. The store itself is safe to share with other programs: SQLite is opened with a busy timeout and
//     immediate write transactions (core.OpenSQLiteAs), so Encode and Merge wait for another program's write
//     instead of failing, and each is one transaction.
//   - The app calls Device.MarkChanged after its own edits, through core.SQLiteStore.SetOnChange (see Wire), and
//     never after a merge: Merge here does not touch the notice, so a round that only merged writes nothing (R8).
//   - A second program writing the same database file (scanin, the review app) is not noticed. Its change is
//     published with the next edit this process makes, or the next time the app calls MarkChanged itself.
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

	mu        sync.Mutex
	encodeErr error
	merged    core.SyncMergeCounts
}

var _ reposync.App = (*App)(nil)

// Wire makes every edit the store's own program makes call dev.MarkChanged. Merges never do.
func Wire(store *core.SQLiteStore, dev *reposync.Device) { store.SetOnChange(dev.MarkChanged) }

// emptyState is a snapshot that holds nothing. Merging it changes nothing anywhere.
var emptyState = []byte(`{"schema":"` + core.SyncSchema + `","shifts":[],"entries":[],"gigs":[]}`)

// Encode is the whole database as a snapshot. reposync's Encode cannot return an error, and a nil state would be
// sealed and written over this device's good file, then fail the merge on every other device. So when the
// database cannot be read, Encode returns the empty snapshot, which no device can be hurt by (a merge of it
// changes nothing), and keeps the error for EncodeError. The next round, when the database can be read, publishes
// the real state again. The empty file is published only if something marked the device changed.
func (a *App) Encode() []byte {
	b, err := a.Store.EncodeSyncState()
	a.mu.Lock()
	a.encodeErr = err
	a.mu.Unlock()
	if err != nil {
		return emptyState
	}
	return b
}

// EncodeError is the error of the last Encode, or nil.
func (a *App) EncodeError() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.encodeErr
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
