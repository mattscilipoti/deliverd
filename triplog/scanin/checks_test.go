package main

import (
	"encoding/json"
	"testing"
)

func TestEnsureChecks(t *testing.T) {
	var doc obj
	src := `{"date_doubt":"year","legend_guess":{"R":"roadie","HD":"Home Depot"},"rows":[
	 {"doubt":["time"],"doubt_note":"smudged","flags":["time_missing","session_start"]},
	 {"flags":["needs_review","x"]},
	 {"flags":["break"]}]}`
	if err := json.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	EnsureChecks(doc)
	checks := doc["checks"].([]any)
	var kinds []string
	for _, c := range checks {
		kinds = append(kinds, str(c.(obj), "kind"))
	}
	want := []string{"date", "legend", "doubt", "time_missing", "review", "x"}
	if len(kinds) != len(want) {
		t.Fatalf("kinds %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("kinds %v, want %v", kinds, want)
		}
	}
	// A doubt about an empty fill-in field, and a "missing" flag, are auto items; a plain review is not.
	if checks[2].(obj)["auto"] != true || checks[3].(obj)["auto"] != true || checks[4].(obj)["auto"] == true {
		t.Errorf("auto flags: %v %v %v", checks[2], checks[3], checks[4])
	}
	if f := strList(checks[3].(obj), "fields"); len(f) != 1 || f[0] != "time" {
		t.Errorf("time_missing fields %v", f)
	}
	if got := str(checks[1].(obj), "text"); got != "Confirm abbreviations: HD = Home Depot, R = roadie" {
		t.Errorf("legend text %q", got)
	}
	if id := str(doc["rows"].([]any)[2].(obj), "id"); id != "r3" {
		t.Errorf("row id %q", id)
	}
	// Existing checks are never regenerated, so resolved state survives.
	doc["checks"].([]any)[0].(obj)["resolved"] = true
	EnsureChecks(doc)
	if len(doc["checks"].([]any)) != len(want) || doc["checks"].([]any)[0].(obj)["resolved"] != true {
		t.Error("checks regenerated")
	}
}

func TestEnsureOriginalsKeepsTheFirstReadingOnly(t *testing.T) {
	var doc obj
	src := `{"rows":[{"id":"r1","time":"12:18","pay_cents":1762,"note":"x"},{"id":"r2","added":true,"time":"13:00"}]}`
	if err := json.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	if !EnsureOriginals(doc) {
		t.Fatal("nothing recorded")
	}
	rows := doc["rows"].([]any)
	r1, r2 := rows[0].(obj), rows[1].(obj)
	orig, _ := r1["orig"].(obj)
	if orig["time"] != "12:18" || orig["pay_cents"] != float64(1762) || orig["odometer"] != nil {
		t.Errorf("orig = %v", orig)
	}
	if _, has := r2["orig"]; has {
		t.Error("a row added by hand has no original reading")
	}
	r1["time"] = "12:10" // a correction made in review
	if EnsureOriginals(doc) {
		t.Error("recorded again")
	}
	if r1["orig"].(obj)["time"] != "12:18" {
		t.Errorf("the original changed with the edit: %v", r1["orig"])
	}
}

func TestEnsureGapKindsConvertsTheOldTrueFalse(t *testing.T) {
	var doc obj
	src := `{"rows":[{"id":"r1","gap_before":true},{"id":"r2","gap_before":false},{"id":"r3","gap_before":true,"gap_kind":"delay"},{"id":"r4"}]}`
	if err := json.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	if !EnsureGapKinds(doc) {
		t.Fatal("nothing converted")
	}
	rows := doc["rows"].([]any)
	want := []string{"off", "worked", "delay", ""}
	for i, w := range want {
		m := rows[i].(obj)
		if str(m, "gap_kind") != w {
			t.Errorf("row %d gap_kind = %q, want %q", i+1, str(m, "gap_kind"), w)
		}
		if _, has := m["gap_before"]; has {
			t.Errorf("row %d still has gap_before", i+1)
		}
	}
	if EnsureGapKinds(doc) {
		t.Error("converted twice")
	}
}

func TestEnsureOriginalsKeepsThePagesFirstReadingToo(t *testing.T) {
	doc := obj{"date": "2026-01-05", "session": obj{"started_at": "09:05", "start_odometer": 100000.0}, "rows": []any{}}
	if !EnsureOriginals(doc) {
		t.Fatal("the first call records the page")
	}
	doc["date"] = "2026-01-06"
	doc["session"].(obj)["started_at"] = "09:10"
	if EnsureOriginals(doc) {
		t.Error("the page's first reading is kept, not recorded again")
	}
	o := doc["orig_page"].(obj)
	if o["date"] != "2026-01-05" || o["started_at"] != "09:05" || o["start_odometer"] != 100000.0 || o["ended_at"] != nil {
		t.Errorf("orig_page = %+v", o)
	}
}
