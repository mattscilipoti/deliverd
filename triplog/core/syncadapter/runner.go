// Runner: one device's sync, shared by the phone and the TUI. It owns the reposync.Device, the one lock around it
// (the Device is for one goroutine), the rule for when a round publishes, and the status the screens show. The phone
// wraps it in JSON for gomobile (triplog/phone/sync.go); the TUI calls it directly (triplog/tui/sync_*.go).
//
// A round publishes when the database carries an unpublished-edit mark (core.SQLiteStore.SyncDirty, set inside every
// local edit's transaction, so an edit made offline survives a restart) and clears the mark only when the round ended
// "ok". A merge never sets it, so a round that only merged writes nothing (R8).
package syncadapter

import (
	"errors"
	"net/http"
	"sync"
	"time"

	reposync "github.com/mattscilipoti/local-first-repo-sync/reposync-go"

	"triplog/core"
)

// Runner is one device's sync over one database.
type Runner struct {
	mu    sync.Mutex
	store *core.SQLiteStore
	app   *App
	dev   *reposync.Device
}

// NewRunner opens the device over store, keeping its id, connection and counters in st (see reposync.OpenDevice). baseURL
// is GitHub's API address; "" keeps the module's default (tests change it). The client needs a timeout.
func NewRunner(store *core.SQLiteStore, st reposync.Storage, client *http.Client, baseURL string) (*Runner, error) {
	app := &App{Store: store}
	dev, err := reposync.OpenDevice(AppID, app, client, st)
	if err != nil {
		return nil, err
	}
	if baseURL != "" {
		dev.BaseURL = baseURL
	}
	return &Runner{store: store, app: app, dev: dev}, nil
}

// Device is the reposync device, for tests and for code that already holds the lock's duties itself. Do not use it
// from another goroutine while a round may be running.
func (r *Runner) Device() *reposync.Device { return r.dev }

// Result is what an operation answers: ok, or the stable code of what was refused or failed (SPEC.md §12).
type Result struct {
	OK     bool   `json:"ok"`
	Code   string `json:"code,omitempty"`
	Detail string `json:"detail,omitempty"`
	// WarnPublic: the repository is not private. The sync works, but anyone can see the file names, sizes and
	// times (the contents are encrypted).
	WarnPublic bool `json:"warnPublic,omitempty"`
}

// ResultOf turns an error from the module into a Result; a plain error is code "unexpected".
func ResultOf(err error) Result {
	r := Result{OK: err == nil}
	var e *reposync.Error
	switch {
	case err == nil:
	case errors.As(err, &e):
		r.Code, r.Detail = e.Code, e.Detail
	default:
		r.Code, r.Detail = "unexpected", err.Error()
	}
	return r
}

// Status is the state of the sync for a screen. It never holds the secret or the token.
type Status struct {
	State      string   `json:"state"`
	Code       string   `json:"code"`
	Names      []string `json:"names"`
	CanReplace bool     `json:"canReplace"`
	Detail     string   `json:"detail"`
	RetryAt    string   `json:"retryAt"` // RFC 3339, or "" when there is no wait
	Repo       string   `json:"repo"`
	Project    string   `json:"project"`
	DeviceID   string   `json:"deviceId"`
	// Merged: rows other devices changed here during the last round (a screen redraws when it is above 0).
	Merged int `json:"merged"`
	// Unpublished: this database has edits no successful round has published yet.
	Unpublished bool `json:"unpublished"`
	// StorageFailed: the last save of the connection or the counters failed; syncing works, but a restart may forget.
	StorageFailed bool `json:"storageFailed,omitempty"`
	// Started is false only where there is no Runner at all (the phone before SyncStart).
	Started bool `json:"started"`
}

func (r *Runner) status(merged int) Status {
	st := r.dev.Status()
	out := Status{State: st.State, Code: st.Code, Names: st.Names, CanReplace: st.CanReplace, Detail: st.Detail, Merged: merged,
		DeviceID: r.dev.DeviceID, StorageFailed: r.dev.StorageError() != nil, Started: true}
	if out.Names == nil {
		out.Names = []string{}
	}
	if !st.RetryAt.IsZero() {
		out.RetryAt = st.RetryAt.UTC().Format(time.RFC3339)
	}
	if s := r.dev.Settings(); s != nil {
		out.Repo, out.Project = s.Repo, s.Project
	}
	d, err := r.store.SyncDirty()
	out.Unpublished = err == nil && d != ""
	return out
}

// Status is the state of the sync without a round.
func (r *Runner) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status(0)
}

func mergedRows(m core.SyncMergeCounts) int {
	return m.ShiftsAdded + m.ShiftsReplaced + m.EntriesAdded + m.EntriesReplaced + m.GigsAdded + m.GigsReplaced
}

// round runs one round with the lock held: publish if there is anything unpublished, merge what others published, and
// clear the mark when the round worked. It returns the rows other devices changed here.
func (r *Runner) round() int {
	dirty, err := r.store.SyncDirty()
	if err == nil && dirty != "" {
		r.dev.MarkChanged() // an edit made offline, or before a restart, is still published
	}
	r.dev.Sync()
	merged := r.app.TakeMerged()
	if err == nil && dirty != "" && r.app.EncodeError() == nil && r.dev.Status().State == "ok" {
		// A round that ends "ok" published our file (R8: it writes when the device marked itself changed). Anything
		// else (offline, another device's damaged file, a database that could not be read for the snapshot) leaves
		// the mark, so the edit goes out on a later round.
		r.store.SyncPublished(dirty)
	}
	return mergedRows(merged)
}

// Round runs one round and returns the status. Call it off the screen's goroutine, only when the network is up. It
// sends nothing while a rate limit holds it off (RetryAt in the status), and does nothing when not set up.
func (r *Runner) Round() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status(r.round())
}

// Setup is "start sync" on the first device: it takes the repository (owner/name) and a fine-grained token limited to
// it with Contents: Read and write, makes the secret, and runs the first round. The caller asks the owner to confirm
// first (R6: a new secret is only ever made by an explicit action). It refuses when the repository already holds
// snapshots this device cannot read (code repo-has-data: join instead).
func (r *Runner) Setup(repo, token string) Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.setup(repo, token)
}

func (r *Runner) setup(repo, token string) Result {
	private := true
	// The warning needs one extra call; Connect verifies again. If this one fails, Connect reports the reason.
	t := &reposync.Transport{BaseURL: r.dev.BaseURL, Repo: repo, Token: token, Client: r.dev.Client, Clock: r.dev.Clock}
	if p, err := t.Verify(); err == nil {
		private = p
	}
	err := r.dev.Connect(repo, token)
	if err == nil {
		r.round() // the first round ran in Connect; this publishes anything marked and clears the mark
	}
	res := ResultOf(err)
	res.WarnPublic = err == nil && !private
	return res
}

// UpdateToken gives the device a new token for the repository it already syncs with (after token-rejected, or for a
// record restored with no token). The secret is kept.
func (r *Runner) UpdateToken(token string) Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.dev.Settings()
	if s == nil {
		return ResultOf(&reposync.Error{Code: "not-set-up", Kind: "input"})
	}
	return r.setup(s.Repo, token)
}

// Join joins from a link another device shows (Link), with this device's own token. The link carries the key; the
// token is never in it. Code invalid-link when the link cannot be used.
func (r *Runner) Join(link, token string) Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.dev.JoinFromLink(link) {
		return ResultOf(&reposync.Error{Code: "invalid-link", Kind: "input", Detail: "the link could not be used"})
	}
	return r.setup(r.dev.Settings().Repo, token)
}

// Link is the link for another device: baseURL, then "#" and the repository and the key. It carries the key (anyone
// holding it and read access to the repository can decrypt): show it for copying, never log it. "" when not set up.
func (r *Runner) Link(baseURL string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dev.SyncLink(baseURL)
}

// RecordJSON is the recovery record (it holds the secret, not the token) for the owner to keep outside this device
// and outside the repository. "" when not set up. Never log it.
func (r *Runner) RecordJSON(appURL string, now time.Time) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.dev.BuildRecoveryRecord(appURL, now)
	if rec == nil {
		return ""
	}
	return string(rec.JSON())
}

// Restore restores the connection from a recovery record. On a device that already syncs with another key it is
// refused (code record-replaces-connection) unless replace is true: the caller asks the owner first. The token is not
// in a record: afterwards the status says needs-token, and UpdateToken sets it.
func (r *Runner) Restore(record []byte, replace bool) Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	return ResultOf(r.dev.JoinFromRecord(record, replace))
}

// ReplaceOwnFile publishes this device's data over its own unreadable file. Offer it only when the status says
// CanReplace, after telling the owner what is lost from the repository (never from this device).
func (r *Runner) ReplaceOwnFile() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dev.ReplaceOwnFile()
	return r.status(mergedRows(r.app.TakeMerged()))
}

// Stop forgets the repository, secret and token on this device. The device id and counters stay, so joining again
// leaves no stray file. The trip data is untouched.
func (r *Runner) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dev.Disconnect()
}

// SnapshotBytes is the size of the snapshot this device would publish now (-1 if it cannot be read). The whole
// history is rewritten every time, so watch it grow.
func (r *Runner) SnapshotBytes() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, err := r.store.EncodeSyncState()
	if err != nil {
		return -1
	}
	return int64(len(b))
}
