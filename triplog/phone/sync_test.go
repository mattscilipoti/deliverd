// Tests for the phone's JSON wrapper around the shared sync: before start, the shape of status and results, the storage
// adapter across a restart. The behaviour of the sync itself (links, records, refusals, rounds) is tested in
// triplog/core/syncadapter. Every secret here is made up.

package tripphone

import (
	"encoding/json"
	"strings"
	"testing"
)

type memSecrets map[string]string

func (m memSecrets) Get(k string) string   { return m[k] }
func (m memSecrets) Set(k, v string) error { m[k] = v; return nil }
func (m memSecrets) Remove(k string) error { delete(m, k); return nil }

func TestSyncBeforeStartSaysNotStartedInsteadOfPanicking(t *testing.T) {
	startMu.Lock()
	saved := theRunner
	theRunner = nil
	startMu.Unlock()
	defer func() { startMu.Lock(); theRunner = saved; startMu.Unlock() }()

	var st struct {
		Code    string
		Started bool
		Names   []string
	}
	if err := json.Unmarshal([]byte(SyncStatusJSON()), &st); err != nil || st.Code != "not-started" || st.Started || st.Names == nil {
		t.Fatalf("status = %+v, %v", st, err)
	}
	for name, got := range map[string]string{
		"setup": SyncSetup("owner/name", "x"), "join": SyncJoin("l", "t", false), "token": SyncUpdateToken("t"), "restore": RestoreFromRecordJSON("{}", false),
	} {
		if got != notStarted {
			t.Errorf("%s before start = %s", name, got)
		}
	}
	if SyncLink("x") != "" || RecoveryRecordJSON() != "" || SyncSnapshotBytes() != -1 {
		t.Error("link, record or size answered before start")
	}
	SyncStop() // nothing to stop, and no panic
}

func TestSyncStatusJSONShapeAndKeysAcrossARestart(t *testing.T) {
	secrets := memSecrets{}
	dir := t.TempDir()
	r, st, err := startRunner(dir+"/triplog.db", secrets, "")
	if err != nil {
		t.Fatal(err)
	}
	if joined, err := r.Device().JoinFromLink("triplog://sync#repo=owner%2Fdata&project=triplog&secret=AAAAAAAAAAAAAAAAAAAAAA", false); !joined || err != nil {
		t.Fatal("link refused")
	}
	id := r.Device().DeviceID
	st.Close()

	r2, st2, err := startRunner(dir+"/triplog.db", secrets, "")
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if r2.Device().DeviceID != id || r2.Device().Settings() == nil {
		t.Fatal("a restart forgot the device id or the connection")
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(js(r2.Status())), &out); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"state", "code", "names", "canReplace", "detail", "retryAt", "repo", "project", "deviceId", "merged", "unpublished", "started"} {
		if _, ok := out[k]; !ok {
			t.Errorf("status JSON lacks %q (the Kotlin side reads it): %v", k, out)
		}
	}
	if out["code"] != "needs-token" || out["repo"] != "owner/data" || out["started"] != true {
		t.Fatalf("status = %v", out)
	}
}

func TestSyncJoinRefusesAnotherKeyUntilReplaceIsChosen(t *testing.T) {
	r, st, err := startRunner(t.TempDir()+"/triplog.db", memSecrets{}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	link := func(secret string) string {
		return "triplog://sync#repo=owner%2Fdata&project=triplog&secret=" + secret
	}
	if joined, err := r.Device().JoinFromLink(link("AAAAAAAAAAAAAAAAAAAAAA"), false); !joined || err != nil {
		t.Fatal("link refused")
	}
	startMu.Lock()
	saved := theRunner
	theRunner = r
	startMu.Unlock()
	defer func() { startMu.Lock(); theRunner = saved; startMu.Unlock() }()

	// an empty token is refused before any request, so nothing here reaches the network
	if got := SyncJoin(link("BBBBBBBBBBBBBBBBBBBBBB"), "", false); !strings.Contains(got, `"code":"link-replaces-connection"`) {
		t.Fatalf("join = %s", got)
	}
	if r.Device().Settings().Secret != "AAAAAAAAAAAAAAAAAAAAAA" {
		t.Fatal("asking changed the key")
	}
	if got := SyncJoin(link("BBBBBBBBBBBBBBBBBBBBBB"), "", true); !strings.Contains(got, `"code":"invalid-token"`) {
		t.Fatalf("join with replace = %s", got)
	}
	if r.Device().Settings().Secret != "BBBBBBBBBBBBBBBBBBBBBB" {
		t.Fatal("replace did not take the link's key")
	}
}
