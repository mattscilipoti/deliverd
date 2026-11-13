package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"obdx/events"
)

func sampleDir(t *testing.T) string {
	dir := t.TempDir()
	now := time.Now()
	at := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	for _, e := range []events.Event{
		{Time: at(48 * time.Hour), Kind: events.KindInstall, Feature: "cron"},
		{Time: at(3 * time.Hour), Kind: events.KindRun, Feature: "snapshot", Trigger: events.TriggerCron, Result: events.ResultOK, Rows: 1, Detail: "warm-sample", DurationMS: 20000, Tries: 2, RSSI: -61},
		{Time: at(2 * time.Hour), Kind: events.KindRun, Feature: "snapshot", Trigger: events.TriggerCron, Result: events.ResultConnectFailed, Detail: "discover services: timeout", Tries: 4, RSSI: -89},
		{Time: at(time.Hour), Kind: events.KindRun, Feature: "startup", Trigger: events.TriggerWake, Result: events.ResultSkipped, Detail: "not a cold start"},
	} {
		if err := events.Append(filepath.Join(dir, "events.jsonl"), e); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(dir, "snapshots.jsonl"), []byte(`{"time":"`+at(3*time.Hour)+`","reason":"warm-sample"}`+"\n"), 0o644)
	return dir
}

func key(m tea.Model, k string) tea.Model {
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	return next
}

func TestTabsRender(t *testing.T) {
	m := model{dir: sampleDir(t), days: 7, w: 120, h: 40, run: newRunState("")}
	m.load()
	var cur tea.Model = m
	want := map[string][]string{
		"1": {"Snapshot logger", "via cron", "installed", "connect-failed", "System totals", "Snapshot rows saved", "Signal strength", "avg -89 dBm"},
		"2": {"Runs per day", "Time of day", "Coverage gaps"},
		"3": {"filter: all", "discover services: timeout", "warm-sample", "dBm", "-89"},
		"4": {"Scheduled components", "Data files", "events.jsonl"},
	}
	for k, subs := range want {
		cur = key(cur, k)
		out := cur.View()
		for _, s := range subs {
			if !strings.Contains(out, s) {
				t.Errorf("tab %s missing %q\n%s", k, s, out)
			}
		}
	}
	// filter cycles to "not ok" and keeps non-ok events only
	cur = key(cur, "3")
	cur = key(cur, "f")
	out := cur.View()
	if !strings.Contains(out, "filter: not ok") || strings.Contains(out, "warm-sample") {
		t.Errorf("filter not applied:\n%s", out)
	}
}

func TestEmptyDirDoesNotPanic(t *testing.T) {
	m := model{dir: t.TempDir(), days: 3, w: 100, h: 30, run: newRunState("")}
	m.load()
	var cur tea.Model = m
	for _, k := range []string{"1", "2", "3", "4", "5"} {
		cur = key(cur, k)
		_ = cur.View()
	}
	if !strings.Contains(key(cur, "1").View(), "no runs recorded yet") {
		t.Error("empty overview should say there are no runs")
	}
}

func fakeObdx(t *testing.T, body string) string {
	p := filepath.Join(t.TempDir(), "obdx")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// drive feeds a command's messages back into the model until the run ends.
func drive(t *testing.T, m tea.Model, cmd tea.Cmd) tea.Model {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for cmd != nil {
		done := make(chan tea.Msg, 1)
		go func(c tea.Cmd) { done <- c() }(cmd)
		var msg tea.Msg
		select {
		case msg = <-done:
		case <-deadline:
			t.Fatal("timed out waiting for the run to finish")
		}
		m, cmd = m.Update(msg)
		if _, ok := msg.(runDoneMsg); ok {
			break
		}
	}
	return m
}

func runModel(t *testing.T, obdx string) model {
	m := model{dir: sampleDir(t), days: 7, w: 120, h: 40, run: newRunState(obdx)}
	m.run.flock = "" // no flock in tests
	m.load()
	return m
}

func TestRunTabListsEveryProcess(t *testing.T) {
	m := runModel(t, "")
	out := key(m, "5").View()
	for _, it := range runItems {
		if !strings.Contains(out, it.name) {
			t.Errorf("Run tab missing %q", it.name)
		}
	}
}

func TestRunTabRunsAndStreamsOutput(t *testing.T) {
	m := runModel(t, fakeObdx(t, `echo "hello from obdx"; echo "args: $*"`))
	var cur tea.Model = key(m, "5")
	next, cmd := cur.Update(tea.KeyMsg{Type: tea.KeyEnter})
	cur = drive(t, next, cmd)
	out := cur.View()
	for _, want := range []string{"hello from obdx", "-snapshot -force", "finished OK"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestRunTabSelectsDifferentProcess(t *testing.T) {
	m := runModel(t, fakeObdx(t, `echo "args: $*"`))
	var cur tea.Model = key(m, "5")
	cur = key(cur, "j")
	cur = key(cur, "j")
	cur = key(cur, "j") // 4th item: cold-start as wake would
	next, cmd := cur.Update(tea.KeyMsg{Type: tea.KeyEnter})
	out := drive(t, next, cmd).View()
	if !strings.Contains(out, "-startup -coldonly") {
		t.Errorf("wrong process started:\n%s", out)
	}
}

func TestRunTabReportsFailureAndMissingBinary(t *testing.T) {
	m := runModel(t, fakeObdx(t, `echo boom; exit 3`))
	var cur tea.Model = key(m, "5")
	next, cmd := cur.Update(tea.KeyMsg{Type: tea.KeyEnter})
	out := drive(t, next, cmd).View()
	if !strings.Contains(out, "finished with error") || !strings.Contains(out, "boom") {
		t.Errorf("failure not shown:\n%s", out)
	}
	missing := runModel(t, "")
	cur = key(missing, "5")
	next, cmd = cur.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || !strings.Contains(next.View(), "obdx binary not found") {
		t.Errorf("missing binary not reported:\n%s", next.View())
	}
}

func TestRunTabCancel(t *testing.T) {
	m := runModel(t, fakeObdx(t, `echo started; sleep 30`))
	var cur tea.Model = key(m, "5")
	next, cmd := cur.Update(tea.KeyMsg{Type: tea.KeyEnter})
	cur = next
	first := <-func() chan tea.Msg { c := make(chan tea.Msg, 1); go func() { c <- cmd() }(); return c }()
	cur, cmd = cur.Update(first) // "$ ..." line
	cur, _ = cur.Update(tea.KeyMsg{Type: tea.KeyEsc})
	cur = drive(t, cur, cmd)
	out := cur.View()
	if !strings.Contains(out, "finished with error") || strings.Contains(out, "running:") {
		t.Errorf("cancel not handled:\n%s", out)
	}
	_ = fmt.Sprint()
}

func TestEventsListNewestFirst(t *testing.T) {
	var evs []events.Event
	base := time.Date(2026, 11, 12, 8, 0, 0, 0, time.Local)
	for i, f := range []string{"oldest", "middle", "newest"} {
		evs = append(evs, events.Event{Time: base.Add(time.Duration(i) * time.Hour).Format(time.RFC3339), Kind: events.KindRun, Feature: f, Result: events.ResultOK})
	}
	out := eventsView(evs, 0, 0, 10, 120)
	if !(strings.Index(out, "newest") < strings.Index(out, "middle") && strings.Index(out, "middle") < strings.Index(out, "oldest")) {
		t.Errorf("events must be listed most recent first:\n%s", out)
	}
}

func TestSetupViewListsExperimentLogsNewestFirst(t *testing.T) {
	now := time.Now()
	logs := []events.FileInfo{{Name: "hybrid-b.jsonl", Exists: true, Updated: now}, {Name: "hybrid-a.jsonl", Exists: true, Updated: now.Add(-time.Hour)}}
	out := setupView(nil, events.DataStats{}, events.Summary{Now: now}, "obdx-logs", logs)
	if !strings.Contains(out, "Experiment logs") || strings.Index(out, "hybrid-b") > strings.Index(out, "hybrid-a") {
		t.Errorf("logs section wrong:\n%s", out)
	}
}
