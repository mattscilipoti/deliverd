// Tests for the Runner when things are not all well: another device's unusable file, a round in progress, and a link
// for a different connection. Made-up data only.

package syncadapter

import (
	"testing"
	"time"
)

func TestAnEditIsMarkedPublishedWhenAnotherDevicesFileIsUnusable(t *testing.T) {
	gh, phone, tui := pair(t)
	gh.Put("triplog/devices", "0123456789abcdef.bin", []byte("not a snapshot"))
	shiftAndEntry(t, tui.store)
	if st := tui.r.Round(); st.State == "ok" || st.Unpublished {
		t.Fatalf("round: %+v; want a problem reported and the edit marked published", st)
	}
	if tui.r.Device().HasUnpublishedChanges() {
		t.Fatal("the device still counts the written edit as unpublished")
	}
	if d, _ := tui.store.SyncDirty(); d != "" {
		t.Fatal("the database's mark was not cleared")
	}
	writes := gh.Writes()
	tui.r.Round()
	if gh.Writes() != writes {
		t.Fatal("the same history was published again")
	}
	if st := phone.r.Round(); st.Merged != 2 {
		t.Fatalf("the phone got %d rows, want 2", st.Merged)
	}
}

func TestStatusAndLinkDoNotWaitForARunningRound(t *testing.T) {
	gh, phone, _ := pair(t)
	link := phone.r.Link("triplog://sync")
	gh.SetDelay(time.Second)
	done := make(chan Status)
	go func() { done <- phone.r.Round() }()
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	st, during := phone.r.Status(), phone.r.Link("triplog://sync")
	phone.r.SnapshotBytes()
	if waited := time.Since(start); waited > 500*time.Millisecond {
		t.Fatalf("waited %v for the round", waited)
	}
	if st.Repo != testRepo || during != link {
		t.Fatalf("during a round: %+v, link kept: %v", st, during == link)
	}
	<-done
}

func TestALinkForAnotherKeyChangesNothingUntilConfirmed(t *testing.T) {
	_, phone, tui := pair(t)
	if res := tui.r.Join(phone.r.Link("triplog://sync"), testToken, false); !res.OK {
		t.Fatalf("the link it joined with replaces nothing: %+v", res)
	}
	if res := tui.r.Join("garbage", testToken, false); res.OK || res.Code != "invalid-link" {
		t.Fatalf("an unusable link: %+v", res)
	}
	before := *tui.r.Device().Settings()
	other := "triplog://sync#repo=owner/data&secret=BBBBBBBBBBBBBBBBBBBBBB&project=triplog"
	if res := tui.r.Join(other, testToken, false); res.OK || res.Code != "link-replaces-connection" {
		t.Fatalf("another key: %+v", res)
	}
	if *tui.r.Device().Settings() != before {
		t.Fatal("asking changed the connection")
	}
	tui.r.Join(other, testToken, true)
	if tui.r.Device().Settings().Secret != "BBBBBBBBBBBBBBBBBBBBBB" {
		t.Fatal("a confirmed join did not replace the key")
	}
}
