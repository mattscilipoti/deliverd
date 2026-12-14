// probe.go: the unattended odometer probe behind obdx -probe. Sends only read
// requests (tester present, mode 01/09, mode 21/22 reads) to each candidate
// ECU header and logs every reply, so the log can be analysed offline.
package main

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// headers are the 11-bit CAN request IDs to try; replies come from ID+8.
var headers = []string{"7C0", "7C2", "7C4", "7D0", "7B0", "7E0", "7E2", "7E4", "7A0"}

// requests are sent to each header in order. All are read-only.
var requests = []string{"3E00", "0100", "2101", "2102", "2103", "2201", "22F190", "22F186"}

func runProbe(w io.Writer, send func(string, time.Duration) string, note string) {
	log := func(cmd string, d time.Duration) string {
		fmt.Fprintf(w, "\n> %s\n", cmd)
		r := send(cmd, d)
		fmt.Fprintf(w, "%s\n", r)
		return r
	}
	fmt.Fprintf(w, "# obdx probe %s\n# note: %s\n", time.Now().Format(time.RFC3339), note)
	for _, c := range initCmds {
		log(c, 8*time.Second)
	}
	log("ATDP", 4*time.Second)
	log("0100", 8*time.Second)
	// Standard odometer PID: walk the supported-PID chain, then ask for A6 directly.
	for _, c := range []string{"0120", "0140", "0160", "0180", "01A0", "01A6"} {
		log(c, 5*time.Second)
	}
	log("0902", 8*time.Second) // VIN
	for _, h := range headers {
		fmt.Fprintf(w, "\n=== header %s (reply expected from %s) ===\n", h, replyID(h))
		log("ATSH"+h, 4*time.Second)
		for _, r := range requests {
			log(r, 4*time.Second)
		}
	}
	sweep(w, send, "7C0", "21")
	log("ATSH7DF", 4*time.Second)
	fmt.Fprintln(w, "\n# done")
}

// replyID returns the response ID for a request ID (request + 8).
func replyID(h string) string {
	var n int
	fmt.Sscanf(h, "%x", &n)
	return fmt.Sprintf("%X", n+8)
}

// oneLine flattens a multi-line reply for the compact sweep table.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// sweep sends svc+00 .. svc+FF to one header and logs one line per ID. For
// service 21 a positive reply starts 61 xx; 7F 21 12 means that local ID is unsupported.
func sweep(w io.Writer, send func(string, time.Duration) string, header, svc string) {
	fmt.Fprintf(w, "\n=== sweep %s service %s, IDs 00-FF ===\n", header, svc)
	send("ATSH"+header, 4*time.Second)
	for id := 0; id <= 0xFF; id++ {
		cmd := fmt.Sprintf("%s%02X", svc, id)
		fmt.Fprintf(w, "%s -> %s\n", cmd, oneLine(send(cmd, 3*time.Second)))
	}
}

// runSweeps is phase 2 (obdx -sweep): service 21 on the other ECUs that answered,
// service 1A (read ECU identification) on the meter, and the OBD distance PIDs.
func runSweeps(w io.Writer, send func(string, time.Duration) string, note string) {
	log := func(cmd string, d time.Duration) {
		fmt.Fprintf(w, "\n> %s\n%s\n", cmd, send(cmd, d))
	}
	fmt.Fprintf(w, "# obdx sweeps %s\n# note: %s\n", time.Now().Format(time.RFC3339), note)
	for _, c := range initCmds {
		log(c, 8*time.Second)
	}
	// Distance PIDs from the engine/hybrid ECUs (not the odometer, but context).
	for _, c := range []string{"0121", "0131"} {
		log(c, 5*time.Second)
	}
	sweep(w, send, "7C0", "1A")
	for _, h := range []string{"7C4", "7D0", "7B0", "7E0", "7E2"} {
		sweep(w, send, h, "21")
	}
	log("ATSH7DF", 4*time.Second)
	fmt.Fprintln(w, "\n# done")
}

// runScan is obdx -scan: find every ECU on the bus by trying each 11-bit request
// ID 700-7F7 with two harmless reads. Replies come from ID+8. Read-only.
func runScan(w io.Writer, send func(string, time.Duration) string, note string) {
	fmt.Fprintf(w, "# obdx scan %s\n# note: %s\n", time.Now().Format(time.RFC3339), note)
	for _, c := range initCmds {
		fmt.Fprintf(w, "> %s -> %s\n", c, oneLine(send(c, 8*time.Second)))
	}
	for id := 0x700; id <= 0x7F7; id++ {
		h := fmt.Sprintf("%X", id)
		send("ATSH"+h, 3*time.Second)
		for _, req := range []string{"0100", "2100"} {
			r := oneLine(send(req, 3*time.Second))
			if r != "NO DATA" {
				fmt.Fprintf(w, "%s %s -> %s\n", h, req, r)
			}
		}
	}
	send("ATSH7DF", 4*time.Second)
	fmt.Fprintln(w, "\n# done (IDs not listed gave NO DATA)")
}

// runSession is obdx -session: ask the meter ECU (7C0) for a diagnostic session,
// and if it accepts, repeat the 21 and 1A sweeps inside it. Only start-session
// requests 10 01 / 10 03 / 10 81 are used: no security access, no programming
// session, no writes, no DTC clearing. The session is re-requested every 16 IDs
// so it does not time out mid-sweep.
func runSession(w io.Writer, send func(string, time.Duration) string, note string) {
	fmt.Fprintf(w, "# obdx session %s\n# note: %s\n", time.Now().Format(time.RFC3339), note)
	for _, c := range initCmds {
		fmt.Fprintf(w, "> %s -> %s\n", c, oneLine(send(c, 8*time.Second)))
	}
	send("ATSH7C0", 4*time.Second)
	for _, sess := range []string{"1001", "1003", "1081"} {
		r := oneLine(send(sess, 4*time.Second))
		fmt.Fprintf(w, "\n=== session %s -> %s ===\n", sess, r)
		if !strings.Contains(r, " 50 ") {
			fmt.Fprintln(w, "(not accepted, skipping sweeps)")
			continue
		}
		for _, svc := range []string{"21", "1A", "22"} {
			fmt.Fprintf(w, "--- service %s inside session %s ---\n", svc, sess)
			for id := 0; id <= 0xFF; id++ {
				if id%16 == 0 {
					send(sess, 3*time.Second)
				}
				cmd := fmt.Sprintf("%s%02X", svc, id)
				r := oneLine(send(cmd, 3*time.Second))
				if !strings.Contains(r, " 7F ") { // log only non-rejections
					fmt.Fprintf(w, "%s -> %s\n", cmd, r)
				}
			}
		}
		send("1001", 3*time.Second) // back to the default session
	}
	send("ATSH7DF", 4*time.Second)
	fmt.Fprintln(w, "\n# done")
}

// runSweepList is obdx -sweep -hdrs a,b,c [-svc 22]: sweep of just those request IDs.
func runSweepList(w io.Writer, send func(string, time.Duration) string, ids []string, svc, note string) {
	fmt.Fprintf(w, "# obdx sweep-list %s\n# note: %s\n", time.Now().Format(time.RFC3339), note)
	for _, c := range initCmds {
		fmt.Fprintf(w, "> %s -> %s\n", c, oneLine(send(c, 8*time.Second)))
	}
	for _, h := range ids {
		sweep(w, send, strings.TrimSpace(h), svc)
	}
	send("ATSH7DF", 4*time.Second)
	fmt.Fprintln(w, "\n# done")
}

// runListen is obdx -listen: passive capture of whatever frames the bus carries
// at the OBD port (ELM327 ATMA). It transmits nothing onto the bus. The log gets
// a per-ID summary (frame count, distinct payloads) followed by the raw lines.
func runListen(w io.Writer, send func(string, time.Duration) string, listen func(time.Duration) string, d time.Duration, note string) {
	fmt.Fprintf(w, "# obdx listen %s for %s\n# note: %s\n", time.Now().Format(time.RFC3339), d, note)
	for _, c := range initCmds {
		fmt.Fprintf(w, "> %s -> %s\n", c, oneLine(send(c, 8*time.Second)))
	}
	raw := listen(d)
	counts := map[string]int{}
	distinct := map[string]map[string]bool{}
	var lines []string
	for _, l := range strings.Split(raw, "\n") {
		l = strings.TrimSpace(strings.ReplaceAll(l, ">", ""))
		if l == "" {
			continue
		}
		lines = append(lines, l)
		f := strings.Fields(l)
		if len(f) >= 2 && len(f[0]) == 3 {
			counts[f[0]]++
			if distinct[f[0]] == nil {
				distinct[f[0]] = map[string]bool{}
			}
			distinct[f[0]][strings.Join(f[1:], " ")] = true
		}
	}
	ids := make([]string, 0, len(counts))
	for id := range counts {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	fmt.Fprintf(w, "\n=== summary: %d lines, %d IDs ===\n", len(lines), len(ids))
	for _, id := range ids {
		fmt.Fprintf(w, "%s frames=%d distinct=%d\n", id, counts[id], len(distinct[id]))
	}
	fmt.Fprintf(w, "\n=== raw ===\n%s\n", strings.Join(lines, "\n"))
	send("ATSH7DF", 4*time.Second)
	fmt.Fprintln(w, "\n# done")
}

type frame struct {
	id   string
	data string
}

// canMapLeft is the time left in a phase of total equal steps when done of them took elapsed (0 when nothing is done yet or all are).
func canMapLeft(done, total int, elapsed time.Duration) time.Duration {
	if done <= 0 || done >= total {
		return 0
	}
	return time.Duration(float64(elapsed) / float64(done) * float64(total-done))
}

// shortDur says a duration to the nearest second under a minute, else to the nearest minute ("45s", "9m").
func shortDur(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Round(time.Second)/time.Second))
	}
	return fmt.Sprintf("%dm", int((d+30*time.Second)/time.Minute))
}

// parseFrames reads ATMA output lines ("7E8 06 41 ..."), dropping markers like
// "<DATA ERROR", "BUFFER FULL" and "STOPPED".
func parseFrames(raw string) []frame {
	var out []frame
	for _, l := range strings.Split(raw, "\n") {
		f := strings.Fields(strings.ReplaceAll(l, ">", ""))
		if len(f) < 2 || len(f[0]) != 3 {
			continue
		}
		var bytes []string
		for _, t := range f[1:] {
			if len(t) != 2 {
				break
			}
			bytes = append(bytes, t)
		}
		if len(bytes) > 0 {
			out = append(out, frame{f[0], strings.Join(bytes, " ")})
		}
	}
	return out
}

// runCanMap is obdx -canmap -secs N. Unfiltered ATMA overflows the ELM buffer on a
// busy bus, so: (1) walk every 16-ID group (ATCF/ATCM) for ~1.2s to find active
// IDs, then (2) capture each active ID alone (ATCRA) for N seconds. The log gets
// a per-ID table (frames, distinct payloads, first/last payload). Passive only.
//
// progress (nil: none) gets short status lines for the person at the terminal, not for the log: which phase, how many steps are done,
// the time elapsed and about how much is left (see canMapLeft). A busy bus (a GM car had 95 active IDs) takes over 10 minutes.
func runCanMap(w io.Writer, send func(string, time.Duration) string, listen func(time.Duration) string, perID time.Duration, note string, progress func(string)) {
	if progress == nil {
		progress = func(string) {}
	}
	fmt.Fprintf(w, "# obdx canmap %s perID=%s\n# note: %s\n", time.Now().Format(time.RFC3339), perID, note)
	for _, c := range initCmds {
		fmt.Fprintf(w, "> %s -> %s\n", c, oneLine(send(c, 8*time.Second)))
	}
	active := map[string]bool{}
	send("ATCM7F0", 3*time.Second)
	const groups = 0x80
	progress(fmt.Sprintf("canmap: phase 1 of 2, finding the active IDs (%d groups of 16); then each ID found is captured alone for %s", groups, perID))
	start1 := time.Now()
	for g := 0; g < groups; g++ {
		if g > 0 && g%8 == 0 {
			el := time.Since(start1)
			// Each ID found costs the capture time plus about a second to set the filter: said as "at least", more IDs may come.
			later := time.Duration(len(active)) * (perID + time.Second)
			progress(fmt.Sprintf("canmap: phase 1 of 2, group %d of %d, %s elapsed, about %s left in this phase, then at least %s for the %d IDs found so far",
				g, groups, shortDur(el), shortDur(canMapLeft(g, groups, el)), shortDur(later), len(active)))
		}
		cf := send(fmt.Sprintf("ATCF%03X", g*16), 3*time.Second)
		raw := listen(1200 * time.Millisecond)
		frames := parseFrames(raw)
		for _, f := range frames {
			active[f.id] = true
		}
		var notes []string
		for _, l := range strings.Split(raw, "\n") {
			l = strings.TrimSpace(l)
			if l != "" && l != "STOPPED" && len(parseFrames(l)) == 0 {
				notes = append(notes, l)
			}
		}
		fmt.Fprintf(w, "group %03X: ATCF->%s frames=%d notes=%q\n", g*16, oneLine(cf), len(frames), notes)
	}
	ids := make([]string, 0, len(active))
	for id := range active {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	fmt.Fprintf(w, "\n=== active IDs found (%d): %s ===\n", len(ids), strings.Join(ids, " "))
	send("ATCM000", 3*time.Second)
	send("ATCF000", 3*time.Second)

	fmt.Fprintf(w, "\n=== per-ID captures ===\n")
	progress(fmt.Sprintf("canmap: phase 2 of 2, capturing %d IDs for %s each: about %s", len(ids), perID, shortDur(time.Duration(len(ids))*(perID+time.Second))))
	start2 := time.Now()
	for k, id := range ids {
		if k > 0 && k%10 == 0 {
			el := time.Since(start2)
			progress(fmt.Sprintf("canmap: phase 2 of 2, ID %d of %d, %s elapsed, about %s left", k, len(ids), shortDur(el), shortDur(canMapLeft(k, len(ids), el))))
		}
		send("ATCRA"+id, 3*time.Second)
		frames := parseFrames(listen(perID))
		seen := map[string]int{}
		var order []string
		for _, f := range frames {
			if f.id != id {
				continue
			}
			if seen[f.data] == 0 {
				order = append(order, f.data)
			}
			seen[f.data]++
		}
		n := 0
		for _, c := range seen {
			n += c
		}
		fmt.Fprintf(w, "%s frames=%d distinct=%d\n", id, n, len(order))
		for i, d := range order {
			if i >= 10 {
				fmt.Fprintf(w, "    ... %d more\n", len(order)-10)
				break
			}
			fmt.Fprintf(w, "    %s  x%d\n", d, seen[d])
		}
	}
	send("ATCRA", 3*time.Second)
	send("ATAR", 3*time.Second)
	fmt.Fprintln(w, "\n# done")
}

// runOdo is obdx -odo: read the odometer from the broadcast frame with CAN ID 611
// (bytes 5-7, big-endian = miles on the 2013 Prius v; matched the dash exactly).
// Passive: it transmits nothing onto the bus.
func runOdo(w io.Writer, send func(string, time.Duration) string, listen func(time.Duration) string) {
	for _, c := range initCmds {
		send(c, 8*time.Second)
	}
	send("ATCRA611", 3*time.Second)
	frames := parseFrames(listen(4 * time.Second))
	send("ATCRA", 3*time.Second)
	send("ATAR", 3*time.Second)
	var vals []int
	for _, f := range frames {
		var b []int
		for _, t := range strings.Fields(f.data) {
			var n int
			fmt.Sscanf(t, "%x", &n)
			b = append(b, n)
		}
		if f.id == "611" && len(b) >= 8 {
			vals = append(vals, b[5]<<16|b[6]<<8|b[7])
		}
	}
	if len(vals) == 0 {
		fmt.Fprintln(w, "no 611 frames seen (ignition on? adapter connected?)")
		return
	}
	mi := vals[len(vals)-1]
	fmt.Fprintf(w, "odometer: %d mi (about %.0f km) from %d frames at %s\n",
		mi, float64(mi)*1.609344, len(vals), time.Now().Format(time.RFC3339))
}
