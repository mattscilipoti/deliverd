// Tests for the gig log: reading it tolerantly, merging by hlc, planning and applying it against a store
// (sessions started, joined, undone), and the rule that importing twice changes nothing.

package core

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const (
	gigA = "0acd9223-7249-4039-8d8b-1d87b11cef47"
	gigB = "1bde0334-8350-4140-8e9c-2e98c22d0f58"
)

func hlc(ms int64, n int) string { return fmt.Sprintf("%013d-%04x-node1", ms, n) }

// line builds a record line the way picr writes it.
func line(id, h string, deleted bool, accepted time.Time, carrier string, pay int) string {
	return fmt.Sprintf(`{"id":%q,"hlc":%q,"deleted":%v,"accepted_at":%q,"carrier":%q,"vendor":"CVS","pay_cents":%d,"miles":12.5,"deliveries":3,"origin":"Largo, MD","destination":"Bowie, MD","notes":"","source":"picr"}`+"\n",
		id, h, deleted, accepted.UTC().Format(time.RFC3339), carrier, pay)
}

func TestReadGigLog(t *testing.T) {
	acc := at(0)
	tests := []struct {
		name        string
		in          string
		wantIDs     int
		wantHLC     map[string]string // id -> winning hlc
		wantSkipped int
	}{
		{"empty", "", 0, nil, 0},
		{"one", line(gigA, hlc(100, 0), false, acc, "Roadie", 4550), 1, map[string]string{gigA: hlc(100, 0)}, 0},
		{"out of order, highest hlc wins", line(gigA, hlc(300, 0), false, acc, "Roadie", 3) + line(gigA, hlc(200, 0), false, acc, "Roadie", 2),
			1, map[string]string{gigA: hlc(300, 0)}, 0},
		{"counter breaks a tie in the wall clock", line(gigA, hlc(100, 1), false, acc, "Roadie", 1) + line(gigA, hlc(100, 2), false, acc, "Roadie", 2),
			1, map[string]string{gigA: hlc(100, 2)}, 0},
		{"repeated line", line(gigA, hlc(100, 0), false, acc, "Roadie", 1) + line(gigA, hlc(100, 0), false, acc, "Roadie", 1),
			1, map[string]string{gigA: hlc(100, 0)}, 0},
		{"tombstone then re-accept", line(gigA, hlc(100, 0), false, acc, "Roadie", 1) + line(gigA, hlc(200, 0), true, acc, "Roadie", 1) + line(gigA, hlc(300, 0), false, acc, "Roadie", 1),
			1, map[string]string{gigA: hlc(300, 0)}, 0},
		{"torn last line is left for later", line(gigA, hlc(100, 0), false, acc, "Roadie", 1) + `{"id":"` + gigB + `","hlc":"`,
			1, map[string]string{gigA: hlc(100, 0)}, 0},
		{"a complete last line without a newline is also left", strings.TrimSuffix(line(gigA, hlc(100, 0), false, acc, "Roadie", 1), "\n"),
			0, nil, 0},
		{"bad line in the middle", line(gigA, hlc(100, 0), false, acc, "Roadie", 1) + "not json\n" + line(gigB, hlc(100, 0), false, acc, "Roadie", 1),
			2, map[string]string{gigA: hlc(100, 0), gigB: hlc(100, 0)}, 1},
		{"blank lines are not counted", "\n\n" + line(gigA, hlc(100, 0), false, acc, "Roadie", 1) + "\n",
			1, map[string]string{gigA: hlc(100, 0)}, 0},
		{"unknown fields are ignored", `{"id":"` + gigA + `","hlc":"` + hlc(100, 0) + `","accepted_at":"2026-10-30T09:00:00Z","carrier":"Roadie","pay_cents":5,"future":{"x":1}}` + "\n",
			1, map[string]string{gigA: hlc(100, 0)}, 0},
		{"no carrier on a live gig is unusable", line(gigA, hlc(100, 0), false, acc, "", 1), 0, nil, 1},
		{"bad id, bad hlc, bad time", `{"id":"x","hlc":"` + hlc(1, 0) + `"}` + "\n" + `{"id":"` + gigA + `","hlc":"junk","accepted_at":"2026-10-30T09:00:00Z","carrier":"R"}` + "\n" +
			`{"id":"` + gigA + `","hlc":"` + hlc(1, 0) + `","accepted_at":"soon","carrier":"R"}` + "\n", 0, nil, 3},
		{"a tombstone needs no time or carrier", `{"id":"` + gigA + `","hlc":"` + hlc(100, 0) + `","deleted":true}` + "\n", 1, map[string]string{gigA: hlc(100, 0)}, 0},
	}
	for _, tt := range tests {
		got, err := ReadGigLog(strings.NewReader(tt.in))
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if len(got.Winners) != tt.wantIDs || got.Skipped != tt.wantSkipped {
			t.Errorf("%s: %d winners, %d skipped; want %d, %d", tt.name, len(got.Winners), got.Skipped, tt.wantIDs, tt.wantSkipped)
		}
		for id, h := range tt.wantHLC {
			if got.Winners[id].HLC != h {
				t.Errorf("%s: %s hlc = %s, want %s", tt.name, id, got.Winners[id].HLC, h)
			}
		}
	}
}

func TestReadGigFileMissingIsEmpty(t *testing.T) {
	got, err := ReadGigFile(t.TempDir() + "/none.jsonl")
	if err != nil || len(got.Winners) != 0 {
		t.Errorf("%v, %v", got, err)
	}
}

func TestNormalizeCarrier(t *testing.T) {
	for in, want := range map[string]string{"Roadie": "roadie", " roadie ": "roadie", "DoorDash": "doordash", "Door Dash": "doordash", "Spark": "spark", "Walmart Spark": "spark", "Spark Driver": "spark", "Walmart": "other", "Uber": "other", "": "other"} {
		if got := NormalizeCarrier(in); got != want {
			t.Errorf("NormalizeCarrier(%q) = %q, want %q", in, got, want)
		}
	}
}

// importLines writes records to a store the way the TUI does: read, plan, apply.
func importLines(t *testing.T, st Store, lines string, now time.Time) (GigPlan, GigResult) {
	t.Helper()
	log, err := ReadGigLog(strings.NewReader(lines))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanGigs(st, log, now)
	if err != nil {
		t.Fatal(err)
	}
	res, err := ApplyGigs(st, plan)
	if err != nil {
		t.Fatal(err)
	}
	return plan, res
}

func TestGigStartsASessionAndImportingTwiceChangesNothing(t *testing.T) {
	st, _ := testStore(t)
	now := at(60)
	in := line(gigA, hlc(1000, 0), false, at(50), "Roadie", 4550)

	plan, res := importLines(t, st, in, now)
	if plan.Starts() != 1 || len(res.Started) != 1 {
		t.Fatalf("plan %+v result %+v", plan, res)
	}
	open, _ := st.OpenSessions()
	if len(open) != 1 || open[0].Carrier == nil || *open[0].Carrier != "roadie" || !open[0].StartedAt.Equal(at(50)) {
		t.Fatalf("open = %+v", open)
	}
	gigs, _ := st.SessionGigs(open[0].ID)
	if len(gigs) != 1 || gigs[0].PayCents != 4550 || gigs[0].Vendor != "CVS" || gigs[0].Miles != 12.5 {
		t.Fatalf("gigs = %+v", gigs)
	}

	plan, res = importLines(t, st, in, now)
	if res.Anything() || plan.Count(GigSame) != 1 {
		t.Errorf("second import changed things: %+v %+v", plan, res)
	}
	if open, _ := st.OpenSessions(); len(open) != 1 {
		t.Errorf("sessions = %d", len(open))
	}
}

func TestGigJoinsOpenSessionForSameCarrier(t *testing.T) {
	st, _ := testStore(t)
	s := Session{ID: NewID(), StartedAt: at(0), Carrier: sp("roadie")}
	st.PutSession(s)
	plan, res := importLines(t, st, line(gigA, hlc(1000, 0), false, at(30), "Roadie", 100), at(60))
	if plan.Joins() != 1 || len(res.Started) != 0 || len(res.Joined) != 1 {
		t.Fatalf("plan %+v result %+v", plan, res)
	}
	if gigs, _ := st.SessionGigs(s.ID); len(gigs) != 1 {
		t.Errorf("gigs = %+v", gigs)
	}
}

func TestGigAdoptedBySessionWithoutCarrier(t *testing.T) {
	st, _ := testStore(t)
	s := Session{ID: NewID(), StartedAt: at(0)}
	st.PutSession(s)
	_, res := importLines(t, st, line(gigA, hlc(1000, 0), false, at(30), "DoorDash", 100), at(60))
	open, _ := st.OpenSessions()
	if len(open) != 1 || open[0].Carrier == nil || *open[0].Carrier != "doordash" || len(res.Adopted) != 1 {
		t.Fatalf("open %+v result %+v", open, res)
	}
	if err := UndoGigs(st, res); err != nil {
		t.Fatal(err)
	}
	if open, _ := st.OpenSessions(); len(open) != 1 || open[0].Carrier != nil {
		t.Errorf("carrier not taken back: %+v", open)
	}
}

func TestGigForAnotherCarrierStartsItsOwnSession(t *testing.T) {
	st, _ := testStore(t)
	st.PutSession(Session{ID: NewID(), StartedAt: at(0), Carrier: sp("roadie")})
	plan, _ := importLines(t, st, line(gigA, hlc(1000, 0), false, at(30), "DoorDash", 100), at(60))
	if plan.Starts() != 1 {
		t.Errorf("plan = %+v", plan)
	}
	if open, _ := st.OpenSessions(); len(open) != 2 {
		t.Errorf("open = %+v", open)
	}
}

func TestTwoGigsInOnePlanShareTheSessionTheFirstStarts(t *testing.T) {
	st, _ := testStore(t)
	in := line(gigA, hlc(1000, 0), false, at(30), "Roadie", 100) + line(gigB, hlc(1001, 0), false, at(40), "Roadie", 200)
	plan, res := importLines(t, st, in, at(60))
	if plan.Starts() != 1 || plan.Joins() != 1 || len(res.Started) != 1 || len(res.Joined) != 2 {
		t.Fatalf("plan %+v result %+v", plan, res)
	}
	if open, _ := st.OpenSessions(); len(open) != 1 {
		t.Errorf("sessions = %d", len(open))
	}
}

func TestOldGigIsStoredWithoutASession(t *testing.T) {
	st, _ := testStore(t)
	plan, res := importLines(t, st, line(gigA, hlc(1000, 0), false, at(0), "Roadie", 100), at(0).Add(30*time.Hour))
	if plan.Starts()+plan.Joins() != 0 || res.Stored != 1 {
		t.Fatalf("plan %+v result %+v", plan, res)
	}
	if open, _ := st.OpenSessions(); len(open) != 0 {
		t.Errorf("an old gig started a session: %+v", open)
	}
	if g, _ := st.Gig(gigA); g == nil || g.SessionID != nil {
		t.Errorf("gig = %+v", g)
	}
}

func TestAcceptEditUnacceptReaccept(t *testing.T) {
	st, _ := testStore(t)
	now := at(60)
	importLines(t, st, line(gigA, hlc(1000, 0), false, at(30), "Roadie", 4000), now)
	open, _ := st.OpenSessions()
	sid := open[0].ID

	_, res := importLines(t, st, line(gigA, hlc(1000, 0), false, at(30), "Roadie", 4000)+line(gigA, hlc(1100, 0), false, at(30), "Roadie", 4550), now)
	if res.Updated != 1 {
		t.Fatalf("edit: %+v", res)
	}
	if g, _ := st.Gig(gigA); g.PayCents != 4550 || g.SessionID == nil || *g.SessionID != sid {
		t.Fatalf("after edit: %+v", g)
	}

	_, res = importLines(t, st, line(gigA, hlc(1200, 0), true, at(30), "Roadie", 4550), now)
	if res.Removed != 1 {
		t.Fatalf("un-accept: %+v", res)
	}
	if gigs, _ := st.SessionGigs(sid); len(gigs) != 0 {
		t.Errorf("a removed gig is still listed: %+v", gigs)
	}

	// An older live record arriving late must not bring it back.
	plan, _ := importLines(t, st, line(gigA, hlc(1100, 0), false, at(30), "Roadie", 4550), now)
	if plan.Count(GigStale) != 1 {
		t.Errorf("late record: %+v", plan)
	}
	if g, _ := st.Gig(gigA); !g.Deleted {
		t.Error("a stale record revived the gig")
	}

	// Re-accepting is a new live record with a higher hlc.
	plan, _ = importLines(t, st, line(gigA, hlc(1300, 0), false, at(30), "Roadie", 5000), now)
	if plan.Count(GigNew) != 1 {
		t.Errorf("re-accept: %+v", plan)
	}
	if g, _ := st.Gig(gigA); g.Deleted || g.PayCents != 5000 {
		t.Errorf("after re-accept: %+v", g)
	}
}

func TestTombstoneForUnknownGigIsRemembered(t *testing.T) {
	st, _ := testStore(t)
	now := at(60)
	plan, _ := importLines(t, st, line(gigA, hlc(2000, 0), true, at(30), "Roadie", 1), now)
	if plan.Count(GigForgotten) != 1 {
		t.Fatalf("plan %+v", plan)
	}
	plan, res := importLines(t, st, line(gigA, hlc(1000, 0), false, at(30), "Roadie", 1), now)
	if plan.Count(GigStale) != 1 || res.Anything() {
		t.Errorf("an older live record was taken: %+v %+v", plan, res)
	}
	if open, _ := st.OpenSessions(); len(open) != 0 {
		t.Errorf("session started: %+v", open)
	}
}

func TestUndoStartedSession(t *testing.T) {
	st, _ := testStore(t)
	in := line(gigA, hlc(1000, 0), false, at(30), "Roadie", 100)
	_, res := importLines(t, st, in, at(60))
	if err := UndoGigs(st, res); err != nil {
		t.Fatal(err)
	}
	if open, _ := st.OpenSessions(); len(open) != 0 {
		t.Errorf("session not removed: %+v", open)
	}
	g, _ := st.Gig(gigA)
	if g == nil || g.SessionID != nil {
		t.Errorf("gig should stay, unlinked: %+v", g)
	}
	// Importing again must not redo what was undone.
	_, res = importLines(t, st, in, at(60))
	if res.Anything() {
		t.Errorf("undo was redone: %+v", res)
	}
}

func TestUndoRefusedOnceTheSessionHasEntries(t *testing.T) {
	st, _ := testStore(t)
	_, res := importLines(t, st, line(gigA, hlc(1000, 0), false, at(30), "Roadie", 100), at(60))
	st.PutEntry(Entry{ID: NewID(), SessionID: res.Started[0].ID, OccurredAt: at(40), Action: ActionPickup})
	if err := UndoGigs(st, res); err == nil {
		t.Error("undo deleted a session that has entries")
	}
	if open, _ := st.OpenSessions(); len(open) != 1 {
		t.Errorf("session lost: %+v", open)
	}
}

func TestImportedHLCKeepsLaterLocalStampsAbove(t *testing.T) {
	st, _ := testStore(t)
	future := hlc(time.Now().Add(48*time.Hour).UnixMilli(), 5)
	importLines(t, st, line(gigA, future, false, time.Now().Add(-time.Hour), "Roadie", 1), time.Now())
	st.PutEntry(Entry{ID: NewID(), SessionID: NewID(), OccurredAt: t0, Action: ActionPickup})
	var last string
	st.db.QueryRow(`SELECT value FROM meta WHERE key = 'last_hlc'`).Scan(&last)
	if last <= future {
		t.Errorf("local stamp %s is not above the imported %s", last, future)
	}
}
