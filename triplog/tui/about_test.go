// Tests for the About page and its place in the tab ring. Made-up data only.

package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestAboutShowsWhereTheDataIsAndWhatItHolds(t *testing.T) {
	ss := pastSession(t)
	ss.press("esc", "esc")
	_, path := testStore(t)
	ss.m.dbPath, ss.m.dataDir = path, "/data/here"
	ss.m.openAbout() // another, empty database: the counts come from the path
	if v := ss.m.View(); !strings.Contains(v, "0 finished, 0 open") {
		t.Fatalf("view:\n%s", v)
	}
	d := newSyncDev(t)
	sh := Session{ID: NewID(), StartedAt: t0, EndedAt: &t0}
	if err := d.store.PutSession(sh); err != nil {
		t.Fatal(err)
	}
	if err := d.store.PutEntry(Entry{ID: NewID(), SessionID: sh.ID, OccurredAt: t0, Action: ActionDelivery, PayCents: 1234}); err != nil {
		t.Fatal(err)
	}
	m := newModel(d.store, func() time.Time { return t0 })
	m.dbPath, m.dataDir = d.dbPath, "/data/here"
	m.openAbout()
	v := m.View()
	for _, want := range []string{d.dbPath, "/data/here", "not set up", "1 finished, 0 open", "$12.34", "2026-", "development build", "stored in UTC"} {
		if !strings.Contains(v, want) {
			t.Errorf("about lacks %q:\n%s", want, v)
		}
	}
}

func TestAboutShowsTheSyncButNeverTheKeyOrToken(t *testing.T) {
	useFake(t)
	d := newSyncDev(t)
	_, out, _ := d.run(true, "setup")
	_, secret, _ := strings.Cut(linkIn(t, out), "secret=")
	secret, _, _ = strings.Cut(secret, "&")
	m := syncModel(t, d)
	m.dbPath = d.dbPath
	m.mode = modeSync
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = next.(model)
	v := m.View()
	if m.mode != modeAbout || !strings.Contains(v, testRepo) || !strings.Contains(v, syncStatePath(d.dbPath)) {
		t.Fatalf("mode %v:\n%s", m.mode, v)
	}
	if secret == "" || strings.Contains(v, secret) || strings.Contains(v, testToken) {
		t.Fatal("the key or token is on the page")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if next.(model).mode != modeView {
		t.Fatal("tab does not end the ring at the session")
	}
}
