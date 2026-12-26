// Tests for `triplog check`: it reports the database it is given or the default one, compares two, refuses a missing
// file without creating it, and refuses more than two. All data is made up.

package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func checkStore(t *testing.T, withShift bool) string {
	t.Helper()
	s, path := testStore(t)
	if withShift {
		if err := s.PutSession(Session{ID: "s-1", StartedAt: t0}); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	return path
}

func TestCheckReportsTheDefaultDatabaseAndComparesTwo(t *testing.T) {
	a, b := checkStore(t, true), checkStore(t, false)
	var out, errOut bytes.Buffer
	if code := runCheck(nil, a, &out, &errOut); code != 0 || !strings.Contains(out.String(), "1 live (0 ended, 1 open)") {
		t.Fatalf("default: code %d, %q, %q", code, out.String(), errOut.String())
	}
	out.Reset()
	if code := runCheck([]string{a, b}, "", &out, &errOut); code != 0 || !strings.Contains(out.String(), "overlap") || !strings.Contains(out.String(), "0 in both, 1 only in the first, 0 only in the second; merged: 1 live") {
		t.Fatalf("two: code %d, %q", code, out.String())
	}
}

func TestCheckRefusesAMissingDatabaseWithoutCreatingItAndMoreThanTwo(t *testing.T) {
	missing := t.TempDir() + "/none.db"
	var out, errOut bytes.Buffer
	if code := runCheck([]string{missing}, "", &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "none.db") {
		t.Fatalf("missing: code %d, %q", code, errOut.String())
	}
	if _, err := os.Stat(missing); err == nil {
		t.Fatal("check created the database")
	}
	if code := runCheck([]string{"a", "b", "c"}, "", &out, &errOut); code != 2 {
		t.Fatalf("three databases: code %d", code)
	}
}
