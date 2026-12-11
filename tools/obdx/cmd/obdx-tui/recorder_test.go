package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"obdx/ctl"
	"obdx/recorder"
	"obdx/store"
)

type statusHost struct{ st recorder.Status }

func (h statusHost) Do(ctx context.Context, reason string, fn func(recorder.Adapter) error) error {
	return nil
}
func (h statusHost) Wake()                            {}
func (h statusHost) Mark(string)                      {}
func (h statusHost) Status() recorder.Status          { return h.st }
func (h statusHost) BoostOdometer(a, b time.Duration) {}
func (h statusHost) ClearBoost()                      {}

func TestRecorderViewWhenRunning(t *testing.T) {
	now := time.Date(2026, 11, 16, 9, 0, 0, 0, time.Local)
	in := recInfo{
		Loaded: now, Running: true,
		St: recorder.Status{State: recorder.Recording, SessionStart: now.Add(-5 * time.Minute), Volts: 14.6, Reads: 300, Missed: 2,
			Boosted: true, BoostEvery: 90 * time.Second, BoostUntil: now.Add(20 * time.Minute)},
		Latest: map[string]recorder.Reading{
			"coolant": {Value: 88, At: now}, "rpm": {Value: 1200, At: now}, "speed": {Value: 61, At: now},
			"mg1_inv": {Value: 21, At: now}, "mg1_inv_max": {Value: 43, At: now}, "mg2_inv": {Value: 20, At: now}, "mg2_inv_max": {Value: 31, At: now},
			"inv_coolant": {Value: 19, At: now}, "odometer": {Value: 262748, At: now},
		},
		Sessions: []store.SessionInfo{{Start: now.Add(-5 * time.Minute), Open: true, Note: "adapter 14.8 V at the start"}},
		Markers:  []store.MarkerInfo{{At: now.Add(-time.Minute), Kind: "odometer-boost", Detail: "started: every 1m30s for up to 30m0s"}},
		DBPath:   "/tmp/db/obdx-2026-11.db", DBSize: 1_500_000, ReadDir: "/tmp/db",
	}
	in.St.DBDir = "/tmp/db"
	out := recorderView(in, now, 120)
	for _, want := range []string{"Recorder running", "RECORDING", "session 5m0s", "14.6 V", "300 fast readings",
		"odometer boost:", "every 1m30s", "another 20m0s", "190 F (88 C)", "61 km/h (38 mph)", "262748 mi",
		"MG1 inverter", "70 F (21 C)", "max 109 F (43 C)", "MG2 inverter", "max 88 F (31 C)", "inverter coolant", "66 F (19 C)",
		"adapter 14.8 V at the start", "odometer-boost", "started: every 1m30s", "1.5 MB", "recording to /tmp/db"} {
		if !strings.Contains(out, want) {
			t.Errorf("view lacks %q:\n%s", want, out)
		}
	}
}

func TestRecorderViewWhenNotRunningShowsTheDatabase(t *testing.T) {
	now := time.Date(2026, 11, 16, 9, 0, 0, 0, time.Local)
	in := recInfo{Loaded: now, FromDB: true, Latest: map[string]recorder.Reading{"coolant": {Value: 20, At: now.Add(-2 * time.Hour)}},
		Sessions: []store.SessionInfo{{Start: now.Add(-3 * time.Hour), End: now.Add(-2 * time.Hour)}}, DBPath: "x.db", DBErr: "no database for this month yet"}
	out := recorderView(in, now, 100)
	for _, want := range []string{"Recorder not running", "obdx -record", "newest stored rows", "68 F (20 C)", "(1h0m0s)", "no database for this month yet"} {
		if !strings.Contains(out, want) {
			t.Errorf("view lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "odometer boost") {
		t.Error("no boost line when the recorder is not running")
	}
	if recorderView(recInfo{Loaded: now}, now, 100) == "" {
		t.Error("an empty view must still render")
	}
}

// loadRecorder against a real database and a socket answering like the recorder.
func TestLoadRecorderReadsTheSocketAndTheDatabase(t *testing.T) {
	dir, _ := os.MkdirTemp("", "rectab")
	defer os.RemoveAll(dir)
	now := time.Now()
	st, _ := store.Open(dir, "test")
	id, _ := st.StartSession(now.Add(-10*time.Minute), "ecu-awake", "adapter 14.8 V at the start")
	st.EndSession(id, now.Add(-10*time.Minute), now.Add(-5*time.Minute))
	st.Marker(now.Add(-6*time.Minute), "odometer-boost", "started: every 1m30s for up to 30m0s")
	st.Add(now.Add(-time.Minute), "hv_2175", []byte{0x61, 0x75, 0x20, 0x0C, 0xB2, 0x3B})
	st.Flush()
	st.Close()

	got := loadRecorder(dir, now) // no recorder yet
	if got.Running || !got.FromDB || got.Latest["inv_coolant"].Value != 19 || len(got.Sessions) != 1 || len(got.Markers) != 1 || got.DBSize == 0 {
		t.Fatalf("without a recorder: %+v", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	host := statusHost{st: recorder.Status{State: recorder.Listening, Volts: 12.6, Boosted: true, BoostEvery: time.Minute, BoostUntil: now.Add(time.Hour),
		Latest: map[string]recorder.Reading{"coolant": {Value: 55, At: now}}}}
	go func() { ctl.Serve(ctx, ctl.SocketPath(dir), host, nil); close(done) }()
	defer func() { cancel(); <-done }()
	for i := 0; i < 200; i++ {
		if _, err := os.Stat(ctl.SocketPath(dir)); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	got = loadRecorder(dir, now)
	if !got.Running || got.FromDB || got.St.State != recorder.Listening || !got.St.Boosted || got.St.BoostEvery != time.Minute || got.Latest["coolant"].Value != 55 {
		t.Fatalf("with a recorder: %+v", got)
	}
}

func TestTabSixIsTheRecorder(t *testing.T) {
	m := model{dir: sampleDir(t), days: 7, w: 120, h: 40, run: newRunState(""), dbdir: t.TempDir()}
	m.load()
	m.rec = recInfo{Loaded: time.Now()}
	next := key(m, "6").(model)
	if next.tab != 5 || tabNames[next.tab] != "Recorder" {
		t.Fatalf("key 6 went to tab %d", next.tab)
	}
	if v := next.View(); !strings.Contains(v, "6 Recorder") || !strings.Contains(v, "Recorder not running") {
		t.Errorf("view:\n%s", v)
	}
}

func TestRecorderServiceCheck(t *testing.T) {
	run := func(answers map[string]string) func(string, ...string) (string, error) {
		return func(name string, args ...string) (string, error) {
			k := strings.Join(args, " ")
			if a, ok := answers[k]; ok {
				if a == "ERR" {
					return "", os.ErrNotExist
				}
				return a, nil
			}
			return "", os.ErrNotExist
		}
	}
	for _, c := range []struct {
		name    string
		answers map[string]string
		state   string
		ok      bool
	}{
		{"no systemd", map[string]string{}, "n/a", false},
		{"not installed", map[string]string{"--user is-enabled obdx-recorder": "disabled"}, "not installed", false},
		{"enabled and active", map[string]string{"--user is-enabled obdx-recorder": "enabled", "--user is-active obdx-recorder": "active"}, "enabled", true},
		{"enabled but stopped", map[string]string{"--user is-enabled obdx-recorder": "enabled", "--user is-active obdx-recorder": "inactive"}, "enabled", false},
	} {
		got := recorderServiceCheck(run(c.answers))
		if got.state != c.state || got.ok != c.ok {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestRecorderViewWarnsWhenItReadsAnotherDatabase(t *testing.T) {
	now := time.Now()
	in := recInfo{Loaded: now, Running: true, ReadDir: "/home/x/.local/share/obdx/db",
		St: recorder.Status{State: recorder.Listening, DBDir: "/repo/obdx-logs/db"}}
	out := recorderView(in, now, 140)
	if !strings.Contains(out, "recording to /repo/obdx-logs/db") || !strings.Contains(out, "WARNING") || !strings.Contains(out, "-db /repo/obdx-logs/db") {
		t.Errorf("view:\n%s", out)
	}
	in.ReadDir = "/repo/obdx-logs/db/"
	if strings.Contains(recorderView(in, now, 140), "WARNING") {
		t.Error("the same folder, written differently, must not warn")
	}
}
