package events

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Class groups results for counting: productive, neutral (ran, nothing to record,
// or adapter/car not there) or failure.
func Class(result string) string {
	switch result {
	case ResultOK:
		return "ok"
	case ResultConnectFailed, ResultError:
		return "fail"
	default:
		return "neutral"
	}
}

// FeatureRow is one line of the overview table.
type FeatureRow struct {
	Name        string
	Indent      bool
	Adopted     time.Time
	AdoptedFrom string // "install" or "first run"
	Last        time.Time
	LastResult  string
	Runs        int
	Counts      map[string]int // by result
	Rows        int            // data rows / points written
	DurSumMS    int64
	DurN        int
	Retries     int // extra connect attempts beyond the first
}

// OKPct is the share of runs that did their job.
func (r FeatureRow) OKPct() float64 {
	if r.Runs == 0 {
		return 0
	}
	return 100 * float64(r.Counts[ResultOK]) / float64(r.Runs)
}

// Fails counts connect-failed and error results.
func (r FeatureRow) Fails() int { return r.Counts[ResultConnectFailed] + r.Counts[ResultError] }

// AvgMS is the mean run duration, from runs that recorded one.
func (r FeatureRow) AvgMS() int64 {
	if r.DurN == 0 {
		return 0
	}
	return r.DurSumMS / int64(r.DurN)
}

// Day is one calendar day of the trend.
type Day struct {
	Date                            time.Time
	Runs, OK, Neutral, Fail, NoAdap int
}

// Gap is a stretch with no scheduled (cron/wake) runs at all.
type Gap struct {
	From, To time.Time
}

// Dur is the gap length.
func (g Gap) Dur() time.Duration { return g.To.Sub(g.From) }

// Summary is everything the TUI shows.
type Summary struct {
	Now          time.Time
	TotalRuns    int
	First, Last  time.Time
	Rows         []FeatureRow
	Days         []Day   // oldest first, ending today
	Hours        [24]int // runs per local hour that found the adapter
	HoursAll     [24]int // all runs per local hour
	Installs     map[string]time.Time
	Removed      map[string]time.Time
	FoundPct     float64 // scheduled runs that saw the adapter
	FoundN       int     // scheduled runs counted
	FirstTryPct  float64 // connected runs that needed one try
	FirstTryN    int
	TotalRetries int
	AvgMS        int64
	LastOK       time.Time // newest run that wrote data
	LongestGap   Gap       // longest gap between scheduled runs, last 7 days
	Gaps         []Gap     // gaps over 30 minutes in the last 7 days, newest first
	LegacyRuns   int       // runs imported from cron.log
	// Signal strength (dBm, negative; closer to 0 is stronger) of runs that got a connection
	// versus runs whose connection attempts all failed. Runs with no reading are left out.
	RSSIConnected, RSSIFailed   float64
	RSSIConnectedN, RSSIFailedN int
}

type rowDef struct {
	name   string
	indent bool
	match  func(Event) bool
	inst   string // install feature that adopts this row, if any
}

func in(s string, set ...string) bool {
	for _, x := range set {
		if s == x {
			return true
		}
	}
	return false
}

var rowDefs = []rowDef{
	{"Snapshot logger", false, func(e Event) bool { return e.Feature == "snapshot" }, ""},
	{"via cron", true, func(e Event) bool { return e.Feature == "snapshot" && e.Trigger == TriggerCron }, "cron"},
	{"manual", true, func(e Event) bool { return e.Feature == "snapshot" && e.Trigger != TriggerCron }, ""},
	{"Cold-start tracker", false, func(e Event) bool { return e.Feature == "startup" }, ""},
	{"via laptop wake", true, func(e Event) bool { return e.Feature == "startup" && e.Trigger == TriggerWake }, "wake"},
	{"manual", true, func(e Event) bool { return e.Feature == "startup" && e.Trigger != TriggerWake }, ""},
	{"Odometer reader", false, func(e Event) bool { return e.Feature == "odo" }, ""},
	{"Exploration modes", false, func(e Event) bool {
		return in(e.Feature, "probe", "sweep", "scan", "session", "listen", "canmap")
	}, ""},
	{"Recorder", false, func(e Event) bool { return e.Feature == "record" }, ""},
	{"as a service", true, func(e Event) bool { return e.Feature == "record" && e.Trigger == TriggerService }, "recorder"},
	{"manual", true, func(e Event) bool { return e.Feature == "record" && e.Trigger != TriggerService }, ""},
	{"Hybrid-ECU log", false, func(e Event) bool { return e.Feature == "hybridlog" }, ""},
	{"Experiments", false, func(e Event) bool { return in(e.Feature, "capabilities", "buswatch") }, ""},
	{"Interactive prompt", false, func(e Event) bool { return e.Feature == "interactive" }, ""},
}

func dayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// Summarize aggregates events as of now, with `days` days of daily trend.
func Summarize(evs []Event, now time.Time, days int) Summary {
	s := Summary{Now: now, Installs: map[string]time.Time{}, Removed: map[string]time.Time{}}
	for _, e := range evs {
		if e.Kind == KindInstall {
			if _, ok := s.Installs[e.Feature]; !ok {
				s.Installs[e.Feature] = e.T()
			}
			delete(s.Removed, e.Feature)
		}
		if e.Kind == KindRemove {
			s.Removed[e.Feature] = e.T()
		}
	}

	for _, d := range rowDefs {
		r := FeatureRow{Name: d.name, Indent: d.indent, Counts: map[string]int{}}
		for _, e := range evs {
			if e.Kind != KindRun || !d.match(e) {
				continue
			}
			t := e.T()
			if r.Adopted.IsZero() {
				r.Adopted, r.AdoptedFrom = t, "first run"
			}
			r.Runs++
			r.Counts[e.Result]++
			r.Rows += e.Rows
			if e.DurationMS > 0 {
				r.DurSumMS += e.DurationMS
				r.DurN++
			}
			if e.Tries > 1 {
				r.Retries += e.Tries - 1
			}
			r.Last, r.LastResult = t, e.Result
		}
		if d.inst != "" {
			if t, ok := s.Installs[d.inst]; ok {
				r.Adopted, r.AdoptedFrom = t, "install"
			}
		}
		if r.Runs > 0 || !r.Adopted.IsZero() {
			s.Rows = append(s.Rows, r)
		}
	}

	// Daily trend.
	today := dayStart(now)
	for i := days - 1; i >= 0; i-- {
		s.Days = append(s.Days, Day{Date: today.AddDate(0, 0, -i)})
	}
	var durSum, durN, tries1, triesN int64
	var sched []time.Time
	for _, e := range evs {
		if e.Kind != KindRun {
			continue
		}
		t := e.T().In(now.Location())
		s.TotalRuns++
		if e.Legacy {
			s.LegacyRuns++
		}
		if s.First.IsZero() {
			s.First = t
		}
		s.Last = t
		s.HoursAll[t.Hour()]++
		if e.Result != ResultNoAdapter {
			s.Hours[t.Hour()]++
		}
		if e.DurationMS > 0 {
			durSum += e.DurationMS
			durN++
		}
		if e.Tries > 0 {
			triesN++
			if e.Tries == 1 {
				tries1++
			}
			s.TotalRetries += e.Tries - 1
		}
		if e.Result == ResultOK && e.Rows > 0 {
			s.LastOK = t
		}
		if e.RSSI != 0 {
			if e.Result == ResultConnectFailed {
				s.RSSIFailed += float64(e.RSSI)
				s.RSSIFailedN++
			} else if e.Tries > 0 {
				s.RSSIConnected += float64(e.RSSI)
				s.RSSIConnectedN++
			}
		}
		if e.Trigger == TriggerCron || e.Trigger == TriggerWake {
			sched = append(sched, t)
			s.FoundN++
			if e.Result != ResultNoAdapter {
				s.FoundPct++
			}
		}
		if idx := int(dayStart(t).Sub(s.Days[0].Date).Hours()/24 + 0.5); idx >= 0 && idx < len(s.Days) {
			d := &s.Days[idx]
			d.Runs++
			switch Class(e.Result) {
			case "ok":
				d.OK++
			case "fail":
				d.Fail++
			default:
				d.Neutral++
			}
			if e.Result == ResultNoAdapter {
				d.NoAdap++
			}
		}
	}
	if s.FoundN > 0 {
		s.FoundPct = 100 * s.FoundPct / float64(s.FoundN)
	}
	if s.RSSIConnectedN > 0 {
		s.RSSIConnected /= float64(s.RSSIConnectedN)
	}
	if s.RSSIFailedN > 0 {
		s.RSSIFailed /= float64(s.RSSIFailedN)
	}
	if triesN > 0 {
		s.FirstTryPct, s.FirstTryN = 100*float64(tries1)/float64(triesN), int(triesN)
	}
	if durN > 0 {
		s.AvgMS = durSum / durN
	}

	// Gaps between scheduled runs in the last 7 days (laptop asleep or away).
	cut := now.AddDate(0, 0, -7)
	var recent []time.Time
	for _, t := range sched {
		if t.After(cut) {
			recent = append(recent, t)
		}
	}
	for i := 1; i < len(recent); i++ {
		g := Gap{recent[i-1], recent[i]}
		if g.Dur() > 30*time.Minute {
			s.Gaps = append(s.Gaps, g)
		}
		if g.Dur() > s.LongestGap.Dur() {
			s.LongestGap = g
		}
	}
	sort.Slice(s.Gaps, func(i, j int) bool { return s.Gaps[i].From.After(s.Gaps[j].From) })
	return s
}

// DataStats counts what the features have produced, read from the data files.
type DataStats struct {
	Snapshots       int
	SnapshotReasons map[string]int
	StartupSessions int
	StartupPoints   int
	SnapshotsFirst  time.Time
	SnapshotsLast   time.Time
	FileInfo        []FileInfo
}

// FileInfo describes one data file.
type FileInfo struct {
	Name    string
	Size    int64
	Lines   int
	Updated time.Time
	Exists  bool
}

func countLines(path string, each func([]byte)) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		n++
		if each != nil {
			each(sc.Bytes())
		}
	}
	return n
}

// ReadDataStats inspects the files in dir.
func ReadDataStats(dir string) DataStats {
	d := DataStats{SnapshotReasons: map[string]int{}}
	countLines(filepath.Join(dir, "snapshots.jsonl"), func(b []byte) {
		var r struct{ Time, Reason string }
		if json.Unmarshal(b, &r) != nil {
			return
		}
		d.Snapshots++
		d.SnapshotReasons[r.Reason]++
		if t, err := time.Parse(time.RFC3339, r.Time); err == nil {
			if d.SnapshotsFirst.IsZero() || t.Before(d.SnapshotsFirst) {
				d.SnapshotsFirst = t
			}
			if t.After(d.SnapshotsLast) {
				d.SnapshotsLast = t
			}
		}
	})
	countLines(filepath.Join(dir, "startups.jsonl"), func(b []byte) {
		var r struct{ Kind string }
		if json.Unmarshal(b, &r) != nil {
			return
		}
		switch r.Kind {
		case "startup-summary":
			d.StartupSessions++
		case "startup-point":
			d.StartupPoints++
		}
	})
	for _, name := range []string{"events.jsonl", "snapshots.jsonl", "startups.jsonl", "cron.log", "startup-runs.log"} {
		fi := FileInfo{Name: name}
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil {
			fi.Exists, fi.Size, fi.Updated = true, st.Size(), st.ModTime()
			fi.Lines = countLines(p, nil)
		}
		d.FileInfo = append(d.FileInfo, fi)
	}
	return d
}

// ReadLogFiles lists the experiment logs in dir (obdx-logs in the directory obdx was run from),
// newest first. A missing directory gives an empty list.
func ReadLogFiles(dir string) []FileInfo {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []FileInfo
	for _, e := range ents {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".orig") {
			continue
		}
		st, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, FileInfo{Name: e.Name(), Exists: true, Size: st.Size(), Updated: st.ModTime(), Lines: countLines(filepath.Join(dir, e.Name()), nil)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out
}
