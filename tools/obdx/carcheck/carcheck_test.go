package carcheck

import (
	"strings"
	"testing"
	"time"
)

// fake is a scripted adapter: command -> reply text (headers on, one frame per line).
func fake(replies map[string]string) func(string, time.Duration) string {
	return func(cmd string, _ time.Duration) string {
		if r, ok := replies[cmd]; ok {
			return r
		}
		return "NO DATA"
	}
}

func TestVINCheckDigit(t *testing.T) {
	if !vinCheckOK("1M8GDM9AXKP042788") { // the standard worked example
		t.Error("a valid VIN failed")
	}
	if vinCheckOK("1M8GDM9A1KP042788") || vinCheckOK("short") {
		t.Error("an invalid VIN passed")
	}
	if vinYear('D') != 2013 || vinYear('A') != 2010 || vinYear('1') != 2001 {
		t.Errorf("model years: %d %d %d", vinYear('D'), vinYear('A'), vinYear('1'))
	}
}

func TestMultiFrameVIN(t *testing.T) {
	// 1M8GDM9AXKP042788 as three frames: 49 02 01 + 17 chars = 20 bytes (0x14)
	text := "7E8 10 14 49 02 01 31 4D 38 \n7E8 21 47 44 4D 39 41 58 4B \n7E8 22 50 30 34 32 37 38 38 "
	if v := decodeVIN(text); v != "1M8GDM9AXKP042788" {
		t.Errorf("VIN = %q", v)
	}
}

func TestMultiFrameCodes(t *testing.T) {
	// 43 03: P0301 P0302 P0171, 8 bytes => first frame (6 data bytes) + one consecutive frame
	text := "7E8 10 08 43 03 03 01 03 02\n7E8 21 01 71 00 00 00 00 00"
	got := decodeDTC(payloads(text)["7E8"], 0x43)
	if strings.Join(got, " ") != "P0301 P0302 P0171" {
		t.Errorf("codes = %v", got)
	}
}

func TestStatusDecode(t *testing.T) {
	var r Result
	// MIL on, 2 codes; B: misfire+fuel+components supported, misfire incomplete; C: catalyst, evap, O2 supported; D: evap incomplete
	decodeStatus([]int{0x82, 0x07 | 0x10, 0x01 | 0x04 | 0x20, 0x04}, &r)
	if r.MIL == nil || !*r.MIL || *r.ECUCodeCnt != 2 {
		t.Fatalf("MIL/count: %+v", r)
	}
	notDone := map[string]bool{}
	for _, m := range r.Monitors {
		if !m.Complete {
			notDone[m.Name] = true
		}
	}
	if len(r.Monitors) != 6 || !notDone["Misfire"] || !notDone["Evaporative system"] || len(notDone) != 2 {
		t.Errorf("monitors = %+v", r.Monitors)
	}
}

func TestRunAndReport(t *testing.T) {
	s := fake(map[string]string{
		"0902": "7E8 10 14 49 02 01 31 4D 38 \n7E8 21 47 44 4D 39 41 58 4B \n7E8 22 50 30 34 32 37 38 38 ",
		"0101": "7E8 06 41 01 00 07 E1 20 ",
		"03":   "7E8 02 43 00 00 00 00 00 00\n7EA 02 43 00 00 00 00 00 00",
		"07":   "7E8 04 47 01 03 01 00 00 00",
		"0A":   "7E8 04 4A 01 03 01 00 00 00",
		"0131": "7E8 04 41 31 00 0A 00 00",
		"014E": "7E8 04 41 4E 00 05 00 00",
		"0130": "7E8 03 41 30 02 00 00 00",
		"0105": "7E8 03 41 05 6E 00 00 00",
		"0142": "7E8 04 41 42 38 A4 00 00",
		"010C": "7E8 04 41 0C 00 00 00 00",
		"0146": "7EA 03 41 46 3C 00 00 00",
	})
	r := Run(s, nil, Options{Init: []string{"ATZ"}, Note: "test car"})
	if r.VIN != "1M8GDM9AXKP042788" || r.VINCheckOK == nil || !*r.VINCheckOK || r.ModelYear != 2019 {
		t.Errorf("VIN: %+v", r)
	}
	if len(r.Stored["7E8"]) != 0 || len(r.Stored) != 2 {
		t.Errorf("stored should be clean on two ECUs: %v", r.Stored)
	}
	if strings.Join(r.Pending["7E8"], "") != "P0301" || strings.Join(r.Permanent["7E8"], "") != "P0301" {
		t.Errorf("pending %v permanent %v", r.Pending, r.Permanent)
	}
	if r.KmSinceClear == nil || *r.KmSinceClear != 10 || *r.MinSinceClear != 5 || *r.WarmupsSinceClear != 2 {
		t.Errorf("clear history: %+v", r)
	}
	if r.CoolantC == nil || *r.CoolantC != 70 || r.AmbientC == nil || *r.AmbientC != 20 || *r.VoltageV != 14.5 {
		t.Errorf("live: %+v", r)
	}
	rep := r.Report()
	for _, want := range []string{"P0301", "NOT complete", "cleared 6 mi (10 km)", "test car", "not a clean bill of health"} {
		if !strings.Contains(rep, want) {
			t.Errorf("report lacks %q:\n%s", want, rep)
		}
	}
}

func TestNoReplyIsNotClean(t *testing.T) {
	r := Run(fake(nil), nil, Options{})
	rep := r.Report()
	if !strings.Contains(rep, "no reply") || strings.Contains(rep, "none (") {
		t.Errorf("a silent adapter must not read as clean:\n%s", rep)
	}
	if strings.Contains(rep, "Nothing stands out") && r.MIL != nil {
		t.Error("unexpected")
	}
}
