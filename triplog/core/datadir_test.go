// Tests for resolving the data directory and the paths inside it.

package core

import (
	"path/filepath"
	"testing"
)

func TestDataDirPrefersTheFlagThenTheEnvironmentThenTheConfigDir(t *testing.T) {
	t.Setenv("TRIPLOG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	t.Setenv("HOME", "/home/u")
	got, err := DataDir("")
	if err != nil || filepath.Base(got) != "triplog" || !filepath.IsAbs(got) {
		t.Fatalf("default = %q, %v; want an absolute .../triplog", got, err)
	}
	t.Setenv("TRIPLOG_DIR", "/from/env")
	if got, _ := DataDir(""); got != "/from/env" {
		t.Errorf("environment = %q", got)
	}
	if got, _ := DataDir("/from/flag"); got != "/from/flag" {
		t.Errorf("flag = %q, want it to win over the environment", got)
	}
	if got, _ := DataDir("rel/dir"); !filepath.IsAbs(got) {
		t.Errorf("a relative flag becomes absolute: %q", got)
	}
}

func TestPathsInsideTheDataDirectory(t *testing.T) {
	if DBPath("/d") != "/d/triplog.db" || ScansDir("/d") != "/d/scans" {
		t.Errorf("paths: %q %q", DBPath("/d"), ScansDir("/d"))
	}
}

func TestTheDevDirectoryIsBesideTheRealOne(t *testing.T) {
	if got := DevDir("/home/u/.config/triplog"); got != "/home/u/.config/triplog-dev" {
		t.Errorf("DevDir = %q", got)
	}
	if DevDir("/d") == "/d" || ScansDir(DevDir("/d")) == ScansDir("/d") {
		t.Error("the dev directory must be separate, and its scans folder is not the real one (a program passes the real scans on purpose)")
	}
}
