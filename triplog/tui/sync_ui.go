// Sync in the screen: a round on start, every so often, on the y key and (in main) at exit, so the changes the phone made
// show here and the changes made here reach the phone. The rounds run off the screen's goroutine (a tea.Cmd) and only one
// at a time; the screen never calls the Runner while a round is running, because the Runner holds its lock for the whole
// round. The shared logic (when a round publishes, the status) is in triplog/core/syncadapter. Setup, join and the rest are
// the `triplog sync` commands (sync_cli.go).
package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"triplog/core/syncadapter"
)

// syncPoll is how often the screen looks at whether a round is due; syncEvery is the longest between pulls. An edit made
// here is published at the next poll (within syncPoll), and a poll that finds nothing new costs one conditional request.
const (
	syncPoll  = 15 * time.Second
	syncEvery = 60 * time.Second
)

// startSync turns sync on in the screen, when this database is set up for it. It holds the settings open (and so
// locked) until release is called (never nil), so no sync command can change them under the screen.
func startSync(m *model, store *SQLiteStore, dbPath string, now func() time.Time) (release func(), err error) {
	r, release, err := openRunner(store, dbPath)
	if err != nil {
		return func() {}, err
	}
	m.sync = newSyncUI(r, store, now)
	if m.sync == nil {
		release() // nothing here will write the settings
		return func() {}, nil
	}
	m.refreshWriters() // the list was loaded before sync was on
	return release, nil
}

// syncUI is the screen's view of the sync. nil in the model means sync is not set up (or not wanted).
type syncUI struct {
	runner    *syncadapter.Runner
	store     *SQLiteStore       // asked directly whether edits are waiting (never through the runner while a round runs)
	busy      bool               // a round is running: do not touch the runner
	last      syncadapter.Status // the status after the last round
	lastRound time.Time          // when it ended
	size      int64              // the copy's size, read when the sync page is opened (-1: unknown)
	unsent    bool               // local edits no round has published yet (checked at each poll)
	stale     bool               // other devices changed rows while a form was open: reload when back at the list
	now       func() time.Time

	gigsWaiting bool // picr's file changed: a round is wanted before it is imported
	gigsSynced  bool // that round has ended
}

type syncDoneMsg struct{ st syncadapter.Status }
type syncTickMsg time.Time

func syncTick() tea.Cmd {
	return tea.Tick(syncPoll, func(t time.Time) tea.Msg { return syncTickMsg(t) })
}

// newSyncUI is nil unless this database is set up to sync with a token (a connection that needs a token is shown by
// `triplog sync status`, not by a bar that would nag on every start).
func newSyncUI(r *syncadapter.Runner, store *SQLiteStore, now func() time.Time) *syncUI {
	if r == nil {
		return nil
	}
	st := r.Status()
	if st.Repo == "" {
		return nil
	}
	return &syncUI{runner: r, store: store, size: -1, last: st, unsent: st.Unpublished, now: now}
}

// readSize reads the copy's size (it encodes the whole history, so only when the sync page is opened or a round ends
// while it is open). It reads the store, not the runner, which a running round holds.
func (s *syncUI) readSize() {
	s.size = -1
	if b, err := s.store.EncodeSyncState(); err == nil {
		s.size = int64(len(b))
	}
}

// round starts one round in the background, unless one is running.
func (s *syncUI) round() tea.Cmd {
	if s == nil || s.busy {
		return nil
	}
	s.busy = true
	r := s.runner
	return func() tea.Msg { return syncDoneMsg{r.Round()} }
}

// syncRedrawMsg redraws the sync page once a second while it is open, so "running for N s" counts up.
type syncRedrawMsg struct{}

func syncRedraw() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return syncRedrawMsg{} })
}

// done takes a finished round. It reports whether the list must be reloaded now.
func (s *syncUI) done(st syncadapter.Status, mode mode) (reload bool) {
	s.busy, s.last, s.lastRound, s.unsent = false, st, s.now(), st.Unpublished
	if st.Merged > 0 {
		if mode == modeView {
			return true
		}
		s.stale = true
	}
	return false
}

// poll runs a round when edits are waiting or the last pull is old.
func (s *syncUI) poll() tea.Cmd {
	if s == nil || s.busy {
		return nil
	}
	d, err := s.store.SyncDirty()
	s.unsent = err == nil && d != ""
	if s.unsent || s.now().Sub(s.lastRound) >= syncEvery {
		return s.round()
	}
	return nil
}

// bar is the small tag after the title: nothing when sync is not set up.
func (s *syncUI) bar() string {
	if s == nil {
		return ""
	}
	switch {
	case s.busy:
		return "  " + dimStyle.Render("sync...")
	case s.last.Code == "ok" || s.last.Code == "syncing":
		if s.unsent {
			return "  " + dimStyle.Render("sync: edits waiting")
		}
		return "  " + dimStyle.Render("sync ok")
	case s.last.State == "offline":
		return "  " + dimStyle.Render("sync offline"+waiting(s.unsent))
	}
	return "  " + errStyle.Render(" sync: "+s.last.Code+" ")
}

func waiting(unsent bool) string {
	if unsent {
		return " (edits waiting)"
	}
	return ""
}

// syncLine is the status in words, for the status line after a key press.
func (s *syncUI) syncLine() string {
	var b strings.Builder
	b.WriteString(syncadapter.Words(s.last.Code))
	if s.last.Merged > 0 {
		fmt.Fprintf(&b, " %d row(s) came from other devices.", s.last.Merged)
	}
	return b.String()
}

// finalSync publishes what was edited since the last round, when the program ends. It does nothing when sync is off or
// nothing is waiting, so quitting is not slowed down; a failure leaves the edits marked for the next start.
func finalSync(s *syncUI, errOut io.Writer) {
	if s == nil {
		return
	}
	if !s.runner.Status().Unpublished {
		return
	}
	fmt.Fprintln(errOut, "syncing before exit...")
	if st := s.runner.Round(); st.Code != "ok" {
		fmt.Fprintf(errOut, "sync: %s Your edits are kept here and go out next time.\n", syncadapter.Words(st.Code))
	}
}

// ---- the sync page (tab from the analysis page; tab goes on to About)

func (m model) updateSync(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.status = ""
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "tab":
		m.openAbout()
	case "esc":
		m.mode = modeView
	case "y":
		if m.sync == nil {
			m.say("sync is not set up on this database: run `triplog sync setup` or `triplog sync join`")
		} else if m.sync.busy {
			m.say("a sync is already running")
		} else {
			m.say("syncing...")
			return m, m.sync.round()
		}
	}
	return m, nil
}

// agoText is "3 min ago", "just now", "2 h ago" or "4 days ago" for how long before now at was.
func agoText(at, now time.Time) string {
	d := now.Sub(at)
	switch {
	case d < 0:
		return "in the future: this clock is off"
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d/time.Hour))
	}
	return fmt.Sprintf("%d days ago", int(d/(24*time.Hour)))
}

// localTime is a stored or reported RFC 3339 time (UTC) as the local date and time.
func localTime(iso string) string {
	at, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return iso
	}
	return at.In(time.Local).Format("2006-01-02 15:04:05")
}

// lastSyncText is the local date and time of the last good round and how long ago, or "never".
func lastSyncText(iso string, now time.Time) string {
	if iso == "" {
		return "never (since this database was set up)"
	}
	at, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return iso
	}
	return at.In(now.Location()).Format("2006-01-02 15:04:05") + " (" + agoText(at, now) + ")"
}

// roundText is what a round cost: "6.2 s, 3 requests".
func roundText(millis int64, requests int) string {
	if requests <= 0 {
		return "none yet in this run"
	}
	s := "s"
	if requests == 1 {
		s = ""
	}
	return fmt.Sprintf("%.1f s, %d request%s", float64(millis)/1000, requests, s)
}

// sizeText is "812 bytes" or "12.3 KB".
func sizeText(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d bytes", n)
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1024)
}

// syncPage is the text of the sync page for a status, and for a round in progress (prog.Busy).
func syncPage(st syncadapter.Status, size int64, prog syncadapter.Progress, now time.Time) string {
	var b strings.Builder
	row := func(k, v string) { fmt.Fprintf(&b, "  %-13s %s\n", k, v) }
	if st.Repo == "" {
		b.WriteString("Sync is not set up on this database.\n\n")
		b.WriteString("  First device:           triplog sync setup\n")
		b.WriteString("  Join another device:    triplog sync join LINK\n")
		b.WriteString("  (add -prod for real data; `triplog sync help` lists the commands)\n")
		return b.String()
	}
	b.WriteString("Sync through a private GitHub repository (experimental)\n\n")
	if prog.Busy {
		row("Status", "syncing now...")
	} else {
		row("Status", syncadapter.Words(st.Code)+"  ["+st.Code+"]")
	}
	row("Last synced", lastSyncText(st.LastSync, now))
	row("Last round", roundText(st.LastRoundMillis, st.LastRoundRequests))
	row("Repository", st.Repo+"  (project "+st.Project+")")
	row("This device", short(st.DeviceID))
	row("Unsent edits", yesNo(st.Unpublished))
	if size >= 0 {
		row("Copy size", sizeText(size)+" (the whole history is sent every time)")
	}
	if st.RetryAt != "" {
		row("Waiting until", localTime(st.RetryAt))
	}
	if st.Detail != "" {
		row("Detail", st.Detail)
	}
	if len(st.Names) > 0 {
		row("Files", strings.Join(st.Names, ", "))
	}
	if st.StorageFailed {
		row("Warning", "the sync settings could not be saved; a restart may forget them")
	}
	if prog.Busy {
		fmt.Fprintf(&b, "\n  Running for %d s, %d request(s) so far.\n", int(prog.Elapsed.Seconds()), prog.Requests)
		if prog.Waiting != "" {
			fmt.Fprintf(&b, "  Waiting %d s for  %s\n", int(prog.WaitingSince.Seconds()), prog.Waiting)
			fmt.Fprintf(&b, "  (a request is given up after %d s; most take 1-4 s)\n", int(syncadapter.RequestTimeout.Seconds()))
		}
	}
	return b.String()
}

func (m model) syncView() string {
	if m.sync == nil {
		return syncPage(syncadapter.Status{}, -1, syncadapter.Progress{}, m.now())
	}
	return syncPage(m.sync.last, m.sync.size, m.sync.runner.Progress(), m.now())
}

// ---- who wrote a row last

// writerIcons end a shift's or entry's line when the database syncs: the kind of program that wrote its latest version.
var writerIcons = map[string]string{"phone": "📱", "tui": "💻"}

// refreshWriters reads who wrote each row last. Only a database that syncs shows it (alone, every row is this program's).
func (m *model) refreshWriters() {
	if m.sync == nil {
		m.writers = nil
		return
	}
	w, err := m.store.WriterKinds()
	if err != nil {
		m.fail(err)
		return
	}
	m.writers = w
}

// writerIcon is what ends the line of the row with this id: a space and the icon, or nothing.
func (m model) writerIcon(id string) string {
	if m.sync == nil {
		return ""
	}
	if icon, ok := writerIcons[m.writers[id]]; ok {
		return " " + icon
	}
	return ""
}
