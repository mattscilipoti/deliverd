// experiments.go: two read-only experiments that settle questions the recorder
// design depends on (see DATA-STORE.md, "TODO" and the budget finding).
//
//	obdx -capabilities   how long the adapter takes for each kind of command, and whether
//	                     a header switch (ATSH) is cheaper than a request. Needs ignition ON.
//	obdx -buswatch       sends NOTHING to the car: listens passively (ATMA) and reads the
//	                     adapter's own voltage (ATRV) to find out whether the CAN bus is
//	                     silent when the car is off and how soon traffic appears after
//	                     it wakes. You mark what you do by typing a word and pressing Enter.
//
// Only AT commands and services 01 and 21 are sent (checked in code).
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"obdx/elm"
)

// ---- -capabilities ----

type timing struct {
	name     string
	n, fails int
	ms       []float64
}

func (t *timing) stats() (mean, p50, max float64) {
	if len(t.ms) == 0 {
		return
	}
	s := append([]float64(nil), t.ms...)
	sort.Float64s(s)
	sum := 0.0
	for _, v := range s {
		sum += v
	}
	return sum / float64(len(s)), s[len(s)/2], s[len(s)-1]
}

// timeCmds sends each command n times, recording the time to the prompt. A command
// counts as failed when the reply is empty, NO DATA, a negative reply or an error.
// failedReply reports an empty reply, NO DATA, an adapter error or a negative response (first payload
// byte 7F). It looks at the reassembled payload, not the text, so a data byte 7F is not a failure.
func failedReply(r string) bool {
	if strings.TrimSpace(r) == "" || strings.Contains(r, "NO DATA") || strings.Contains(r, "ERROR") || strings.Contains(r, "?") {
		return true
	}
	for _, p := range elm.Assemble(r) {
		if len(p) > 0 && p[0] == 0x7F {
			return true
		}
	}
	return false
}

func timeCmds(send func(string, time.Duration) string, name string, n int, cmds ...string) *timing {
	t := &timing{name: name}
	for i := 0; i < n; i++ {
		for _, c := range cmds {
			if !(strings.HasPrefix(c, "AT") || elm.ReadOnly(c)) {
				panic("experiment would send a non-read command: " + c)
			}
			start := time.Now()
			r := send(c, 4*time.Second)
			t.ms = append(t.ms, float64(time.Since(start).Microseconds())/1000)
			t.n++
			if failedReply(r) {
				t.fails++
			}
		}
	}
	return t
}

func runCapabilities(w io.Writer, send func(string, time.Duration) string, listen func(time.Duration) string, note string, g *Guide) {
	for _, c := range initCmds {
		send(c, 8*time.Second)
	}
	if g != nil {
		probe := func() bool {
			send("ATSH7E0", 4*time.Second)
			return strings.Contains(send("0105", 4*time.Second), "41 05")
		}
		if t := g.capabilitiesIntro(probe); t != "" {
			note = strings.TrimSpace(note + " " + t)
		}
	}
	fmt.Fprintf(w, "# obdx capabilities %s\n# note: %s\n# ignition must be ON (engine off is fine). Sends AT commands and read services 01/21 only.\n",
		time.Now().Format(time.RFC3339), note)
	fmt.Fprintln(w, "\n== identity (adapter-local, no bus traffic) ==")
	for _, c := range []string{"ATI", "AT@1", "ATDP", "ATRV"} {
		fmt.Fprintf(w, "%-5s -> %s\n", c, oneLine(send(c, 4*time.Second)))
	}

	send("ATSH7E0", 4*time.Second)
	var rows []*timing
	rows = append(rows, timeCmds(send, "ATRV (adapter-local)", 20, "ATRV"))
	rows = append(rows, timeCmds(send, "ATSH switch 7E0<->7E2", 10, "ATSH7E2", "ATSH7E0"))
	send("ATSH7E0", 4*time.Second)
	rows = append(rows, timeCmds(send, "7E0 0105 (engine ECU)", 20, "0105"))
	send("ATSH7E2", 4*time.Second)
	rows = append(rows, timeCmds(send, "7E2 0146 (hybrid ECU PID)", 10, "0146"))
	rows = append(rows, timeCmds(send, "7E2 2161 (hybrid block, 5 bytes)", 10, "2161"))
	rows = append(rows, timeCmds(send, "7E2 2101 (hybrid block, 25 bytes)", 10, "2101"))
	send("ATSH7E0", 4*time.Second)

	fmt.Fprintln(w, "\n== timings (ms from sending to the prompt) ==")
	fmt.Fprintf(w, "%-36s %5s %6s %7s %7s %7s\n", "command", "n", "fails", "mean", "median", "max")
	byName := map[string]float64{}
	for _, t := range rows {
		m, p, x := t.stats()
		byName[t.name] = m
		fmt.Fprintf(w, "%-36s %5d %6d %7.0f %7.0f %7.0f\n", t.name, t.n, t.fails, m, p, x)
	}

	// The two schedules the recorder uses, timed as a whole.
	fmt.Fprintln(w, "\n== the recorder's two shapes, timed whole ==")
	fast := timeCmds(send, "fast cycle", 5, "0105", "010C", "010D", "0104", "0111")
	fm, _, fx := fast.stats()
	fmt.Fprintf(w, "fast cycle (5 requests on 7E0), mean of 5 cycles: %.0f ms, worst request %.0f ms, %d failures\n", fm*5, fx, fast.fails)
	var bursts []float64
	bf := 0
	for i := 0; i < 5; i++ {
		start := time.Now()
		send("ATSH7E2", 4*time.Second)
		for _, c := range []string{"0146", "0105", "2101", "2161", "2162", "2170", "2171", "2174", "2175"} {
			r := send(c, 4*time.Second)
			if !strings.Contains(r, "41 ") && !strings.Contains(r, "61 ") {
				bf++
			}
		}
		send("ATSH7E0", 4*time.Second)
		bursts = append(bursts, float64(time.Since(start).Milliseconds()))
	}
	sort.Float64s(bursts)
	fmt.Fprintf(w, "hybrid-ECU burst (2 switches + 9 requests): median %.0f ms, max %.0f ms, %d failed replies; the simulation assumed 1760 ms\n", bursts[len(bursts)/2], bursts[len(bursts)-1], bf)

	fmt.Fprintln(w, "\n== passive listen, 2 s ==")
	fr := parseFrames(listen(2 * time.Second))
	ids := map[string]int{}
	for _, f := range fr {
		ids[f.id]++
	}
	fmt.Fprintf(w, "%d frames, %d distinct IDs\n", len(fr), len(ids))
	send("ATAR", 4*time.Second)

	if r, s := byName["7E0 0105 (engine ECU)"], byName["ATSH switch 7E0<->7E2"]; r > 0 {
		fmt.Fprintf(w, "\n== reading ==\none request about %.0f ms; one header switch about %.0f ms (%.0f%% of a request); implied %.1f requests/s\n", r, s, 100*s/r, 1000/r)
	}
	fmt.Fprintln(w, "\n# done")
	if g != nil {
		g.Say("\nFinished. You can turn the car off.")
	}
}

// ---- -buswatch ----

// busTracker turns per-window observations into silent/active transitions.
type busTracker struct {
	state     string // "", "silent" or "active"
	changedAt time.Time
}

// observe records a window and returns a description of a state change, or "".
func (b *busTracker) observe(at time.Time, frames int) string {
	s := "silent"
	if frames > 0 {
		s = "active"
	}
	if s == b.state {
		return ""
	}
	prev, since := b.state, b.changedAt
	b.state, b.changedAt = s, at
	if prev == "" {
		return "start: bus is " + s
	}
	return fmt.Sprintf("bus %s -> %s (was %s for %s)", prev, s, prev, at.Sub(since).Round(time.Second))
}

// BusRow is one JSONL line of the buswatch file.
type BusRow struct {
	Time   string   `json:"time"`
	Kind   string   `json:"kind"` // cycle, mark, change
	Volts  *float64 `json:"adapter_volts,omitempty"`
	Frames *int     `json:"frames,omitempty"`
	IDs    []string `json:"ids,omitempty"`
	Text   string   `json:"text,omitempty"`
}

func parseVolts(s string) *float64 {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ToUpper(s), "V", ""))
	for _, l := range strings.Split(s, "\n") {
		if v, err := strconv.ParseFloat(strings.TrimSpace(l), 64); err == nil {
			return &v
		}
	}
	return nil
}

// runBusWatch listens for total, in windows of window each, sending nothing to the
// car. Lines typed on stdin are logged as marks. file is a JSONL path.
func runBusWatch(w io.Writer, send func(string, time.Duration) string, listen func(time.Duration) string,
	file string, total, window time.Duration, note string, marks io.Reader, guided bool) {
	w = &lockedWriter{w: w} // the guide script and this loop both print
	awayFor := awayDuration
	for _, c := range initCmds {
		send(c, 8*time.Second)
	}
	f, err := os.Create(file)
	must(err, "create buswatch file")
	defer f.Close()
	var mu sync.Mutex
	emit := func(r BusRow, line string) {
		mu.Lock()
		defer mu.Unlock()
		json.NewEncoder(f).Encode(r)
		if line != "" {
			fmt.Fprintln(w, line)
		}
	}
	stamp := func() string { return time.Now().Format(time.RFC3339Nano) }
	emit(BusRow{Time: stamp(), Kind: "mark", Text: "start: " + note},
		fmt.Sprintf("%s  start. Every reading goes to %s; the screen shows only prompts, marks, bus changes and a status line every 5 minutes. Ctrl-C ends.", time.Now().Format("15:04:05"), file))
	var g *Guide
	scriptDone := make(chan struct{})
	if guided && marks != nil {
		g = NewGuide(marks, w)
		go func() {
			defer close(scriptDone)
			busScript(g, func(at time.Time, label, text string) {
				emit(BusRow{Time: at.Format(time.RFC3339Nano), Kind: "mark", Text: strings.TrimSpace(label + ": " + text)},
					fmt.Sprintf("%s  MARK %s %s", at.Format("15:04:05"), label, text))
			}, awayFor)
		}()
	} else {
		close(scriptDone)
	}
	if marks != nil && g == nil {
		go func() {
			sc := bufio.NewScanner(marks)
			for sc.Scan() {
				if t := strings.TrimSpace(sc.Text()); t != "" {
					emit(BusRow{Time: stamp(), Kind: "mark", Text: t}, fmt.Sprintf("%s  MARK: %s", time.Now().Format("15:04:05"), t))
				}
			}
		}()
	}
	var tr busTracker
	noLink := 0
	lastVolts := "?"
	lastStatus := time.Now()
	const statusEvery = 5 * time.Minute
	const maxNoLink = 20
	end := time.Now().Add(total)
	finished := func() bool {
		select {
		case <-scriptDone:
			return g != nil
		default:
			return false
		}
	}
	for time.Now().Before(end) && !finished() {
		fr := parseFrames(listen(window))
		now := time.Now()
		volts := parseVolts(send("ATRV", 3*time.Second))
		set := map[string]bool{}
		for _, x := range fr {
			set[x.id] = true
		}
		var ids []string
		for id := range set {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		n := len(fr)
		if volts == nil {
			// ATRV is answered by the adapter itself, so no answer means the link is down. That says
			// nothing about the bus, so it must not be logged as silence.
			noLink++
			emit(BusRow{Time: now.Format(time.RFC3339Nano), Kind: "nolink", Text: "adapter did not answer ATRV; this window says nothing about the bus"}, "")
			if noLink == 1 {
				fmt.Fprintf(w, "%s  *** ADAPTER NOT ANSWERING (link lost?). These windows are NOT counted as a silent bus.\n", now.Format("15:04:05"))
			}
			if noLink >= maxNoLink {
				fmt.Fprintf(w, "%s  *** Giving up after %d windows with no answer. Is the laptop still within range of the adapter? Put it in the car, lid open, and run again.\n", now.Format("15:04:05"), noLink)
				break
			}
			continue
		}
		if noLink > 0 {
			fmt.Fprintf(w, "%s  *** adapter answering again after %d windows\n", now.Format("15:04:05"), noLink)
			noLink = 0
		}
		vs := fmt.Sprintf("%.1fV", *volts)
		emit(BusRow{Time: now.Format(time.RFC3339Nano), Kind: "cycle", Volts: volts, Frames: &n, IDs: ids}, "") // log only: the screen is for prompts
		lastVolts = vs
		if now.Sub(lastStatus) >= statusEvery {
			lastStatus = now
			fmt.Fprintf(w, "%s  status: bus %s for %s, adapter %s (readings are in the log)\n", now.Format("15:04:05"), tr.state, now.Sub(tr.changedAt).Round(time.Second), lastVolts)
		}
		if ch := tr.observe(now, n); ch != "" {
			emit(BusRow{Time: now.Format(time.RFC3339Nano), Kind: "change", Text: ch}, fmt.Sprintf("%s  *** %s", now.Format("15:04:05"), ch))
		}
	}
	fmt.Fprintln(w, "# done:", file)
}

// lockedWriter lets two goroutines print to one writer without interleaving or racing.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// runBusWatchGuidedForTest runs the guided watch with the hold times removed.
func runBusWatchGuidedForTest(w io.Writer, send func(string, time.Duration) string, listen func(time.Duration) string, file string, in io.Reader) {
	holdSleep = func(time.Duration) {}
	runBusWatch(w, send, listen, file, time.Minute, time.Millisecond, "test", in, true)
}

// awayDuration is how long the guided wake experiment waits while the person is away.
// It is a variable so tests can shorten it.
var awayDuration = 30 * time.Minute
