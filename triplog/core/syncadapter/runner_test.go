// Tests for the Runner through a fake of GitHub (host_test.go): two devices converge, an idle round writes nothing, an edit made
// offline is published after a restart, setup and join refusals, the recovery record, and what stop keeps. Every record,
// repository and token here is made up.
package syncadapter

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
	"time"

	reposync "github.com/mattscilipoti/local-first-repo-sync/reposync-go"

	"triplog/core"
)

const (
	testRepo  = "owner/data"
	testToken = "ghp_madeUpTokenForTestsOnly0000"
)

var t0 = time.Date(2026, 10, 30, 9, 0, 0, 0, time.UTC)

type testDevice struct {
	r       *Runner
	store   *core.SQLiteStore
	secrets *reposync.MemoryStorage
	dbPath  string
}

func newDevice(t *testing.T, program string, host *testHost) *testDevice {
	t.Helper()
	d := &testDevice{secrets: reposync.NewMemoryStorage(), dbPath: t.TempDir() + "/t.db"}
	d.open(t, program, host)
	return d
}

// open (re)opens the database and the runner on the same storage: what a restart does.
func (d *testDevice) open(t *testing.T, program string, host *testHost) {
	t.Helper()
	st, err := core.OpenSQLiteAs(d.dbPath, program)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r, err := NewRunner(st, d.secrets, &http.Client{Transport: host, Timeout: 5 * time.Second}, "")
	if err != nil {
		t.Fatal(err)
	}
	d.r, d.store = r, st
}

func (d *testDevice) edit(t *testing.T, mut func(s *core.SQLiteStore)) { t.Helper(); mut(d.store) }

func shiftAndEntry(t *testing.T, s *core.SQLiteStore) (core.Session, core.Entry) {
	t.Helper()
	sh := core.Session{ID: core.NewID(), StartedAt: t0}
	e := core.Entry{ID: core.NewID(), SessionID: sh.ID, OccurredAt: t0.Add(time.Minute), Action: "pickup", Vendor: ptr("Test Store")}
	if err := s.PutSession(sh); err != nil {
		t.Fatal(err)
	}
	if err := s.PutEntry(e); err != nil {
		t.Fatal(err)
	}
	return sh, e
}

func ptr(s string) *string { return &s }

func snapshot(t *testing.T, s *core.SQLiteStore) []byte {
	t.Helper()
	b, err := s.EncodeSyncState()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// pair sets up the first device (phone) with data and joins the second (tui) from the link.
func pair(t *testing.T) (gh *testHost, phone, tui *testDevice) {
	t.Helper()
	gh = newHost()
	phone, tui = newDevice(t, "phone", gh), newDevice(t, "tui", gh)
	if res := phone.r.Setup(testRepo, testToken); !res.OK {
		t.Fatalf("setup: %+v", res)
	}
	link := phone.r.Link("triplog://sync")
	if link == "" {
		t.Fatal("no link after setup")
	}
	if res := tui.r.Join(link, testToken, false); !res.OK {
		t.Fatalf("join: %+v", res)
	}
	return gh, phone, tui
}

func TestTwoDevicesSeeEachOthersChanges(t *testing.T) {
	gh, phone, tui := pair(t)
	sh, e := shiftAndEntry(t, phone.store) // the phone logs
	if st := phone.r.Round(); st.Code != "ok" || st.Unpublished {
		t.Fatalf("phone round: %+v", st)
	}
	if st := tui.r.Round(); st.Code != "ok" || st.Merged != 2 {
		t.Fatalf("tui round merged %d rows, status %+v; want the shift and the entry", st.Merged, st)
	}
	if got, _ := tui.store.Entries(sh.ID); len(got) != 1 || got[0].ID != e.ID {
		t.Fatalf("the TUI does not show the phone's entry: %+v", got)
	}

	// the TUI ends the shift and adds an entry; the phone deletes its own entry
	end := t0.Add(time.Hour)
	sh.EndedAt, sh.EndOdometer = &end, new(float64)
	if err := tui.store.PutSession(sh); err != nil {
		t.Fatal(err)
	}
	e2 := core.Entry{ID: core.NewID(), SessionID: sh.ID, OccurredAt: t0.Add(5 * time.Minute), Action: "delivery", PayCents: 700}
	if err := tui.store.PutEntry(e2); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	if err := phone.store.DeleteEntry(e.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // two rounds each: everyone has published and everyone has read
		tui.r.Round()
		phone.r.Round()
	}
	if !bytes.Equal(snapshot(t, phone.store), snapshot(t, tui.store)) {
		t.Fatal("the two devices did not end the same")
	}
	if open, _ := phone.store.OpenSessions(); len(open) != 0 {
		t.Fatalf("the shift the TUI ended is still open on the phone")
	}
	if got, _ := tui.store.Entries(sh.ID); len(got) != 1 || got[0].ID != e2.ID {
		t.Fatalf("entries on the TUI = %+v; want only the TUI's own (the phone deleted the first)", got)
	}
	if gh.FileCount() != 2 {
		t.Fatalf("files in the repository = %d, want one per device", gh.FileCount())
	}
}

func TestAnIdleRoundWritesNothingAndAMergeDoesNotCauseAWrite(t *testing.T) {
	gh, phone, tui := pair(t)
	shiftAndEntry(t, phone.store)
	phone.r.Round()
	tui.r.Round() // merges the phone's rows; must not publish them back (R8)
	base := gh.Writes()
	for i := 0; i < 3; i++ {
		phone.r.Round()
		tui.r.Round()
	}
	if gh.Writes() != base {
		t.Fatalf("idle rounds wrote %d times (R8: none)", gh.Writes()-base)
	}
	if tui.r.Status().Unpublished {
		t.Fatal("a merge marked the TUI's database as having unpublished edits")
	}
}

func TestAnEditMadeOfflineIsPublishedAfterARestart(t *testing.T) {
	gh, phone, tui := pair(t)
	// the phone goes offline (its host does not answer), edits, and the app is closed
	dead := newHost()
	dead.Offline = true
	phone.open(t, "phone", dead)
	shiftAndEntry(t, phone.store)
	if st := phone.r.Round(); st.Code != "network" || !st.Unpublished {
		t.Fatalf("offline round: %+v; want network, and the edit still marked unpublished", st)
	}
	if d, _ := phone.store.SyncDirty(); d == "" {
		t.Fatal("a round that wrote nothing cleared the database's mark")
	}
	phone.store.Close()
	phone.open(t, "phone", gh) // a restart, now online, with a fresh in-memory device
	if !phone.r.Status().Unpublished || !phone.r.Device().HasUnpublishedChanges() {
		t.Fatal("the unpublished mark did not survive the restart")
	}
	if st := phone.r.Round(); st.Code != "ok" || st.Unpublished {
		t.Fatalf("round after the restart: %+v", st)
	}
	if st := tui.r.Round(); st.Merged != 2 {
		t.Fatalf("the TUI got %d rows from the phone's offline edit, want 2", st.Merged)
	}
}

func TestSetupRefusalsNeedNoNetwork(t *testing.T) {
	offline := newHost()
	offline.Offline = true
	d := newDevice(t, "phone", offline)
	for _, c := range []struct{ repo, token, want string }{
		{"not a repo", testToken, "invalid-repo"},
		{"owner/name", "short", "invalid-token"},
	} {
		if res := d.r.Setup(c.repo, c.token); res.OK || res.Code != c.want {
			t.Errorf("setup(%q, <token>) = %+v, want %q", c.repo, res, c.want)
		}
	}
	if res := d.r.Join("triplog://sync#repo=nope&secret=short", testToken, false); res.OK || res.Code != "invalid-link" {
		t.Errorf("a bad link: %+v", res)
	}
	if res := d.r.UpdateToken(testToken); res.OK || res.Code != "not-set-up" {
		t.Errorf("a token before set up: %+v", res)
	}
	if st := d.r.Status(); st.Code != "not-set-up" || st.Repo != "" {
		t.Errorf("status = %+v", st)
	}
}

func TestSetupOnARepositoryThatHoldsDataIsRefusedAndAPublicOneWarns(t *testing.T) {
	gh, phone, _ := pair(t)
	shiftAndEntry(t, phone.store)
	phone.r.Round()
	third := newDevice(t, "tui", gh)
	if res := third.r.Setup(testRepo, testToken); res.OK || res.Code != "repo-has-data" {
		t.Fatalf("starting a new sync over existing data: %+v, want repo-has-data (join instead, R5)", res)
	}
	if third.r.Link("x") != "" {
		t.Fatal("a refused setup left a connection behind")
	}

	pub := newHost()
	pub.public = true
	if res := newDevice(t, "phone", pub).r.Setup(testRepo, testToken); !res.OK || !res.WarnPublic {
		t.Fatalf("public repository: %+v, want ok with a warning", res)
	}
}

func TestATokenTheHostRejectsIsReportedByCode(t *testing.T) {
	gh := newHost()
	d := newDevice(t, "phone", gh)
	if res := d.r.Setup(testRepo, "ghp_anotherMadeUpTokenNotAccepted00"); res.OK || res.Code != "token-rejected" {
		t.Fatalf("setup with a wrong token: %+v", res)
	}
}

func TestRecoveryRecordRestoresAnotherDeviceAndStopKeepsTheDeviceId(t *testing.T) {
	gh, phone, _ := pair(t)
	shiftAndEntry(t, phone.store)
	phone.r.Round()
	rec := phone.r.RecordJSON("triplog://sync", time.Now())
	if !strings.Contains(rec, "local-first-recovery/2") || strings.Contains(rec, testToken) {
		t.Fatalf("record = %q (it must carry the key and never the token)", rec)
	}

	fresh := newDevice(t, "tui", gh)
	if res := fresh.r.Restore([]byte(rec), false); !res.OK {
		t.Fatalf("restore: %+v", res)
	}
	if st := fresh.r.Status(); st.Code != "needs-token" || st.Repo != testRepo {
		t.Fatalf("after a restore: %+v", st)
	}
	if res := fresh.r.UpdateToken(testToken); !res.OK {
		t.Fatalf("token after restore: %+v", res)
	}
	// (setting the token ran the first round, which pulled the phone's rows)
	if st := fresh.r.Round(); st.Code != "ok" || !bytes.Equal(snapshot(t, fresh.store), snapshot(t, phone.store)) {
		t.Fatalf("restored device round: %+v; it should hold what the phone holds", st)
	}
	other := strings.ReplaceAll(rec, fresh.r.Device().Settings().Secret, "BBBBBBBBBBBBBBBBBBBBBB")
	if res := fresh.r.Restore([]byte(other), false); res.OK || res.Code != "record-replaces-connection" {
		t.Fatalf("a different key over a syncing device: %+v", res)
	}
	for _, bad := range []string{`{"schema":"local-first-recovery/9"}`, `x`} {
		if res := fresh.r.Restore([]byte(bad), true); res.OK {
			t.Errorf("record %q accepted", bad)
		}
	}

	id := fresh.r.Status().DeviceID
	fresh.r.Stop()
	if st := fresh.r.Status(); st.Code != "not-set-up" || st.DeviceID != id || id == "" {
		t.Fatalf("after stop: %+v (the device id must stay, so joining again leaves no stray file)", st)
	}
}

func TestRestartKeepsTheDeviceAndItsConnection(t *testing.T) {
	gh := newHost()
	d := newDevice(t, "phone", gh)
	if res := d.r.Setup(testRepo, testToken); !res.OK {
		t.Fatal(res)
	}
	id := d.r.Status().DeviceID
	d.store.Close()
	d.open(t, "phone", gh)
	if st := d.r.Status(); st.DeviceID != id || st.Repo != testRepo || st.Code == "not-set-up" {
		t.Fatalf("after a restart: %+v", st)
	}
	if gh.FileCount() != 1 {
		t.Fatalf("files = %d; a restart must replace the device's own file, not leave a stray one", gh.FileCount())
	}
}

func TestWordsCoverEveryCodeOfTheSpec(t *testing.T) {
	for _, code := range []string{
		"not-set-up", "needs-token", "network", "token-rejected", "rate-limited", "forbidden", "not-found", "host-error", "read-only-token",
		"conflict", "unexpected", "repo-has-data", "own-file-newer", "own-file-damaged", "own-file-malformed", "key-mismatch",
		"own-file-old-key", "own-file-unchecked", "newer-file", "this-device-key", "other-device-key", "keys-differ", "damaged-file",
		"malformed-file", "rollback", "syncing", "ok", "invalid-repo", "invalid-project", "invalid-token", "invalid-link",
		"record-unsupported", "record-invalid", "record-wrong-app", "record-replaces-connection",
	} {
		if _, ok := words[code]; !ok {
			t.Errorf("no words for %q", code)
		}
	}
	if Words("future-code") != `Sync reports "future-code".` {
		t.Error("an unknown code must still say something")
	}
}

func TestLastSyncIsTheLastGoodRoundAndSurvivesARestart(t *testing.T) {
	gh := newHost()
	d := newDevice(t, "phone", gh)
	now := time.Date(2026, 12, 24, 14, 5, 12, 0, time.UTC)
	d.r.Now = func() time.Time { return now }
	if st := d.r.Status(); st.LastSync != "" {
		t.Fatalf("last sync before any round: %q", st.LastSync)
	}
	if res := d.r.Setup(testRepo, testToken); !res.OK {
		t.Fatal(res)
	}
	if st := d.r.Round(); st.Code != "ok" || st.LastSync != "2026-12-24T14:05:12Z" {
		t.Fatalf("after a good round: %+v", st)
	}

	// an offline round does not move it
	d.store.Close()
	dead := newHost()
	dead.Offline = true
	d.open(t, "phone", dead)
	later := now.Add(time.Hour)
	d.r.Now = func() time.Time { return later }
	if st := d.r.Round(); st.Code != "network" || st.LastSync != "2026-12-24T14:05:12Z" {
		t.Fatalf("an offline round: %+v; the last good time must stay", st)
	}
	if st := d.r.Status(); st.LastSync != "2026-12-24T14:05:12Z" {
		t.Fatalf("after a restart the last sync time was forgotten: %+v", st)
	}
}

func TestProgressSaysWhatASlowRoundIsWaitingFor(t *testing.T) {
	gh := newHost()
	d := newDevice(t, "phone", gh)
	if res := d.r.Setup(testRepo, testToken); !res.OK {
		t.Fatal(res)
	}
	if p := d.r.Progress(); p.Busy {
		t.Fatalf("busy before a round: %+v", p)
	}
	gh.SetDelay(400 * time.Millisecond)
	done := make(chan Status)
	go func() { done <- d.r.Round() }()
	time.Sleep(150 * time.Millisecond)
	// the Runner's lock is held by the round: Progress must still answer
	p := d.r.Progress()
	if !p.Busy || p.Requests < 1 || !strings.HasPrefix(p.Waiting, "GET /repos/"+testRepo+"/contents/") || p.Elapsed <= 0 || p.WaitingSince <= 0 {
		t.Fatalf("progress during a slow round: %+v", p)
	}
	st := <-done
	if st.Code != "ok" || st.LastRoundRequests < 1 || st.LastRoundMillis < 300 {
		t.Fatalf("after the round: %+v (it should say it took about 400 ms and made a request)", st)
	}
	if p := d.r.Progress(); p.Busy || p.Waiting != "" {
		t.Fatalf("progress after the round: %+v", p)
	}
}

// An edit, then a restart with no round in between: the device itself knows there is something to publish. This also
// covers the upgrade from reposync-go v0.2.0, which saved no mark of its own: the database's mark is enough.
func TestAnEditThenARestartWithoutSyncingLeavesTheDeviceMarked(t *testing.T) {
	gh, phone, _ := pair(t)
	if phone.r.Device().HasUnpublishedChanges() {
		t.Fatal("marked before the edit")
	}
	shiftAndEntry(t, phone.store)
	phone.store.Close()
	phone.open(t, "phone", gh)
	if !phone.r.Device().HasUnpublishedChanges() || !phone.r.Status().Unpublished {
		t.Fatal("the edit is not marked on the device after a restart")
	}
}

// A read-only runner saves nothing, even with an edit waiting, and still says one is waiting.
func TestAReadOnlyRunnerWritesNothingToTheStorage(t *testing.T) {
	gh, phone, _ := pair(t)
	shiftAndEntry(t, phone.store)
	st := &countingStorage{Storage: phone.secrets}
	r, err := NewReadOnlyRunner(phone.store, st, &http.Client{Transport: gh})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Status().Unpublished || r.Link("x") == "" || r.RecordJSON("x", t0) == "" {
		t.Fatalf("status %+v", r.Status())
	}
	if st.writes != 0 {
		t.Fatalf("%d writes to the storage", st.writes)
	}
}

type countingStorage struct {
	reposync.Storage
	writes int
}

func (c *countingStorage) Set(k, v string) error { c.writes++; return c.Storage.Set(k, v) }
func (c *countingStorage) Remove(k string) error { c.writes++; return c.Storage.Remove(k) }
