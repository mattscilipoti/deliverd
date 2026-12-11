// mobile_test.go: the mobile engine started with a fake Kotlin side (Transport, Link, Logger).
package mobile

import (
	"encoding/json"
	"errors"
	"obdx/store"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"obdx/sim"
)

type fakeLog struct {
	mu    sync.Mutex
	lines []string
}

func (f *fakeLog) Line(s string) { f.mu.Lock(); f.lines = append(f.lines, s); f.mu.Unlock() }
func (f *fakeLog) all() string   { f.mu.Lock(); defer f.mu.Unlock(); return strings.Join(f.lines, "\n") }

// noAdapter is a phone whose Bluetooth never finds the adapter.
type noAdapter struct {
	mu    sync.Mutex
	tries int
}

func (n *noAdapter) Connect() (Link, error) {
	n.mu.Lock()
	n.tries++
	n.mu.Unlock()
	return nil, errors.New("adapter not found")
}

func (n *noAdapter) count() int { n.mu.Lock(); defer n.mu.Unlock(); return n.tries }

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestSearchesWhenNoAdapterAndStopsCleanly(t *testing.T) {
	tr, lg := &noAdapter{}, &fakeLog{}
	e, err := Start(t.TempDir(), "", "prius-v", tr, lg)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first connect attempt", func() bool { return tr.count() >= 1 })
	if got := e.State(); got != "searching" {
		t.Errorf("state = %q, want searching", got)
	}
	e.Mark("test mark")
	e.Wake()
	var st struct {
		State  string                    `json:"state"`
		DBDir  string                    `json:"db_dir"`
		Latest map[string]map[string]any `json:"latest"`
	}
	if err := json.Unmarshal([]byte(e.StatusJSON()), &st); err != nil {
		t.Fatalf("status is not JSON: %v", err)
	}
	if st.State != "searching" || st.DBDir == "" || st.Latest == nil {
		t.Errorf("status = %+v", st)
	}
	if err := e.Stop(); err != nil {
		t.Errorf("Stop = %v, want nil", err)
	}
}

func TestStartNeedsATransport(t *testing.T) {
	if _, err := Start(t.TempDir(), "", "prius-v", nil, nil); err == nil {
		t.Error("Start with no transport succeeded")
	}
}

func TestBadConfigFallsBackToDefaultsAndSaysSo(t *testing.T) {
	dir := t.TempDir()
	bad := dir + "/config.json"
	if err := writeFile(bad, "{not json"); err != nil {
		t.Fatal(err)
	}
	lg := &fakeLog{}
	e, err := Start(dir, bad, "prius-v", &noAdapter{}, lg)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	if !strings.Contains(lg.all(), "sampling config ignored") {
		t.Errorf("log does not mention the ignored config:\n%s", lg.all())
	}
}

func writeFile(path, s string) error { return os.WriteFile(path, []byte(s), 0o644) }

// A simulated car that is already awake (no sleep, no wake-up burst wait): the real recorder finds it,
// starts a session and stores coolant readings; the status shows them in Celsius.
func TestSimulatedCarRecordsASession(t *testing.T) {
	lg := &fakeLog{}
	dir := t.TempDir()
	e, err := StartSimulated(dir, "", "", 1, 1, 600, lg)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	var st struct {
		State  string `json:"state"`
		Reads  int    `json:"reads"`
		Latest map[string]struct {
			Value float64 `json:"value"`
		} `json:"latest"`
	}
	for i := 0; i < 2000; i++ { // up to 20 s: a start takes about 10 s (a listen window, the wake-up, then a probe at most every 5 s), then a few seconds of readings
		json.Unmarshal([]byte(e.StatusJSON()), &st)
		if st.State == "recording" && st.Reads >= 2 && len(st.Latest) >= 8 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st.State != "recording" || st.Reads < 2 {
		t.Fatalf("state %q, %d coolant reads after the wait; log:\n%s", st.State, st.Reads, lg.all())
	}
	if c := st.Latest["coolant"].Value; c < -40 || c > 120 {
		t.Errorf("coolant = %.1f", c)
	}
	// Which OBD_dialect, and which state of it, recorded this: in the session's note and in a marker from the start.
	want := "dialect prius-v "
	rd, err := store.OpenReader(dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer rd.Close()
	ss, _ := rd.RecentSessions(5)
	if len(ss) == 0 || !strings.Contains(ss[0].Note, want) {
		t.Errorf("session notes %+v: want one with %q", ss, want)
	}
	ms, _ := rd.RecentMarkers(50)
	found := false
	for _, m := range ms {
		found = found || (m.Kind == "dialect" && strings.HasPrefix(m.Detail, "prius-v "))
	}
	if !found {
		t.Errorf("no dialect marker in %+v", ms)
	}
}

func TestVehicleChoosesPlanAndFolder(t *testing.T) {
	v := Dialects()
	if !strings.Contains(v, "prius-v\t") || !strings.Contains(v, "mazda-nc\t") || !strings.HasPrefix(v, "buick-encore\t") {
		t.Fatalf("Dialects() = %q: want every dialect, in id order, with no default first", v)
	}
	if _, err := Start(t.TempDir(), "", "", &noAdapter{}, nil); err == nil {
		t.Error("a start with no dialect must fail: there is no default")
	}
	if DBFolder("") != "db" || DBFolder("prius-v") != "db" || DBFolder("mazda-nc") != "db-mazda-nc" {
		t.Errorf("DBFolder: %q %q %q", DBFolder(""), DBFolder("prius-v"), DBFolder("mazda-nc"))
	}
	if _, err := Start(t.TempDir(), "", "no-such-car", &noAdapter{}, nil); err == nil {
		t.Error("an unknown vehicle started")
	}
}

func TestCheckReturnsReportAndJSON(t *testing.T) {
	out, err := CheckSimulated("prius-v-used", "test")
	if err != nil {
		t.Fatal(err)
	}
	rep, js, ok := strings.Cut(out, "\n---\n")
	if !ok || !strings.Contains(rep, "Car check") || !strings.HasPrefix(js, "{") {
		t.Errorf("unexpected output:\n%s", out)
	}
	if _, err := Check("no-such-car", "", simTransport{}); err == nil {
		t.Error("an unknown vehicle was checked")
	}
	if DBFolder("prius-v-used") != "db-prius-v-used" {
		t.Errorf("DBFolder = %q", DBFolder("prius-v-used"))
	}
}

func TestSetOdometerWritesAMarker(t *testing.T) {
	e, err := StartSimulated(t.TempDir(), "", "", 1, 1, 600, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	for _, bad := range []int64{0, -5, 5000000} {
		if e.SetOdometer(bad) == nil {
			t.Errorf("SetOdometer(%d) was accepted", bad)
		}
	}
	if err := e.SetOdometer(26871); err != nil {
		t.Fatal(err)
	}
}

func TestBuildStampDefaultsToUnknown(t *testing.T) {
	// A core not built by build-core.sh has no stamp: it says so rather than claiming a version.
	if b := Build(); !strings.Contains(b, "src ") || !strings.Contains(b, "commit ") || !strings.Contains(b, "built ") {
		t.Errorf("Build() = %q", b)
	}
}

// countingTransport counts how often the recorder asks for a connection, and can refuse it.
type countingTransport struct {
	mu    sync.Mutex
	n     int
	inner Transport // nil: always refuse
}

func (c *countingTransport) Connect() (Link, error) {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
	if c.inner == nil {
		return nil, errors.New("not in range")
	}
	return c.inner.Connect()
}

func (c *countingTransport) count() int { c.mu.Lock(); defer c.mu.Unlock(); return c.n }

// Look now: while searching it starts a new try at once and the status gives the next look; while connected it does nothing
// (the recorder's own wake would drop the link and end a recording).
func TestLookNowOnlyWhileSearching(t *testing.T) {
	ct := &countingTransport{}
	e, err := Start(t.TempDir(), "", "prius-v", ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for i := 0; i < 500; i++ {
			if ok() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s; status %s", what, e.StatusJSON())
	}
	waitFor("the first failed try", func() bool { return ct.count() == 1 && strings.Contains(e.StatusJSON(), `"look_try":1`) })
	var st struct {
		State    string `json:"state"`
		NextLook int64  `json:"next_look_ms"`
		LookWait int64  `json:"look_wait_s"`
		LookNext int64  `json:"look_next_wait_s"`
		LookMax  int64  `json:"look_max_wait_s"`
		LookWhy  string `json:"look_why"`
	}
	if err := json.Unmarshal([]byte(e.StatusJSON()), &st); err != nil {
		t.Fatal(err)
	}
	if st.State != "searching" || st.LookWait != 30 || st.LookNext != 60 || st.LookMax != 7200 || st.LookWhy != "not in range" || st.NextLook < time.Now().UnixMilli() {
		t.Errorf("status while searching: %+v", st)
	}
	e.Wake()
	waitFor("a new try after Look now", func() bool { return ct.count() == 2 })

	// Connected (the simulated car): Look now must leave the link alone.
	sc := &countingTransport{inner: simTransport{sim.New(sim.Options{})}}
	e2, err := Start(t.TempDir(), "", "prius-v", sc, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer e2.Stop()
	for i := 0; i < 500 && !strings.Contains(e2.StatusJSON(), `"state":"listening"`); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(e2.StatusJSON(), `"state":"listening"`) {
		t.Fatalf("never reached listening: %s", e2.StatusJSON())
	}
	e2.Wake()
	time.Sleep(300 * time.Millisecond)
	if sc.count() != 1 || strings.Contains(e2.StatusJSON(), `"state":"searching"`) {
		t.Errorf("Look now while connected dropped the link: %d connects, %s", sc.count(), e2.StatusJSON())
	}
}

// The status says whether the car's plan reads the odometer, so the screen offers to type it only for a car that cannot give it.
func TestStatusSaysWhetherTheOdometerIsPlanned(t *testing.T) {
	for car, want := range map[string]string{"prius-v": `"odometer_planned":true`, "prius-v-2012": `"odometer_planned":true`, "mazda-nc": `"odometer_planned":false`} {
		e, err := Start(t.TempDir(), "", car, &countingTransport{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := e.StatusJSON(); !strings.Contains(got, want) {
			t.Errorf("%s: status %s, want %s", car, got, want)
		}
		e.Stop()
	}
}
