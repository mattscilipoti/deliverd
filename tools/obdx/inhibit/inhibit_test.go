package inhibit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fake puts a stand-in systemd-inhibit first on PATH. It records its arguments, then runs the
// command it was given (the last argument), as the real one does.
func fake(t *testing.T, body string) (argsFile string) {
	t.Helper()
	dir := t.TempDir()
	argsFile = filepath.Join(dir, "args")
	script := "#!/bin/sh\necho \"$@\" > " + argsFile + "\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "systemd-inhibit"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return argsFile
}

func TestTakeHoldsUntilRelease(t *testing.T) {
	args := fake(t, `for last; do :; done; exec "$last"`)
	l, err := Take("recording a drive")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(args)
	for _, want := range []string{"--what=sleep:idle", "--mode=block", "--why=recording a drive"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("arguments %q lack %q", got, want)
		}
	}
	select {
	case <-l.gone:
		t.Fatal("the lock process ended before Release")
	default:
	}
	l.Release()
	l.Release() // twice is fine
	select {
	case <-l.gone:
	case <-time.After(3 * time.Second):
		t.Error("the lock process kept running after Release")
	}
}

func TestTakeReportsARefusal(t *testing.T) {
	fake(t, `echo "Failed to inhibit: Access denied" >&2; exit 1`)
	if l, err := Take("x"); err == nil {
		l.Release()
		t.Error("a systemd-inhibit that exits at once must be an error")
	}
}

func TestTakeWithoutSystemdInhibit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if Available() {
		t.Error("Available with an empty PATH")
	}
	if _, err := Take("x"); err == nil {
		t.Error("want an error")
	}
}
