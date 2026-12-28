// Tests for the TUI's sync: the commands (setup, join, now, status, link, record, stop) and the screen's behaviour, with two
// databases syncing through a fake of GitHub (host_test.go). Every repository, token and record is made up. The token must never
// appear in anything the commands print.

package main

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"triplog/core"
)

const (
	testToken = "ghp_madeUpTokenForTestsOnly0000"
	testRepo  = "owner/data"
)

type syncDev struct {
	t      *testing.T
	store  *SQLiteStore
	dbPath string
	out    *bytes.Buffer
	errOut *bytes.Buffer
}

func newSyncDev(t *testing.T) *syncDev {
	s, path := testStore(t)
	return &syncDev{t: t, store: s, dbPath: path}
}

// run is `triplog sync ...` on this device, answering -yes to the confirmations.
func (d *syncDev) run(dev bool, args ...string) (code int, out, errOut string) {
	d.t.Helper()
	d.out, d.errOut = &bytes.Buffer{}, &bytes.Buffer{}
	io_ := syncIO{in: bufio.NewReader(strings.NewReader("")), out: d.out, errOut: d.errOut, outTerminal: true, yes: true}
	code = runSync(args, d.store, d.dbPath, dev, io_)
	return code, d.out.String(), d.errOut.String()
}

func useFake(t *testing.T) *testHost {
	gh := newHost()
	syncTransport = gh
	t.Cleanup(func() { syncTransport = nil })
	t.Setenv("REPO_TOKEN_REPOSYNC_DATA_DEV", testToken)
	t.Setenv("REPO_NAME_REPOSYNC_DATA_DEV", testRepo)
	return gh
}

func linkIn(t *testing.T, out string) string {
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "triplog://sync#") {
			return l
		}
	}
	t.Fatalf("no link in %q", out)
	return ""
}

func TestSyncEnvNamesFollowTheDataMode(t *testing.T) {
	if r, k := syncEnvNames(true); r != "REPO_NAME_REPOSYNC_DATA_DEV" || k != "REPO_TOKEN_REPOSYNC_DATA_DEV" {
		t.Errorf("dev: %s %s", r, k)
	}
	if r, k := syncEnvNames(false); r != "REPO_NAME_REPOSYNC_DATA_DELIVERD" || k != "REPO_TOKEN_REPOSYNC_DATA_DELIVERD" {
		t.Errorf("real: %s %s", r, k)
	}
}

func TestSyncUsageAndStatusBeforeSetupNeedNoNetwork(t *testing.T) {
	d := newSyncDev(t)
	if code, out, _ := d.run(true); code != 0 || !strings.Contains(out, "usage: triplog") || !strings.Contains(out, "not independently security-reviewed") {
		t.Fatalf("usage: %d %q", code, out)
	}
	if code, out, _ := d.run(true, "status"); code != 0 || !strings.Contains(out, "Sync is not set up") {
		t.Fatalf("status: %d %q", code, out)
	}
	if code, _, _ := d.run(true, "bogus"); code != 2 {
		t.Fatalf("an unknown command exits %d, want 2", code)
	}
	if code, _, e := d.run(true, "link"); code == 0 || !strings.Contains(e, "not set up") {
		t.Fatalf("link before set up: %d %q", code, e)
	}
}

func TestSetupNeedsATokenFromTheEnvironmentOrATerminalNeverAnArgument(t *testing.T) {
	d := newSyncDev(t)
	t.Setenv("REPO_TOKEN_REPOSYNC_DATA_DEV", "")
	if code, _, e := d.run(true, "setup", testRepo); code == 0 || !strings.Contains(e, "REPO_TOKEN_REPOSYNC_DATA_DEV") {
		t.Fatalf("setup with no token and no terminal: %d %q (it must name the variable)", code, e)
	}
	if code, _, e := d.run(true, "setup"); code == 0 || !strings.Contains(e, "REPO_NAME_REPOSYNC_DATA_DEV") {
		t.Fatalf("setup with no repository: %d %q", code, e)
	}
	// a real mode reads the DELIVERD variables, not the DEV ones
	t.Setenv("REPO_TOKEN_REPOSYNC_DATA_DEV", testToken)
	if code, _, e := d.run(false, "setup", testRepo); code == 0 || !strings.Contains(e, "REPO_TOKEN_REPOSYNC_DATA_DELIVERD") {
		t.Fatalf("real data must not use the DEV token: %d %q", code, e)
	}
}

func TestSetupConfirmationIsAskedAndNoAnswersNothing(t *testing.T) {
	gh := useFake(t)
	d := newSyncDev(t)
	d.out, d.errOut = &bytes.Buffer{}, &bytes.Buffer{}
	io_ := syncIO{in: bufio.NewReader(strings.NewReader("n\n")), out: d.out, errOut: d.errOut, terminal: true, stdinFd: -1}
	if code := runSync([]string{"setup"}, d.store, d.dbPath, true, io_); code == 0 {
		t.Fatal("a no was taken as a yes")
	}
	if gh.FileCount() != 0 || !strings.Contains(d.errOut.String(), "NEW sync") {
		t.Fatalf("files %d, asked %q", gh.FileCount(), d.errOut.String())
	}
}

func TestTwoTUIDatabasesSeeEachOthersChangesAndTheTokenIsNeverPrinted(t *testing.T) {
	gh := useFake(t)
	a, b := newSyncDev(t), newSyncDev(t)

	code, out, errOut := a.run(true, "setup")
	if code != 0 {
		t.Fatalf("setup: %d %q %q", code, out, errOut)
	}
	link := linkIn(t, out)
	for _, s := range []string{out, errOut} {
		if strings.Contains(s, testToken) {
			t.Fatalf("the token was printed: %q", s)
		}
	}
	if !strings.Contains(out, "KEY") || !strings.Contains(out, "record save") {
		t.Errorf("setup must say the link carries the key and point to the recovery record: %q", out)
	}
	if st, err := os.Stat(syncStatePath(a.dbPath)); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("the sync settings: %v, %v (the secret and token live there: mode 0600)", st, err)
	}

	if code, _, e := b.run(true, "join", link); code != 0 {
		t.Fatalf("join: %d %q", code, e)
	}
	if gh.FileCount() != 2 {
		t.Fatalf("files = %d, want one per device", gh.FileCount())
	}

	// A logs a shift; B sees it after `now`
	sh := Session{ID: "7a7f0a0e-0b5c-4e53-9a53-111111111111", StartedAt: t0}
	if err := a.store.PutSession(sh); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := a.run(true, "now"); code != 0 || !strings.Contains(out, "unpublished edits: no") {
		t.Fatalf("a now: %d %q", code, out)
	}
	if code, out, _ := b.run(true, "now"); code != 0 || !strings.Contains(out, "merged 1 row(s)") {
		t.Fatalf("b now: %d %q", code, out)
	}
	if open, _ := b.store.OpenSessions(); len(open) != 1 || open[0].ID != sh.ID {
		t.Fatalf("B does not show A's shift: %+v", open)
	}
	if code, out, _ := b.run(true, "status"); code != 0 || !strings.Contains(out, "Not checked in this run") || !strings.Contains(out, "repository "+testRepo) {
		t.Fatalf("status: %d %q (a fresh process has not run a round, and status makes no network call)", code, out)
	}
}

func TestRecordSaveIsPrivateNeverOverwritesAndRestoreWorks(t *testing.T) {
	useFake(t)
	a, b := newSyncDev(t), newSyncDev(t)
	if code, _, e := a.run(true, "setup"); code != 0 {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "record.json")
	if code, _, e := a.run(true, "record", "save", file); code != 0 {
		t.Fatal(e)
	}
	if st, _ := os.Stat(file); st == nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("record mode = %v, want 0600", st)
	}
	raw, _ := os.ReadFile(file)
	if strings.Contains(string(raw), testToken) || !strings.Contains(string(raw), "local-first-recovery/2") {
		t.Fatal("the record must hold the key and never the token")
	}
	if code, _, e := a.run(true, "record", "save", file); code == 0 || !strings.Contains(e, "never overwritten") {
		t.Fatalf("a second save over the file: %d %q", code, e)
	}
	if code, out, e := b.run(true, "record", "restore", file); code != 0 {
		t.Fatalf("restore: %d %q %q", code, out, e)
	}
	if code, out, _ := b.run(true, "status"); code != 0 || !strings.Contains(out, "repository "+testRepo) {
		t.Fatalf("status after restore: %q", out)
	}
	if code, _, _ := b.run(true, "record", "restore", filepath.Join(t.TempDir(), "missing.json")); code == 0 {
		t.Fatal("a missing file restored")
	}
}

func TestStopForgetsTheConnectionAndKeepsTheData(t *testing.T) {
	useFake(t)
	a := newSyncDev(t)
	a.run(true, "setup")
	if err := a.store.PutSession(Session{ID: "7a7f0a0e-0b5c-4e53-9a53-222222222222", StartedAt: t0}); err != nil {
		t.Fatal(err)
	}
	if code, _, e := a.run(true, "stop"); code != 0 {
		t.Fatal(e)
	}
	if code, out, _ := a.run(true, "status"); code != 0 || !strings.Contains(out, "Sync is not set up") {
		t.Fatalf("status after stop: %q", out)
	}
	if open, _ := a.store.OpenSessions(); len(open) != 1 {
		t.Fatal("stop touched the data")
	}
}

func TestJoinNeedsAValidLink(t *testing.T) {
	useFake(t)
	b := newSyncDev(t)
	if code, _, e := b.run(true, "join", "triplog://sync#repo=nope&secret=short"); code == 0 || !strings.Contains(e, "link cannot be used") {
		t.Fatalf("a bad link: %d %q", code, e)
	}
}

// ---- the screen

func syncModel(t *testing.T, d *syncDev) model {
	t.Helper()
	r := mustRunner(t, d)
	m := newModel(d.store, func() time.Time { return t0 })
	m.sync = newSyncUI(r, d.store, func() time.Time { return t0 })
	if m.sync == nil {
		t.Fatal("sync is not set up on this device")
	}
	return m
}

// finish runs a round command the way Bubble Tea would, and feeds its message back.
func finish(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	if cmd == nil {
		t.Fatal("no command")
	}
	next, _ := m.Update(cmd())
	return next.(model)
}

func TestScreenShowsWhatAnotherDeviceDidAndPublishesLocalEdits(t *testing.T) {
	useFake(t)
	phone, tui := newSyncDev(t), newSyncDev(t)
	_, out, _ := phone.run(true, "setup")
	if code, _, e := tui.run(true, "join", linkIn(t, out)); code != 0 {
		t.Fatal(e)
	}
	m := syncModel(t, tui)
	if m.session != nil {
		t.Fatal("the TUI starts with an open session")
	}

	// the phone starts a shift and publishes
	if err := phone.store.PutSession(Session{ID: "7a7f0a0e-0b5c-4e53-9a53-333333333333", StartedAt: t0}); err != nil {
		t.Fatal(err)
	}
	phone.run(true, "now")

	// y syncs now: the list shows the phone's shift
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = next.(model)
	if !m.sync.busy || cmd == nil {
		t.Fatal("y did not start a round")
	}
	if n2, c2 := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}); n2.(model).status != "a sync is already running" || c2 != nil {
		t.Fatal("a second y while a round runs must not start another")
	}
	m = finish(t, m, cmd)
	if m.session == nil || m.session.ID != "7a7f0a0e-0b5c-4e53-9a53-333333333333" {
		t.Fatalf("the screen does not show the phone's shift: %+v", m.session)
	}
	if m.sync.busy || !strings.Contains(m.View(), "sync ok") {
		t.Fatalf("after the round: busy=%v view=%q", m.sync.busy, m.View())
	}

	// an edit made here is picked up by the next poll and published; the phone then has it
	if err := tui.store.PutEntry(Entry{ID: "8b8f0a0e-0b5c-4e53-9a53-444444444444", SessionID: m.session.ID, OccurredAt: at(5), Action: "pickup"}); err != nil {
		t.Fatal(err)
	}
	cmd = m.sync.poll()
	if cmd == nil || !m.sync.unsent || !m.sync.busy {
		t.Fatalf("the poll did not notice the edit (unsent=%v, busy=%v, cmd nil=%v)", m.sync.unsent, m.sync.busy, cmd == nil)
	}
	if !strings.Contains(m.View(), "sync...") {
		t.Fatalf("the bar does not say a round is running: %q", m.View())
	}
	m = finish(t, m, cmd)
	phone.run(true, "now")
	if got, _ := phone.store.Entries(m.session.ID); len(got) != 1 {
		t.Fatalf("the phone did not get the TUI's entry: %+v", got)
	}
	if cmd := m.sync.poll(); cmd != nil {
		t.Fatal("a poll with nothing waiting and a fresh pull started a round")
	}
}

func TestScreenDoesNotReloadUnderAnOpenFormAndDoesWhenBack(t *testing.T) {
	useFake(t)
	phone, tui := newSyncDev(t), newSyncDev(t)
	_, out, _ := phone.run(true, "setup")
	tui.run(true, "join", linkIn(t, out))
	m := syncModel(t, tui)
	phone.store.PutSession(Session{ID: "7a7f0a0e-0b5c-4e53-9a53-555555555555", StartedAt: t0})
	phone.run(true, "now")

	m.mode = modeEntry // a form is open
	m = finish(t, m, m.sync.round())
	if m.session != nil || !m.sync.stale {
		t.Fatalf("the list changed under an open form (session=%v stale=%v)", m.session, m.sync.stale)
	}
	m.mode = modeView
	next, _ := m.Update(syncTickMsg{})
	m = next.(model)
	if m.session == nil {
		t.Fatal("the list was not reloaded once the form was closed")
	}
}

func TestScreenWithoutSyncIsUnchanged(t *testing.T) {
	d := newSyncDev(t)
	m := newModel(d.store, func() time.Time { return t0 })
	if m.sync.bar() != "" || m.sync.round() != nil || m.sync.poll() != nil {
		t.Fatal("a nil sync must do nothing")
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if cmd != nil || next.(model).sync.bar() != "" || strings.Contains(next.(model).View(), "sync ok") {
		t.Fatal("y does something without sync")
	}
}

func TestNewSyncUIIsNilUntilSetUp(t *testing.T) {
	d := newSyncDev(t)
	r := mustRunner(t, d)
	if newSyncUI(r, d.store, func() time.Time { return t0 }) != nil {
		t.Fatal("a database that is not set up shows a sync bar")
	}
}

func TestFinalSyncPublishesWaitingEditsAndSaysNothingWhenThereAreNone(t *testing.T) {
	gh := useFake(t)
	d := newSyncDev(t)
	d.run(true, "setup")
	m := syncModel(t, d)
	var out bytes.Buffer
	finalSync(m.sync, &out)
	if out.Len() != 0 {
		t.Fatalf("nothing was waiting but it said %q", out.String())
	}
	d.store.PutSession(Session{ID: "7a7f0a0e-0b5c-4e53-9a53-666666666666", StartedAt: t0})
	before := gh.Writes()
	finalSync(m.sync, &out)
	if gh.Writes() != before+1 || !strings.Contains(out.String(), "syncing before exit") {
		t.Fatalf("writes %d -> %d, said %q", before, gh.Writes(), out.String())
	}
	if dirty, _ := d.store.SyncDirty(); dirty != "" {
		t.Fatal("the edit is still marked after a good final round")
	}
}

// ---- the sync page

func TestAgoAndLastSyncText(t *testing.T) {
	now := time.Date(2026, 12, 24, 14, 8, 12, 0, time.UTC)
	for _, c := range []struct {
		iso, want string
	}{
		{"", "never (since this database was set up)"},
		{"2026-12-24T14:08:00Z", "2026-12-24 14:08:00 (just now)"},
		{"2026-12-24T14:05:12Z", "2026-12-24 14:05:12 (3 min ago)"},
		{"2026-12-24T11:08:12Z", "2026-12-24 11:08:12 (3 h ago)"},
		{"2026-12-20T14:08:12Z", "2026-12-20 14:08:12 (4 days ago)"},
		{"2026-12-24T16:00:00Z", "2026-12-24 16:00:00 (in the future: this clock is off)"},
		{"garbage", "garbage"},
	} {
		if got := lastSyncText(c.iso, now); got != c.want {
			t.Errorf("lastSyncText(%q) = %q, want %q", c.iso, got, c.want)
		}
	}
	if sizeText(812) != "812 bytes" || sizeText(12595) != "12.3 KB" {
		t.Error("sizeText")
	}
	if roundText(6200, 3) != "6.2 s, 3 requests" || roundText(400, 1) != "0.4 s, 1 request" || roundText(0, 0) != "none yet in this run" {
		t.Error("roundText")
	}
}

func TestSyncPageNotSetUpSaysHowToStart(t *testing.T) {
	d := newSyncDev(t)
	m := newModel(d.store, func() time.Time { return t0 })
	m.mode = modeSync
	v := m.View()
	for _, want := range []string{"Sync is not set up", "triplog sync setup", "triplog sync join", "-prod"} {
		if !strings.Contains(v, want) {
			t.Errorf("page lacks %q:\n%s", want, v)
		}
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if cmd != nil || !strings.Contains(next.(model).status, "not set up") {
		t.Fatalf("y on an unset sync page: cmd=%v status=%q", cmd, next.(model).status)
	}
}

func TestSyncPageShowsLastSyncRepositoryAndWhatIsWaiting(t *testing.T) {
	useFake(t)
	d := newSyncDev(t)
	d.run(true, "setup")
	m := syncModel(t, d)
	clock := time.Now()
	m.now = func() time.Time { return clock }
	m = finish(t, m, m.sync.round()) // a round, so "last synced" is now
	if m.sync.last.LastSync == "" {
		t.Fatalf("a good round did not set the last sync time: %+v", m.sync.last)
	}
	m.mode = modeSync
	m.sync.readSize() // what opening the page does
	clock = clock.Add(3*time.Minute + 5*time.Second)
	v := m.View()
	for _, want := range []string{"Sync through a private GitHub repository", "Synced.", "[ok]", "Last synced", "(3 min ago)", "Last round", "request", testRepo + "  (project triplog)", "Unsent edits  no", "bytes", "y sync now"} {
		if !strings.Contains(v, want) {
			t.Errorf("page lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, testToken) {
		t.Fatal("the token is on the page")
	}
}

func TestSyncPageSaysWhatASlowRoundIsWaitingFor(t *testing.T) {
	gh := useFake(t)
	d := newSyncDev(t)
	d.run(true, "setup")
	m := syncModel(t, d)
	gh.SetDelay(600 * time.Millisecond)
	m.mode = modeSync
	cmd := m.sync.round()
	done := make(chan tea.Msg)
	go func() { done <- cmd() }()
	time.Sleep(250 * time.Millisecond)
	v := m.View() // drawn while the round runs and holds the runner's lock: it must not block
	for _, want := range []string{"syncing now...", "Running for", "Waiting", "GET /repos/" + testRepo + "/contents/", "given up after 20 s"} {
		if !strings.Contains(v, want) {
			t.Errorf("page lacks %q:\n%s", want, v)
		}
	}
	next, _ := m.Update(<-done)
	if strings.Contains(next.(model).View(), "syncing now...") {
		t.Fatal("the page still says syncing after the round")
	}
}

func TestSyncPageIsTheEndOfTheTabRingAndRedrawsEachSecond(t *testing.T) {
	ss := newSession(t)
	ss.m.mode = modeAnalysis
	next, cmd := ss.m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m := next.(model)
	if m.mode != modeSync || cmd == nil {
		t.Fatalf("tab from the analysis page: mode %v, cmd nil %v; want the sync page and a redraw tick", m.mode, cmd == nil)
	}
	if _, c := m.Update(syncRedrawMsg{}); c == nil {
		t.Fatal("the page stopped redrawing while open")
	}
	m.mode = modeView
	if _, c := m.Update(syncRedrawMsg{}); c != nil {
		t.Fatal("the redraw tick keeps running after the page is closed")
	}
	m.mode = modeSync
	if n, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc}); n.(model).mode != modeView {
		t.Fatal("esc does not leave the sync page")
	}
}

// The wait GitHub asked for is shown in local time, not as the UTC text the status carries.
func TestTheWaitTimeIsShownInLocalTime(t *testing.T) {
	saved := time.Local
	time.Local = time.FixedZone("test", -5*3600)
	defer func() { time.Local = saved }()
	if got := localTime("2026-12-28T14:30:00Z"); got != "2026-12-28 09:30:00" {
		t.Errorf("localTime = %q", got)
	}
}

// endsLine says whether some line of the view ends with what.
func endsLine(view, what string) bool { return strings.Contains(view+"\n", what+"\n") }

// ---- the icon of who wrote a row last

func TestRowsShowWhichDeviceWroteThemLast(t *testing.T) {
	useFake(t)
	d := newSyncDev(t)
	d.run(true, "setup")
	phone, err := core.OpenSQLiteAs(t.TempDir()+"/p.db", "phone")
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	open := core.Session{ID: core.NewID(), StartedAt: t0.Add(-time.Hour)}
	done := core.Session{ID: core.NewID(), StartedAt: t0.Add(-5 * time.Hour), EndedAt: &t0}
	end2 := t0.Add(-2 * time.Hour)
	done2 := core.Session{ID: core.NewID(), StartedAt: t0.Add(-3 * time.Hour), EndedAt: &end2}
	for _, s := range []core.Session{open, done, done2} {
		if err := phone.PutSession(s); err != nil {
			t.Fatal(err)
		}
	}
	e := core.Entry{ID: core.NewID(), SessionID: open.ID, OccurredAt: t0.Add(-30 * time.Minute), Action: "pickup"}
	if err := phone.PutEntry(e); err != nil {
		t.Fatal(err)
	}
	gas := core.Entry{ID: core.NewID(), SessionID: done.ID, OccurredAt: t0.Add(-4 * time.Hour), Action: "gas", ExpenseCents: 2500}
	if err := phone.PutEntry(gas); err != nil {
		t.Fatal(err)
	}
	b, err := phone.EncodeSyncState()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.store.MergeSyncState(b); err != nil {
		t.Fatal(err)
	}
	m := syncModel(t, d)
	m.expAll = true
	m.openExpenses()
	if v := m.View(); !endsLine(v, "📱") {
		t.Fatalf("an expense the phone wrote:\n%s", v)
	}
	m.mode = modeView
	m.reload()
	if v := m.View(); !endsLine(v, "📱") || strings.Contains(v, "💻") {
		t.Fatalf("an entry the phone wrote:\n%s", v)
	}
	m.openHistory()
	if v := m.View(); strings.Count(v, "📱\n") != 2 { // the selected row and the one below it
		t.Fatalf("two shifts the phone wrote:\n%s", v)
	}
	// An edit here makes this program the latest writer, and the icon follows.
	time.Sleep(3 * time.Millisecond)
	done.Carrier = sp("Test Carrier")
	if err := d.store.PutSession(done); err != nil {
		t.Fatal(err)
	}
	m.openHistory()
	if v := m.View(); strings.Count(v, "💻\n") != 1 || strings.Count(v, "📱\n") != 1 {
		t.Fatalf("one shift edited here, one not:\n%s", v)
	}
}

func TestRowsShowNoIconWithoutSync(t *testing.T) {
	ss := newSession(t)
	ss.press("n")
	ss.press("enter")
	if v := ss.m.View(); strings.Contains(v, "📱") || strings.Contains(v, "💻") {
		t.Fatalf("an icon without sync:\n%s", v)
	}
	if ss.m.writerIcon("x") != "" {
		t.Fatal("there is an icon without sync")
	}
}

// Setup output that is not a terminal (piped, tee'd, saved by sync-log.sh) must not hold the key.
func TestSetupDoesNotPrintTheLinkWhenOutputIsNotATerminal(t *testing.T) {
	useFake(t)
	d := newSyncDev(t)
	d.out, d.errOut = &bytes.Buffer{}, &bytes.Buffer{}
	io_ := syncIO{in: bufio.NewReader(strings.NewReader("")), out: d.out, errOut: d.errOut, yes: true} // outTerminal false
	if code := runSync([]string{"setup"}, d.store, d.dbPath, true, io_); code != 0 {
		t.Fatalf("setup: %d %q", code, d.errOut.String())
	}
	if strings.Contains(d.out.String(), "triplog://") || strings.Contains(d.errOut.String(), "triplog://") {
		t.Fatalf("the link (it carries the key) was printed to output that is not a terminal: %q", d.out.String())
	}
	if !strings.Contains(d.out.String(), "triplog sync link") {
		t.Errorf("setup must say how to print the link on its own: %q", d.out.String())
	}
	// And the link is still available on its own.
	code, out, _ := d.run(true, "link")
	if code != 0 || !strings.HasPrefix(strings.TrimSpace(out), "triplog://sync#") {
		t.Fatalf("link: %d %q", code, out)
	}
}
