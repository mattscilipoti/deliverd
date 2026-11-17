// instrument.go: records one events.jsonl line per obdx run (feature, trigger,
// result, duration, connect tries, signal strength) so the obdx-tui can show how
// the tool itself is behaving. Every exit path calls runFinish, including the
// os.Exit ones, which skip deferred calls.
package main

import (
	"time"

	"obdx/events"
)

// buildTime is stamped in by build.sh (-X main.buildTime=...).
var buildTime string

var run struct {
	start          time.Time
	feature, trig  string
	path           string
	tries, rssi    int
	rows           int
	result, detail string
	via            bool // the run borrowed the adapter from the recorder instead of connecting
	done           bool
}

// runInit starts tracking. path "off" disables recording.
func runInit(feature, trigger, path string) {
	run.start, run.feature, run.path = time.Now(), feature, path
	switch trigger {
	case events.TriggerCron, events.TriggerWake, events.TriggerService:
		run.trig = trigger
	default:
		run.trig = events.TriggerManual
	}
}

// setOutcome records how the run ended; runFinish writes it. The last call wins.
func setOutcome(result, detail string, rows int) {
	run.result, run.detail, run.rows = result, detail, rows
}

// runFail records a failure outcome and writes the event now (for exit paths).
func runFail(result, detail string) {
	if run.done {
		return
	}
	setOutcome(result, detail, 0)
	runFinish()
}

// runFinish writes the event once. A run with no recorded outcome counts as ok.
func runFinish() {
	if run.done || run.feature == "" {
		return
	}
	run.done = true
	if run.path == "off" {
		return
	}
	res := run.result
	if res == "" {
		res = events.ResultOK
	}
	_ = events.Append(run.path, events.Event{
		Time:       run.start.Format(time.RFC3339),
		Kind:       events.KindRun,
		Feature:    run.feature,
		Trigger:    run.trig,
		Result:     res,
		Detail:     runDetail(run.detail, run.via),
		DurationMS: time.Since(run.start).Milliseconds(),
		Tries:      run.tries,
		RSSI:       run.rssi,
		Rows:       run.rows,
		Version:    buildTime,
	})
}

// runDetail adds "via the recorder" to a run's detail when it went through the control socket, so the
// system log tells those runs from direct ones.
func runDetail(detail string, via bool) string {
	switch {
	case !via:
		return detail
	case detail == "":
		return "via the recorder"
	}
	return "via the recorder; " + detail
}
