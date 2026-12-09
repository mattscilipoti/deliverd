package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"obdx/sampling"
)

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func count(t *testing.T, path, table string) int {
	t.Helper()
	db, err := sql.Open("sqlite", dsn(path, "ro"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The registry is append-only: these ids are written into every file.
func TestChannelIDsArePinned(t *testing.T) {
	want := "coolant rpm speed load throttle ambient voltage intake_air run_time coolant_hybrid odometer dtc_stored dtc_pending dtc_permanent hv_2101 hv_2161 hv_2162 hv_2170 hv_2171 hv_2174 hv_2175 mg1_inv mg1_inv_max mg2_inv mg2_inv_max inv_coolant"
	var got []string
	for _, c := range sampling.Registry[:len(strings.Fields(want))] {
		got = append(got, c.Name)
	}
	if strings.Join(got, " ") != want {
		t.Fatalf("registry order changed; ids in existing files would point at the wrong channels:\n%v", got)
	}
	if id, _ := ChannelID("coolant"); id != 1 {
		t.Errorf("coolant id = %d", id)
	}
}

func TestWriteRawAndDecoded(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, "test")
	t0 := at("2026-11-11T12:00:00Z")
	s.Add(t0, "coolant", []byte{0x41, 0x05, 0x7B})
	s.Add(t0, "hv_2101", []byte{0x61, 0x01, 0xAA, 0xBB})
	s.Add(t0, "dtc_stored", []byte{0x43, 0x02, 0x01, 0x33, 0, 0})
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	p := s.Path(t0)
	if filepath.Base(p) != "obdx-2026-11.db" {
		t.Fatal(p)
	}
	if n := count(t, p, "raw"); n != 3 {
		t.Errorf("raw rows = %d", n)
	}
	if n := count(t, p, "decoded"); n != 2 { // hv_2101 is raw only
		t.Errorf("decoded rows = %d", n)
	}
	if n := count(t, p, "details"); n != 1 {
		t.Errorf("details rows = %d", n)
	}
	s.Close()
}

func TestDecodeErrorKeepsRaw(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, "test")
	t0 := at("2026-11-11T12:00:00Z")
	for i := 0; i < 3; i++ {
		s.Add(t0.Add(time.Duration(i)*time.Second), "coolant", []byte{0x7F, 0x01, 0x11})
	}
	s.Flush()
	p := s.Path(t0)
	if count(t, p, "raw") != 3 || count(t, p, "decoded") != 0 {
		t.Error("raw must be kept, decoded empty")
	}
	if count(t, p, "markers") != 1 || s.DecodeErrors["coolant"] != 3 {
		t.Errorf("want one marker and three counted errors, got %d and %d", count(t, p, "markers"), s.DecodeErrors["coolant"])
	}
	s.Close()
}

func TestMonthRolloverSplitsFlush(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, "test")
	a, b := at("2026-11-30T23:59:59Z"), at("2026-12-01T00:00:01Z")
	s.Add(a, "coolant", []byte{0x41, 0x05, 0x50})
	s.Add(b, "coolant", []byte{0x41, 0x05, 0x51})
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if count(t, filepath.Join(dir, "obdx-2026-11.db"), "raw") != 1 || count(t, filepath.Join(dir, "obdx-2026-12.db"), "raw") != 1 {
		t.Error("one row expected in each month")
	}
}

func TestSessionsAndMarkers(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, "test")
	t0 := at("2026-11-30T23:00:00Z")
	id, err := s.StartSession(t0, "ecu-awake", "cold")
	if err != nil {
		t.Fatal(err)
	}
	s.Add(at("2026-12-01T00:30:00Z"), "coolant", []byte{0x41, 0x05, 0x50})
	if err := s.EndSession(id, t0, at("2026-12-01T00:31:00Z")); err != nil { // ends in the next month
		t.Fatal(err)
	}
	s.Marker(at("2026-12-01T00:32:00Z"), "paused", "sweep")
	s.Close()
	db, _ := sql.Open("sqlite", dsn(filepath.Join(dir, "obdx-2026-11.db"), "ro"))
	defer db.Close()
	var end int64
	db.QueryRow(`SELECT end_ts FROM sessions WHERE id=?`, id).Scan(&end)
	if end != at("2026-12-01T00:31:00Z").UnixMilli() {
		t.Errorf("session end = %d", end)
	}
	if count(t, filepath.Join(dir, "obdx-2026-12.db"), "markers") != 1 {
		t.Error("marker missing")
	}
}

func TestRedecode(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, "test")
	t0 := at("2026-11-11T12:00:00Z")
	s.Add(t0, "coolant", []byte{0x41, 0x05, 0x7B})
	s.Flush()
	p := s.Path(t0)
	s.Close()
	db, _ := sql.Open("sqlite", dsn(p, "rw"))
	db.Exec(`UPDATE decoded SET value=-999`)
	db.Close()
	ok, failed, err := Redecode(p, "coolant")
	if err != nil || ok != 1 || failed != 0 {
		t.Fatal(ok, failed, err)
	}
	r, _ := OpenReader(dir, t0)
	defer r.Close()
	l, _ := r.Latest()
	if l["coolant"].Value != 83 {
		t.Errorf("after redecode = %v", l["coolant"].Value)
	}
	if _, _, err := Redecode(p, "hv_2101"); err == nil {
		t.Error("raw-only channel must be refused")
	}
}

func TestReaderWhileWriterOpenAndAcrossMonths(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, "test")
	defer s.Close()
	s.Add(at("2026-11-30T23:59:58Z"), "coolant", []byte{0x41, 0x05, 0x50}) // 40
	s.Add(at("2026-12-01T00:00:02Z"), "coolant", []byte{0x41, 0x05, 0x52}) // 42
	if err := s.Flush(); err != nil {                                      // the writer stays open
		t.Fatal(err)
	}
	r, err := OpenReader(dir, at("2026-12-01T00:00:10Z"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := r.Series("coolant", at("2026-11-30T00:00:00Z"))
	if err != nil || len(got) != 2 || got[0].Value != 40 || got[1].Value != 42 {
		t.Fatalf("series = %+v, %v", got, err)
	}
	l, _ := r.Latest()
	if l["coolant"].Value != 42 {
		t.Errorf("latest = %+v", l["coolant"])
	}
	// the writer keeps going and the reader sees it
	s.Add(at("2026-12-01T00:00:03Z"), "coolant", []byte{0x41, 0x05, 0x53})
	s.Flush()
	if l, _ = r.Latest(); l["coolant"].Value != 43 {
		t.Errorf("reader did not see the new row: %+v", l["coolant"])
	}
}

func TestUnknownChannel(t *testing.T) {
	s, _ := Open(t.TempDir(), "test")
	if err := s.Add(time.Now(), "nope", nil); err == nil {
		t.Error("expected an error")
	}
}

// Check the sizing in design/sizing.py (20 B per raw row, 18 per decoded) against a
// real file: one simulated day of the default plan at 8 hours awake.
func TestSizeOfADay(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	dir := t.TempDir()
	s, _ := Open(dir, "test")
	plan := sampling.Default()
	t0 := at("2026-11-11T08:00:00Z")
	rng := uint32(12345)
	next := func() byte { rng = rng*1664525 + 1013904223; return byte(rng >> 24) }
	pay := func(name string) []byte {
		c, _ := sampling.Lookup(name)
		switch c.Name {
		case "rpm", "voltage", "run_time":
			return []byte{0x41, 0, 0x10 + next()%8, next()}
		case "coolant", "speed", "load", "throttle", "ambient", "intake_air", "coolant_hybrid":
			return []byte{0x41, 0, 60 + next()%40}
		}
		return append([]byte{0x61, 0x01}, make([]byte, 20)...)
	}
	fix := map[string]byte{"coolant": 5, "speed": 0x0D, "load": 4, "throttle": 0x11, "ambient": 0x46, "intake_air": 0x0F, "coolant_hybrid": 5, "rpm": 0x0C, "voltage": 0x42, "run_time": 0x1F}
	add := func(ts time.Time, n string) {
		p := pay(n)
		if id, ok := fix[n]; ok {
			p[1] = id
		}
		s.Add(ts, n, p)
	}
	for sec := 0; sec < 8*3600; sec++ {
		ts := t0.Add(time.Duration(sec) * time.Second)
		for _, n := range plan.Fast.Channels {
			add(ts, n)
		}
		if sec%30 == 0 {
			for _, n := range plan.Slow.Channels {
				add(ts, n)
			}
		}
		if err := s.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	fi, _ := os.Stat(s.Path(t0))
	raw := count(t, s.Path(t0), "raw")
	t.Logf("8 h: %d raw rows, file %.1f MB (%.1f B/row both tables), per 30-day month at 8 h: %.0f MB",
		raw, float64(fi.Size())/1e6, float64(fi.Size())/float64(raw), 30*float64(fi.Size())/1e6)
}

func TestReport(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, "test")
	t0 := at("2026-11-11T12:00:00Z")
	id, _ := s.StartSession(t0, "ecu-awake", "adapter 12.0 V at the start")
	s.Add(t0, "coolant", []byte{0x41, 0x05, 0x7B})
	s.Marker(t0, "paused", "sweep")
	s.EndSession(id, t0, t0.Add(90*time.Second))
	s.Close()
	out, err := Report(dir, t0)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sessions: 1 (0 still open)", "coolant", "83", "paused", "sweep", "1m30s"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
}

// A block reading also writes the derived temperatures, and Redecode rebuilds them from raw.
func TestDerivedValuesAreStoredAndRedecoded(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, "test")
	t0 := at("2026-11-16T13:39:39Z")
	s.Add(t0, "hv_2170", []byte{0x61, 0x70, 0x3E, 0x3F, 0x53, 0x00})
	s.Add(t0, "hv_2175", []byte{0x61, 0x75, 0x20, 0x0C, 0xB2, 0x3B})
	s.Add(t0, "hv_2161", []byte{0x61, 0x61, 0x5B, 0x5B, 0x5C, 0x80, 0x00})
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	s.Close()
	db, err := sql.Open("sqlite", dsn(filepath.Join(dir, MonthFile(t0)), "rw"))
	if err != nil {
		t.Fatal(err)
	}
	get := func(name string) (float64, bool) {
		var v float64
		err := db.QueryRow(`SELECT value FROM readings WHERE name=?`, name).Scan(&v)
		return v, err == nil
	}
	for name, want := range map[string]float64{"mg1_inv": 22, "mg1_inv_max": 43, "inv_coolant": 19} {
		if v, ok := get(name); !ok || v != want {
			t.Errorf("%s = %v (found %v), want %v", name, v, ok, want)
		}
	}
	if _, ok := get("mg2_inv"); ok {
		t.Error("no 2171 was stored, so mg2_inv must have no rows")
	}
	if n := count(t, filepath.Join(dir, MonthFile(t0)), "decoded"); n != 3 {
		t.Errorf("decoded rows = %d, want 3 (the 2161 block stays raw only)", n)
	}
	db.Exec(`DELETE FROM decoded`)
	db.Close()
	if n := count(t, filepath.Join(dir, MonthFile(t0)), "decoded"); n != 0 {
		t.Fatalf("setup: decoded rows = %d, want 0", n)
	}
	ok, failed, err := Redecode(filepath.Join(dir, MonthFile(t0)), "mg1_inv", "mg1_inv_max", "inv_coolant")
	if err != nil || ok != 3 || failed != 0 {
		t.Fatalf("redecode: %d ok, %d failed, %v", ok, failed, err)
	}
	if n := count(t, filepath.Join(dir, MonthFile(t0)), "decoded"); n != 3 {
		t.Errorf("after Redecode decoded rows = %d, want 3", n)
	}
}

func TestReaderListsRecentSessionsAndMarkers(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, "test")
	t0 := at("2026-11-11T12:00:00Z")
	id, err := s.StartSession(t0, "ecu-awake", "adapter 14.8 V at the start")
	if err != nil {
		t.Fatal(err)
	}
	s.EndSession(id, t0, t0.Add(10*time.Minute))
	s.StartSession(t0.Add(time.Hour), "ecu-awake", "")
	s.Marker(t0.Add(time.Minute), "mark", "ready")
	s.Marker(t0.Add(2*time.Minute), "odometer-boost", "started: every 1m30s for up to 30m0s")
	s.Close()
	r, err := OpenReader(dir, t0)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ss, err := r.RecentSessions(5)
	if err != nil || len(ss) != 2 || !ss[0].Open || ss[1].Open || ss[1].End.Sub(ss[1].Start) != 10*time.Minute || ss[1].Note != "adapter 14.8 V at the start" {
		t.Errorf("sessions %+v %v", ss, err)
	}
	ms, err := r.RecentMarkers(1)
	if err != nil || len(ms) != 1 || ms[0].Kind != "odometer-boost" || ms[0].Detail != "started: every 1m30s for up to 30m0s" {
		t.Errorf("markers %+v %v", ms, err)
	}
}

func TestReaderDetailsAcrossMonths(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, "test")
	defer s.Close()
	s.Add(at("2026-11-30T23:59:58Z"), "dtc_pending", []byte{0x47, 0x01, 0x03, 0x01}) // P0301
	s.Add(at("2026-12-01T00:00:02Z"), "dtc_pending", []byte{0x47, 0x00})             // none: no detail row
	s.Add(at("2026-12-01T00:00:04Z"), "dtc_pending", []byte{0x47, 0x02, 0x03, 0x01, 0x03, 0x04})
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	r, err := OpenReader(dir, at("2026-12-01T00:00:10Z"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := r.Details("dtc_pending", at("2026-11-30T00:00:00Z"))
	if err != nil || len(got) != 2 || got[0].Text != "P0301" || got[1].Text != "P0301 P0304" {
		t.Fatalf("details = %+v, %v", got, err)
	}
}
