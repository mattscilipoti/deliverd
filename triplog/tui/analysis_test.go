package main

import (
	"strings"
	"testing"
	"triplog/core"
)

// analysisSession stores a finished session with a pickup and a delivery 3 hours apart (a gap with a job in hand).
func analysisSession(t *testing.T, ss *session) Entry {
	t.Helper()
	sid := "33333333-3333-4333-8333-333333333333"
	end := at(300)
	roadie := "roadie"
	if err := ss.s.PutSession(Session{ID: sid, StartedAt: at(0), EndedAt: &end, StartOdometer: f(100), EndOdometer: f(120), Carrier: &roadie}); err != nil {
		t.Fatal(err)
	}
	p := Entry{ID: NewID(), SessionID: sid, OccurredAt: at(10), Action: ActionPickup, Odometer: f(102), Carrier: &roadie}
	d := Entry{ID: NewID(), SessionID: sid, OccurredAt: at(190), Action: ActionDelivery, Odometer: f(104), Carrier: &roadie, PayCents: 800, Note: sp("I-95 closed")}
	for _, e := range []Entry{p, d} {
		if err := ss.s.PutEntry(e); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func TestAnalysisTabShowsGapsAndSavesADecision(t *testing.T) {
	ss := newSession(t)
	d := analysisSession(t, ss)
	ss.press("tab")
	ss.press("tab")
	ss.press("tab")
	if ss.m.mode != modeAnalysis {
		t.Fatalf("mode = %v, want analysis", ss.m.mode)
	}
	v := ss.m.View()
	for _, want := range []string{"Analysis", "Gaps (1, 1 undecided)", "G1", "3h00", "guess delay 90%", "why: a job in hand", "Checks (0)", "$8.00", "1-6"} {
		if !strings.Contains(v, want) {
			t.Errorf("analysis lacks %q:\n%s", want, v)
		}
	}
	ss.press("enter") // take the guess
	got, err := ss.s.Entry(d.ID)
	if err != nil || got == nil || got.GapKind == nil || *got.GapKind != "delay" {
		t.Fatalf("saved gap kind = %+v, %v", got, err)
	}
	if v := ss.m.View(); !strings.Contains(v, "it was: delay") || !strings.Contains(v, "0 undecided") {
		t.Errorf("decision not shown:\n%s", v)
	}
	ss.press("5") // off
	if got, _ := ss.s.Entry(d.ID); *got.GapKind != "off" {
		t.Errorf("kind = %s, want off", *got.GapKind)
	}
	ss.press("6") // unknown: the use is not known
	if got, _ := ss.s.Entry(d.ID); *got.GapKind != "unknown" {
		t.Errorf("kind = %s, want unknown", *got.GapKind)
	}
	if v := ss.m.View(); !strings.Contains(v, "unknown (needs attention)") || !strings.Contains(v, "1 undecided") {
		t.Errorf("an unknown gap is still undecided:\n%s", v)
	}
	ss.press("u")
	if got, _ := ss.s.Entry(d.ID); got.GapKind != nil {
		t.Errorf("u should clear the decision")
	}
}

func TestAnalysisTabShowsRuleBreaks(t *testing.T) {
	ss := newSession(t)
	sid := "44444444-4444-4444-8444-444444444444"
	end := at(60)
	if err := ss.s.PutSession(Session{ID: sid, StartedAt: at(0), EndedAt: &end, StartOdometer: f(100)}); err != nil {
		t.Fatal(err)
	}
	if err := ss.s.PutEntry(Entry{ID: NewID(), SessionID: sid, OccurredAt: at(5), Action: ActionPickup, Odometer: f(101)}); err != nil {
		t.Fatal(err)
	}
	ss.press("tab")
	ss.press("tab")
	ss.press("tab")
	if v := ss.m.View(); !strings.Contains(v, "row 1: a pickup needs a carrier") {
		t.Errorf("missing finding:\n%s", v)
	}
}

func TestAnalysisSuggestsABlankTimeAndAcceptingItVerifiesIt(t *testing.T) {
	ss := newSession(t)
	d := analysisSession(t, ss)
	es, _ := ss.s.Entries(d.SessionID) // the two entries of the scanned log, in order: positions 1 and 3
	for i, pos := range []int{1, 3} {
		es[i].Seq = pos
		if err := ss.s.PutEntry(es[i]); err != nil {
			t.Fatal(err)
		}
	}
	blank := Entry{ID: NewID(), SessionID: d.SessionID, Action: ActionDelivery, Odometer: f(103), Seq: 2, Blank: []string{core.BlankTime}}
	if err := ss.s.PutEntry(blank); err != nil {
		t.Fatal(err)
	}
	ss.press("tab")
	ss.press("tab")
	ss.press("tab")
	v := ss.m.View()
	for _, want := range []string{"Confidence 66%", "1 of 3 entries have no time", "Blank on the scan (1 suggestions", "row 2  time →"} {
		if !strings.Contains(v, want) {
			t.Errorf("analysis lacks %q:\n%s", want, v)
		}
	}
	if got, _ := ss.s.Entry(blank.ID); got.TimeKnown() {
		t.Fatal("showing a suggestion must not fill the time in")
	}
	ss.press("a")
	got, _ := ss.s.Entry(blank.ID)
	if !got.TimeKnown() || len(got.Blank) != 1 || got.Blank[0] != core.BlankTime {
		t.Errorf("accepted entry %+v: it has its time now and still records that the scan was blank", got)
	}
	if v := ss.m.View(); strings.Contains(v, "Confidence") {
		t.Errorf("a complete session has no confidence warning:\n%s", v)
	}
}

func TestAcceptingASuggestionIsLoggedAndEditingAScannedEntryKeepsItsScanFields(t *testing.T) {
	ss := newSession(t)
	d := analysisSession(t, ss)
	es, _ := ss.s.Entries(d.SessionID)
	for i, pos := range []int{1, 3} {
		es[i].Seq = pos
		ss.s.PutEntry(es[i])
	}
	src, ref := "scan", "20261102_log#r2"
	blank := Entry{ID: NewID(), SessionID: d.SessionID, Action: ActionDelivery, Odometer: f(103), Seq: 2, Blank: []string{core.BlankTime}, Source: &src, SourceRef: &ref}
	ss.s.PutEntry(blank)
	ss.press("tab")
	ss.press("tab")
	ss.press("tab")
	ss.press("a")
	log, _ := ss.s.Evidence()
	n := 0
	for _, e := range log {
		if e.Kind == core.EvSuggestionDecided && e.Subject == blank.ID && strings.Contains(e.Detail, `"outcome":"accepted"`) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("decisions logged: %d (%+v)", n, log)
	}
	got, _ := ss.s.Entry(blank.ID)
	if got.Seq != 2 || got.Source == nil {
		t.Errorf("accepting kept the entry's fields: %+v", got)
	}
}
