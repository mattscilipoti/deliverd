// Runner: one device's sync, shared by the phone and the TUI. It owns the reposync.Device, the one lock around it
// (the Device is for one goroutine), the rule for when a round publishes, and the status the screens show. The phone
// wraps it in JSON for gomobile (triplog/phone/sync.go); the TUI calls it directly (triplog/tui/sync_*.go).
//
// A local edit marks the database (core.SQLiteStore.SyncDirty, set inside the edit's transaction), so it is noticed
// whichever program made it. The Runner passes that on to the device (Device.MarkChanged) when it opens for writing and
// at the start of a round, and clears the database's mark once the device says nothing is left to publish
// (Device.HasUnpublishedChanges), whatever the round says about other devices' files. A merge never marks, so a round
// that only merged writes nothing (R8).
package syncadapter

import (
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	reposync "github.com/mattscilipoti/local-first-repo-sync/reposync-go"

	"triplog/core"
)

// RequestTimeout is how long one request to GitHub may take before it is given up (the round then fails as "network" and is
// tried again). A round makes one to three requests, which took 1 to 4 s each on a slow link when measured.
const RequestTimeout = 20 * time.Second

// lastSyncKey is where the time of the last good round is kept, in the same storage as the connection (namespaced by
// appId like the module's own keys). It is only a time, never a secret.
const lastSyncKey = AppID + ":last-sync"

// Runner is one device's sync over one database.
type Runner struct {
	mu    sync.Mutex
	store *core.SQLiteStore
	app   *App
	dev   *reposync.Device
	keep  reposync.Storage
	// Now is the clock for the last-sync time and round durations; tests change it.
	Now func() time.Time

	lastSync time.Time // the last round that ended "ok"; kept across restarts
	last     roundInfo // the last round's duration and number of requests (this run only)
	obs      *observer
	// seen is what Status and Link answer while another operation holds the lock, so a screen never waits for GitHub.
	seen atomic.Pointer[seenState]
}

type seenState struct {
	status Status
	link   string // the link without its base: "#..." ("" when not set up). It carries the key.
}

// unlock remembers what the operation left behind, then releases the lock. Every operation that holds the lock ends here.
func (r *Runner) unlock() {
	r.seen.Store(&seenState{status: r.status(0), link: r.dev.SyncLink("")})
	r.mu.Unlock()
}

// roundInfo is what the last round cost.
type roundInfo struct {
	Millis   int64
	Requests int
}

// observer counts and times the requests a round makes, without a lock, so a screen can say what a slow round is
// waiting for while the Runner's own lock is held for the whole round.
type observer struct {
	base      http.RoundTripper
	busy      atomic.Bool
	roundFrom atomic.Int64 // unix nanoseconds the running round started
	requests  atomic.Int64 // requests made by the running (or last) round
	inFlight  atomic.Value // string "METHOD path" of the request now waiting, or ""
	flightAt  atomic.Int64 // unix nanoseconds that request started
}

func (o *observer) RoundTrip(req *http.Request) (*http.Response, error) {
	o.requests.Add(1)
	o.inFlight.Store(req.Method + " " + req.URL.Path)
	o.flightAt.Store(time.Now().UnixNano())
	defer func() { o.inFlight.Store("") }()
	return o.base.RoundTrip(req)
}

// Progress is what a round in progress is doing, readable while the round runs.
type Progress struct {
	Busy bool
	// Elapsed is how long the running round has been going.
	Elapsed time.Duration
	// Requests is how many requests the running round has made (including the one in flight).
	Requests int
	// Waiting is the request in flight ("GET /repos/owner/name/contents/triplog/devices") and how long it has waited; "" when none.
	Waiting      string
	WaitingSince time.Duration
}

// Progress is safe to call at any time, including while a round holds the Runner's lock.
func (r *Runner) Progress() Progress {
	o := r.obs
	p := Progress{Busy: o.busy.Load()}
	if !p.Busy {
		return p
	}
	p.Elapsed = time.Since(time.Unix(0, o.roundFrom.Load()))
	p.Requests = int(o.requests.Load())
	if w, _ := o.inFlight.Load().(string); w != "" {
		p.Waiting, p.WaitingSince = w, time.Since(time.Unix(0, o.flightAt.Load()))
	}
	return p
}

// NewRunner opens the device over store, keeping its id, connection and counters in st (see reposync.OpenDevice). baseURL
// is GitHub's API address; "" keeps the module's default (tests change it). The client needs a timeout. st must be
// writable and stay open as long as the Runner; a database with unpublished edits is marked changed on the device.
func NewRunner(store *core.SQLiteStore, st reposync.Storage, client *http.Client, baseURL string) (*Runner, error) {
	r, err := newRunner(store, st, client, baseURL)
	if err != nil {
		return nil, err
	}
	if d, err := store.SyncDirty(); err == nil && d != "" {
		r.dev.MarkChanged()
	}
	return r, nil
}

// NewReadOnlyRunner is for a command that only looks (status, link, record save) while another program may have the
// storage open: it writes nothing to st. Call only Status, Link, RecordJSON, SnapshotBytes and Progress on it.
func NewReadOnlyRunner(store *core.SQLiteStore, st reposync.Storage, client *http.Client) (*Runner, error) {
	return newRunner(store, st, client, "")
}

func newRunner(store *core.SQLiteStore, st reposync.Storage, client *http.Client, baseURL string) (*Runner, error) {
	app := &App{Store: store}
	// Wrap the client's transport so a round can say what it is waiting for (the caller's client is not changed).
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	obs := &observer{base: base}
	obs.inFlight.Store("")
	observed := *client
	observed.Transport = obs
	dev, err := reposync.OpenDevice(AppID, app, &observed, st)
	if err != nil {
		return nil, err
	}
	if baseURL != "" {
		dev.BaseURL = baseURL
	}
	r := &Runner{store: store, app: app, dev: dev, keep: st, Now: time.Now, obs: obs}
	if v, ok := st.Get(lastSyncKey); ok {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			r.lastSync = t
		}
	}
	r.mu.Lock()
	r.unlock() // fills what Status answers during the first operation
	return r, nil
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
	// LastSync is when the last round ended "ok" (RFC 3339, UTC), or "" if none has since this device was set up. It is kept
	// across restarts.
	LastSync string `json:"lastSync"`
	// LastRoundMillis and LastRoundRequests say what the last round in this run cost: a slow sync shows here. 0 before any.
	LastRoundMillis   int64 `json:"lastRoundMillis"`
	LastRoundRequests int   `json:"lastRoundRequests"`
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
	out.Unpublished = r.dev.HasUnpublishedChanges() || (err == nil && d != "")
	if !r.lastSync.IsZero() {
		out.LastSync = r.lastSync.UTC().Format(time.RFC3339)
	}
	out.LastRoundMillis, out.LastRoundRequests = r.last.Millis, r.last.Requests
	return out
}

// Status is the state of the sync without a round. It never waits: while another operation holds the lock it answers
// what the last one left, so it is safe to call on a screen's goroutine.
func (r *Runner) Status() Status {
	if r.mu.TryLock() {
		defer r.mu.Unlock()
		return r.status(0)
	}
	out := r.seen.Load().status
	out.Merged = 0
	d, err := r.store.SyncDirty()
	out.Unpublished = out.Unpublished || (err == nil && d != "")
	return out
}

func mergedRows(m core.SyncMergeCounts) int {
	return m.ShiftsAdded + m.ShiftsReplaced + m.EntriesAdded + m.EntriesReplaced + m.GigsAdded + m.GigsReplaced
}

// round runs one round with the lock held: merge what others published, publish if there is anything unpublished, and
// clear the database's mark once the edit is published. It returns the rows other devices changed here.
func (r *Runner) round() int {
	started := r.Now()
	r.obs.requests.Store(0)
	r.obs.roundFrom.Store(time.Now().UnixNano())
	r.obs.busy.Store(true)
	defer func() {
		r.obs.busy.Store(false)
		r.last = roundInfo{Millis: r.Now().Sub(started).Milliseconds(), Requests: int(r.obs.requests.Load())}
	}()
	dirty, err := r.store.SyncDirty()
	if err == nil && dirty != "" {
		r.dev.MarkChanged() // an edit made offline, or before a restart, is still published
	}
	r.dev.Sync()
	merged := r.app.TakeMerged()
	if r.dev.Status().State == "ok" {
		// The round worked (nothing wrong with our own file, the host or the key): that is the time shown as "last synced".
		r.lastSync = r.Now()
		if r.keep != nil {
			r.keep.Set(lastSyncKey, r.lastSync.UTC().Format(time.RFC3339)) // best effort: a failed save only loses a display time
		}
	}
	if err == nil && dirty != "" && !r.dev.HasUnpublishedChanges() {
		// Our file was written, so the edit is published, even if the state is not "ok" (another device's file may be
		// newer or damaged). A round that wrote nothing (offline, our own file unreadable, a database that could not
		// be read for the snapshot) leaves the change pending, so the edit goes out on a later round.
		r.store.SyncPublished(dirty)
	}
	return mergedRows(merged)
}

// Round runs one round and returns the status. Call it off the screen's goroutine, only when the network is up. It
// sends nothing while a rate limit holds it off (RetryAt in the status), and does nothing when not set up.
func (r *Runner) Round() Status {
	r.mu.Lock()
	defer r.unlock()
	return r.status(r.round())
}

// Setup is "start sync" on the first device: it takes the repository (owner/name) and a fine-grained token limited to
// it with Contents: Read and write, makes the secret, and runs the first round. The caller asks the owner to confirm
// first (R6: a new secret is only ever made by an explicit action). It refuses when the repository already holds
// snapshots this device cannot read (code repo-has-data: join instead).
func (r *Runner) Setup(repo, token string) Result {
	r.mu.Lock()
	defer r.unlock()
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
	defer r.unlock()
	s := r.dev.Settings()
	if s == nil {
		return ResultOf(&reposync.Error{Code: "not-set-up", Kind: "input"})
	}
	return r.setup(s.Repo, token)
}

// Join joins from a link another device shows (Link), with this device's own token. The link carries the key; the
// token is never in it. Code invalid-link when the link cannot be used. On a device that already syncs with another
// repository, project or key it is refused (code link-replaces-connection) and nothing changes, unless replace is true:
// the caller asks the owner first, because the key held now may be saved nowhere else.
func (r *Runner) Join(link, token string, replace bool) Result {
	r.mu.Lock()
	defer r.unlock()
	joined, err := r.dev.JoinFromLink(link, replace)
	if err != nil {
		return ResultOf(err)
	}
	if !joined {
		return ResultOf(&reposync.Error{Code: "invalid-link", Kind: "input", Detail: "the link could not be used"})
	}
	return r.setup(r.dev.Settings().Repo, token)
}

// Link is the link for another device: baseURL, then "#" and the repository and the key. It carries the key (anyone
// holding it and read access to the repository can decrypt): show it for copying, never log it. "" when not set up.
func (r *Runner) Link(baseURL string) string {
	if r.mu.TryLock() {
		defer r.mu.Unlock()
		return r.dev.SyncLink(baseURL)
	}
	if tail := r.seen.Load().link; tail != "" {
		return baseURL + tail
	}
	return ""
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
	defer r.unlock()
	return ResultOf(r.dev.JoinFromRecord(record, replace))
}

// ReplaceOwnFile publishes this device's data over its own unreadable file. Offer it only when the status says
// CanReplace, after telling the owner what is lost from the repository (never from this device).
func (r *Runner) ReplaceOwnFile() Status {
	r.mu.Lock()
	defer r.unlock()
	r.dev.ReplaceOwnFile()
	return r.status(mergedRows(r.app.TakeMerged()))
}

// Stop forgets the repository, secret and token on this device. The device id and counters stay, so joining again
// leaves no stray file. The trip data is untouched.
func (r *Runner) Stop() {
	r.mu.Lock()
	defer r.unlock()
	r.dev.Disconnect()
}

// SnapshotBytes is the size of the snapshot this device would publish now (-1 if it cannot be read). The whole
// history is rewritten every time, so watch it grow. It encodes the whole history, so it is asked for only when a screen
// shows the size (it is not part of Status). It reads only the database, so it does not wait for a running round.
func (r *Runner) SnapshotBytes() int64 {
	b, err := r.store.EncodeSyncState()
	if err != nil {
		return -1
	}
	return int64(len(b))
}
