package tripphone

import (
	"encoding/json"
	"math"
	"strconv"
	"testing"
	"time"
	"triplog/core"
)

var nan = math.NaN()

func open(t *testing.T) *App {
	t.Helper()
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	a.now = func() time.Time { clock = clock.Add(time.Minute); return clock }
	t.Cleanup(func() { a.Close() })
	return a
}

type state struct {
	Shift *struct {
		StartedMs int64 `json:"started_ms"`
	} `json:"shift"`
	Entries []struct {
		ID, Action   string
		Vendor       string
		Reason       string
		ExpenseKind  string `json:"expense_kind"`
		ExpenseCents int    `json:"expense_cents"`
		Odometer     *float64
		HasLocation  bool `json:"has_location"`
		PayCents     int  `json:"pay_cents"`
		Note         string
	}
	Miles   *float64
	LastOdo *float64 `json:"last_odo"`
	Carrier string
}

func get(t *testing.T, a *App) state {
	t.Helper()
	s, err := a.State()
	if err != nil {
		t.Fatal(err)
	}
	var st state
	if err := json.Unmarshal([]byte(s), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestFirstLogStartsShift(t *testing.T) {
	a := open(t)
	if get(t, a).Shift != nil {
		t.Fatal("shift before any entry")
	}
	if _, err := a.Log("pickup", "roadie", "", 1000, 38.9, -76.5); err != nil {
		t.Fatal(err)
	}
	a.Log("delivery", "roadie", "", 1012.5, nan, nan)
	st := get(t, a)
	if st.Shift == nil || len(st.Entries) != 2 || st.Entries[0].Action != "delivery" {
		t.Fatalf("state %+v", st)
	}
	if st.Miles == nil || *st.Miles != 12.5 || st.Carrier != "roadie" {
		t.Errorf("miles %v carrier %q", st.Miles, st.Carrier)
	}
	if !st.Entries[1].HasLocation || st.Entries[0].HasLocation {
		t.Error("location flags wrong")
	}
}

func TestMissingStaysBlankAndBackwardOdoDropped(t *testing.T) {
	a := open(t)
	a.Log("pickup", "", "", 1000, nan, 5) // lat missing: no location at all
	a.Log("delivery", "", "", 990, nan, nan)
	st := get(t, a)
	if st.Entries[0].Odometer != nil || st.Entries[1].HasLocation {
		t.Errorf("%+v", st.Entries)
	}
}

func TestUndoRemovesEmptyShift(t *testing.T) {
	a := open(t)
	id, _ := a.Log("break", "", "", nan, nan, nan)
	if err := a.Undo(id); err != nil {
		t.Fatal(err)
	}
	if get(t, a).Shift != nil {
		t.Error("empty shift kept after undo")
	}
	a.Log("pickup", "", "", nan, nan, nan)
	id2, _ := a.Log("delivery", "", "", nan, nan, nan)
	a.Undo(id2)
	if st := get(t, a); st.Shift == nil || len(st.Entries) != 1 {
		t.Errorf("%+v", st)
	}
}

func TestLateLocationAndDetails(t *testing.T) {
	a := open(t)
	id, _ := a.Log("delivery", "doordash", "", nan, nan, nan)
	a.SetLocation(id, 38.9, -76.5)
	a.SetLocation(id, 1, 1) // never replaces
	if err := a.UpdateEntry(id, "", 725, 0, "left at door"); err != nil {
		t.Fatal(err)
	}
	e := get(t, a).Entries[0]
	if !e.HasLocation || e.PayCents != 725 || e.Note != "left at door" {
		t.Errorf("%+v", e)
	}
	if _, err := a.Log("flying", "", "", nan, nan, nan); err == nil {
		t.Error("bad action accepted")
	}
}

func TestEndShift(t *testing.T) {
	a := open(t)
	a.Log("pickup", "", "", 1000, nan, nan)
	if err := a.EndShift(1020); err != nil {
		t.Fatal(err)
	}
	if get(t, a).Shift != nil {
		t.Error("shift still open")
	}
	if err := a.EndShift(nan); err != nil {
		t.Error(err)
	}
}

func TestLogAtKeepsTypedOdoAndMovesShiftStart(t *testing.T) {
	a := open(t)
	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	a.LogAt("pickup", "", "", 1000, nan, nan, t0.UnixMilli())
	id, err := a.LogAt("delivery", "", "", 990, nan, nan, t0.Add(-30*time.Minute).UnixMilli()) // typed, lower, earlier
	if err != nil {
		t.Fatal(err)
	}
	st := get(t, a)
	if len(st.Entries) != 2 || st.Entries[1].Action != "delivery" || st.Entries[1].Odometer == nil || *st.Entries[1].Odometer != 990 {
		t.Errorf("%+v", st.Entries)
	}
	if want := t0.Add(-30 * time.Minute).UnixMilli(); st.Shift.StartedMs != want {
		t.Errorf("shift start %d, want %d", st.Shift.StartedMs, want)
	}
	if err := a.SetTime(id, t0.Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if st := get(t, a); st.Entries[0].Action != "delivery" {
		t.Errorf("order after SetTime: %+v", st.Entries)
	}
	a.SetOdometer(id, nan)
	if st := get(t, a); st.Entries[0].Odometer != nil {
		t.Error("odometer not cleared")
	}
}

func TestVendorSpellingAndSuggestions(t *testing.T) {
	a := open(t)
	a.LogAt("pickup", "", "CVS", nan, nan, nan, time.Now().UnixMilli())
	a.LogAt("pickup", "", "CVS", nan, nan, nan, time.Now().UnixMilli())
	id, _ := a.LogAt("pickup", "", "  cvs ", nan, nan, nan, time.Now().UnixMilli()) // takes the spelling in use
	a.LogAt("pickup", "", "Omaha Steaks", nan, nan, nan, time.Now().UnixMilli())
	st := get(t, a)
	if v := st.Entries[1].Vendor; v != "CVS" {
		t.Errorf("vendor %q, want CVS", v)
	}
	if got := a.Vendors(); got != `["CVS","Omaha Steaks"]` {
		t.Errorf("Vendors() = %s", got)
	}
	a.UpdateEntry(id, "Rite Aid", 0, 0, "")
	if got := a.Vendors(); got != `["CVS","Omaha Steaks","Rite Aid"]` {
		t.Errorf("after edit Vendors() = %s", got)
	}
}

func TestVendorsIncludeGigsFromPicr(t *testing.T) {
	a := open(t)
	g := core.Gig{ID: core.NewID(), HLC: "0000000000001-0000-picr", AcceptedAt: time.Now(), Carrier: "Roadie", Vendor: "Omaha Steaks"}
	if err := a.st.PutGig(g); err != nil {
		t.Fatal(err)
	}
	a.LogAt("pickup", "", "CVS", nan, nan, nan, time.Now().UnixMilli())
	if got := a.Vendors(); got != `["CVS","Omaha Steaks"]` {
		t.Errorf("Vendors() = %s", got)
	}
	if id, _ := a.LogAt("pickup", "", "omaha steaks", nan, nan, nan, time.Now().UnixMilli()); get(t, a).Entries[0].ID != id || get(t, a).Entries[0].Vendor != "Omaha Steaks" {
		t.Error("typed vendor did not take picr's spelling")
	}
}

func TestLogJSONCarriesReasonNoteAndMoney(t *testing.T) {
	a := open(t)
	at := time.Now().UnixMilli()
	if _, err := a.LogJSON(`{"action":"cancel","reason":"no-show","note":" left a card ","at_ms":` + itoa(at) + `}`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.LogJSON(`{"action":"pickup","pay_cents":750,"vendor":"CVS","odometer":1000,"at_ms":` + itoa(at+1000) + `}`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.LogJSON(`{"action":"delivery","expense_cents":325,"expense_kind":"toll","reason":"x","at_ms":` + itoa(at+2000) + `}`); err != nil {
		t.Fatal(err) // a reason on a delivery is dropped, not an error
	}
	st := get(t, a)
	if len(st.Entries) != 3 {
		t.Fatalf("%+v", st.Entries)
	}
	del, pick, can := st.Entries[0], st.Entries[1], st.Entries[2]
	if can.Reason != "no-show" || can.Note != "left a card" || pick.PayCents != 750 || del.ExpenseCents != 325 || del.ExpenseKind != "toll" || del.Reason != "" {
		t.Errorf("%+v", st.Entries)
	}
	if _, err := a.LogJSON(`{"action":"cancel","reason":"bored","at_ms":1}`); err == nil {
		t.Error("a bad reason was stored")
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestVehicleStartsShiftAndCanChange(t *testing.T) {
	a := open(t)
	if _, err := a.LogJSON(`{"action":"pickup","carrier":"roadie","at_ms":1700000000000,"vehicle":"Prius v"}`); err != nil {
		t.Fatal(err)
	}
	var st struct{ Vehicle string }
	get := func() {
		j, _ := a.State()
		st.Vehicle = ""
		if err := json.Unmarshal([]byte(j), &st); err != nil {
			t.Fatal(err)
		}
	}
	get()
	if st.Vehicle != "Prius v" {
		t.Fatalf("vehicle %q", st.Vehicle)
	}
	if err := a.SetVehicle("Miata"); err != nil {
		t.Fatal(err)
	}
	get()
	if st.Vehicle != "Miata" {
		t.Fatalf("after change %q", st.Vehicle)
	}
}
