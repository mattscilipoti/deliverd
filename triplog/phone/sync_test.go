// Tests for the phone's sync API that need no network: before start, bad input, links, the recovery record and the
// shape of the status. The rounds themselves (two devices through GitHub) are not tested here: the module's fake
// GitHub is a test file inside reposync-go and cannot be imported (see the README's "Not tested").
// Every record and secret here is made up.

package tripphone

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

type memSecrets map[string]string

func (m memSecrets) Get(k string) string   { return m[k] }
func (m memSecrets) Set(k, v string) error { m[k] = v; return nil }
func (m memSecrets) Remove(k string) error { delete(m, k); return nil }

func started(t *testing.T) (*syncer, memSecrets) {
	t.Helper()
	m := memSecrets{}
	y := &syncer{}
	if err := y.start(t.TempDir()+"/triplog.db", m); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { y.store.Close() })
	return y, m
}

func code(t *testing.T, j string) (bool, string) {
	t.Helper()
	var r result
	if err := json.Unmarshal([]byte(j), &r); err != nil {
		t.Fatalf("%q: %v", j, err)
	}
	return r.OK, r.Code
}

func TestSyncBeforeStartIsUnavailableNotAPanic(t *testing.T) {
	y := &syncer{}
	var st statusJSON
	if err := json.Unmarshal([]byte(y.status(0)), &st); err != nil || st.Code != "not-started" || st.Started || st.Names == nil {
		t.Fatalf("status = %+v, %v", st, err)
	}
}

func TestSyncStartedButNotSetUp(t *testing.T) {
	y, _ := started(t)
	var st statusJSON
	json.Unmarshal([]byte(y.status(0)), &st)
	if st.State != "not-set-up" || st.Code != "not-set-up" || !st.Started || st.Repo != "" {
		t.Fatalf("status = %+v", st)
	}
	if y.dev.SyncLink("triplog://sync") != "" {
		t.Error("a link before set up")
	}
	// a round with nothing set up does nothing and does not fail
	y.round()
}

func TestSyncSetupRefusesBadInputBeforeAnyNetworkCall(t *testing.T) {
	y, _ := started(t)
	y.dev.BaseURL = "http://127.0.0.1:1" // nothing listens: a call that reached the network would be code "network"
	for _, c := range []struct{ repo, token, want string }{
		{"not a repo", "ghp_" + strings.Repeat("a", 30), "invalid-repo"},
		{"owner/name", "short", "invalid-token"},
	} {
		if ok, got := code(t, y.setup(c.repo, c.token)); ok || got != c.want {
			t.Errorf("setup(%q, %q) = %v %q, want %q", c.repo, "<token>", ok, got, c.want)
		}
	}
}

func TestSyncJoinFromLinkNeedsAValidLink(t *testing.T) {
	y, _ := started(t)
	if got := resultOf(nil); !strings.Contains(got, `"ok":true`) {
		t.Fatal(got)
	}
	if y.dev.JoinFromLink("triplog://sync#repo=nope&secret=short") {
		t.Fatal("a bad link was accepted")
	}
	if !y.dev.JoinFromLink("triplog://sync#repo=owner%2Fdata&project=triplog&secret=AAAAAAAAAAAAAAAAAAAAAA") {
		t.Fatal("a good link was refused")
	}
	var st statusJSON
	json.Unmarshal([]byte(y.status(0)), &st)
	if st.Code != "needs-token" || st.Repo != "owner/data" || st.Project != "triplog" {
		t.Fatalf("status = %+v; a joined device with no token needs one", st)
	}
}

func TestSyncRecoveryRecordRestoresOnAnotherDeviceAndKeepsTheSecretOutOfStatus(t *testing.T) {
	a, _ := started(t)
	if rec := RecoveryRecordJSON(); rec != "" && theSyncer.dev == nil {
		t.Fatal("a record before start")
	}
	a.dev.JoinFromLink("triplog://sync#repo=owner%2Fdata&project=triplog&secret=AAAAAAAAAAAAAAAAAAAAAA")
	rec := a.dev.BuildRecoveryRecord("triplog://sync", time.Now())
	if rec == nil {
		t.Fatal("no record")
	}
	raw := string(rec.JSON())

	b, bSecrets := started(t)
	if ok, c := code(t, resultOf(b.dev.JoinFromRecord([]byte(raw), false))); !ok {
		t.Fatalf("restore: %s", c)
	}
	var st statusJSON
	json.Unmarshal([]byte(b.status(0)), &st)
	if st.Code != "needs-token" || st.Repo != "owner/data" {
		t.Fatalf("after a restore status = %+v", st)
	}
	if strings.Contains(b.status(0), "AAAAAAAAAAAAAAAAAAAAAA") {
		t.Fatal("the secret is in the status")
	}
	// restoring a different record over a device that syncs needs the owner's confirmation
	other := strings.ReplaceAll(raw, "AAAAAAAAAAAAAAAAAAAAAA", "BBBBBBBBBBBBBBBBBBBBBB")
	if ok, c := code(t, resultOf(b.dev.JoinFromRecord([]byte(other), false))); ok || c != "record-replaces-connection" {
		t.Fatalf("restore over another key: %v %q", ok, c)
	}
	if ok, _ := code(t, resultOf(b.dev.JoinFromRecord([]byte(other), true))); !ok {
		t.Fatal("restore with replace was refused")
	}
	// the connection is kept in the secret store (this is what survives a restart), the device id too
	if bSecrets["triplog:device-id"] == "" || !strings.Contains(bSecrets["triplog:sync-connection"], "BBBBBBBBBBBBBBBBBBBBBB") {
		t.Fatalf("secret store = %v", keys(bSecrets))
	}
	for _, bad := range []string{`{"schema":"local-first-recovery/9"}`, `{"schema":"local-first-recovery/2","app":"picr"}`, `x`} {
		if ok, _ := code(t, resultOf(b.dev.JoinFromRecord([]byte(bad), true))); ok {
			t.Errorf("record %q was accepted", bad)
		}
	}
}

func keys(m memSecrets) []string {
	var k []string
	for x := range m {
		k = append(k, x)
	}
	return k
}

func TestSyncStopForgetsTheConnectionButKeepsTheDeviceId(t *testing.T) {
	y, secrets := started(t)
	y.dev.JoinFromLink("triplog://sync#repo=owner%2Fdata&project=triplog&secret=AAAAAAAAAAAAAAAAAAAAAA")
	id := secrets["triplog:device-id"]
	y.dev.Disconnect()
	if secrets["triplog:sync-connection"] != "" || secrets["triplog:device-id"] != id || id == "" {
		t.Fatalf("after stop: %v", keys(secrets))
	}
}

func TestSyncStartKeepsTheDeviceIdAcrossRestarts(t *testing.T) {
	m := memSecrets{}
	dir := t.TempDir()
	y1 := &syncer{}
	if err := y1.start(dir+"/triplog.db", m); err != nil {
		t.Fatal(err)
	}
	y1.dev.JoinFromLink("triplog://sync#repo=owner%2Fdata&project=triplog&secret=AAAAAAAAAAAAAAAAAAAAAA")
	id := y1.dev.DeviceID
	y1.store.Close()
	y2 := &syncer{}
	if err := y2.start(dir+"/triplog.db", m); err != nil {
		t.Fatal(err)
	}
	defer y2.store.Close()
	if y2.dev.DeviceID != id || y2.dev.Settings() == nil || y2.dev.Settings().Repo != "owner/data" {
		t.Fatalf("a restart forgot the device or its connection")
	}
}

func TestSyncSnapshotBytes(t *testing.T) {
	if SyncSnapshotBytes() != -1 && theSyncer.adapter == nil {
		t.Fatal("before start the size is unknown (-1)")
	}
	y, _ := started(t)
	if n := len(mustBytes(t, y)); n < 40 {
		t.Fatalf("an empty snapshot is %d bytes", n)
	}
}

func mustBytes(t *testing.T, y *syncer) []byte {
	b, err := y.store.EncodeSyncState()
	if err != nil {
		t.Fatal(err)
	}
	return b
}
