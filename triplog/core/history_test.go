package core

import (
	"math"
	"path/filepath"
	"testing"
	"time"
)

func TestBuildHistory(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	t0 := time.Date(2026, 11, 1, 14, 0, 0, 0, time.UTC)
	str := func(s string) *string { return &s }
	fl := func(v float64) *float64 { return &v }
	mk := func(id string, startH int, hours int, carrier *string, pay int, odoStart, odoEnd float64, addr string) {
		start := t0.Add(time.Duration(startH) * time.Hour)
		end := start.Add(time.Duration(hours) * time.Hour)
		s := Session{ID: id, StartedAt: start, EndedAt: &end, StartOdometer: fl(odoStart), EndOdometer: fl(odoEnd), Carrier: carrier}
		if err := st.PutSession(s); err != nil {
			t.Fatal(err)
		}
		e := Entry{ID: NewID(), SessionID: id, OccurredAt: start.Add(30 * time.Minute), Action: ActionDelivery, PayCents: pay}
		if addr != "" {
			e.Address = &addr
		}
		if err := st.PutEntry(e); err != nil {
			t.Fatal(err)
		}
	}
	mk("11111111-1111-4111-8111-111111111111", 0, 2, str("roadie"), 5000, 100, 120, "Largo, MD")
	mk("22222222-2222-4222-8222-222222222222", 24, 4, str("roadie"), 7000, 120, 160, "")
	mk("33333333-3333-4333-8333-333333333333", 48, 1, str("doordash"), 1000, 160, 165, "")
	mk("44444444-4444-4444-8444-444444444444", 60, 1, nil, 500, 165, 166, "")
	if err := st.PutEntry(Entry{ID: NewID(), SessionID: "11111111-1111-4111-8111-111111111111", OccurredAt: t0.Add(10 * time.Minute),
		Action: ActionPickup, Vendor: str("CVS"), Address: str("Laurel, MD")}); err != nil {
		t.Fatal(err)
	}
	reason := "customer"
	if err := st.PutEntry(Entry{ID: NewID(), SessionID: "11111111-1111-4111-8111-111111111111", OccurredAt: t0.Add(time.Hour),
		Action: ActionCancel, Reason: &reason, PayCents: 500}); err != nil {
		t.Fatal(err)
	}
	// An open session is not part of the review.
	if err := st.PutSession(Session{ID: "55555555-5555-4555-8555-555555555555", StartedAt: t0.Add(100 * time.Hour)}); err != nil {
		t.Fatal(err)
	}

	h, err := BuildHistory(st, t0.Add(200*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Rows) != 4 || h.Rows[0].Session.ID[0] != '4' {
		t.Fatalf("rows (newest first): %+v", h.Rows)
	}
	// Session 1 picked up at a store and delivered to an address; the others have neither.
	if h.Rows[3].Origin != "CVS, Laurel, MD" || h.Rows[3].Destination != "Largo, MD" || h.Rows[2].Origin != "" || h.Rows[2].Destination != "" {
		t.Errorf("origin/destination: %q %q, %q %q", h.Rows[3].Origin, h.Rows[3].Destination, h.Rows[2].Origin, h.Rows[2].Destination)
	}
	if h.Rows[0].Carrier != NoCarrier {
		t.Errorf("carrier = %q", h.Rows[0].Carrier)
	}
	if len(h.ByCarrier) != 3 || h.ByCarrier[0].Label != "roadie" {
		t.Fatalf("by carrier: %+v", h.ByCarrier)
	}
	r := h.ByCarrier[0]
	if r.Sessions != 2 || r.GrossCents != 12500 || r.DurationSec != 6*3600 || r.Miles != 60 {
		t.Errorf("roadie = %+v", r)
	}
	if r.GrossPerHour == nil || math.Abs(*r.GrossPerHour-125.0/6) > 1e-9 || math.Abs(*r.GrossPerMile-125.0/60) > 1e-9 {
		t.Errorf("roadie rates = %v %v", r.GrossPerHour, r.GrossPerMile)
	}
	// Sessions 1 and 2 start 24 hours apart (different days); each is the only one that day.
	if d := h.ByDay[DayKey(h.Rows[3].Session.StartedAt)]; d.Sessions != 1 || d.GrossCents != 5500 {
		t.Errorf("day = %+v", d)
	}
	if c := h.Rows[3].Cancels; len(c) != 1 || *c[0].Reason != "customer" || h.All.Cancels != 1 || h.ByCarrier[0].Cancels != 1 {
		t.Errorf("cancels: %+v, all %d", c, h.All.Cancels)
	}
	if h.Rows[3].Deliveries != 1 || r.Deliveries != 2 || h.All.Deliveries != 4 {
		t.Errorf("trips: row %d, roadie %d, all %d", h.Rows[3].Deliveries, r.Deliveries, h.All.Deliveries)
	}
	if h.All.Sessions != 4 || h.All.GrossCents != 14000 || h.All.NetCents != 14000 {
		t.Errorf("all = %+v", h.All)
	}
}

func TestBuildHistoryEmpty(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	h, err := BuildHistory(st, time.Now())
	if err != nil || len(h.Rows) != 0 || h.All.GrossPerHour != nil {
		t.Fatalf("%+v %v", h, err)
	}
}
