// elm.go: the ELM327 side of coolmon. A Transport sends one request to one ECU
// header and returns the text reply; the parsing here turns reply text (with
// ATH1 headers on) into reassembled ISO-TP payloads, mode-01 / mode-21 data and
// trouble codes. It never sends service 04 (clear codes): coolmon only reads.
package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Transport is a connected adapter (BLE hardware or the simulator).
type Transport interface {
	// Query sets the request header (e.g. "7E0") if it changed, sends cmd
	// (hex, e.g. "010C") and returns the raw reply text.
	Query(header, cmd string, timeout time.Duration) (string, error)
	// Listen monitors broadcast frames for d (ATMA) and returns the text.
	Listen(filterID string, d time.Duration) (string, error)
	Connected() bool
	Close()
}

var ErrNoData = errors.New("no data")

// Frames returns the reassembled ISO-TP payload (service byte first) for every
// responding ID in an ELM reply with headers on, e.g. "7E8 03 41 05 5A".
func Frames(text string) map[string][]byte {
	type acc struct {
		want int
		b    []byte
	}
	got := map[string]*acc{}
	order := []string{}
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n") {
		f := strings.Fields(l)
		if len(f) < 2 || len(f[0]) != 3 {
			continue
		}
		var b []byte
		okLine := true
		for _, t := range f[1:] {
			var n int
			if len(t) != 2 {
				okLine = false
				break
			}
			if _, err := fmt.Sscanf(t, "%x", &n); err != nil {
				okLine = false
				break
			}
			b = append(b, byte(n))
		}
		if !okLine || len(b) == 0 {
			continue
		}
		a := got[f[0]]
		switch b[0] >> 4 {
		case 0:
			n := int(b[0] & 0xF)
			if n > len(b)-1 {
				n = len(b) - 1
			}
			if a == nil {
				order = append(order, f[0])
			}
			got[f[0]] = &acc{want: n, b: b[1 : 1+n]}
		case 1:
			if len(b) < 2 {
				continue
			}
			if a == nil {
				order = append(order, f[0])
			}
			got[f[0]] = &acc{want: int(b[0]&0xF)<<8 | int(b[1]), b: append([]byte{}, b[2:]...)}
		case 2:
			if a != nil {
				a.b = append(a.b, b[1:]...)
			}
		}
	}
	out := map[string][]byte{}
	for _, id := range order {
		a := got[id]
		if len(a.b) > a.want {
			a.b = a.b[:a.want]
		}
		out[id] = a.b
	}
	return out
}

// Positive returns the data bytes after "<service+0x40> <pid>" from the first
// ECU that answered positively, or an error describing the failure.
func Positive(text string, svc, pid int) ([]byte, error) {
	u := strings.ToUpper(text)
	for _, bad := range []string{"NO DATA", "UNABLE TO CONNECT", "BUS BUSY", "CAN ERROR", "BUS ERROR", "WRITE FAILED", "STOPPED"} {
		if strings.Contains(u, bad) {
			return nil, fmt.Errorf("%s", strings.ToLower(bad))
		}
	}
	for _, p := range Frames(text) {
		if len(p) >= 3 && p[0] == byte(svc+0x40) && p[1] == byte(pid) {
			return p[2:], nil
		}
		if len(p) >= 3 && p[0] == 0x7F {
			return nil, fmt.Errorf("negative response %02X", p[2])
		}
	}
	return nil, ErrNoData
}

// ParseDTCs decodes a mode 03 / 07 / 0A reply (response service 43 / 47 / 4A).
func ParseDTCs(text string, respSvc int) ([]string, error) {
	u := strings.ToUpper(text)
	if strings.Contains(u, "NO DATA") {
		return []string{}, nil // an ECU with no codes may also answer 43 00
	}
	codes := []string{}
	seen := false
	for _, p := range Frames(text) {
		if len(p) < 2 || p[0] != byte(respSvc) {
			continue
		}
		seen = true
		body := p[1:]
		// Mode 03 replies carry a count byte first on CAN; the pairs follow.
		if len(body)%2 == 1 {
			body = body[1:]
		}
		for i := 0; i+1 < len(body); i += 2 {
			a, c := body[i], body[i+1]
			if a == 0 && c == 0 {
				continue
			}
			codes = append(codes, fmt.Sprintf("%c%d%X%02X", "PCBU"[a>>6], (a>>4)&3, a&0xF, c))
		}
	}
	if !seen {
		return nil, ErrNoData
	}
	return codes, nil
}

// CoolingCodes are the codes worth calling out (meanings per SAE J2012 / Toyota
// hybrid practice; confirm in the repair manual). Anything else is still logged.
var CoolingCodes = map[string]string{
	"P0115": "Engine coolant temperature circuit", "P0116": "ECT circuit range/performance",
	"P0117": "ECT circuit low", "P0118": "ECT circuit high", "P0119": "ECT circuit intermittent",
	"P0125": "Insufficient coolant temperature for closed loop", "P0128": "Thermostat: coolant below regulating temperature",
	"P0217": "Engine over-temperature condition", "P0480": "Cooling fan 1 control circuit", "P0481": "Cooling fan 2 control circuit",
	"P0A93": "Inverter cooling system performance", "P0A94": "DC/DC converter performance",
	"P0300": "Random/multiple cylinder misfire (head-gasket watch)", "P0301": "Cylinder 1 misfire",
	"P0302": "Cylinder 2 misfire", "P0303": "Cylinder 3 misfire", "P0304": "Cylinder 4 misfire",
}

// ELM scheduler helpers ------------------------------------------------------

// readVal decodes one numeric value from data bytes: raw = big-endian bytes at
// [off, off+n); value = raw*scale + add.
func readVal(data []byte, off, n int, scale, add float64) (float64, bool) {
	if off < 0 || n < 1 || off+n > len(data) {
		return 0, false
	}
	var raw float64
	for _, b := range data[off : off+n] {
		raw = raw*256 + float64(b)
	}
	return raw*scale + add, true
}

func sscanHex(s string, n *int) (int, error) { return fmt.Sscanf(s, "%x", n) }
