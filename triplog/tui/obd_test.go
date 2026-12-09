// Tests for reading obdx's output and for finding the obdx executable.

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestParseObdxOutput(t *testing.T) {
	tests := []struct {
		name string
		out  string
		want float64
		ok   bool
	}{
		{"reading", "Connecting to X (try 1) ...\nOK\nodometer: 261324 mi (about 420560 km) from 5 frames at 2026-11-07T23:10:11-05:00\nlog written to x\n", 261324, true},
		{"no frames", "OK\nno 611 frames seen (ignition on? adapter connected?)\nlog written to x\n", 0, false},
		{"empty", "", 0, false},
	}
	for _, tt := range tests {
		got, err := parseObdxOutput(tt.out)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("%s: %v, %v", tt.name, got, err)
		}
	}
}

func fakeObdx(t *testing.T, script string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "obdx")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestObdxReaderRunsTheProgram(t *testing.T) {
	ok := fakeObdx(t, `[ "$1" = "-odo" ] || exit 2
echo "odometer: 1234 mi (about 1986 km) from 3 frames at now"`)
	if v, err := ObdxReader(ok)(context.Background()); err != nil || v != 1234 {
		t.Errorf("got %v, %v", v, err)
	}
	bad := fakeObdx(t, `echo "no 611 frames seen (ignition on? adapter connected?)"`)
	if _, err := ObdxReader(bad)(context.Background()); err == nil {
		t.Error("expected an error")
	}
	fails := fakeObdx(t, `echo "connect: no adapter"; exit 1`)
	if _, err := ObdxReader(fails)(context.Background()); err == nil || err.Error() != "connect: no adapter" {
		t.Errorf("err = %v", err)
	}
}

func TestFindObdx(t *testing.T) {
	dir := t.TempDir()
	if got := findObdx("off", dir); got != "" {
		t.Errorf("off = %q", got)
	}
	if got := findObdx("/x/obdx", dir); got != "/x/obdx" {
		t.Errorf("explicit = %q", got)
	}
	t.Setenv("PATH", t.TempDir()) // none on PATH
	if got := findObdx("", dir); got != "" {
		t.Errorf("none = %q", got)
	}
	p := filepath.Join(dir, "obdx-linux-amd64")
	os.WriteFile(p, []byte("x"), 0o755)
	if got := findObdx("", dir); got != p {
		t.Errorf("beside exe = %q", got)
	}
}
