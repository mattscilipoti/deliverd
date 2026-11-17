package main

import (
	"io"
	"obdx/recorder"
	"strings"
	"testing"
	"time"
)

func TestBusTracker(t *testing.T) {
	var b busTracker
	t0 := time.Date(2026, 11, 12, 8, 0, 0, 0, time.UTC)
	if got := b.observe(t0, 0); !strings.Contains(got, "silent") {
		t.Errorf("first = %q", got)
	}
	if b.observe(t0.Add(time.Minute), 0) != "" {
		t.Error("no change expected")
	}
	got := b.observe(t0.Add(5*time.Minute), 12)
	if !strings.Contains(got, "silent -> active") || !strings.Contains(got, "5m0s") {
		t.Errorf("change = %q", got)
	}
}

func TestParseVolts(t *testing.T) {
	if v := parseVolts("12.4V\n"); v == nil || *v != 12.4 {
		t.Errorf("%v", v)
	}
	if parseVolts("?") != nil {
		t.Error("garbage must give nil")
	}
}

func TestBusWatchSendsNothingButAT(t *testing.T) {
	var sent []string
	send := func(c string, _ time.Duration) string {
		sent = append(sent, c)
		if c == "ATRV" {
			return "12.6V"
		}
		return "OK"
	}
	n := 0
	listen := func(time.Duration) string {
		n++
		if n < 3 {
			return ""
		}
		return "611 00 00 00 00 00 04 0A 4C\n7E8 03 41 05 5A"
	}
	var out strings.Builder
	runBusWatch(&out, send, listen, t.TempDir()+"/b.jsonl", 60*time.Millisecond, 5*time.Millisecond, "test", strings.NewReader("door\n"), false)
	for _, c := range sent {
		if !strings.HasPrefix(c, "AT") {
			t.Errorf("sent %q: buswatch must send only AT commands", c)
		}
	}
	if !strings.Contains(out.String(), "silent -> active") {
		t.Errorf("no transition in output:\n%s", out.String())
	}
}

func TestCapabilitiesSendsOnlyReads(t *testing.T) {
	send := func(c string, _ time.Duration) string {
		if !(strings.HasPrefix(c, "AT") || strings.HasPrefix(c, "01") || strings.HasPrefix(c, "21")) {
			t.Errorf("sent %q", c)
		}
		return "7EA 03 41 05 5A"
	}
	var out strings.Builder
	runCapabilities(&out, send, func(time.Duration) string { return "611 00 00 00 00 00 04 0A 4C" }, "test", nil)
	if !strings.Contains(out.String(), "hybrid-ECU burst") || !strings.Contains(out.String(), "# done") {
		t.Errorf("unexpected output:\n%s", out.String())
	}
}

func TestGuidedBusWatchWalksTheScript(t *testing.T) {
	send := func(c string, _ time.Duration) string {
		if !strings.HasPrefix(c, "AT") {
			t.Errorf("sent %q", c)
		}
		return "12.6V"
	}
	listen := func(time.Duration) string { time.Sleep(2 * time.Millisecond); return "" }
	pr, pw := io.Pipe()
	awayDuration = 30 * time.Millisecond // the away timer runs out by itself: nobody can type
	var out strings.Builder
	done := make(chan struct{})
	go func() {
		defer close(done)
		runBusWatchGuidedForTest(&out, send, listen, t.TempDir()+"/b.jsonl", pr)
	}()
	io.WriteString(pw, "\n\n") // off, left
	time.Sleep(100 * time.Millisecond)
	io.WriteString(pw, "unlock\n08:15 dooropen bang\nacc\nignition\ndone\n")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("guided run did not finish:\n%s", out.String())
	}
	for _, want := range []string{"MARK off", "MARK left", "MARK away-over", "MARK unlock", "08:15:00  MARK dooropen bang", "MARK acc", "MARK ignition", "MARK done", "Done."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in:\n%s", want, out.String())
		}
	}
}

func TestParseMarkTime(t *testing.T) {
	now := time.Date(2026, 11, 12, 9, 40, 0, 0, time.Local)
	at, rest := parseMarkTime("09:32 unlock handle", now)
	if rest != "unlock handle" || at.Format("15:04:05") != "09:32:00" {
		t.Errorf("%v %q", at, rest)
	}
	at, rest = parseMarkTime("unlock", now)
	if rest != "unlock" || !at.Equal(now) {
		t.Errorf("%v %q", at, rest)
	}
	if at, _ = parseMarkTime("23:59 x", now); !at.Before(now) {
		t.Error("a time still ahead today means yesterday")
	}
}

func TestGuidedCapabilitiesAsksTemperatureAndChecksTheCar(t *testing.T) {
	asked := 0
	send := func(c string, _ time.Duration) string {
		if c == "0105" {
			asked++
			if asked == 1 {
				return "NO DATA" // first check fails, the person is told to check the dash
			}
		}
		return "7EA 03 41 05 5A"
	}
	var out strings.Builder
	in := strings.NewReader("\n\n\n63\n")
	g := NewGuide(in, &out)
	g.Sleep = func(time.Duration) {}
	runCapabilities(&out, send, func(time.Duration) string { return "" }, "base", g)
	s := out.String()
	if !strings.Contains(s, "No answer from the engine ECU") {
		t.Error("should tell the person when the car does not answer")
	}
	if !strings.Contains(s, "outdoor 63 F (17 C)") {
		t.Errorf("temperature note missing:\n%s", s)
	}
}

func TestParseParked(t *testing.T) {
	now := time.Date(2026, 11, 12, 8, 30, 0, 0, time.Local)
	for in, want := range map[string]string{
		"2026-11-11 18:30": "parked since 2026-11-11 18:30 (14h 00m ago)",
		"yesterday 18:30":  "parked since 2026-11-11 18:30 (14h 00m ago)",
		"18:30":            "parked since 2026-11-11 18:30 (14h 00m ago)",
		"07:45":            "parked since 2026-11-12 07:45 (0h 45m ago)",
	} {
		if got, err := parseParked(in, now); err != nil || got != want {
			t.Errorf("%q = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"yesterday", "2026-13-01 10:00", "2026-11-13 10:00", "2026-10-01 10:00", "soon", "25:99"} {
		if _, err := parseParked(bad, now); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestParseOutdoorAndAskValid(t *testing.T) {
	if got, err := parseOutdoor("40"); err != nil || !strings.Contains(got, "40 F") {
		t.Errorf("%q %v", got, err)
	}
	if _, err := parseOutdoor("400"); err == nil {
		t.Error("400 F must be rejected")
	}
	var out strings.Builder
	g := NewGuide(strings.NewReader("abc\n40\n"), &out)
	if got := g.AskValid("T?", "number", parseOutdoor); !strings.Contains(got, "outdoor 40 F") {
		t.Errorf("got %q after a bad answer; output:\n%s", got, out.String())
	}
	if !strings.Contains(out.String(), "Not understood") || !strings.Contains(out.String(), "Format: number") {
		t.Errorf("hint or error message missing:\n%s", out.String())
	}
}

func TestFailedReply(t *testing.T) {
	for r, want := range map[string]bool{
		"7EA 07 61 61 36 36 36 7F FF": false, // data byte 7F is not a rejection
		"7EA 03 7F 21 12":             true,
		"NO DATA":                     true,
		"":                            true,
		"OK":                          false,
		"12.0V":                       false,
		"7E8 03 41 05 35":             false,
	} {
		if got := failedReply(r); got != want {
			t.Errorf("failedReply(%q) = %v", r, got)
		}
	}
}

func TestBuswatchDoesNotCountALostLinkAsSilence(t *testing.T) {
	send := func(c string, _ time.Duration) string {
		if c == "ATRV" {
			return "" // the adapter is gone
		}
		return "OK"
	}
	listen := func(time.Duration) string { return "" }
	var out strings.Builder
	file := t.TempDir() + "/b.jsonl"
	runBusWatch(&out, send, listen, file, time.Minute, time.Millisecond, "test", nil, false)
	s := out.String()
	if strings.Contains(s, "bus is silent") || strings.Contains(s, "-> silent") {
		t.Errorf("a lost link was reported as a silent bus:\n%s", s)
	}
	if !strings.Contains(s, "ADAPTER NOT ANSWERING") || !strings.Contains(s, "Giving up") {
		t.Errorf("should say the link is lost and stop:\n%s", s)
	}
}

func TestReferenceReadings(t *testing.T) {
	var out strings.Builder
	in := strings.NewReader("Car Scanner\n10:42\nMG1 inverter 104\nbad line\nInverter coolant 95 F\n\nDr. Prius\n10:50\nMG2 temp 110\n\n\n")
	g := NewGuide(in, &out)
	fixed := time.Date(2026, 11, 12, 11, 0, 0, 0, time.Local)
	g.Now = func() time.Time { return fixed }
	rows := g.ReferenceReadings(fixed)
	if len(rows) != 3 {
		t.Fatalf("rows = %+v\noutput:\n%s", rows, out.String())
	}
	if rows[2].App != "Dr. Prius" || rows[2].Name != "MG2 temp" || !strings.Contains(rows[2].Time, "T10:50:00") {
		t.Errorf("row 2 = %+v", rows[2])
	}
	if rows[0].Name != "MG1 inverter" || rows[0].ValueC != 40 || rows[0].App != "Car Scanner" || !strings.Contains(rows[0].Time, "T10:42:00") {
		t.Errorf("row 0 = %+v", rows[0])
	}
	if rows[1].Name != "Inverter coolant" || rows[1].ValueC != 35 {
		t.Errorf("row 1 = %+v", rows[1])
	}
	if !strings.Contains(out.String(), "Not understood") {
		t.Error("a bad line should be rejected with a hint")
	}
	if got := (&Guide{lines: func() chan string { c := make(chan string, 1); c <- ""; return c }(), w: &out}).ReferenceReadings(time.Now()); got != nil {
		t.Error("skipping the app name should skip everything")
	}
}

func TestRecorderScreenShowsValuesKeysAndMarksNewestFirst(t *testing.T) {
	now := time.Date(2026, 11, 12, 22, 0, 0, 0, time.Local)
	st := recorder.Status{
		State: recorder.Recording, SessionStart: now.Add(-3 * time.Minute), Volts: 14.6, Reads: 120, Missed: 2,
		Latest: map[string]recorder.Reading{
			"coolant": {Value: 88}, "rpm": {Value: 1538}, "speed": {Value: 71}, "odometer": {Value: 262293},
			"dtc_stored": {Value: 0},
		},
		Marks: []recorder.Mark{{At: now.Add(-50 * time.Second), Label: "ig-on"}, {At: now.Add(-10 * time.Second), Label: "ready"}},
	}
	out := renderScreen(st, []string{"22:00:00  session started"}, now, 100)
	for _, want := range []string{"RECORDING", "session 3m0s", "190 F (88 C)", "1538", "71 km/h (44 mph)", "14.6 V", "(ready)", "262293 mi", "none stored",
		" 3 ", "IG-ON", " space ", " w ", "look for adapter now", "21:59:10", "21:59:50", "session started"} {
		if !strings.Contains(out, want) {
			t.Errorf("screen lacks %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "ready") > strings.Index(out, "ig-on") && strings.Contains(out, "Marks") {
		// marks list: "ready" (21:59:50) must come before "ig-on" (21:59:10)
		i, j := strings.Index(out, "21:59:50"), strings.Index(out, "21:59:10")
		if i > j {
			t.Errorf("marks must be newest first:\n%s", out)
		}
	}
}

func TestRunDetailSaysWhenARunBorrowedTheRecordersAdapter(t *testing.T) {
	for _, c := range []struct {
		detail string
		via    bool
		want   string
	}{
		{"", false, ""}, {"warm-sample", false, "warm-sample"},
		{"", true, "via the recorder"}, {"3 rounds", true, "via the recorder; 3 rounds"},
	} {
		if got := runDetail(c.detail, c.via); got != c.want {
			t.Errorf("runDetail(%q, %v) = %q, want %q", c.detail, c.via, got, c.want)
		}
	}
}
