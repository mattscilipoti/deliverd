// Opening the sync settings (<database file>.sync.json). The module's file storage holds them all in memory and rewrites
// them on every save, so it locks <that file>.lock: one triplog at a time may change them (the TUI while it is syncing,
// or one sync command). Commands that only look open a read-only copy, which needs no lock and saves nothing.

package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"

	reposync "github.com/mattscilipoti/local-first-repo-sync/reposync-go"

	"triplog/core/syncadapter"
)

var errSyncBusy = errors.New("another triplog has this database's sync open (close the TUI, or wait for the other command)")

func syncClient() *http.Client {
	return &http.Client{Transport: syncTransport, Timeout: syncadapter.RequestTimeout} // a round must end
}

func unreadableSettings(dbPath string, err error) error {
	return fmt.Errorf("the sync settings in %s cannot be read (nothing was changed): %w", syncStatePath(dbPath), err)
}

// openRunner opens the sync for writing. release closes the settings (never nil). errSyncBusy when another has them.
func openRunner(store *SQLiteStore, dbPath string) (r *syncadapter.Runner, release func(), err error) {
	st, err := reposync.OpenFileStorage(syncStatePath(dbPath))
	if errors.Is(err, reposync.ErrStorageInUse) {
		return nil, func() {}, errSyncBusy
	}
	if err != nil {
		return nil, func() {}, unreadableSettings(dbPath, err)
	}
	r, err = syncadapter.NewRunner(store, st, syncClient(), "")
	if err != nil {
		st.Close()
		return nil, func() {}, err
	}
	return r, func() { st.Close() }, nil
}

// openViewer opens the sync to look only (status, link, record save): no lock, and nothing is written. A database that
// was never set up has no settings file; a store in memory stands in, since a read-only one cannot take a new device id.
func openViewer(store *SQLiteStore, dbPath string) (r *syncadapter.Runner, release func(), err error) {
	var st reposync.Storage = reposync.NewMemoryStorage()
	if _, err := os.Stat(syncStatePath(dbPath)); !errors.Is(err, fs.ErrNotExist) {
		if st, err = reposync.OpenFileStorageReadOnly(syncStatePath(dbPath)); err != nil {
			return nil, func() {}, unreadableSettings(dbPath, err)
		}
	}
	r, err = syncadapter.NewReadOnlyRunner(store, st, syncClient())
	return r, func() {}, err
}

// syncWrites says whether a sync command changes the settings file.
func syncWrites(args []string) bool {
	switch args[0] {
	case "setup", "join", "now", "stop", "replace", "token":
		return true
	case "record":
		return len(args) > 1 && args[1] == "restore"
	}
	return false
}

// syncNow runs one round, for a command that is about to change shifts or has just done so. It does nothing when sync is
// not set up, and only says so when a round fails: the edits stay marked for the next one.
func syncNow(store *SQLiteStore, dbPath string, errOut io.Writer) {
	if _, err := os.Stat(syncStatePath(dbPath)); err != nil {
		return
	}
	r, release, err := openRunner(store, dbPath)
	if err != nil {
		fmt.Fprintln(errOut, "sync:", err)
		return
	}
	defer release()
	if r == nil || r.Status().Repo == "" {
		return
	}
	if st := r.Round(); st.Code != "ok" {
		fmt.Fprintf(errOut, "sync: %s\n", syncadapter.Words(st.Code))
	}
}
