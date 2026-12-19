package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestAChangeToTheTermsKeepsTheOldTermsAndTheNew(t *testing.T) {
	at := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
	prev := Route{Pay: 38.09, Miles: 10, Duration: time.Hour, PostedAt: at.Add(-time.Hour)}
	next := prev
	next.Pay = 42.52
	got := Revised(prev, next, at)
	if len(got.Revisions) != 2 || got.Revisions[0].Pay != 38.09 || !got.Revisions[0].From.Equal(prev.PostedAt) ||
		got.Revisions[1].Pay != 42.52 || !got.Revisions[1].From.Equal(at) {
		t.Fatalf("revisions = %+v", got.Revisions)
	}
	again := got
	again.Pay = 44
	if n := len(Revised(got, again, at.Add(time.Hour)).Revisions); n != 3 {
		t.Errorf("a second change gives %d revisions, want 3", n)
	}
}

func TestAnEditThatLeavesTheTermsAloneKeepsNoRevision(t *testing.T) {
	prev := Route{Pay: 10, Miles: 5, Duration: time.Hour}
	next := prev
	next.Notes = "cold items"
	if got := Revised(prev, next, time.Now()); len(got.Revisions) != 0 {
		t.Errorf("revisions = %+v", got.Revisions)
	}
}

func TestRevisionsSurviveSavingAndLoading(t *testing.T) {
	r := Revised(Route{Pay: 1, Miles: 1, Duration: time.Hour}, Route{Pay: 2, Miles: 1, Duration: time.Hour}, time.Now())
	b, _ := json.Marshal(r)
	var back Route
	if err := json.Unmarshal(b, &back); err != nil || len(back.Revisions) != 2 {
		t.Fatalf("err %v, revisions %+v", err, back.Revisions)
	}
}
