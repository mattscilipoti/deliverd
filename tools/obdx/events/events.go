// Package events is obdx's system log: one JSON line per run of any obdx mode,
// plus install/remove records written by the installers. The obdx binary appends
// to it and the obdx-tui reads it. It describes the tool's own behaviour (what
// ran, when, how it ended), not the vehicle.
package events

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Event kinds.
const (
	KindRun     = "run"
	KindInstall = "install"
	KindRemove  = "remove"
)

// Run results. ok = the run did its job; skipped/no-adapter/no-car = ran but
// nothing to record (normal); connect-failed/error = something went wrong.
const (
	ResultOK            = "ok"
	ResultSkipped       = "skipped"
	ResultNoAdapter     = "no-adapter"
	ResultNoCar         = "no-car"
	ResultConnectFailed = "connect-failed"
	ResultError         = "error"
)

// Triggers.
const (
	TriggerCron   = "cron"
	TriggerWake   = "wake"
	TriggerManual = "manual"
)

// Event is one line of events.jsonl.
type Event struct {
	Time       string `json:"time"`    // RFC3339, local time
	Kind       string `json:"kind"`    // run | install | remove
	Feature    string `json:"feature"` // run: snapshot, startup, odo, probe, ...; install/remove: cron, wake
	Trigger    string `json:"trigger,omitempty"`
	Result     string `json:"result,omitempty"`
	Detail     string `json:"detail,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
	Tries      int    `json:"connect_tries,omitempty"` // BLE connect attempts that were needed
	RSSI       int    `json:"rssi,omitempty"`          // adapter signal strength seen in the scan
	Rows       int    `json:"rows,omitempty"`          // data rows / points this run wrote
	Version    string `json:"version,omitempty"`       // obdx build time
	Legacy     bool   `json:"-"`                       // synthesized from an older log file
}

// T parses the event time (zero if malformed).
func (e Event) T() time.Time {
	t, _ := time.Parse(time.RFC3339, e.Time)
	return t
}

// DefaultDir is where obdx keeps its data.
func DefaultDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "obdx")
}

// DefaultPath is the events file inside DefaultDir.
func DefaultPath() string { return filepath.Join(DefaultDir(), "events.jsonl") }

// Append writes one event as a JSON line, creating the folder if needed.
func Append(path string, e Event) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return err
}

// ReadAll reads every parsable event, oldest first. A missing file is not an error.
func ReadAll(path string) ([]Event, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var e Event
		if json.Unmarshal(sc.Bytes(), &e) == nil && !e.T().IsZero() {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T().Before(out[j].T()) })
	return out, sc.Err()
}
