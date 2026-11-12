// Package decode turns the raw bytes the recorder stored for a channel into a
// value. It is the "OBD processor" of ../DATA-STORE.md: pure functions, no I/O.
//
// What a channel's raw payload is:
//   - PID and DTC channels: the reply's data bytes starting at the response
//     service byte, for example 41 05 7B for coolant (service 41, PID 05, A = 7B).
//     Multi-frame replies are already reassembled and cut to their declared length.
//   - odometer: the 8 data bytes of the broadcast CAN frame with ID 611.
//   - hybrid-ECU blocks (hv_*): the reassembled reply; no decoder yet.
//
// A decoder is added only once its meaning is verified (rules in OBD-NOTES.md).
// Each has a version; raise it when the decoding changes, then run store.Redecode.
package decode

import (
	"fmt"
	"strings"
)

// Result is one decoded reading.
type Result struct {
	Value float64 // the number apps use (a count for trouble codes)
	Text  string  // optional detail, e.g. the trouble codes themselves
}

// Decoder decodes one channel.
type Decoder struct {
	Name    string // short description, stored in the channels table
	Version int
	Fn      func(payload []byte) (Result, error)
}

// For returns the decoder for a channel, or false when the channel is raw only.
func For(channel string) (Decoder, bool) {
	d, ok := decoders[channel]
	return d, ok
}

// Channels lists the channels that have a decoder.
func Channels() []string {
	var n []string
	for k := range decoders {
		n = append(n, k)
	}
	return n
}

// pid builds a decoder for a mode 01 reply: 41, the PID, then the data bytes.
func pid(name string, id byte, need int, f func(d []byte) float64) Decoder {
	return Decoder{Name: name, Version: 1, Fn: func(p []byte) (Result, error) {
		if len(p) < 2+need {
			return Result{}, fmt.Errorf("reply too short: %d bytes, need %d", len(p), 2+need)
		}
		if p[0] != 0x41 || p[1] != id {
			return Result{}, fmt.Errorf("not a reply to 01%02X: % X", id, p[:2])
		}
		return Result{Value: f(p[2:])}, nil
	}}
}

var decoders = map[string]Decoder{
	"coolant":        pid("A - 40 (C)", 0x05, 1, func(d []byte) float64 { return float64(d[0]) - 40 }),
	"coolant_hybrid": pid("A - 40 (C)", 0x05, 1, func(d []byte) float64 { return float64(d[0]) - 40 }),
	"ambient":        pid("A - 40 (C)", 0x46, 1, func(d []byte) float64 { return float64(d[0]) - 40 }),
	"intake_air":     pid("A - 40 (C)", 0x0F, 1, func(d []byte) float64 { return float64(d[0]) - 40 }),
	"rpm":            pid("(256A + B) / 4", 0x0C, 2, func(d []byte) float64 { return float64(int(d[0])<<8|int(d[1])) / 4 }),
	"speed":          pid("A (km/h)", 0x0D, 1, func(d []byte) float64 { return float64(d[0]) }),
	"load":           pid("100A / 255 (%)", 0x04, 1, func(d []byte) float64 { return pct(d[0]) }),
	"throttle":       pid("100A / 255 (%)", 0x11, 1, func(d []byte) float64 { return pct(d[0]) }),
	"voltage":        pid("(256A + B) / 1000 (V)", 0x42, 2, func(d []byte) float64 { return float64(int(d[0])<<8|int(d[1])) / 1000 }),
	"run_time":       pid("256A + B (s)", 0x1F, 2, func(d []byte) float64 { return float64(int(d[0])<<8 | int(d[1])) }),
	"odometer":       {Name: "CAN ID 611, bytes 5-7 big-endian (miles)", Version: 1, Fn: odometer},
	"dtc_stored":     dtc("43"),
	"dtc_pending":    dtc("47"),
	"dtc_permanent":  dtc("4A"),
}

// pct converts a one-byte percentage and rounds to 0.1 so the stored value is short.
func pct(a byte) float64 { return float64(int(1000*float64(a)/255+0.5)) / 10 }

func odometer(p []byte) (Result, error) {
	if len(p) != 8 {
		return Result{}, fmt.Errorf("odometer frame has %d bytes, want 8", len(p))
	}
	return Result{Value: float64(int(p[5])<<16 | int(p[6])<<8 | int(p[7]))}, nil
}

// dtc decodes the reply to service 03, 07 or 0A: the response byte, a count, then
// two bytes per code (00 00 is padding). Value is the number of codes; Text lists them.
func dtc(svc string) Decoder {
	var want byte
	fmt.Sscanf(svc, "%X", &want)
	return Decoder{Name: "SAE J1979 code pairs; value = number of codes", Version: 1, Fn: func(p []byte) (Result, error) {
		if len(p) < 2 {
			return Result{}, fmt.Errorf("reply too short: %d bytes", len(p))
		}
		if p[0] != want {
			return Result{}, fmt.Errorf("not a %02X reply: % X", want, p[:1])
		}
		var codes []string
		for i := 2; i+1 < len(p); i += 2 {
			a, c := p[i], p[i+1]
			if a == 0 && c == 0 {
				continue
			}
			codes = append(codes, fmt.Sprintf("%c%d%X%02X", "PCBU"[a>>6], (a>>4)&3, a&0xF, c))
		}
		return Result{Value: float64(len(codes)), Text: strings.Join(codes, " ")}, nil
	}}
}
