// Tests of the sync rounds through the module's own fake of GitHub (reposynctest), with the real adapter over real
// temporary databases: two devices converge per row, a failed read of the database writes nothing and is reported as
// "unexpected", and a round that only merged writes nothing (R8). The fake cannot show real rate limits, expiring
// tokens or a mobile network: those stay for the hand test on a throwaway private repository. Everything here is made up.
package syncadapter

import (
	"bytes"
	"errors"
	"net/http"
	"testing"
	"time"

	reposync "github.com/mattscilipoti/local-first-repo-sync/reposync-go"
	"github.com/mattscilipoti/local-first-repo-sync/reposync-go/reposynctest"

	"triplog/core"
)

const fakeRepo = "owner/data"

// fakeDevice is a Runner over a fresh database and the shared fake.
func fakeDevice(t *testing.T, program string, host *reposynctest.FakeGitHub) *testDevice {
	t.Helper()
	d := &testDevice{secrets: reposync.NewMemoryStorage(), dbPath: t.TempDir() + "/t.db"}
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
	return d
}

// fakePair sets the phone up and joins the TUI from its link, then clears the request log.
func fakePair(t *testing.T) (host *reposynctest.FakeGitHub, phone, tui *testDevice) {
	t.Helper()
	host = reposynctest.New(fakeRepo)
	phone, tui = fakeDevice(t, "phone", host), fakeDevice(t, "tui", host)
	if res := phone.r.Setup(fakeRepo, reposynctest.Token); !res.OK {
		t.Fatalf("setup: %+v", res)
	}
	if res := tui.r.Join(phone.r.Link("triplog://sync"), reposynctest.Token); !res.OK {
		t.Fatalf("join: %+v", res)
	}
	host.ClearRequests()
	return host, phone, tui
}

func puts(h *reposynctest.FakeGitHub) (n int) {
	for _, r := range h.Requests() {
		if r.Method == http.MethodPut {
			n++
		}
	}
	return n
}

// settle runs rounds until both have published and read: two each is enough for two devices.
func settle(phone, tui *testDevice) {
	for i := 0; i < 2; i++ {
		phone.r.Round()
		tui.r.Round()
	}
}

func TestFakeTwoDevicesEditingTheSameRowsEndTheSameAndTheLastWriterWinsPerRow(t *testing.T) {
	_, phone, tui := fakePair(t)
	sh, e := shiftAndEntry(t, phone.store)
	gone := core.Entry{ID: core.NewID(), SessionID: sh.ID, OccurredAt: t0.Add(2 * time.Minute), Action: "delivery"}
	if err := phone.store.PutEntry(gone); err != nil {
		t.Fatal(err)
	}
	settle(phone, tui)
	if got, _ := tui.store.Entries(sh.ID); len(got) != 2 {
		t.Fatalf("the TUI did not get the phone's rows: %+v", got)
	}

	// The same shift edited on both (the TUI later), one entry deleted on one device, and one entry edited on both.
	time.Sleep(3 * time.Millisecond)
	sh.StartOdometer = ptrF(100)
	if err := phone.store.PutSession(sh); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	sh.StartOdometer = ptrF(200)
	if err := tui.store.PutSession(sh); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	if err := tui.store.DeleteEntry(gone.ID); err != nil {
		t.Fatal(err)
	}
	e.Odometer = ptrF(101) // the phone edits the odometer ...
	if err := phone.store.PutEntry(e); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	e.Odometer, e.Note = nil, ptr("edited on the tui") // ... and the TUI, later, the note (its copy of the row wins whole)
	if err := tui.store.PutEntry(e); err != nil {
		t.Fatal(err)
	}
	settle(phone, tui)

	if !bytes.Equal(snapshot(t, phone.store), snapshot(t, tui.store)) {
		t.Fatal("the two devices did not end the same")
	}
	for name, d := range map[string]*testDevice{"phone": phone, "tui": tui} {
		open, _ := d.store.OpenSessions()
		if len(open) != 1 || open[0].StartOdometer == nil || *open[0].StartOdometer != 200 {
			t.Errorf("%s: the later write of the shift should win: %+v", name, open)
		}
		es, _ := d.store.Entries(sh.ID)
		if len(es) != 1 || es[0].ID != e.ID || es[0].Note == nil || *es[0].Note != "edited on the tui" || es[0].Odometer != nil {
			t.Errorf("%s: the deleted entry is back, or the row is not the TUI's whole later write: %+v", name, es)
		}
	}
}

func ptrF(f float64) *float64 { return &f }

func TestFakeAFailedEncodeWritesNothingIsReportedAsUnexpectedAndTheNextRoundPublishes(t *testing.T) {
	host, phone, tui := fakePair(t)
	shiftAndEntry(t, phone.store) // an edit: the device is marked changed
	fail := true
	phone.r.app.encodeState = func() ([]byte, error) {
		if fail {
			fail = false // once
			return nil, errors.New("database is locked")
		}
		return phone.store.EncodeSyncState()
	}
	st := phone.r.Round()
	if st.Code != "unexpected" || st.Detail == "" {
		t.Fatalf("status after a failed Encode: %+v; want code unexpected with the reason in the detail", st)
	}
	if puts(host) != 0 {
		t.Fatalf("a failed Encode still wrote: %v", host.Requests())
	}
	if !st.Unpublished {
		t.Fatal("the change is no longer pending after a failed round")
	}
	if got := tui.r.Round(); got.Merged != 0 {
		t.Fatalf("the TUI merged something the phone never published: %+v", got)
	}
	st = phone.r.Round() // the next round tries again
	if st.Code != "ok" || st.Unpublished || puts(host) != 1 {
		t.Fatalf("next round: %+v, %d writes; want it published", st, puts(host))
	}
	if got := tui.r.Round(); got.Merged != 2 {
		t.Fatalf("the TUI merged %d rows after the retry, want the shift and the entry", got.Merged)
	}
}

func TestFakeARoundThatOnlyMergedWritesNothing(t *testing.T) { // R8
	host, phone, tui := fakePair(t)
	shiftAndEntry(t, phone.store)
	phone.r.Round() // publishes
	host.ClearRequests()
	if st := tui.r.Round(); st.Merged != 2 || puts(host) != 0 { // merges the phone's file: no write, nothing of its own to send
		t.Fatalf("a merging round: merged %d, %d writes", st.Merged, puts(host))
	}
	host.ClearRequests()
	if st := tui.r.Round(); st.Code != "ok" || puts(host) != 0 { // and the next, idle round
		t.Fatalf("an idle round after a merge: %+v, requests %v", st, host.Requests())
	}
}
