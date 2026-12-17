// adaptercheck.go: a quick check, made when a one-shot tool (-probe, -listen, -canmap, ...) has just connected, that the
// adapter answers in step with the commands sent. If another device holds the adapter, or it is in a bad state, its replies
// arrive late or mixed up (STOPPED, the previous command's answer) and a whole run records nothing useful
// (buick-probe-1.log, mazda3-probe-1.log). Better to stop at once and say what to fix.
package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

var voltReply = regexp.MustCompile(`(?i)\b\d{1,2}(\.\d+)?\s*V\b`)

// adapterProblem asks the adapter three things whose answers cannot be confused (its identity, its voltage, its identity
// again) and returns "" when each reply fits its question, or a description of what went wrong. It tries twice, with a pause,
// because the first reply after a connect is sometimes late.
func adapterProblem(send func(string, time.Duration) string, pause time.Duration) string {
	var why string
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			time.Sleep(pause)
		}
		why = adapterProblemOnce(send)
		if why == "" {
			return ""
		}
	}
	return why
}

func adapterProblemOnce(send func(string, time.Duration) string) string {
	type ask struct {
		cmd  string
		want func(string) bool
		what string
	}
	isID := func(r string) bool { return strings.Contains(strings.ToUpper(r), "ELM327") }
	isVolt := func(r string) bool { return voltReply.MatchString(r) }
	for _, a := range []ask{
		{"ATI", isID, "its name (ELM327)"},
		{"ATRV", isVolt, "its voltage"},
		{"ATI", isID, "its name (ELM327)"},
	} {
		r := send(a.cmd, 3*time.Second)
		if !a.want(r) {
			return fmt.Sprintf("asked %s for %s and got %q", a.cmd, a.what, shortReply(r))
		}
	}
	return ""
}

func shortReply(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 60 {
		s = s[:60] + "..."
	}
	return s
}

// adapterAdvice is what the user should do when adapterProblem finds something.
const adapterAdvice = `The adapter is not answering in step with the commands, so this run would record nothing useful. Stopped before it started.
Most likely another device is connected to the adapter, or the adapter is in a bad state. To fix:
  1. Turn Bluetooth off on the phone, and close any other OBD app or obdx on any computer.
  2. Unplug the adapter from the car's OBD port, wait 10 seconds, plug it in again, and wait for its light to settle.
  3. Run the same command again.`
