// Tests for resolving the data directory and the paths inside it, and for which mode a build is in.

package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDataDirPrefersTheFlagThenTheEnvironmentThenTheConfigDir(t *testing.T) {
	t.Setenv("TRIPLOG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	t.Setenv("HOME", "/home/u")
	got, err := DataDir("", false)
	if err != nil || filepath.Base(got) != "triplog" || !filepath.IsAbs(got) {
		t.Fatalf("default = %q, %v; want an absolute .../triplog", got, err)
	}
	if want := filepath.Join("/cfg", "deliverd", "triplog"); got != want {
		t.Errorf("default = %q, want %q: with the other deliverd apps", got, want)
	}
	t.Setenv("TRIPLOG_DIR", "/from/env")
	if got, _ := DataDir("", false); got != "/from/env" {
		t.Errorf("environment = %q", got)
	}
	if got, _ := DataDir("/from/flag", false); got != "/from/flag" {
		t.Errorf("flag = %q, want it to win over the environment", got)
	}
	if got, _ := DataDir("/from/flag", true); got != "/from/flag" {
		t.Errorf("an explicit directory is used as given in dev mode too: %q", got)
	}
	if got, _ := DataDir("rel/dir", false); !filepath.IsAbs(got) {
		t.Errorf("a relative flag becomes absolute: %q", got)
	}
}

func TestPathsInsideTheDataDirectory(t *testing.T) {
	if DBPath("/d") != "/d/triplog.db" || ScansDir("/d") != "/d/scanin/scans" {
		t.Errorf("paths: %q %q", DBPath("/d"), ScansDir("/d"))
	}
}

func TestDevDataIsInTheSourceTreeAndNotTheRealDirectory(t *testing.T) {
	t.Setenv("TRIPLOG_DIR", "")
	dev, err := DataDir("", true)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(dev) != "devdata" {
		t.Fatalf("dev data = %q, want .../triplog/devdata", dev)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dev), "go.work")); err != nil {
		t.Errorf("devdata should sit beside go.work in the triplog source tree: %v", err)
	}
	real, _ := DataDir("", false)
	if real == dev {
		t.Error("real and dev data must differ")
	}
}

func TestDevModeDefaultsFromTheBuildAndTheFlagsOverrideIt(t *testing.T) {
	defer func(old string) { release = old }(release)
	for _, c := range []struct {
		release         string
		dev, prod, want bool
	}{
		{"", false, false, true},      // go run, go test: dev
		{"true", false, false, false}, // build.sh binary: real
		{"true", true, false, true},   // -dev on a release build
		{"", false, true, false},      // -prod on a dev build
		{"", true, true, true},        // both: -dev wins, the safe choice
	} {
		release = c.release
		if got := DevMode(c.dev, c.prod); got != c.want {
			t.Errorf("release=%q -dev=%v -prod=%v: dev mode = %v, want %v", c.release, c.dev, c.prod, got, c.want)
		}
	}
}

func TestOldLayoutsAreRefusedWithTheMoveCommandAndNeverMovedByThePrograms(t *testing.T) {
	t.Setenv("TRIPLOG_DIR", "")
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("HOME", cfg)
	old := filepath.Join(cfg, "triplog")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := DataDir("", false)
	if err == nil || !strings.Contains(err.Error(), "mv "+old) {
		t.Fatalf("old data dir: err = %v, want the move command", err)
	}
	if _, e := os.Stat(old); e != nil {
		t.Error("the old directory must be left where it is")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "scans"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := DataDir(dir, false); err == nil || !strings.Contains(err.Error(), "scanin/scans") {
		t.Fatalf("old scans: err = %v", err)
	}
	if err := os.MkdirAll(ScansDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := DataDir(dir, false); err != nil {
		t.Errorf("new layout present: %v", err)
	}
}
