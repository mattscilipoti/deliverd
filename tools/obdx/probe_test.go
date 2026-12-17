package main

import (
	"strings"
	"testing"
	"time"
)

func TestCanMapLeft(t *testing.T) {
	cases := []struct {
		done, total int
		elapsed     time.Duration
		want        time.Duration
	}{
		{0, 128, 0, 0}, // nothing done: no estimate
		{16, 128, 32 * time.Second, 224 * time.Second}, // 2 s a group, 112 to go
		{128, 128, 4 * time.Minute, 0},                 // finished
		{10, 95, 70 * time.Second, 595 * time.Second},  // 7 s an ID, 85 to go
	}
	for _, c := range cases {
		if got := canMapLeft(c.done, c.total, c.elapsed); got != c.want {
			t.Errorf("canMapLeft(%d, %d, %s) = %s, want %s", c.done, c.total, c.elapsed, got, c.want)
		}
	}
}

func TestShortDur(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "0s", 44 * time.Second: "44s", 59 * time.Second: "59s", 90 * time.Second: "2m", 9 * time.Minute: "9m", 9*time.Minute + 20*time.Second: "9m"} {
		if got := shortDur(d); got != want {
			t.Errorf("shortDur(%s) = %q, want %q", d, got, want)
		}
	}
}

// A canmap on a fake bus with two active IDs: the progress lines name both phases, go to the progress func and not into the log,
// and the log still ends as before.
func TestCanMapReportsProgress(t *testing.T) {
	send := func(cmd string, _ time.Duration) string { return "OK" }
	listen := func(d time.Duration) string {
		if d == 1200*time.Millisecond { // phase 1: every group sees one frame
			return "123 01 02\n"
		}
		return "123 01 02\n123 01 03\n"
	}
	var log, prog strings.Builder
	runCanMap(&log, send, listen, 2*time.Second, "test", func(m string) { prog.WriteString(m + "\n") })
	p := prog.String()
	t.Logf("progress lines:\n%s", p)
	for _, want := range []string{"phase 1 of 2, finding the active IDs", "phase 1 of 2, group 8 of 128", "phase 2 of 2, capturing 1 IDs"} {
		if !strings.Contains(p, want) {
			t.Errorf("progress lacks %q:\n%s", want, p)
		}
	}
	if strings.Contains(log.String(), "phase 1 of 2") {
		t.Error("progress lines must not go into the log")
	}
	if !strings.Contains(log.String(), "=== active IDs found (1): 123 ===") {
		t.Errorf("the log lost its list of IDs:\n%s", log.String())
	}
	var quiet strings.Builder
	runCanMap(&quiet, send, listen, 2*time.Second, "test", nil) // nil progress must not panic
}
