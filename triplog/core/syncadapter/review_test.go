// Tests for the Runner when things are not all well: another device's unusable file, a round in progress, and a link
// for a different connection. Made-up data only.

package syncadapter

import (
	"net/http"
	"testing"
	"time"

	reposync "github.com/mattscilipoti/local-first-repo-sync/reposync-go"
)

func TestAnEditIsMarkedPublishedWhenAnotherDevicesFileIsUnusable(t *testing.T) {
	gh, phone, tui := pair(t)
	junk := &reposync.Transport{BaseURL: gh.URL(), Repo: testRepo, Token: testToken, Client: &http.Client{}, Clock: reposync.SystemClock{}}
	if _, err := junk.Write("triplog/devices", "0123456789abcdef.bin", []byte("not a snapshot"), "", "junk"); err != nil {
		t.Fatal(err)
	}
	shiftAndEntry(t, tui.store)
	if st := tui.r.Round(); st.State == "ok" || st.Unpublished {
		t.Fatalf("round: %+v; want a problem reported and the edit marked published", st)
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

func TestLinkReplacesOnlyADifferentConnection(t *testing.T) {
	_, phone, tui := pair(t)
	if tui.r.LinkReplaces(phone.r.Link("triplog://sync")) {
		t.Error("the link it joined with replaces nothing")
	}
	if !tui.r.LinkReplaces("triplog://sync#repo=owner/other&secret=BBBBBBBBBBBBBBBBBBBBBB&project=triplog") {
		t.Error("another repository and key would replace the connection")
	}
	if tui.r.LinkReplaces("garbage") {
		t.Error("an unusable link replaces nothing")
	}
	if tui.r.Link("x") != phone.r.Link("x") {
		t.Error("asking changed the connection")
	}
}
