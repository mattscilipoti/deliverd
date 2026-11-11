// hybridlog.go: obdx -hybridlog, a read-only time-series logger for finding the
// hybrid system's temperature parameters. Every round it reads a set of context
// values (coolant from both ECUs, rpm, speed, load, throttle, run time, voltage,
// ambient) and every service-21 block that answered on the hybrid ECU (7E2) and
// the engine ECU (7E0) in probe2.log, and appends one JSON line per reply with
// its own timestamp. It decodes nothing: the payload is stored as hex so any
// reader can decode it later (coolmon, the notes' analysis, other apps).
//
// Only services 01 and 21 are ever sent (checked in code). The 7E2 and 7E0 lists
// below leave out blocks that were all zero in every capture; their sources are
// probe2.log (7E2 and 7E0 sweeps) and sweep3.log (the 712 alias of 7E2).
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"obdx/events"
)

var blocks7E2 = []string{
	"2100", "2101", "2106", "2120", "2121", "2126", "213E", "213F",
	"2140", "2141", "2144", "2146", "2160", "2161", "2162", "2167",
	"2168", "2170", "2171", "2174", "2175", "2179", "217C", "217D",
	"2180", "2181", "2187", "218A", "218E", "2192", "2195", "2198",
	"219B", "21A0", "21A1", "21A2", "21B0", "21B1", "21B3", "21B5",
	"21C0", "21C1", "21C2", "21D1", "21E0", "21E1", "21E2",
}

var blocks7E0 = []string{
	"2100", "2101", "2103", "2104", "2105", "2106", "2120", "2123",
	"2124", "2126", "2133", "2137", "2139", "213A", "213C", "2140",
	"2141", "2145", "2146", "2149", "2154", "2155", "2157", "2160",
	"2180", "21A0", "21A1", "21A2", "21A4", "21A7", "21A8", "21A9",
	"21AA", "21AB", "21AC", "21AF", "21B0", "21C0", "21C1", "21C2",
	"21C3", "21C4", "21C5", "21C6", "21C7", "21E0", "21E1", "21E2",
}

// contextPIDs are mode-01 reads sent to the broadcast ID 7DF: both ECUs answer,
// so one request gives the engine ECU (7E8) and hybrid ECU (7EA) values.
var contextPIDs = []string{"0105", "010C", "010D", "0104", "0111", "011F", "0142", "0146", "010F"}

// HybridRow is one JSONL line: one reply from one ECU to one request.
type HybridRow struct {
	Time    string `json:"time"` // RFC3339 with milliseconds, local, taken when the reply arrived
	Session string `json:"session"`
	Round   int    `json:"round"`
	Header  string `json:"header"`            // request ID the adapter was set to (7DF, 7E2, 7E0)
	Request string `json:"request"`           // e.g. 21C3, 0105
	From    string `json:"from,omitempty"`    // responding ECU ID, e.g. 7EA
	Payload string `json:"payload,omitempty"` // reassembled reply bytes as hex, starting with the service byte (61 ...) or 7F
	Err     string `json:"err,omitempty"`     // "no data", "timeout" ...
	Note    string `json:"note,omitempty"`    // only on the first row of a session
}

var hexByte = regexp.MustCompile(`^[0-9A-Fa-f]{2}$`)

// assemble reassembles ISO-TP replies per responding ID from ELM327 text with
// headers on (ATH1): single frames (0n), first frames (10 ll), consecutive (2n).
func assemble(text string) map[string][]int {
	out := map[string][]int{}
	want := map[string]int{} // declared length from a first frame
	defer func() {           // drop the padding in the last consecutive frame
		for id, n := range want {
			if len(out[id]) > n {
				out[id] = out[id][:n]
			}
		}
	}()
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		for len(f) > 0 {
			// A line can hold several frames when the adapter joins them: split at each 3-digit ID.
			if len(f[0]) != 3 {
				break
			}
			id, rest := f[0], f[1:]
			end := len(rest)
			for i, t := range rest {
				if len(t) == 3 {
					end = i
					break
				}
			}
			var b []int
			for _, t := range rest[:end] {
				if !hexByte.MatchString(t) {
					break
				}
				var n int
				fmt.Sscanf(t, "%x", &n)
				b = append(b, n)
			}
			if len(b) > 0 {
				switch b[0] >> 4 {
				case 0:
					if n := b[0] & 0xF; n <= len(b)-1 {
						out[id] = append(out[id], b[1:1+n]...)
					} else {
						out[id] = append(out[id], b[1:]...)
					}
				case 1:
					if len(b) > 2 {
						want[id] = (b[0]&0xF)<<8 | b[1]
						out[id] = append(out[id], b[2:]...)
					}
				case 2:
					out[id] = append(out[id], b[1:]...)
				}
			}
			f = rest[end:]
		}
	}
	return out
}

func hexOf(b []int) string {
	s := make([]string, len(b))
	for i, x := range b {
		s[i] = fmt.Sprintf("%02X", x)
	}
	return strings.Join(s, " ")
}

// readOnly reports whether a request uses only services 01 or 21. Nothing else is ever sent.
func readOnly(req string) bool {
	return len(req) >= 4 && (strings.HasPrefix(req, "01") || strings.HasPrefix(req, "21"))
}

func runHybridLog(send func(string, time.Duration) string, file string, rounds, every int, note string) {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		fatal("create log folder: " + err.Error())
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		fatal("open log: " + err.Error())
	}
	defer f.Close()
	session := time.Now().Format("20060102-150405")
	rows := 0
	emit := func(r HybridRow) {
		b, _ := json.Marshal(r)
		f.Write(append(b, '\n'))
		rows++
	}
	query := func(round int, header, req string) {
		if !readOnly(req) {
			panic("hybridlog: refusing non-read request " + req)
		}
		text := send(req, 3*time.Second)
		ts := time.Now().Format("2006-01-02T15:04:05.000-07:00")
		got := assemble(text)
		if len(got) == 0 {
			e := "no data"
			if strings.Contains(text, "timeout") {
				e = "timeout"
			}
			emit(HybridRow{Time: ts, Session: session, Round: round, Header: header, Request: req, Err: e})
			return
		}
		for id, b := range got {
			emit(HybridRow{Time: ts, Session: session, Round: round, Header: header, Request: req, From: id, Payload: hexOf(b)})
		}
	}
	for _, c := range initCmds {
		send(c, 8*time.Second)
	}
	for r := 1; r <= rounds; r++ {
		start := time.Now()
		if r == 1 {
			emit(HybridRow{Time: start.Format("2006-01-02T15:04:05.000-07:00"), Session: session, Round: 0, Header: "-", Request: "-", Note: note})
		}
		send("ATSH7DF", 4*time.Second)
		for _, p := range contextPIDs {
			query(r, "7DF", p)
		}
		send("ATSH7E2", 4*time.Second)
		for _, p := range blocks7E2 {
			query(r, "7E2", p)
		}
		send("ATSH7E0", 4*time.Second)
		for _, p := range blocks7E0 {
			query(r, "7E0", p)
		}
		send("ATSH7DF", 4*time.Second)
		// One more coolant and context reading at the end of the round, so heat that
		// changed during the round is visible.
		for _, p := range []string{"0105", "010C", "010D"} {
			query(r, "7DF", p)
		}
		fmt.Println(stamped(fmt.Sprintf("hybridlog round %d/%d done in %s (%d rows so far)", r, rounds, time.Since(start).Round(time.Second), rows)))
		if r < rounds {
			next := start.Add(time.Duration(every) * time.Second)
			for time.Now().Before(next) {
				time.Sleep(200 * time.Millisecond)
			}
		}
	}
	setOutcome(events.ResultOK, fmt.Sprintf("%d rounds, %d rows -> %s", rounds, rows, file), rows)
	fmt.Println(stamped("hybridlog done: " + file))
}
