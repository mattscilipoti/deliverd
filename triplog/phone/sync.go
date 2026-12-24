// Sync for the phone: the Go side of syncing triplog through a private GitHub repository (the module reposync-go,
// through triplog/core/syncadapter). Kotlin owns the screen, the network check, the timers and the place the secret
// and the token are kept; this file owns the rounds. Every exported signature is simple (strings, bools, errors), so
// gomobile can bind it; results are JSON, and the screen keys off the "code" in them, never off text (SPEC.md §12).
//
// Syncing never blocks logging. Logging goes straight to the database; a round runs only when Kotlin calls SyncNow
// (on a background thread), holds this file's own lock, and uses its own database handle. SQLite makes a write wait
// for the other handle for a few milliseconds at most. The package is experimental and not independently
// security-reviewed; trip data holds locations and odometer readings, so do not call it safe for sensitive data.
package tripphone

import (
	"encoding/json"
	"errors"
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

// syncer is one device's sync. There is one per process (theSyncer); tests make their own.
type syncer struct {
	mu      sync.Mutex // one goroutine in the Device at a time: rounds, setup, join, status, record
	store   *core.SQLiteStore
	adapter *syncadapter.App
	dev     *reposync.Device
	client  *http.Client
	baseURL string // GitHub's API; tests change it
}

var theSyncer = &syncer{}

// newHTTPClient has a timeout: a round on a bad mobile connection must end.
func newHTTPClient() *http.Client { return &http.Client{Timeout: 30 * time.Second} }

func (y *syncer) start(dbPath string, secrets SecretStore) error {
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.dev != nil {
		return nil // already started: the activities each call it
	}
	// Its own handle on the database, so a closed screen cannot close it from under a round.
	st, err := core.OpenSQLiteAs(dbPath, "phone")
	if err != nil {
		return err
	}
	ad := &syncadapter.App{Store: st}
	dev, err := reposync.OpenDevice(syncadapter.AppID, ad, newHTTPClient(), storage{secrets})
	if err != nil {
		st.Close()
		return err
	}
	if y.baseURL != "" {
		dev.BaseURL = y.baseURL
	}
	y.store, y.adapter, y.dev = st, ad, dev
	return nil
}

// SyncStart opens the sync for the database in dir, with the secrets kept in secrets. Call it once at start; a
// second call does nothing. It does no network work.
func SyncStart(dir string, secrets SecretStore) error {
	return theSyncer.start(filepath.Join(dir, "triplog.db"), secrets)
}

// result is what an operation answers: ok, or the stable code of what was refused or failed.
type result struct {
	OK     bool   `json:"ok"`
	Code   string `json:"code,omitempty"`
	Detail string `json:"detail,omitempty"`
	// WarnPublic: the repository is not private. The sync works, but trip data would be readable by anyone who can
	// guess the file names (the contents are encrypted, the names and sizes are not).
	WarnPublic bool `json:"warnPublic,omitempty"`
}

func resultOf(err error) string {
	r := result{OK: err == nil}
	var e *reposync.Error
	switch {
	case err == nil:
	case errors.As(err, &e):
		r.Code, r.Detail = e.Code, e.Detail
	default:
		r.Code, r.Detail = "unexpected", err.Error()
	}
	b, _ := json.Marshal(r)
	return string(b)
}

const notStarted = `{"ok":false,"code":"not-started"}`

// statusJSON is Status for the screen. It never holds the secret or the token.
type statusJSON struct {
	State      string   `json:"state"`
	Code       string   `json:"code"`
	Names      []string `json:"names"`
	CanReplace bool     `json:"canReplace"`
	Detail     string   `json:"detail"`
	RetryAt    string   `json:"retryAt"` // RFC 3339, or "" when no wait
	Repo       string   `json:"repo"`
	Project    string   `json:"project"`
	// Merged: rows other devices changed here during the last round (the screen redraws when it is above 0).
	Merged int `json:"merged"`
	// StorageFailed: the last save of the connection or the counters failed; syncing works, but a restart may forget.
	StorageFailed bool `json:"storageFailed,omitempty"`
	// Started is false before SyncStart: sync is unavailable (for example its secret store could not be read).
	Started bool `json:"started"`
}

func (y *syncer) status(merged int) string {
	if y.dev == nil {
		b, _ := json.Marshal(statusJSON{State: "unavailable", Code: "not-started", Names: []string{}})
		return string(b)
	}
	st := y.dev.Status()
	out := statusJSON{State: st.State, Code: st.Code, Names: st.Names, CanReplace: st.CanReplace, Detail: st.Detail, Merged: merged,
		StorageFailed: y.dev.StorageError() != nil, Started: true}
	if out.Names == nil {
		out.Names = []string{}
	}
	if !st.RetryAt.IsZero() {
		out.RetryAt = st.RetryAt.UTC().Format(time.RFC3339)
	}
	if s := y.dev.Settings(); s != nil {
		out.Repo, out.Project = s.Repo, s.Project
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// SyncStatusJSON is the state of the sync: {state, code, names, canReplace, detail, retryAt, repo, project, merged,
// storageFailed, started}. The screen shows words for the code.
func SyncStatusJSON() string {
	theSyncer.mu.Lock()
	defer theSyncer.mu.Unlock()
	return theSyncer.status(0)
}

// round runs one round: publish if there is anything unpublished, merge what others published, and clear the mark
// when the round worked. It returns the rows other devices changed here.
func (y *syncer) round() int {
	dirty, err := y.store.SyncDirty()
	if err == nil && dirty != "" {
		y.dev.MarkChanged() // an edit made offline, or before a restart, is still published
	}
	y.dev.Sync()
	merged := y.adapter.TakeMerged()
	if err == nil && dirty != "" && y.adapter.EncodeError() == nil && y.dev.Status().State == "ok" {
		// A round that ends "ok" published our file (R8: it writes when the device marked itself changed). Anything
		// else (offline, another device's damaged file, a database that could not be read for the snapshot) leaves the
		// mark, so the edit goes out on a later round.
		y.store.SyncPublished(dirty)
	}
	return mergedRows(merged)
}

func mergedRows(m core.SyncMergeCounts) int {
	return m.ShiftsAdded + m.ShiftsReplaced + m.EntriesAdded + m.EntriesReplaced + m.GigsAdded + m.GigsReplaced
}

// SyncNow runs one round and returns the status. Call it on a background thread, only when the network is up, when
// the app opens, after a Save settles (once the Undo bar has gone) and when the app goes to the background. It
// sends nothing while a rate limit holds it off (retryAt in the status).
func SyncNow() string {
	y := theSyncer
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.dev == nil {
		return y.status(0)
	}
	return y.status(y.round())
}

// SyncSetup is "start sync" on the first device (R6 is the screen's explicit confirmation before calling it): it
// takes the repository (owner/name) and a fine-grained token limited to it with Contents: Read and write, makes the
// secret, and runs the first round. It refuses when the repository already holds snapshots this device cannot read
// (code repo-has-data: join with the link instead). Returns {ok, code, detail, warnPublic}.
func SyncSetup(repo, token string) string {
	y := theSyncer
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.dev == nil {
		return notStarted
	}
	return y.setup(repo, token)
}

func (y *syncer) setup(repo, token string) string {
	private := true
	// The warning needs one extra call; Connect verifies again. If this one fails, Connect reports the reason.
	t := &reposync.Transport{BaseURL: y.dev.BaseURL, Repo: repo, Token: token, Client: y.dev.Client, Clock: y.dev.Clock}
	if p, err := t.Verify(); err == nil {
		private = p
	}
	err := y.dev.Connect(repo, token)
	if err == nil {
		y.round() // the first round ran in Connect; this publishes anything marked and clears the mark
	}
	r := resultOf(err)
	if err == nil && !private {
		var out result
		json.Unmarshal([]byte(r), &out)
		out.WarnPublic = true
		b, _ := json.Marshal(out)
		return string(b)
	}
	return r
}

// SyncUpdateToken gives the device a new token for the repository it already syncs with (after token-rejected, or
// for a record restored with no token). The secret is kept.
func SyncUpdateToken(token string) string {
	y := theSyncer
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.dev == nil {
		return notStarted
	}
	s := y.dev.Settings()
	if s == nil {
		return resultOf(&reposync.Error{Code: "not-set-up", Kind: "input"})
	}
	return y.setup(s.Repo, token)
}

// SyncJoin joins from a link another device shows (SyncLink), with this device's own token. The link carries the
// key; the token is never in it. Returns {ok, code, detail}; code invalid-link when the link cannot be used.
func SyncJoin(link, token string) string {
	y := theSyncer
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.dev == nil {
		return notStarted
	}
	if !y.dev.JoinFromLink(link) {
		return resultOf(&reposync.Error{Code: "invalid-link", Kind: "input", Detail: "the link could not be used"})
	}
	return y.setup(y.dev.Settings().Repo, token)
}

// SyncLink is the link for another device: baseURL, then "#" and the repository and the key. It carries the key
// (anyone holding it and read access to the repository can decrypt): show it for copying, never log it. "" when not set up.
func SyncLink(baseURL string) string {
	y := theSyncer
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.dev == nil {
		return ""
	}
	return y.dev.SyncLink(baseURL)
}

// RecoveryRecordJSON is the recovery record (it holds the secret, not the token) for the user to keep outside this
// phone and outside the repository. "" when not set up. Never log it.
func RecoveryRecordJSON() string {
	y := theSyncer
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.dev == nil {
		return ""
	}
	rec := y.dev.BuildRecoveryRecord("triplog://sync", time.Now())
	if rec == nil {
		return ""
	}
	return string(rec.JSON())
}

// RestoreFromRecordJSON restores the connection from a recovery record. On a device that already syncs with
// another key it is refused (code record-replaces-connection) unless replace is true: the screen asks the owner
// first. The token is not in a record: after a restore the status says needs-token, and SyncUpdateToken sets it.
func RestoreFromRecordJSON(record string, replace bool) string {
	y := theSyncer
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.dev == nil {
		return notStarted
	}
	return resultOf(y.dev.JoinFromRecord([]byte(record), replace))
}

// SyncReplaceOwnFile publishes this device's data over its own unreadable file. The screen offers it only when
// the status says canReplace, after telling the owner what is lost from the repository (never from this phone).
func SyncReplaceOwnFile() string {
	y := theSyncer
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.dev == nil {
		return y.status(0)
	}
	y.dev.ReplaceOwnFile()
	return y.status(mergedRows(y.adapter.TakeMerged()))
}

// SyncStop forgets the repository, secret and token on this device. The device id and counters stay, so joining
// again leaves no stray file. The trip data is untouched.
func SyncStop() {
	y := theSyncer
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.dev != nil {
		y.dev.Disconnect()
	}
}

// SyncSnapshotBytes is the size of the snapshot this device would publish now, in bytes (-1 if it cannot be read).
// The format was checked to 1 MB on real GitHub, and the whole history is rewritten each time, so watch it grow.
func SyncSnapshotBytes() int64 {
	y := theSyncer
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.adapter == nil {
		return -1
	}
	b, err := y.store.EncodeSyncState()
	if err != nil {
		return -1
	}
	return int64(len(b))
}
