// Test for the sync page's copy size: it is read when the page is opened, not with every status.

package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"triplog/core/syncadapter"
)

// The copy size encodes the whole history, so it is read when the sync page is opened, not with every status.
func TestCopySizeIsReadOnlyWhenTheSyncPageIsOpened(t *testing.T) {
	useFake(t)
	d := newSyncDev(t)
	d.run(true, "setup")
	ss := newSession(t)
	ss.m.mode = modeAnalysis
	ss.m.store = d.store
	ss.m.sync = newSyncUI(mustRunner(t, d), d.store, time.Now)
	if ss.m.sync.size != -1 {
		t.Fatalf("size read before the page was opened: %d", ss.m.sync.size)
	}
	next, _ := ss.m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m := next.(model)
	if m.mode != modeSync || m.sync.size <= 0 || !strings.Contains(m.syncView(), "Copy size") {
		t.Fatalf("mode %v, size %d\n%s", m.mode, m.sync.size, m.syncView())
	}
}

func mustRunner(t *testing.T, d *syncDev) *syncadapter.Runner {
	r, release, err := openRunner(d.store, d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return r
}
