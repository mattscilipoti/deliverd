package core

import (
	"path/filepath"
	"testing"
	"time"
)

func expenseEntry(cents int) Entry {
	return Entry{ID: NewID(), SessionID: "11111111-1111-4111-8111-111111111111", OccurredAt: time.Date(2026, 11, 1, 15, 0, 0, 0, time.UTC),
		Action: ActionGas, ExpenseCents: cents}
}

func TestReimbursementTransitions(t *testing.T) {
	at := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	later := at.Add(48 * time.Hour)
	e := expenseEntry(2500)
	if e.ReimbursementStatus() != ToRequest || e.Owed() != 2500 {
		t.Fatalf("new expense: %v owed %d", e.ReimbursementStatus(), e.Owed())
	}
	e, err := MarkRequested(e, at)
	if err != nil || e.ReimbursementStatus() != Requested || e.Owed() != 2500 {
		t.Fatalf("requested: %v %v", e.ReimbursementStatus(), err)
	}
	// Received later: keeps its request time.
	r, err := MarkReceived(e, later, 2500)
	if err != nil || r.ReimbursementStatus() != Received || r.Owed() != 0 || !r.RequestedAt.Equal(at) || !r.ReimbursedAt.Equal(later) {
		t.Fatalf("received: %+v %v", r, err)
	}
	// Received without ever being requested: the request time is filled in with the received time.
	r2, err := MarkReceived(expenseEntry(1000), later, 800)
	if err != nil || !r2.RequestedAt.Equal(later) || r2.Owed() != 200 {
		t.Fatalf("received only: %+v %v", r2, err)
	}
	// More than the expense is refused.
	if _, err := MarkReceived(expenseEntry(1000), later, 1001); err == nil {
		t.Error("reimbursing more than the expense should fail")
	}
	// Not reimbursable, and back.
	n, err := SetReimbursable(e, false)
	if err != nil || n.ReimbursementStatus() != NotReimbursable || n.RequestedAt != nil || n.Owed() != 2500 {
		t.Fatalf("not reimbursable: %+v %v", n, err)
	}
	if n, err = SetReimbursable(n, true); err != nil || n.ReimbursementStatus() != ToRequest {
		t.Fatalf("reimbursable again: %v %v", n.ReimbursementStatus(), err)
	}
	if _, err := SetReimbursable(r, false); err == nil {
		t.Error("a received expense cannot be marked not reimbursable")
	}
	if _, err := MarkRequested(r, at); err == nil {
		t.Error("a received expense cannot be requested again")
	}
	// Clearing returns it to the start.
	c, err := ClearReimbursement(r)
	if err != nil || c.ReimbursementStatus() != ToRequest || c.ReimbursedCents != 0 {
		t.Fatalf("cleared: %+v %v", c, err)
	}
	// Marking requested clears a not-reimbursable flag.
	if m, err := MarkRequested(n, at); err != nil || m.NotReimbursable {
		t.Fatalf("requesting a not-reimbursable expense: %+v %v", m, err)
	}
	if _, err := MarkRequested(Entry{ID: NewID(), SessionID: e.SessionID, OccurredAt: at, Action: ActionDelivery}, at); err == nil {
		t.Error("an entry with no expense cannot be reimbursed")
	}
}

func TestReimbursedExpensesDoNotCostNetPay(t *testing.T) {
	start := time.Date(2026, 11, 1, 14, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)
	s := Session{ID: "11111111-1111-4111-8111-111111111111", StartedAt: start, EndedAt: &end}
	deliver := Entry{ID: NewID(), SessionID: s.ID, OccurredAt: start.Add(30 * time.Minute), Action: ActionDelivery, PayCents: 5000}
	gas := expenseEntry(2000)
	gas.OccurredAt = start.Add(time.Hour)

	if got := Summarize(s, []Entry{deliver, gas}, end); got.NetCents != 3000 || got.ReimbursedCents != 0 {
		t.Errorf("unreimbursed: net %d reimbursed %d, want 3000 and 0", got.NetCents, got.ReimbursedCents)
	}
	req, _ := MarkRequested(gas, end)
	if got := Summarize(s, []Entry{deliver, req}, end); got.NetCents != 3000 {
		t.Errorf("requested but not received still costs: net %d", got.NetCents)
	}
	rec, _ := MarkReceived(gas, end, 2000)
	if got := Summarize(s, []Entry{deliver, rec}, end); got.NetCents != 5000 || got.ExpenseCents != 2000 || got.ReimbursedCents != 2000 {
		t.Errorf("received: net %d expenses %d reimbursed %d, want 5000, 2000, 2000", got.NetCents, got.ExpenseCents, got.ReimbursedCents)
	}
	part, _ := MarkReceived(gas, end, 1500)
	if got := Summarize(s, []Entry{deliver, part}, end); got.NetCents != 4500 {
		t.Errorf("short-paid: net %d, want 4500", got.NetCents)
	}
	no, _ := SetReimbursable(gas, false)
	if got := Summarize(s, []Entry{deliver, no}, end); got.NetCents != 3000 {
		t.Errorf("not reimbursable still costs: net %d", got.NetCents)
	}
}

func TestBuildExpenses(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sid := "11111111-1111-4111-8111-111111111111"
	start := time.Date(2026, 11, 1, 14, 0, 0, 0, time.UTC)
	if err := st.PutSession(Session{ID: sid, StartedAt: start}); err != nil {
		t.Fatal(err)
	}
	mk := func(minutes, cents int) Entry {
		e := expenseEntry(cents)
		e.SessionID, e.OccurredAt = sid, start.Add(time.Duration(minutes)*time.Minute)
		return e
	}
	a, b, c, d := mk(10, 1000), mk(20, 2000), mk(30, 3000), mk(40, 4000)
	b, _ = MarkRequested(b, start.Add(time.Hour))
	c, _ = MarkReceived(c, start.Add(2*time.Hour), 2500)
	d, _ = SetReimbursable(d, false)
	for _, e := range []Entry{a, b, c, d, {ID: NewID(), SessionID: sid, OccurredAt: start, Action: ActionDelivery, PayCents: 900}} {
		if err := st.PutEntry(e); err != nil {
			t.Fatal(err)
		}
	}
	r, err := BuildExpenses(st)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.All) != 4 || r.All[0].ID != d.ID {
		t.Fatalf("all (newest first): %d, first %v", len(r.All), r.All[0].ID == d.ID)
	}
	if len(r.ToProcess) != 2 || r.ToProcess[0].ID != a.ID || r.ToProcess[1].ID != b.ID {
		t.Fatalf("to process (oldest first): %+v", r.ToProcess)
	}
	if r.Total != 10000 || r.Reimbursed != 2500 || r.Unreimbursed != 7500 || r.ShortPaid != 500 {
		t.Errorf("totals %d reimbursed %d unreimbursed %d short %d", r.Total, r.Reimbursed, r.Unreimbursed, r.ShortPaid)
	}
	if r.Count[ToRequest] != 1 || r.Count[Requested] != 1 || r.Count[Received] != 1 || r.Count[NotReimbursable] != 1 || r.Cents[Requested] != 2000 {
		t.Errorf("counts %v cents %v", r.Count, r.Cents)
	}
	// The fields survive a round entry through the database.
	got := r.All[1] // c
	if got.ReimbursedAt == nil || got.ReimbursedCents != 2500 || got.RequestedAt == nil {
		t.Errorf("stored reimbursement lost: %+v", got)
	}
}

func TestExpenseKindsAreValid(t *testing.T) {
	for _, k := range ExpenseKinds {
		if err := ValidateEntry(Entry{ID: NewID(), SessionID: NewID(), OccurredAt: time.Now(), Action: ActionGas, ExpenseCents: 100, ExpenseKind: &k}); err != nil {
			t.Errorf("kind %q refused: %v", k, err)
		}
	}
}

func TestEntryExpensesBelongToTheTripAndAreReportedWithIt(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sid := "11111111-1111-4111-8111-111111111111"
	start := time.Date(2026, 11, 1, 14, 0, 0, 0, time.UTC)
	if err := st.PutSession(Session{ID: sid, StartedAt: start}); err != nil {
		t.Fatal(err)
	}
	entry := Entry{ID: NewID(), SessionID: sid, OccurredAt: start.Add(time.Hour), Action: ActionDelivery, PayCents: 4500, Vendor: &sid}
	toll := Entry{ID: NewID(), SessionID: sid, OccurredAt: entry.OccurredAt, Action: ActionExpense, ExpenseCents: 400, ExpenseKind: &[]string{"toll"}[0], EntryID: &entry.ID}
	parking := toll
	parking.ID, parking.ExpenseCents, parking.ExpenseKind = NewID(), 1500, &[]string{"parking"}[0]
	for _, e := range []Entry{entry, toll, parking} {
		if err := st.PutEntry(e); err != nil {
			t.Fatal(err)
		}
	}
	r, err := BuildExpenses(st)
	if err != nil || len(r.All) != 2 || r.Total != 1900 {
		t.Fatalf("report: %+v %v", r, err)
	}
	if got, ok := r.Entries[entry.ID]; !ok || got.PayCents != 4500 {
		t.Errorf("entries = %+v", r.Entries)
	}
	// Both expenses count against the session's net, with the delivery's pay.
	s := Summarize(Session{ID: sid, StartedAt: start}, []Entry{entry, toll, parking}, start.Add(2*time.Hour))
	if s.GrossCents != 4500 || s.ExpenseCents != 1900 || s.NetCents != 2600 {
		t.Errorf("summary %+v", s)
	}
	// Validation: an expense entry needs an amount; only an expense entry has an entry.
	bad := toll
	bad.ExpenseCents = 0
	if ValidateEntry(bad) == nil {
		t.Error("an expense entry with no amount should be refused")
	}
	notExpense := entry
	notExpense.EntryID = &entry.ID
	if ValidateEntry(notExpense) == nil {
		t.Error("a delivery with an entry id should be refused")
	}
	if got, _ := st.Entry(toll.ID); got == nil || got.EntryID == nil || *got.EntryID != entry.ID {
		t.Errorf("entry id lost in storage: %+v", got)
	}
	if got, _ := st.Entry(NewID()); got != nil {
		t.Errorf("a missing entry should be nil")
	}
}

func TestEntriesPutAnEntryBeforeItsExpensesEvenAfterTheTripIsEdited(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sid := "11111111-1111-4111-8111-111111111111"
	at := time.Date(2026, 11, 1, 15, 0, 0, 0, time.UTC)
	if err := st.PutSession(Session{ID: sid, StartedAt: at.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	entry := Entry{ID: NewID(), SessionID: sid, OccurredAt: at, Action: ActionDelivery}
	toll := Entry{ID: NewID(), SessionID: sid, OccurredAt: at, Action: ActionExpense, ExpenseCents: 400, EntryID: &entry.ID}
	for _, e := range []Entry{entry, toll} {
		if err := st.PutEntry(e); err != nil {
			t.Fatal(err)
		}
	}
	entry.PayCents = 100 // editing the entry stamps it newer than its expense
	if err := st.PutEntry(entry); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Entries(sid)
	if len(got) != 2 || got[0].ID != entry.ID || got[1].ID != toll.ID {
		t.Errorf("order: %v", []string{got[0].Action, got[1].Action})
	}
}
