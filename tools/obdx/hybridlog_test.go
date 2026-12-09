package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAssembleMultiFrame(t *testing.T) {
	// The real 7E0 21C3 reply from probe2.log, flattened onto one line as the log has it.
	text := "7E8 10 1B 61 C3 82 5D 75 61 7E8 21 00 00 FF 00 FF 00 FF 7E8 22 8A 58 8C 55 8D 5F 86 7E8 23 62 00 FF 00 FF 00 FF"
	got := assemble(text)["7E8"]
	want := "61 C3 82 5D 75 61 00 00 FF 00 FF 00 FF 8A 58 8C 55 8D 5F 86 62 00 FF 00 FF 00 FF"
	if len(got) != 27 || hexOf(got) != want {
		t.Fatalf("got %d bytes: %s", len(got), hexOf(got))
	}
}

func TestAssembleOtherCases(t *testing.T) {
	two := assemble("7E8 03 41 05 5A\n7EA 03 41 05 58")
	if hexOf(two["7E8"]) != "41 05 5A" || hexOf(two["7EA"]) != "41 05 58" {
		t.Fatalf("two ECUs: %v", two)
	}
	if got := assemble("7EA 03 7F 21 12"); hexOf(got["7EA"]) != "7F 21 12" {
		t.Fatalf("negative response: %v", got)
	}
	if got := assemble("NO DATA"); len(got) != 0 {
		t.Fatalf("NO DATA should give nothing: %v", got)
	}
	// 7E2 21 01 reply split over frames, as printed with line breaks.
	if got := assemble("7EA 10 18 61 01 92 34 43 37\n7EA 21 65 4D 14 00 00 02 7B\n7EA 22 31 29 51 80 19 A7 26\n7EA 23 7E 39 11 A3 00 00 00"); len(got["7EA"]) != 24 {
		t.Fatalf("21 01 length %d", len(got["7EA"]))
	}
}

// Nothing but services 01 and 21 may ever be requested.
func TestOnlyReadRequests(t *testing.T) {
	var all []string
	all = append(all, contextPIDs...)
	all = append(all, blocks7E2...)
	all = append(all, blocks7E0...)
	for _, r := range all {
		if !readOnly(r) {
			t.Errorf("request %q is not a service 01/21 read", r)
		}
	}
	for _, bad := range []string{"04", "1003", "2701", "2E01", "2F01", "3E00", "22F190", ""} {
		if readOnly(bad) {
			t.Errorf("%q must be refused", bad)
		}
	}
	if len(blocks7E2) < 40 || len(blocks7E0) < 40 {
		t.Errorf("block lists look truncated: %d, %d", len(blocks7E2), len(blocks7E0))
	}
}

func TestRunHybridLogWritesRows(t *testing.T) {
	var sent []string
	send := func(cmd string, _ time.Duration) string {
		sent = append(sent, cmd)
		switch {
		case strings.HasPrefix(cmd, "AT"):
			return "OK"
		case cmd == "0105":
			return "7E8 03 41 05 5A\n7EA 03 41 05 58"
		case cmd == "21C3":
			return "NO DATA"
		case cmd == "2101":
			return "7EA 10 18 61 01 92 34 43 37\n7EA 21 65 4D 14 00 00 02 7B\n7EA 22 31 29 51 80 19 A7 26\n7EA 23 7E 39 11 A3 00 00 00"
		}
		return "7EA 03 7F 21 12"
	}
	file := filepath.Join(t.TempDir(), "x", "h.jsonl")
	runHybridLog(send, file, 1, 1, "cold, parked, ambient 12 C")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var rows []HybridRow
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var r HybridRow
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("bad line %q: %v", l, err)
		}
		rows = append(rows, r)
	}
	if rows[0].Round != 0 || rows[0].Note != "cold, parked, ambient 12 C" {
		t.Errorf("first row should carry the note: %+v", rows[0])
	}
	got := map[string]string{}
	for _, r := range rows {
		got[r.Header+" "+r.Request+" "+r.From] = r.Payload + r.Err
	}
	for k, want := range map[string]string{
		"7DF 0105 7E8": "41 05 5A", "7DF 0105 7EA": "41 05 58",
		"7E2 2101 7EA": "61 01 92 34 43 37 65 4D 14 00 00 02 7B 31 29 51 80 19 A7 26 7E 39 11 A3",
		"7E2 2161 7EA": "7F 21 12",
	} {
		if got[k] != want {
			t.Errorf("%s: got %q want %q", k, got[k], want)
		}
	}
	for _, c := range sent {
		if !strings.HasPrefix(c, "AT") && !readOnly(c) {
			t.Errorf("sent a non-read request: %q", c)
		}
	}
}
