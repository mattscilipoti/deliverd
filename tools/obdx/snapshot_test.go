package main

import (
	"testing"
	"time"
)

func TestPidBytes(t *testing.T) {
	got := pidBytes("7E8 03 41 05 5A\n7EA 03 41 05 58", 0x05)
	if got["7E8"][0] != 0x5A || got["7EA"][0] != 0x58 {
		t.Fatalf("got %v", got)
	}
	if v := pidBytes("7E8 04 41 0C 0B B8", 0x0C)["7E8"]; len(v) != 2 || (v[0]*256+v[1])/4 != 750 {
		t.Fatalf("rpm %v", v)
	}
	if len(pidBytes("NO DATA", 0x05)) != 0 {
		t.Fatal("NO DATA should give nothing")
	}
}

func TestDtcList(t *testing.T) {
	if got := dtcList("7E8 02 43 00", 0x43); len(got) != 0 {
		t.Fatalf("no codes: %v", got)
	}
	// 43, count 1, 01 33 = P0133
	if got := dtcList("7E8 04 43 01 01 33", 0x43); len(got) != 1 || got[0] != "P0133" {
		t.Fatalf("one code: %v", got)
	}
	// 03 00 = P0300; 43 count 2
	if got := dtcList("7E8 06 43 02 03 00 01 71", 0x43); len(got) != 2 || got[0] != "P0300" || got[1] != "P0171" {
		t.Fatalf("two codes: %v", got)
	}
}

func TestDecide(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.Local)
	gap := 60 * time.Minute
	cur := Snapshot{Time: now.Format(time.RFC3339), EngineOK: true, OdometerMi: ip(1), DTCStored: []string{}}
	warmAt := func(ago time.Duration) Snapshot {
		return Snapshot{Time: now.Add(-ago).Format(time.RFC3339), EngineOK: true, DTCStored: []string{}}
	}
	if r := decide(cur, nil, false, 4, gap); r != "warm-sample" {
		t.Fatalf("first warm: %q", r)
	}
	if r := decide(cur, []Snapshot{warmAt(2 * time.Hour)}, false, 4, gap); r != "warm-sample" {
		t.Fatalf("second warm, 2h later: %q", r)
	}
	if r := decide(cur, []Snapshot{warmAt(10 * time.Minute)}, false, 4, gap); r != "" {
		t.Fatalf("too soon after the last warm sample: %q", r)
	}
	four := []Snapshot{warmAt(5 * time.Hour), warmAt(4 * time.Hour), warmAt(3 * time.Hour), warmAt(2 * time.Hour)}
	if r := decide(cur, four, false, 4, gap); r != "" {
		t.Fatalf("daily limit reached: %q", r)
	}
	old := Snapshot{Time: now.Add(-8 * 24 * time.Hour).Format(time.RFC3339), DTCStored: []string{}}
	cold := Snapshot{Time: now.Format(time.RFC3339), OdometerMi: ip(1), DTCStored: []string{}}
	if r := decide(cold, []Snapshot{old}, false, 4, gap); r != "weekly" {
		t.Fatalf("weekly: %q", r)
	}
	changed := Snapshot{Time: now.Format(time.RFC3339), DTCStored: []string{"P0300"}}
	recent := Snapshot{Time: now.Add(-time.Hour).Format(time.RFC3339), DTCStored: []string{}}
	if r := decide(changed, []Snapshot{recent}, false, 4, gap); r != "dtc-change" {
		t.Fatalf("dtc: %q", r)
	}
	if r := decide(cold, []Snapshot{recent}, true, 4, gap); r != "forced" {
		t.Fatalf("forced: %q", r)
	}
}
