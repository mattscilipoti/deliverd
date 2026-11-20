package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func mustDoc(t *testing.T, s string) obj {
	t.Helper()
	var d obj
	if err := json.Unmarshal([]byte(s), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

const base = `{"date":"2026-10-29","session":{"started_at":"09:00"},"tax":{"status":"open","category":{}},
"rows":[{"id":"r1","time":"09:30","odometer":105,"action":"pickup","note":null,"verified":false},{"id":"r2","time":"10:00","action":"deliver"}],
"checks":[{"id":"c1","row":"r1","text":"7 or 2?","resolved":false,"answer":""},{"id":"c2","row":"r2","text":"no odometer","resolved":false,"auto":true}]}`

func TestDiffRecordsCorrectionsAndVerificationsButNotWhatTheAppDid(t *testing.T) {
	old := mustDoc(t, base)
	cur := mustDoc(t, base)
	rows := cur["rows"].([]any)
	rows[0].(obj)["odometer"] = 102.0 // a correction
	rows[0].(obj)["verified"] = true
	rows[0].(obj)["note"] = ""        // null -> "" is not a change
	rows[1].(obj)["odometer"] = 110.0 // filled in by the person too: still a correction (a field of the row)
	cur["rows"] = append(rows, obj{"id": "r3", "time": "11:00", "action": "home"})
	checks := cur["checks"].([]any)
	checks[0].(obj)["resolved"] = true
	checks[1].(obj)["resolved"] = true // filled in by the app
	checks[1].(obj)["resolved_by"] = "auto"
	cur["tax"] = obj{"status": "verified", "start_place": "home", "category": obj{"to_work": "commute"}}
	got := DiffDrafts("p", old, cur)
	var lines []string
	for _, c := range got {
		lines = append(lines, c.Kind+" "+c.Subject+" "+toStr(c.Detail))
	}
	all := strings.Join(lines, "\n")
	for _, want := range []string{
		`correction p#r1 map[field:odometer from:105 to:102]`,
		`verification p#r1 map[verified:true what:row]`,
		`correction p#r2 map[field:odometer from:<nil> to:110]`,
		`correction p#r3 map[field:row from:<nil> to:added]`,
		`verification p#r1 map[answer: check:c1 resolved:true text:7 or 2? what:doubt]`,
		`tax p map[verified:true what:tax verified]`,
		`tax p map[field:start_place from:<nil> to:home]`,
		`tax p map[field:category of to_work from:<nil> to:commute]`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if strings.Contains(all, "c2") || strings.Contains(all, "p#r1 map[field:note") {
		t.Errorf("the app's own fill-in or a null/empty note was recorded:\n%s", all)
	}
	cur["rows"] = cur["rows"].([]any)[:1]
	if all := toStr(DiffDrafts("p", old, cur)); !strings.Contains(all, "to:deleted") {
		t.Errorf("a deleted row should be recorded: %s", all)
	}
}

func toStr(v any) string { return sprint(v) }
