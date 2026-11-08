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
