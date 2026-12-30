package core

import (
	"path/filepath"
	"testing"
	"time"
)

func TestMergeAndCurrentSession(t *testing.T) {
	st, err := OpenSQLiteAs(filepath.Join(t.TempDir(), "t.db"), "tui")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	at := func(h int) time.Time { return time.Date(2026, 12, 29, h, 0, 0, 0, time.UTC) }
	road, odo := "roadie", 100.0
	real := Session{ID: NewID(), StartedAt: at(1), StartOdometer: &odo}
	gig := Session{ID: NewID(), StartedAt: at(18), Carrier: &road}
	put := func(s Session) {
		if err := st.PutSession(s); err != nil {
			t.Fatal(err)
		}
	}
	entry := func(s Session, h int) {
		if err := st.PutEntry(Entry{ID: NewID(), SessionID: s.ID, OccurredAt: at(h), Action: "delivery"}); err != nil {
			t.Fatal(err)
		}
	}
	put(real)
	put(gig)
	entry(real, 17)
	current := func() string {
		open, err := st.OpenSessions()
		if err != nil {
			t.Fatal(err)
		}
		s, err := CurrentSession(st, open)
		if err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	if current() != real.ID {
		t.Error("an empty newer shift must not hide one with entries")
	}
	entry(gig, 22)
	m, err := PlanMerge(st, gig.ID[:8], real.ID[:8])
	if err != nil {
		t.Fatal(err)
	}
	if err := ApplyMerge(st, m); err != nil {
		t.Fatal(err)
	}
	open, _ := st.OpenSessions()
	es, _ := st.Entries(real.ID)
	if len(open) != 1 || len(es) != 2 {
		t.Fatalf("%d open shifts, %d entries", len(open), len(es))
	}
	if s := open[0]; !s.StartedAt.Equal(at(17)) || s.Carrier == nil || *s.Carrier != road || *s.StartOdometer != odo {
		t.Errorf("merged shift: %+v", s)
	}
	if _, err := PlanMerge(st, real.ID, real.ID); err == nil {
		t.Error("merging a shift with itself must be an error")
	}
}
