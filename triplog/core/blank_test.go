package core

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func clock(h, m int) time.Time { return time.Date(2026, 11, 2, h, m, 0, 0, time.Local) }
func f64(v float64) *float64   { return &v }

func TestAnEntryTheScanLeftBlankIsStoredAsBlankAndComesBackInItsPlaceInTheLog(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	sid := NewID()
	if err := st.PutSession(Session{ID: sid, StartedAt: clock(9, 0)}); err != nil {
		t.Fatal(err)
	}
	put := func(e Entry) {
		e.ID, e.SessionID = NewID(), sid
		if err := st.PutEntry(e); err != nil {
			t.Fatal(err)
		}
	}
	put(Entry{OccurredAt: clock(9, 5), Action: ActionPickup, Seq: 1})
	put(Entry{Action: ActionDelivery, Seq: 2, Blank: []string{BlankTime}, Odometer: f64(105)}) // no time on the scan
	put(Entry{OccurredAt: clock(10, 0), Action: ActionPickup, Seq: 3})
	put(Entry{OccurredAt: clock(10, 20), Seq: 4, Blank: []string{BlankAction}, PayCents: 800})
	es, err := st.Entries(sid)
	if err != nil {
		t.Fatal(err)
	}
	var seqs []int
	for _, e := range es {
		seqs = append(seqs, e.Seq)
	}
	if len(es) != 4 || seqs[0] != 1 || seqs[1] != 2 || seqs[2] != 3 || seqs[3] != 4 {
		t.Fatalf("order %v", seqs)
	}
	if es[1].TimeKnown() || es[1].ClockText() != "--:--" || es[3].Action != "" || es[3].ActionText() != "?" || es[3].Blank[0] != BlankAction {
		t.Errorf("blank fields not kept: %+v %+v", es[1], es[3])
	}
}

func TestABlankMustBeSaidToBeBlank(t *testing.T) {
	e := Entry{ID: NewID(), SessionID: NewID(), Action: ActionPickup}
	if err := ValidateEntry(e); err == nil || !strings.Contains(err.Error(), "occurred_at") {
		t.Errorf("a missing time with no blank mark must be refused: %v", err)
	}
	e.Blank = []string{BlankTime}
	if err := ValidateEntry(e); err != nil {
		t.Errorf("a blank time marked as blank is fine: %v", err)
	}
	e = Entry{ID: NewID(), SessionID: NewID(), OccurredAt: clock(9, 0)}
	if err := ValidateEntry(e); err == nil {
		t.Error("a missing action with no blank mark must be refused")
	}
	e.Blank = []string{"vendor"}
	if err := ValidateEntry(e); err == nil {
		t.Error("only time and action can be blank")
	}
}

func blankDay() (Session, []Entry) {
	s := Session{ID: "s", StartedAt: clock(9, 0), EndedAt: ptrT(clock(12, 0)), StartOdometer: f64(100), EndOdometer: f64(130)}
	return s, []Entry{
		{ID: "a", OccurredAt: clock(9, 10), Action: ActionPickup, Odometer: f64(101), Seq: 1},
		{ID: "b", Action: ActionDelivery, Odometer: f64(110), PayCents: 900, Seq: 2, Blank: []string{BlankTime}},
		{ID: "c", OccurredAt: clock(10, 10), Action: ActionHome, Odometer: f64(120), Seq: 3},
	}
}

func ptrT(t time.Time) *time.Time { return &t }

func TestTheRollupUsesWhatABlankEntryHasAndSaysHowCompleteItIs(t *testing.T) {
	s, es := blankDay()
	sum := Summarize(s, es, clock(12, 0))
	if sum.GrossCents != 900 || sum.Miles != 30 {
		t.Errorf("the pay and the odometer of the entry without a time still count: %+v", sum)
	}
	if sum.Entries != 3 || sum.Incomplete != 1 || sum.Confidence != 66 {
		t.Errorf("completeness: entries %d incomplete %d confidence %d", sum.Entries, sum.Incomplete, sum.Confidence)
	}
}

func TestAnalysisSuggestsATimeFromTheMilesAndNeverFillsItIn(t *testing.T) {
	s, es := blankDay()
	a := Analyze(s, es, clock(12, 0))
	if es[1].TimeKnown() {
		t.Fatal("analysis must not fill the time in")
	}
	var sug *Suggestion
	for i := range a.Suggestions {
		if a.Suggestions[i].Field == BlankTime {
			sug = &a.Suggestions[i]
		}
	}
	// 110 is 9 of the 19 miles between 101 (09:10) and 120 (10:10): about 09:38
	if sug == nil || sug.Value != "09:38" || sug.Conf != 70 || !strings.Contains(sug.Why, "miles") {
		t.Fatalf("suggestion %+v", sug)
	}
	found := false
	for _, f := range a.Findings {
		if f.EntryID == "b" && strings.Contains(f.Text, "no time") && strings.Contains(f.Text, "09:38") && f.Warning {
			found = true
		}
	}
	if !found {
		t.Errorf("findings %+v", a.Findings)
	}
	if len(a.Gaps) != 0 {
		t.Errorf("no gap can be worked out across an entry with no time: %+v", a.Gaps)
	}
}

func TestATypeIsSuggestedFromPayAndLeftAloneWhenNothingDecidesIt(t *testing.T) {
	es := []Entry{{ID: "a", OccurredAt: clock(9, 0), Action: ActionPickup}, {ID: "b", OccurredAt: clock(9, 30), PayCents: 700, Blank: []string{BlankAction}}, {ID: "c", OccurredAt: clock(10, 0), Blank: []string{BlankAction}}}
	got := Suggest(es)
	if len(got) != 1 || got[0].EntryID != "b" || got[0].Value != ActionDelivery {
		t.Errorf("suggestions %+v", got)
	}
}

func TestATimeNeedsAnEntryWithATimeOnEachSideToBeSuggested(t *testing.T) {
	es := []Entry{{ID: "a", Action: ActionPickup, Blank: []string{BlankTime}}, {ID: "b", OccurredAt: clock(9, 0), Action: ActionDelivery}}
	if got := Suggest(es); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestTheImportFileCarriesTheBlanksAndTheLogPosition(t *testing.T) {
	st, _ := OpenSQLite(filepath.Join(t.TempDir(), "t.db"))
	sid, eid := NewID(), NewID()
	f := ImportFile{Format: ImportFormat, Sessions: []ImportSession{{ID: sid, StartedAt: clock(9, 0), SourceRef: "p",
		Entries: []ImportEntry{{ID: eid, Action: ActionDelivery, Seq: 2, Blank: []string{BlankTime}}}}}}
	plan, err := PlanImport(st, f)
	if err != nil || len(plan.Errors) != 0 {
		t.Fatalf("%v %v", err, plan.Errors)
	}
	if !strings.Contains(plan.Report(), "--:--") {
		t.Errorf("report: %s", plan.Report())
	}
}

func TestFillingABlankLogsWhatWasSuggestedNextToWhatWasChosenAndTheReportTalliesIt(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, es := blankDay() // the blank time is suggested as 09:38 by miles
	blank := es[1]
	accepted := blank
	accepted.OccurredAt = clock(9, 38)
	if err := RecordFilled(st, es, blank, accepted); err != nil {
		t.Fatal(err)
	}
	changed := blank
	changed.OccurredAt = clock(9, 48) // typed by hand, ten minutes later
	if err := RecordFilled(st, es, blank, changed); err != nil {
		t.Fatal(err)
	}
	log, _ := st.Evidence()
	var got []EvidenceEntry
	for _, e := range log {
		if e.Kind == EvSuggestionDecided {
			got = append(got, e)
		}
	}
	if len(got) != 2 || !strings.Contains(got[0].Detail, `"outcome":"accepted"`) || !strings.Contains(got[1].Detail, `"outcome":"changed"`) ||
		!strings.Contains(got[1].Detail, `"suggested":"09:38"`) || !strings.Contains(got[1].Detail, `"chosen":"09:48"`) || !strings.Contains(got[1].Detail, `"off_minutes":10`) {
		t.Fatalf("logged %+v", got)
	}
	r := SuggestionReport(log)
	if !strings.Contains(r, "time.miles") || !strings.Contains(r, "50%") || !strings.Contains(r, "70%") || !strings.Contains(r, "10 min") {
		t.Errorf("report:\n%s", r)
	}
	if _, err := st.VerifyEvidence(); err != nil {
		t.Errorf("chain: %v", err)
	}
}

func TestSessionVehicleIsStored(t *testing.T) {
	st, err := OpenSQLite(t.TempDir() + "/v.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	v := "Miata"
	end := time.Date(2026, 11, 21, 17, 30, 0, 0, time.UTC)
	if err := st.PutSession(Session{ID: "s1", StartedAt: end.Add(-2 * time.Hour), EndedAt: &end, Vehicle: &v}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutSession(Session{ID: "s2", StartedAt: end.Add(-5 * time.Hour), EndedAt: &end}); err != nil {
		t.Fatal(err)
	}
	ss, err := st.EndedSessions()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*string{}
	for _, s := range ss {
		got[s.ID] = s.Vehicle
	}
	if got["s1"] == nil || *got["s1"] != "Miata" || got["s2"] != nil {
		t.Errorf("vehicles: %v %v", got["s1"], got["s2"])
	}
}

func TestOldActionNamesAreMigrated(t *testing.T) {
	path := t.TempDir() + "/m.db"
	st, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`INSERT INTO sessions (id, started_at, hlc, deleted) VALUES ('s', '2026-11-01T09:00:00Z', 'h', 0)`); err != nil {
		t.Fatal(err)
	}
	for i, a := range []string{"deliver", "offer"} {
		if _, err := st.db.Exec(`INSERT INTO entries (id, session_id, occurred_at, action, hlc, deleted) VALUES (?, 's', '2026-11-01T09:0'||?||':00Z', ?, 'h', 0)`, a, i, a); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()
	st, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var n int
	st.db.QueryRow(`SELECT COUNT(*) FROM entries WHERE action IN ('delivery', 'accepted')`).Scan(&n)
	if n != 2 {
		t.Errorf("migrated %d of 2", n)
	}
}
