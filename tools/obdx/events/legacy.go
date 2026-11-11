package events

import (
	"bufio"
	"os"
	"regexp"
	"strings"
	"time"
)

var cronLine = regexp.MustCompile(`^(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d) (.*)$`)

// ParseCronLog turns lines of the older cron.log into synthetic run events, so
// history from before events.jsonl existed still shows up. Lines look like
// "2026-11-09 12:40:16 snapshot written: warm-sample -> /path" or
// "... snapshot skipped (no rule matched)" or "... error: ...".
func ParseCronLog(path string) []Event {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Event
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		m := cronLine.FindStringSubmatch(sc.Text())
		if m == nil {
			continue
		}
		t, err := time.ParseInLocation("2006-01-02 15:04:05", m[1], time.Local)
		if err != nil {
			continue
		}
		e := Event{Time: t.Format(time.RFC3339), Kind: KindRun, Feature: "snapshot", Trigger: TriggerCron, Legacy: true}
		msg := m[2]
		switch {
		case strings.HasPrefix(msg, "snapshot written:"):
			e.Result, e.Rows = ResultOK, 1
			e.Detail = strings.TrimSpace(strings.SplitN(strings.TrimPrefix(msg, "snapshot written:"), "->", 2)[0])
			if e.Detail == "forced" {
				e.Trigger = TriggerManual
			}
		case strings.HasPrefix(msg, "snapshot skipped"):
			e.Result = ResultSkipped
		case strings.Contains(msg, "giving up"):
			e.Result = ResultConnectFailed
		case strings.Contains(msg, "error:"):
			e.Result, e.Detail = ResultError, msg
		default:
			continue // per-try connect noise and other lines
		}
		out = append(out, e)
	}
	return out
}

// Merged returns events.jsonl plus legacy cron.log events that happened before
// the first real event (so nothing is counted twice once both exist).
func Merged(dir string) ([]Event, error) {
	real, err := ReadAll(DefaultPathIn(dir))
	if err != nil {
		return nil, err
	}
	legacy := ParseCronLog(dir + "/cron.log")
	var first time.Time
	for _, e := range real {
		if e.Kind == KindRun {
			first = e.T()
			break
		}
	}
	all := real
	for _, e := range legacy {
		if first.IsZero() || e.T().Before(first) {
			all = append(all, e)
		}
	}
	sortEvents(all)
	return all, nil
}

// DefaultPathIn is the events file inside a given data directory.
func DefaultPathIn(dir string) string { return dir + "/events.jsonl" }

func sortEvents(es []Event) {
	for i := 1; i < len(es); i++ { // insertion sort: lists are small and nearly sorted
		for j := i; j > 0 && es[j].T().Before(es[j-1].T()); j-- {
			es[j], es[j-1] = es[j-1], es[j]
		}
	}
}
