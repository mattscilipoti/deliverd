package main

import "testing"

func TestVerifyingARowAnswersItsSuspicionsButNotItsErrors(t *testing.T) {
	doc := obj{"date": "2026-10-29", "session": obj{"started_at": "09:00"}, "rows": []any{
		obj{"id": "r1", "time": "09:30", "action": "pickup", "confidence": 40.0},
		obj{"id": "r2", "time": "09:40", "action": "pickup", "confidence": 40.0, "verified": true},
		obj{"id": "r3", "time": "09:50", "verified": true}, // no action: an error, whatever was verified
	}}
	c := CheckPage(doc)
	if len(c.Questions) != 1 || c.Questions[0].Row != "r1" {
		t.Errorf("questions = %+v, want only the unverified row's", c.Questions)
	}
	if len(c.Blocking) != 1 {
		t.Errorf("blocking = %+v, want the missing action", c.Blocking)
	}
}
