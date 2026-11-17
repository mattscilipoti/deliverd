package events

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func ts(base time.Time, d time.Duration) string { return base.Add(d).Format(time.RFC3339) }

func TestAppendReadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "events.jsonl")
	now := time.Now()
	if err := Append(p, Event{Time: ts(now, 0), Kind: KindRun, Feature: "odo", Result: ResultOK}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(p, append(mustRead(t, p), []byte("not json\n")...), 0o644)
	got, err := ReadAll(p)
	if err != nil || len(got) != 1 || got[0].Feature != "odo" {
		t.Fatalf("got %v %v", got, err)
	}
	if got, _ := ReadAll(filepath.Join(t.TempDir(), "missing")); got != nil {
		t.Fatal("missing file should read as empty")
	}
}

func mustRead(t *testing.T, p string) []byte {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseCronLog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cron.log")
	os.WriteFile(p, []byte(`2026-11-09 11:20:16 snapshot skipped (no rule matched)
2026-11-09 11:38:54 snapshot written: forced -> /x
2026-11-09 12:40:16 snapshot written: daily-warm -> /x
2026-11-09 13:00:00 error: connect: boom
2026-11-09 13:10:00 connect try 1/4 failed: x
garbage
`), 0o644)
	got := ParseCronLog(p)
	if len(got) != 4 {
		t.Fatalf("want 4 events, got %d: %v", len(got), got)
	}
	if got[0].Result != ResultSkipped || got[1].Trigger != TriggerManual || got[2].Detail != "daily-warm" || got[3].Result != ResultError {
		t.Fatalf("bad parse: %+v", got)
	}
}

func TestMergedAvoidsDoubleCounting(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "cron.log"), []byte("2026-11-09 10:00:00 snapshot skipped (no rule matched)\n2026-11-11 10:00:00 snapshot skipped (no rule matched)\n"), 0o644)
	first := time.Date(2026, 11, 10, 9, 0, 0, 0, time.Local)
	Append(DefaultPathIn(dir), Event{Time: first.Format(time.RFC3339), Kind: KindRun, Feature: "snapshot", Trigger: TriggerCron, Result: ResultSkipped})
	all, _ := Merged(dir)
	if len(all) != 2 { // the 11-09 legacy line plus the real event; the 11-11 legacy line is a duplicate era
		t.Fatalf("got %d: %+v", len(all), all)
	}
}

func TestSummarize(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.Local)
	at := func(h int) string { return time.Date(2026, 11, 12, h, 0, 0, 0, time.Local).Format(time.RFC3339) }
	evs := []Event{
		{Time: at(1), Kind: KindInstall, Feature: "cron"},
		{Time: at(2), Kind: KindRun, Feature: "snapshot", Trigger: TriggerCron, Result: ResultNoAdapter, DurationMS: 8000},
		{Time: at(3), Kind: KindRun, Feature: "snapshot", Trigger: TriggerCron, Result: ResultOK, Rows: 1, Tries: 2, DurationMS: 20000, RSSI: -60},
		{Time: at(9), Kind: KindRun, Feature: "snapshot", Trigger: TriggerCron, Result: ResultConnectFailed, Tries: 4, RSSI: -88},
		{Time: at(10), Kind: KindRun, Feature: "startup", Trigger: TriggerWake, Result: ResultOK, Rows: 12, Tries: 1},
	}
	s := Summarize(evs, now, 3)
	if s.TotalRuns != 4 || len(s.Days) != 3 || s.Days[2].Runs != 4 {
		t.Fatalf("totals wrong: %+v", s)
	}
	var cron *FeatureRow
	for i := range s.Rows {
		if s.Rows[i].Name == "via cron" {
			cron = &s.Rows[i]
		}
	}
	if cron == nil || cron.Runs != 3 || cron.Counts[ResultOK] != 1 || cron.Fails() != 1 || cron.AdoptedFrom != "install" || cron.Retries != 4 {
		t.Fatalf("cron row wrong: %+v", cron)
	}
	if s.LongestGap.Dur() != 6*time.Hour || s.FirstTryN != 3 || s.TotalRetries != 4 {
		t.Fatalf("gap/tries wrong: gap=%v firstTryN=%d retries=%d", s.LongestGap.Dur(), s.FirstTryN, s.TotalRetries)
	}
	if s.FoundN != 4 || int(s.FoundPct+0.5) != 75 {
		t.Fatalf("found pct wrong: %d %.1f", s.FoundN, s.FoundPct)
	}
	if s.RSSIConnectedN != 1 || s.RSSIConnected != -60 || s.RSSIFailedN != 1 || s.RSSIFailed != -88 {
		t.Fatalf("rssi wrong: %v/%d %v/%d", s.RSSIConnected, s.RSSIConnectedN, s.RSSIFailed, s.RSSIFailedN)
	}
	if s.Hours[2] != 0 || s.HoursAll[2] != 1 || s.Hours[3] != 1 {
		t.Fatalf("hour buckets wrong")
	}
}

func TestRecorderServiceRunsAreCountedSeparately(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	at := func(h int) string { return now.Add(-time.Duration(h) * time.Hour).Format(time.RFC3339) }
	evs := []Event{
		{Time: at(30), Kind: KindInstall, Feature: "recorder"},
		{Time: at(20), Kind: KindRun, Feature: "record", Trigger: TriggerService, Result: ResultOK, Detail: "3 sessions", DurationMS: 3600000},
		{Time: at(5), Kind: KindRun, Feature: "record", Trigger: TriggerManual, Result: ResultOK},
	}
	s := Summarize(evs, now, 3)
	rows := map[string]FeatureRow{}
	for _, r := range s.Rows {
		rows[r.Name] = r
	}
	svc, ok := rows["as a service"]
	if !ok || svc.Runs != 1 || svc.AdoptedFrom != "install" {
		t.Errorf("service row: %+v (found %v)", svc, ok)
	}
	if rows["Recorder"].Runs != 2 || rows["manual"].Runs != 1 {
		t.Errorf("recorder rows: %+v", rows)
	}
	if s.FoundN != 0 {
		t.Errorf("a long-running service run must not count as a scheduled run that looked for the adapter: found %d", s.FoundN)
	}
}
