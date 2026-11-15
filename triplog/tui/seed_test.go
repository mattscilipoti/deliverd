package main

import (
	"io"
	"strings"
	"testing"
)

func TestSeedDev(t *testing.T) {
	ss := newSession(t)
	ss.cur = at(0).AddDate(0, 0, 30) // any day: the data is relative
	if err := seedDev(ss.s, ss.cur, io.Discard); err != nil {
		t.Fatal(err)
	}
	ss.m.reload()
	if ss.m.session == nil || len(ss.m.entries) == 0 {
		t.Fatal("expected an open session with entries")
	}
	ss.press("tab")
	v := ss.m.View()
	if len(ss.m.hist.Rows) != 7 || !strings.Contains(v, "roadie") || !strings.Contains(v, "doordash") {
		t.Errorf("history rows = %d:\n%s", len(ss.m.hist.Rows), v)
	}
	if err := seedDev(ss.s, ss.cur, io.Discard); err == nil {
		t.Error("seeding a non-empty database should fail")
	}
}
