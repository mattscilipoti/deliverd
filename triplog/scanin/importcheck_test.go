package main

import (
	"strings"
	"testing"
)

func TestVerifyingARowAnswersItsSuspicionsButNotItsErrors(t *testing.T) {
	doc := obj{"date": "2026-10-29", "session": obj{"started_at": "09:00", "ended_at": "23:00"}, "rows": []any{
		obj{"id": "r1", "time": "09:30", "action": "pickup", "vendor": "V", "confidence": 40.0},
		obj{"id": "r2", "time": "09:40", "action": "pickup", "vendor": "V", "confidence": 40.0, "verified": true},
		obj{"id": "r3", "time": "09:50", "odometer": "9o", "verified": true}, // not a number: an error, whatever was verified
	}}
	c := CheckPage(doc)
	if len(c.Questions) != 1 || c.Questions[0].Row != "r1" {
		t.Errorf("questions = %+v, want only the unverified row's", c.Questions)
	}
	if len(c.Blocking) != 1 {
		t.Errorf("blocking = %+v, want the odometer that is not a number", c.Blocking)
	}
}

func TestABlankTimeOrActionIsAQuestionToVerifyNotAnError(t *testing.T) {
	doc := obj{"date": "2026-10-29", "session": obj{"started_at": "09:00", "ended_at": "23:00"}, "rows": []any{
		obj{"id": "r1", "time": "", "action": "pickup", "vendor": "V"},
		obj{"id": "r2", "time": "09:40", "action": ""},
		obj{"id": "r3", "time": "", "action": "", "verified": true}, // verified as blank there
	}}
	c := CheckPage(doc)
	if len(c.Blocking) != 0 || len(c.Questions) != 2 || c.Questions[0].Row != "r1" || c.Questions[1].Row != "r2" {
		t.Errorf("blocking %+v questions %+v", c.Blocking, c.Questions)
	}
}

func TestATripTooFastOrTooFarIsAQuestionAboutTheReading(t *testing.T) {
	doc := obj{"date": "2026-10-29", "session": obj{"started_at": "09:00", "start_odometer": 100.0, "ended_at": "23:00"}, "rows": []any{
		obj{"id": "r1", "time": "09:30", "odometer": 110.0, "action": "pickup", "vendor": "V"}, // 10 mi in 30 min: fine
		obj{"id": "r2", "time": "09:40", "odometer": 160.0, "action": "delivery"},              // 50 mi in 10 min: 300 mph
		obj{"id": "r3", "time": "12:00", "odometer": 230.0, "action": "pickup", "vendor": "V"}, // 70 mi in 140 min: 30 mph, but a long hop
	}}
	c := CheckPage(doc)
	got := map[string]string{}
	for _, q := range c.Questions {
		got[q.Row] = q.Text
	}
	if len(c.Blocking) != 0 || len(c.Questions) != 2 {
		t.Fatalf("blocking %+v questions %+v", c.Blocking, c.Questions)
	}
	if !strings.Contains(got["r2"], "mph") || !strings.Contains(got["r3"], "one hop") || got["r1"] != "" {
		t.Errorf("questions = %+v", got)
	}
}

func TestTwoEntriesAtTheSameTimeAndReadingAreAskedAboutAsADuplicate(t *testing.T) {
	doc := obj{"date": "2026-10-29", "session": obj{"started_at": "09:00", "ended_at": "23:00"}, "rows": []any{
		obj{"id": "r1", "time": "17:55", "odometer": 100122.0, "action": "home"},
		obj{"id": "r2", "time": "17:55", "odometer": 100122.0, "action": "home", "added": true},
	}}
	c := CheckPage(doc)
	if len(c.Blocking) != 0 || len(c.Questions) != 1 || c.Questions[0].Row != "r2" || !strings.Contains(c.Questions[0].Text, "duplicate") {
		t.Errorf("blocking %+v questions %+v", c.Blocking, c.Questions)
	}
}
