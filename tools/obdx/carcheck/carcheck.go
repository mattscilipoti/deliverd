// Package carcheck is the one-shot check of a car you might buy: connect, read what the car will
// say about itself once, and print a plain report. It reads only (services 01, 03, 07, 09, 0A), never
// clears anything, and is shared by the laptop command (obdx -check) and the phone's Check button,
// so both give the same answer.
//
// It reports facts, not a verdict. A clean reading is not a clean bill of health: a seller can clear
// codes, and a head gasket fails gradually. Observations only say what the numbers could mean.
//
// What it reads, all standard SAE J1979 unless marked:
//   - VIN (09 02), with its check digit tested (North American cars only; others show "n/a")
//   - the warning lamp (MIL) and the ECU's own code count (01 01)
//   - stored (03), pending (07) and permanent (0A) trouble codes, per ECU, multi-frame replies included
//   - readiness monitors (01 01): which self-tests the car supports and which have not run
//   - how long ago the codes were cleared: distance (01 31), minutes (01 4E), warm-ups (01 30), and
//     distance driven with the lamp on (01 21)
//   - odometer, Prius only (broadcast CAN ID 611, see OBD-NOTES.md), when asked for
//   - a few live values for context: coolant, ambient, battery volts, rpm
//
// The decoding is unit-tested on made-up replies. Only the "no codes" reply and the Prius VIN reply
// have been seen on a real car so far [unverified for real codes and the clear-history PIDs].
package carcheck

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"obdx/units"
)

// Options says what to read.
type Options struct {
	Init     []string // adapter start-up commands (the vehicle profile's)
	Odometer bool     // read the Prius odometer from broadcast ID 611
	Note     string   // free text kept with the result (the listing, the seller, the dash odometer)
}

// Monitor is one readiness monitor.
type Monitor struct {
	Name     string `json:"name"`
	Complete bool   `json:"complete"` // the test has run since the codes were last cleared
}

// Result is everything read. A nil pointer or an absent list means "not read" (no reply), never zero.
type Result struct {
	Time string `json:"time"`
	Note string `json:"note,omitempty"`

	VIN         string    `json:"vin,omitempty"`
	VINCheckOK  *bool     `json:"vin_check_ok,omitempty"`
	ModelYear   int       `json:"model_year,omitempty"`
	MIL         *bool     `json:"mil_on,omitempty"`
	ECUCodeCnt  *int      `json:"ecu_code_count,omitempty"` // the engine ECU's own count in 01 01
	Monitors    []Monitor `json:"monitors,omitempty"`
	Compression bool      `json:"compression_ignition,omitempty"` // monitor list not decoded (diesel layout)

	// Trouble codes per list, per ECU id. An ECU that answered with none has an empty slice; one that
	// did not answer has no key. That difference is the point: "no reply" is not "clean".
	Stored    map[string][]string `json:"dtc_stored"`
	Pending   map[string][]string `json:"dtc_pending"`
	Permanent map[string][]string `json:"dtc_permanent"`

	KmSinceClear      *int `json:"km_since_clear,omitempty"`      // 01 31
	MinSinceClear     *int `json:"min_since_clear,omitempty"`     // 01 4E
	WarmupsSinceClear *int `json:"warmups_since_clear,omitempty"` // 01 30
	KmWithMIL         *int `json:"km_with_mil,omitempty"`         // 01 21

	OdometerMi *int     `json:"odometer_mi,omitempty"`
	CoolantC   *int     `json:"coolant_c,omitempty"`
	AmbientC   *int     `json:"ambient_c,omitempty"`
	VoltageV   *float64 `json:"voltage_v,omitempty"`
	RPM        *int     `json:"rpm,omitempty"`
}

// JSON is the result as one line, for the log file.
func (r Result) JSON() string { b, _ := json.Marshal(r); return string(b) }

// ecuName labels the usual 11-bit reply IDs.
var ecuName = map[string]string{"7E8": "engine", "7E9": "transmission", "7EA": "hybrid", "7EB": "battery", "7EC": "ECU 5"}

func ecuLabel(id string) string {
	if n, ok := ecuName[id]; ok {
		return id + " " + n
	}
	return id
}

// payloads turns a reply (adapter text with headers on, one frame per line) into one reassembled
// payload per ECU: single frames, and first frame (1x) plus consecutive frames (2x) joined and cut to
// the stated length. Lines that are not frames ("SEARCHING...", "NO DATA", "7F ..." included as data)
// are ignored; a frame sequence that never completes yields what arrived.
func payloads(text string) map[string][]int {
	out := map[string][]int{}
	want := map[string]int{}
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n") {
		f := strings.Fields(l)
		if len(f) < 2 || len(f[0]) != 3 {
			continue
		}
		var id string
		if _, err := fmt.Sscanf(f[0], "%x", new(int)); err != nil {
			continue
		}
		id = strings.ToUpper(f[0])
		var b []int
		for _, t := range f[1:] {
			var n int
			if len(t) != 2 {
				break
			}
			if _, err := fmt.Sscanf(t, "%x", &n); err != nil {
				break
			}
			b = append(b, n)
		}
		if len(b) == 0 {
			continue
		}
		switch b[0] >> 4 {
		case 0: // single frame
			n := b[0] & 0xF
			if n > len(b)-1 {
				n = len(b) - 1
			}
			out[id] = append(out[id], b[1:1+n]...)
		case 1: // first frame
			if len(b) < 2 {
				continue
			}
			want[id] = (b[0]&0xF)<<8 | b[1]
			out[id] = append([]int(nil), b[2:]...)
		case 2: // consecutive frame
			out[id] = append(out[id], b[1:]...)
		}
	}
	for id, n := range want {
		if len(out[id]) > n {
			out[id] = out[id][:n]
		}
	}
	return out
}

// decodeDTC lists the codes in a mode 03/07/0A payload: the response service byte, a count byte,
// then 2-byte codes. Empty pairs (00 00) are padding. The result is never nil.
func decodeDTC(p []int, respSvc int) []string {
	codes := []string{}
	if len(p) < 2 || p[0] != respSvc {
		return codes
	}
	for i := 2; i+1 < len(p); i += 2 {
		a, c := p[i], p[i+1]
		if a == 0 && c == 0 {
			continue
		}
		codes = append(codes, fmt.Sprintf("%c%d%X%02X", "PCBU"[a>>6], (a>>4)&3, a&0xF, c))
	}
	return codes
}

// codeList reads one trouble-code list from every ECU that answers it.
func codeList(send func(string, time.Duration) string, cmd string, respSvc int) map[string][]string {
	out := map[string][]string{}
	for id, p := range payloads(send(cmd, 6*time.Second)) {
		if len(p) >= 2 && p[0] == respSvc {
			out[id] = decodeDTC(p, respSvc)
		}
	}
	return out
}

// pid returns the data bytes of a mode 01 reply from the engine ECU 7E8, or nil.
func pid(send func(string, time.Duration) string, p int) []int {
	d, ok := payloads(send(fmt.Sprintf("01%02X", p), 4*time.Second))["7E8"]
	if !ok || len(d) < 3 || d[0] != 0x41 || d[1] != p {
		return nil
	}
	return d[2:]
}

var sparkMonitors = [8]string{"Catalyst", "Heated catalyst", "Evaporative system", "Secondary air", "A/C refrigerant",
	"Oxygen sensor", "Oxygen sensor heater", "EGR / VVT"}

// decodeStatus reads PID 01 01: A bit 7 is the lamp, bits 0-6 the ECU's count of codes; B bits 0-2 say which
// continuous monitors are supported and bits 4-6 which of them are not complete; B bit 3 says compression
// ignition (diesel list, not decoded here); C bits say which of the others are supported and D bits which are not complete.
func decodeStatus(d []int, r *Result) {
	if len(d) < 4 {
		return
	}
	mil, n := d[0]&0x80 != 0, d[0]&0x7F
	r.MIL, r.ECUCodeCnt = &mil, &n
	if d[1]&0x08 != 0 {
		r.Compression = true
		return
	}
	for i, name := range []string{"Misfire", "Fuel system", "Components"} {
		if d[1]&(1<<i) != 0 {
			r.Monitors = append(r.Monitors, Monitor{name, d[1]&(1<<(4+i)) == 0})
		}
	}
	for i, name := range sparkMonitors {
		if d[2]&(1<<i) != 0 {
			r.Monitors = append(r.Monitors, Monitor{name, d[3]&(1<<i) == 0})
		}
	}
}

// vinYear maps the 10th VIN character to a model year, 2010 to 2039 (digits are 2001 to 2009; the year
// letters repeat every 30 years, and a North American car after 2010 has a letter or digit here).
func vinYear(c byte) int {
	const letters = "ABCDEFGHJKLMNPRSTVWXY" // no I, O, Q, U, Z
	if i := strings.IndexByte(letters, c); i >= 0 {
		return 2010 + i
	}
	if c >= '1' && c <= '9' {
		return 2001 + int(c-'1')
	}
	return 0
}

// vinCheckOK tests the check digit (position 9), which North American VINs must carry.
func vinCheckOK(v string) bool {
	if len(v) != 17 {
		return false
	}
	const letters = "ABCDEFGHJKLMNPRSTUVWXYZ"
	vals := [23]int{1, 2, 3, 4, 5, 6, 7, 8, 1, 2, 3, 4, 5, 7, 9, 2, 3, 4, 5, 6, 7, 8, 9}
	weights := [17]int{8, 7, 6, 5, 4, 3, 2, 10, 0, 9, 8, 7, 6, 5, 4, 3, 2}
	sum := 0
	for i := 0; i < 17; i++ {
		c := v[i]
		var n int
		switch {
		case c >= '0' && c <= '9':
			n = int(c - '0')
		case strings.IndexByte(letters, c) >= 0:
			n = vals[strings.IndexByte(letters, c)]
		default:
			return false
		}
		sum += n * weights[i]
	}
	want := byte('0' + sum%11)
	if sum%11 == 10 {
		want = 'X'
	}
	return v[8] == want
}

// decodeVIN reads the 09 02 reply: 49 02 <count> then the 17 ASCII characters.
func decodeVIN(text string) string {
	for _, p := range payloads(text) {
		if len(p) >= 4 && p[0] == 0x49 && p[1] == 0x02 {
			var sb strings.Builder
			for _, c := range p[3:] {
				if c >= '0' && c <= 'Z' || c == ' ' {
					if c != ' ' {
						sb.WriteByte(byte(c))
					}
				}
			}
			return sb.String()
		}
	}
	return ""
}

// Run does the check. send and listen are the adapter (a recorder's or a direct link). It sends the
// start-up commands first, so it can be the first thing to talk to the adapter.
func Run(send func(string, time.Duration) string, listen func(time.Duration) string, o Options) Result {
	for _, c := range o.Init {
		t := 6 * time.Second
		if c == "ATZ" {
			t = 10 * time.Second
		}
		send(c, t)
	}
	r := Result{Time: time.Now().Format(time.RFC3339), Note: o.Note}

	// The first request after start-up makes the adapter search for the protocol; give it time.
	send("0100", 10*time.Second)

	r.VIN = decodeVIN(send("0902", 8*time.Second))
	if len(r.VIN) == 17 {
		ok := vinCheckOK(r.VIN)
		r.VINCheckOK = &ok
		r.ModelYear = vinYear(r.VIN[9])
	}
	if d := pid(send, 0x01); d != nil {
		decodeStatus(d, &r)
	}
	r.Stored = codeList(send, "03", 0x43)
	r.Pending = codeList(send, "07", 0x47)
	r.Permanent = codeList(send, "0A", 0x4A)

	two := func(p int) *int {
		if d := pid(send, p); len(d) >= 2 {
			v := d[0]<<8 | d[1]
			return &v
		}
		return nil
	}
	r.KmSinceClear = two(0x31)
	r.MinSinceClear = two(0x4E)
	r.KmWithMIL = two(0x21)
	if d := pid(send, 0x30); len(d) >= 1 {
		v := d[0]
		r.WarmupsSinceClear = &v
	}
	if d := pid(send, 0x05); len(d) >= 1 {
		v := d[0] - 40
		r.CoolantC = &v
	}
	if d := pid(send, 0x46); len(d) >= 1 {
		v := d[0] - 40
		r.AmbientC = &v
	} else if d, ok := payloads(send("0146", 4*time.Second))["7EA"]; ok && len(d) >= 3 && d[0] == 0x41 && d[1] == 0x46 {
		v := d[2] - 40 // the Prius answers ambient from the hybrid ECU
		r.AmbientC = &v
	}
	if d := pid(send, 0x42); len(d) >= 2 {
		v := float64(d[0]<<8|d[1]) / 1000
		r.VoltageV = &v
	}
	if d := pid(send, 0x0C); len(d) >= 2 {
		v := (d[0]<<8 | d[1]) / 4
		r.RPM = &v
	}
	if o.Odometer && listen != nil {
		send("ATCRA611", 3*time.Second)
		text := listen(4 * time.Second)
		send("ATCRA", 3*time.Second)
		send("ATAR", 3*time.Second)
		for _, l := range strings.Split(text, "\n") {
			f := strings.Fields(l)
			if len(f) < 9 || f[0] != "611" {
				continue
			}
			var b []int
			for _, t := range f[1:] {
				var n int
				fmt.Sscanf(t, "%x", &n)
				b = append(b, n)
			}
			if len(b) >= 8 {
				v := b[5]<<16 | b[6]<<8 | b[7]
				r.OdometerMi = &v
			}
		}
	}
	return r
}

func mi(km int) string { return fmt.Sprintf("%.0f mi (%d km)", float64(km)/1.609344, km) }

// sortedKeys gives the ECU ids of a list in a stable order.
func sortedKeys(m map[string][]string) []string {
	var k []string
	for id := range m {
		k = append(k, id)
	}
	sort.Strings(k)
	return k
}

func (r Result) codeLine(name string, m map[string][]string) string {
	if len(m) == 0 {
		return fmt.Sprintf("  %-9s no reply (this car or ECU may not offer the list; that is not the same as clean)\n", name)
	}
	var sb strings.Builder
	for _, id := range sortedKeys(m) {
		if len(m[id]) == 0 {
			fmt.Fprintf(&sb, "  %-9s none (%s)\n", name, ecuLabel(id))
		} else {
			fmt.Fprintf(&sb, "  %-9s %s (%s)\n", name, strings.Join(m[id], " "), ecuLabel(id))
		}
	}
	return sb.String()
}

func anyCodes(m map[string][]string) bool {
	for _, c := range m {
		if len(c) > 0 {
			return true
		}
	}
	return false
}

// Observations are the things in the numbers worth a look. They state what was read and what it can
// mean; none is a verdict, and an empty list does not mean the car is fine.
func (r Result) Observations() []string {
	var o []string
	if r.MIL != nil && *r.MIL {
		o = append(o, "The warning lamp (MIL) is commanded on.")
	}
	if anyCodes(r.Stored) || anyCodes(r.Pending) || anyCodes(r.Permanent) {
		o = append(o, "There are trouble codes (above). Look each up for this model; a misfire code (P0300 to P0304) has many causes and is not by itself a head-gasket verdict.")
	}
	if anyCodes(r.Permanent) && !anyCodes(r.Stored) {
		o = append(o, "A permanent code with no stored code: stored codes may have been cleared. A scan tool cannot clear a permanent code; only the car can, after the fault is gone and the test passes.")
	}
	inc := 0
	for _, m := range r.Monitors {
		if !m.Complete {
			inc++
		}
	}
	if inc > 0 {
		s := fmt.Sprintf("%d readiness monitor(s) have not completed", inc)
		if r.KmSinceClear != nil {
			s += fmt.Sprintf("; the codes were cleared %s ago (or the battery was disconnected)", mi(*r.KmSinceClear))
		}
		o = append(o, s+". A car whose codes or battery were reset recently shows this until it has been driven enough; ask the seller why, and drive it more before judging. (How much driving the tests need varies by car and by test: not a number this tool knows.)")
	}
	if r.KmWithMIL != nil && *r.KmWithMIL > 0 {
		o = append(o, "It has been driven "+mi(*r.KmWithMIL)+" with the lamp on since it last came on.")
	}
	if r.VINCheckOK != nil && !*r.VINCheckOK {
		o = append(o, "The VIN's check digit does not match. A misread, or a VIN that does not belong to this car: compare it with the dash plate and the title.")
	}
	if r.OdometerMi != nil {
		o = append(o, fmt.Sprintf("The car's own odometer reads %d mi: compare it with the dash and the listing. A mismatch is a rollback flag.", *r.OdometerMi))
	}
	return o
}

// Report is the plain-text report.
func (r Result) Report() string {
	var sb strings.Builder
	w := func(f string, a ...any) { fmt.Fprintf(&sb, f, a...) }
	w("Car check %s\n", r.Time)
	if r.Note != "" {
		w("Note: %s\n", r.Note)
	}
	w("\n")
	switch {
	case r.VIN == "":
		w("VIN:         no reply\n")
	case r.VINCheckOK != nil && *r.VINCheckOK:
		w("VIN:         %s (check digit OK; model year %d by the 10th character)\n", r.VIN, r.ModelYear)
	default:
		w("VIN:         %s (check digit does not match, or not a North American VIN)\n", r.VIN)
	}
	if r.OdometerMi != nil {
		w("Odometer:    %d mi (the car's own, broadcast ID 611)\n", *r.OdometerMi)
	}
	if r.MIL == nil {
		w("Lamp (MIL):  no reply\n")
	} else {
		w("Lamp (MIL):  %s; the ECU counts %d code(s)\n", map[bool]string{true: "ON", false: "off"}[*r.MIL], *r.ECUCodeCnt)
	}
	w("\nTrouble codes\n")
	w("%s%s%s", r.codeLine("stored", r.Stored), r.codeLine("pending", r.Pending), r.codeLine("permanent", r.Permanent))

	w("\nHistory since the codes were last cleared\n")
	if r.KmSinceClear == nil && r.MinSinceClear == nil && r.WarmupsSinceClear == nil {
		w("  no reply (this car does not offer it)\n")
	}
	if r.KmSinceClear != nil {
		w("  driven       %s\n", mi(*r.KmSinceClear))
	}
	if r.MinSinceClear != nil {
		w("  engine time  %d min\n", *r.MinSinceClear)
	}
	if r.WarmupsSinceClear != nil {
		w("  warm-ups     %d\n", *r.WarmupsSinceClear)
	}
	if r.KmWithMIL != nil {
		w("  driven with the lamp on: %s\n", mi(*r.KmWithMIL))
	}

	w("\nReadiness monitors\n")
	switch {
	case r.Compression:
		w("  compression-ignition list, not decoded\n")
	case len(r.Monitors) == 0:
		w("  no reply\n")
	}
	for _, m := range r.Monitors {
		w("  %-22s %s\n", m.Name, map[bool]string{true: "complete", false: "NOT complete"}[m.Complete])
	}

	w("\nLive values (for context)\n")
	if r.CoolantC != nil {
		w("  coolant  %s\n", units.Full(float64(*r.CoolantC)))
	}
	if r.AmbientC != nil {
		w("  ambient  %s\n", units.Full(float64(*r.AmbientC)))
	}
	if r.VoltageV != nil {
		w("  battery  %.1f V\n", *r.VoltageV)
	}
	if r.RPM != nil {
		w("  rpm      %d\n", *r.RPM)
	}
	if r.CoolantC == nil && r.AmbientC == nil && r.VoltageV == nil && r.RPM == nil {
		w("  no reply\n")
	}

	w("\nWorth a look\n")
	obs := r.Observations()
	if len(obs) == 0 {
		w("  Nothing stands out in what the car reported.\n")
	}
	for _, s := range obs {
		w("  - %s\n", s)
	}
	w("\nA clean reading is not a clean bill of health: codes can be cleared, and a head gasket fails gradually. Drive it, and record the drive.\n")
	return sb.String()
}
