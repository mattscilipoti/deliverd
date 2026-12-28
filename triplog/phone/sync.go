// Sync for the phone: the Go side of syncing triplog through a private GitHub repository. The rounds, the status and the
// merge are shared with the TUI in triplog/core/syncadapter (Runner); this file only adapts them for gomobile. Kotlin owns
// the screen, the network check, the timers and the place the secret and the token are kept. Every exported signature is
// simple (strings, bools, errors), so gomobile can bind it; results are JSON, and the screen keys off the "code" in them,
// never off text (SPEC.md §12).
//
// Syncing never blocks logging. Logging goes straight to the database; a round runs only when Kotlin calls SyncNow (on a
// background thread), holds the Runner's own lock, and uses its own database handle. SQLite makes a write wait for the
// other handle for a few milliseconds at most. The package is experimental and not independently security-reviewed; trip
// data holds locations and odometer readings, so do not call it safe for sensitive data.
package tripphone

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	reposync "github.com/mattscilipoti/local-first-repo-sync/reposync-go"

	"triplog/core"
	"triplog/core/syncadapter"
)

// SecretStore is where Kotlin keeps the sync secret, the token, the device id and the counters, in protected
// storage (see SecretStore.kt). Values are never empty, so Get returns "" for a key that is not there. Open it
// before SyncStart; a store that cannot be read must stop there with an error, because an empty answer for a
// damaged store would make this device start afresh and leave a stray file in the repository.
type SecretStore interface {
	Get(key string) string
	Set(key, value string) error
	Remove(key string) error
}

// storage adapts SecretStore to reposync.Storage.
type storage struct{ s SecretStore }

func (s storage) Get(key string) (string, bool) {
	v := s.s.Get(key)
	return v, v != ""
}
func (s storage) Set(key, value string) error { return s.s.Set(key, value) }
func (s storage) Remove(key string) error     { return s.s.Remove(key) }

// theRunner is the one device per process; startMu guards its creation.
var (
	startMu   sync.Mutex
	theRunner *syncadapter.Runner
	theStore  *core.SQLiteStore
)

// newHTTPClient has a timeout: a round on a bad mobile connection must end.
func newHTTPClient() *http.Client { return &http.Client{Timeout: syncadapter.RequestTimeout} }

func startRunner(dbPath string, secrets SecretStore, baseURL string) (*syncadapter.Runner, *core.SQLiteStore, error) {
	// Its own handle on the database, so a closed screen cannot close it from under a round.
	st, err := core.OpenSQLiteAs(dbPath, "phone")
	if err != nil {
		return nil, nil, err
	}
	r, err := syncadapter.NewRunner(st, storage{secrets}, newHTTPClient(), baseURL)
	if err != nil {
		st.Close()
		return nil, nil, err
	}
	return r, st, nil
}

// SyncStart opens the sync for the database in dir, with the secrets kept in secrets. Call it once at start; a
// second call does nothing. It does no network work.
func SyncStart(dir string, secrets SecretStore) error {
	startMu.Lock()
	defer startMu.Unlock()
	if theRunner != nil {
		return nil // already started: the activities each call it
	}
	r, st, err := startRunner(filepath.Join(dir, "triplog.db"), secrets, "")
	if err != nil {
		return err
	}
	theRunner, theStore = r, st
	return nil
}

func runner() *syncadapter.Runner {
	startMu.Lock()
	defer startMu.Unlock()
	return theRunner
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

const notStarted = `{"ok":false,"code":"not-started"}`

// statusJSON is the status for the screen: before SyncStart it says "not-started".
func statusJSON(r *syncadapter.Runner, st func() syncadapter.Status) string {
	if r == nil {
		return js(syncadapter.Status{State: "unavailable", Code: "not-started", Names: []string{}})
	}
	return js(st())
}

// SyncStatusJSON is the state of the sync: {state, code, names, canReplace, detail, retryAt, repo, project, deviceId, merged,
// unpublished, storageFailed, started}. The screen shows words for the code.
func SyncStatusJSON() string {
	r := runner()
	return statusJSON(r, func() syncadapter.Status { return r.Status() })
}

// SyncNow runs one round and returns the status. Call it on a background thread, only when the network is up, when
// the app opens, after a Save settles (once the Undo bar has gone) and when the app goes to the background. It
// sends nothing while a rate limit holds it off (retryAt in the status).
func SyncNow() string {
	r := runner()
	return statusJSON(r, func() syncadapter.Status { return r.Round() })
}

// SyncSetup is "start sync" on the first device (R6 is the screen's explicit confirmation before calling it): it
// takes the repository (owner/name) and a fine-grained token limited to it with Contents: Read and write, makes the
// secret, and runs the first round. It refuses when the repository already holds snapshots this device cannot read
// (code repo-has-data: join with the link instead). Returns {ok, code, detail, warnPublic}.
func SyncSetup(repo, token string) string {
	if r := runner(); r != nil {
		return js(r.Setup(repo, token))
	}
	return notStarted
}

// SyncUpdateToken gives the device a new token for the repository it already syncs with (after token-rejected, or
// for a record restored with no token). The secret is kept.
func SyncUpdateToken(token string) string {
	if r := runner(); r != nil {
		return js(r.UpdateToken(token))
	}
	return notStarted
}

// SyncJoin joins from a link another device shows (SyncLink), with this device's own token. The link carries the
// key; the token is never in it. Returns {ok, code, detail}; code invalid-link when the link cannot be used. On a
// phone that already syncs with another key it is refused (code link-replaces-connection) unless replace is true: the
// screen asks the owner first.
func SyncJoin(link, token string, replace bool) string {
	if r := runner(); r != nil {
		return js(r.Join(link, token, replace))
	}
	return notStarted
}

// SyncLink is the link for another device: baseURL, then "#" and the repository and the key. It carries the key
// (anyone holding it and read access to the repository can decrypt): show it for copying, never log it. "" when not set up.
func SyncLink(baseURL string) string {
	if r := runner(); r != nil {
		return r.Link(baseURL)
	}
	return ""
}

// RecoveryRecordJSON is the recovery record (it holds the secret, not the token) for the user to keep outside this
// phone and outside the repository. "" when not set up. Never log it.
func RecoveryRecordJSON() string {
	if r := runner(); r != nil {
		return r.RecordJSON("triplog://sync", time.Now())
	}
	return ""
}

// RestoreFromRecordJSON restores the connection from a recovery record. On a device that already syncs with
// another key it is refused (code record-replaces-connection) unless replace is true: the screen asks the owner
// first. The token is not in a record: after a restore the status says needs-token, and SyncUpdateToken sets it.
func RestoreFromRecordJSON(record string, replace bool) string {
	if r := runner(); r != nil {
		return js(r.Restore([]byte(record), replace))
	}
	return notStarted
}

// SyncReplaceOwnFile publishes this device's data over its own unreadable file. The screen offers it only when
// the status says canReplace, after telling the owner what is lost from the repository (never from this phone).
func SyncReplaceOwnFile() string {
	r := runner()
	return statusJSON(r, func() syncadapter.Status { return r.ReplaceOwnFile() })
}

// SyncStop forgets the repository, secret and token on this device. The device id and counters stay, so joining
// again leaves no stray file. The trip data is untouched.
func SyncStop() {
	if r := runner(); r != nil {
		r.Stop()
	}
}

// SyncSnapshotBytes is the size of the snapshot this device would publish now, in bytes (-1 if it cannot be read).
// The format was checked to 1 MB on real GitHub, and the whole history is rewritten each time, so watch it grow.
func SyncSnapshotBytes() int64 {
	if r := runner(); r != nil {
		return r.SnapshotBytes()
	}
	return -1
}

var _ reposync.Storage = storage{} // the secret store is what reposync keeps its state in
