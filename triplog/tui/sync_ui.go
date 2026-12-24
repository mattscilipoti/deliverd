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

// syncUI is the screen's view of the sync. nil in the model means sync is not set up (or not wanted).
type syncUI struct {
	runner    *syncadapter.Runner
	store     *SQLiteStore       // asked directly whether edits are waiting (never through the runner while a round runs)
	busy      bool               // a round is running: do not touch the runner
	last      syncadapter.Status // the status after the last round
	lastRound time.Time          // when it ended
	unsent    bool               // local edits no round has published yet (checked at each poll)
	stale     bool               // other devices changed rows while a form was open: reload when back at the list
	now       func() time.Time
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
	return &syncUI{runner: r, store: store, last: st, unsent: st.Unpublished, now: now}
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
	if d, err := s.store.SyncDirty(); err != nil || d == "" {
		return
	}
	fmt.Fprintln(errOut, "syncing before exit...")
	if st := s.runner.Round(); st.Code != "ok" {
		fmt.Fprintf(errOut, "sync: %s Your edits are kept here and go out next time.\n", syncadapter.Words(st.Code))
	}
}
