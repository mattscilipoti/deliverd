// Tests for the first-run setup: finding what is missing, asking, and never creating things unasked.

package core

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMissingItemsAreOnlyThoseThatDoNotExist(t *testing.T) {
	dir := t.TempDir()
	have := filepath.Join(dir, "have")
	if err := os.Mkdir(have, 0o755); err != nil {
		t.Fatal(err)
	}
	got := MissingItems([]SetupItem{{have, "directory", "x"}, {filepath.Join(dir, "gone"), "directory", "y"}, {filepath.Join(dir, "gone.db"), "database", "z"}})
	if len(got) != 2 || got[0].Why != "y" || got[1].Kind != "database" {
		t.Errorf("missing = %+v", got)
	}
	if len(MissingItems(nil)) != 0 {
		t.Error("nothing is missing from nothing")
	}
}

func TestConfirmSetupAsksAndOnlyAYesCreatesThings(t *testing.T) {
	missing := []SetupItem{{"/d", "directory", "holds everything"}, {"/d/triplog.db", "database", "the trip log"}}
	for _, c := range []struct {
		answer string
		want   bool
	}{{"y\n", true}, {"YES\n", true}, {"n\n", false}, {"\n", false}, {"maybe\n", false}, {"", false}} {
		var out bytes.Buffer
		got, err := ConfirmSetup(strings.NewReader(c.answer), &out, "triplog", missing, false, true)
		if err != nil || got != c.want {
			t.Errorf("answer %q: got %v, %v; want %v", c.answer, got, err, c.want)
		}
		for _, want := range []string{"triplog needs to create", "/d  (holds everything)", "/d/triplog.db", "Create them? [y/N]"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("answer %q: the prompt is missing %q:\n%s", c.answer, want, out.String())
			}
		}
	}
}

func TestConfirmSetupRefusesWhenItCannotAskAndSkipsAskingWithYes(t *testing.T) {
	missing := []SetupItem{{"/d", "directory", "x"}}
	var out bytes.Buffer
	if ok, err := ConfirmSetup(strings.NewReader("y\n"), &out, "scanin", missing, false, false); ok || err == nil || !strings.Contains(err.Error(), "-yes") {
		t.Errorf("without a terminal it must refuse and say how to proceed: %v, %v", ok, err)
	}
	out.Reset()
	if ok, err := ConfirmSetup(strings.NewReader(""), &out, "scanin", missing, true, false); !ok || err != nil || strings.Contains(out.String(), "[y/N]") {
		t.Errorf("-yes: %v, %v\n%s", ok, err, out.String())
	}
	out.Reset()
	if ok, err := ConfirmSetup(strings.NewReader(""), &out, "scanin", nil, false, false); !ok || err != nil || out.Len() != 0 {
		t.Errorf("nothing missing must be silent and fine: %v, %v, %q", ok, err, out.String())
	}
}

func TestCreateItemsMakesDirectoriesAndLeavesTheDatabaseToBeOpened(t *testing.T) {
	d := filepath.Join(t.TempDir(), "a", "b")
	db := filepath.Join(d, "triplog.db")
	if err := CreateItems([]SetupItem{{d, "directory", "x"}, {db, "database", "y"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(d); err != nil {
		t.Error("the directory was not created")
	}
	if _, err := os.Stat(db); err == nil {
		t.Error("a database file must be created by opening it, not by setup")
	}
}

func TestIsTerminalIsFalseForFilesPipesAndDevNull(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	file, err := os.Create(filepath.Join(t.TempDir(), "f"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	for name, f := range map[string]*os.File{"/dev/null": null, "a file": file, "a pipe": r} {
		if IsTerminal(f) {
			t.Errorf("%s was taken for a terminal", name)
		}
	}
}
