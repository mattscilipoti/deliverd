package main

import (
	"strings"
	"testing"
	"time"
)

func TestAdapterProblem(t *testing.T) {
	good := func(cmd string, _ time.Duration) string {
		if cmd == "ATRV" {
			return "12.4V"
		}
		return "ELM327 v2.2"
	}
	if got := adapterProblem(good, 0); got != "" {
		t.Errorf("healthy adapter reported %q", got)
	}
	stopped := func(string, time.Duration) string { return "STOPPED" }
	if got := adapterProblem(stopped, 0); !strings.Contains(got, "STOPPED") {
		t.Errorf("STOPPED not reported: %q", got)
	}
	// replies one command behind: ATI gets the old answer, ATRV gets the identity
	last := "ELM327 v2.2"
	behind := func(cmd string, _ time.Duration) string {
		r := last
		if cmd == "ATRV" {
			last = "12.4V"
		} else {
			last = "ELM327 v2.2"
		}
		return r
	}
	if got := adapterProblem(behind, 0); got == "" {
		t.Error("replies one command behind were not noticed")
	}
	// the first reply is late, the second try is fine
	n := 0
	late := func(cmd string, _ time.Duration) string {
		n++
		if n == 1 {
			return "(empty)"
		}
		return good(cmd, 0)
	}
	if got := adapterProblem(late, 0); got != "" {
		t.Errorf("a late first reply should be retried: %q", got)
	}
}
