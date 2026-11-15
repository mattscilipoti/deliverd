package main

import (
	"strings"
	"testing"
	"time"

	"triplog/core"
)

// expenseSession has an ended session with three expenses: gas $25 (CVS, oldest), gas $18 and a $4 toll.
func expenseSession(t *testing.T) (*session, []Entry) {
	ss := newSession(t)
	sid := "11111111-1111-4111-8111-111111111111"
	end := at(300)
	if err := ss.s.PutSession(Session{ID: sid, StartedAt: at(0), EndedAt: &end}); err != nil {
		t.Fatal(err)
	}
	var out []Entry
	for i, x := range []struct {
		cents  int
		vendor string
		kind   string
	}{{2500, "CVS", "gas"}, {1800, "Shell", "gas"}, {400, "E-ZPass", "toll"}} {
		e := Entry{ID: NewID(), SessionID: sid, OccurredAt: at(30 + i*60), Action: ActionGas, ExpenseCents: x.cents, Vendor: sp(x.vendor), ExpenseKind: sp(x.kind)}
		if err := ss.s.PutEntry(e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	ss.cur = at(600)
	return ss, out
}

func (ss *session) stored(id string) Entry {
	ss.t.Helper()
	all, err := ss.s.ExpenseEntries()
	if err != nil {
		ss.t.Fatal(err)
	}
	for _, e := range all {
		if e.ID == id {
			return e
		}
	}
	ss.t.Fatalf("entry %s not found", id)
	return Entry{}
}

func TestExpensesScreenListsWhatIsToProcess(t *testing.T) {
	ss, es := expenseSession(t)
	ss.press("tab", "tab")
	v := ss.m.View()
	for _, want := range []string{"Expenses", "Reimbursed", "Unreimbursed", "$47.00", "To process (3)", "CVS", "E-ZPass", "toll", "Expense", "Owed", "to request"} {
		if !strings.Contains(v, want) {
			t.Errorf("screen lacks %q:\n%s", want, v)
		}
	}
	// Oldest first: the CVS gas is selected.
	if sel, _ := ss.m.selectedExpense(); sel.ID != es[0].ID {
		t.Errorf("selected %v, want the oldest", sel.Vendor)
	}
}

func TestReceivedWithoutRequestedFillsBothAndStopsCostingNet(t *testing.T) {
	ss, es := expenseSession(t)
	ss.press("tab", "tab", "R")
	if ss.m.mode != modeReimburse || !strings.Contains(ss.m.View(), "Reimbursement received") {
		t.Fatalf("expected the received prompt:\n%s", ss.m.View())
	}
	if ss.m.pay.Value() != "25.00" {
		t.Errorf("amount defaults to the whole expense, got %q", ss.m.pay.Value())
	}
	ss.press("enter")
	got := ss.stored(es[0].ID)
	if got.ReimbursedAt == nil || got.ReimbursedCents != 2500 || got.RequestedAt == nil || !got.RequestedAt.Equal(*got.ReimbursedAt) {
		t.Fatalf("stored: %+v", got)
	}
	if !got.ReimbursedAt.Equal(ss.cur) {
		t.Errorf("received time = %v, want now %v", got.ReimbursedAt, ss.cur)
	}
	v := ss.m.View()
	if !strings.Contains(v, "To process (2)") || strings.Count(v, "CVS") != 1 || !strings.Contains(v, "net pay no longer includes it") { // CVS only in the message
		t.Errorf("after receiving:\n%s", v)
	}
	if ss.m.exp.Reimbursed != 2500 || ss.m.exp.Unreimbursed != 2200 {
		t.Errorf("summary reimbursed %d unreimbursed %d", ss.m.exp.Reimbursed, ss.m.exp.Unreimbursed)
	}
	all, _ := ss.s.EndedSessions()
	entries, _ := ss.s.Entries(all[0].ID)
	if s := summarize(all[0], entries, ss.cur); s.ReimbursedCents != 2500 || s.NetCents != -(1800+400) {
		t.Errorf("net after reimbursement: %d reimbursed %d", s.NetCents, s.ReimbursedCents)
	}
}

func TestRequestedThenReceivedWithPartialAmount(t *testing.T) {
	ss, es := expenseSession(t)
	ss.press("tab", "tab", "r")
	ss.m.when.SetValue("09:00") // 09:00 on the day of ss.cur, before now
	ss.press("enter")
	got := ss.stored(es[0].ID)
	if got.RequestedAt == nil || got.ReimbursedAt != nil || got.ReimbursementStatus() != core.Requested {
		t.Fatalf("requested: %+v", got)
	}
	if !strings.Contains(ss.m.View(), "requested") || !strings.Contains(ss.m.View(), "To process (3)") {
		t.Errorf("a requested expense stays in the list:\n%s", ss.m.View())
	}
	ss.press("R")
	ss.m.pay.SetValue("20")
	ss.press("enter")
	got = ss.stored(es[0].ID)
	if got.ReimbursedCents != 2000 || got.RequestedAt.Hour() != 9 && got.RequestedAt.Equal(*got.ReimbursedAt) {
		t.Errorf("partial: %+v", got)
	}
	if !strings.Contains(ss.m.View(), "Short-paid $5.00") {
		t.Errorf("short-paid in the summary:\n%s", ss.m.View())
	}
	ss.press("a", "end", "r") // the received one is no longer in the to-process list: find it in all (oldest last)
	if ss.m.mode == modeReimburse || !strings.Contains(ss.m.View(), "already received") {
		t.Errorf("requesting a received expense should be refused:\n%s", ss.m.View())
	}
}

func TestNotReimbursableLeavesTheListButStaysMarkedInAll(t *testing.T) {
	ss, es := expenseSession(t)
	ss.press("tab", "tab", "n")
	got := ss.stored(es[0].ID)
	if !got.NotReimbursable {
		t.Fatalf("stored: %+v", got)
	}
	v := ss.m.View()
	if strings.Count(v, "CVS") != 1 || !strings.Contains(v, "To process (2)") || !strings.Contains(v, "Not reimbursable $25.00 (1)") || !strings.Contains(v, "stays against net pay") {
		t.Errorf("to-process view:\n%s", v)
	}
	ss.press("a")
	v = ss.m.View()
	if !strings.Contains(v, "All expenses (3)") || !strings.Contains(v, "CVS") || !strings.Contains(v, "✗ not reimbursable") {
		t.Errorf("all view should mark it:\n%s", v)
	}
	// Toggle back from the all list (the oldest is last: newest first).
	ss.press("end", "n")
	if ss.stored(es[0].ID).NotReimbursable || !strings.Contains(ss.m.View(), "reimbursable again") {
		t.Errorf("n again should restore it")
	}
	ss.press("u")
	if got := ss.stored(es[0].ID); got.RequestedAt != nil {
		t.Errorf("u clears: %+v", got)
	}
}

func TestExpensesNarrowShowsOnlyTheDifference(t *testing.T) {
	ss, _ := expenseSession(t)
	ss.press("tab", "tab")
	ss.m.width = 120
	wide := ss.m.View()
	ss.m.width = 80
	narrow := ss.m.View()
	if !strings.Contains(wide, "Reimbursed") || !strings.Contains(wide, "Expense ") {
		t.Errorf("wide lacks the expense and reimbursed columns:\n%s", wide)
	}
	header := func(v string) string {
		for _, l := range strings.Split(v, "\n") {
			if strings.Contains(l, "Owed") {
				return l
			}
		}
		return ""
	}
	if h := header(narrow); strings.Contains(h, "Reimbursed") || strings.Contains(h, "Expense") || !strings.Contains(h, "Owed") {
		t.Errorf("narrow header = %q", h)
	}
}

func TestReimbursePromptRefusesAFutureTimeAndEscCancels(t *testing.T) {
	ss, es := expenseSession(t)
	ss.press("tab", "tab", "r")
	ss.m.when.SetValue("2030-01-01 09:00")
	ss.press("enter")
	if ss.m.mode != modeReimburse || !ss.m.statusIn {
		t.Errorf("a future time should be refused: %q", ss.m.status)
	}
	ss.press("esc")
	if ss.m.mode != modeExpenses || ss.stored(es[0].ID).RequestedAt != nil {
		t.Errorf("esc should cancel without saving")
	}
}

func TestSessionScreenNotesReimbursedExpenses(t *testing.T) {
	ss := newSession(t)
	sid := NewID()
	if err := ss.s.PutSession(Session{ID: sid, StartedAt: at(0)}); err != nil {
		t.Fatal(err)
	}
	e := Entry{ID: NewID(), SessionID: sid, OccurredAt: at(10), Action: ActionGas, ExpenseCents: 3000}
	e, _ = core.MarkReceived(e, at(20).Add(time.Hour), 3000)
	if err := ss.s.PutEntry(e); err != nil {
		t.Fatal(err)
	}
	ss.cur = at(120)
	ss.m.reload()
	v := ss.m.View()
	if !strings.Contains(v, "reimbursed $30.00") || !strings.Contains(v, "Net $0.00") {
		t.Errorf("session screen:\n%s", v)
	}
}

func TestEditingAnEntryKeepsItsReimbursement(t *testing.T) {
	ss, es := expenseSession(t)
	got, _ := core.MarkReceived(es[1], at(200), 1800)
	if err := ss.s.PutEntry(got); err != nil {
		t.Fatal(err)
	}
	ss.m.reload()
	ss.m.mode = modeView
	// Edit the toll's note through the form (the expense is unchanged).
	ended, _ := ss.s.EndedSessions()
	entries, _ := ss.s.Entries(ended[0].ID)
	ss.m.session = &ended[0]
	ss.m.entries = entries
	ss.m.openEdit(entries[1])
	ss.m.note.SetValue("receipt in the glovebox")
	ss.press("enter")
	if ss.m.statusIn {
		t.Fatalf("edit failed: %s", ss.m.status)
	}
	after := ss.stored(es[1].ID)
	if after.ReimbursedAt == nil || after.ReimbursedCents != 1800 || after.RequestedAt == nil || after.ExpenseKind == nil || *after.ExpenseKind != "gas" {
		t.Errorf("edit lost the reimbursement: %+v", after)
	}
	if after.Note == nil || *after.Note != "receipt in the glovebox" {
		t.Errorf("note not saved: %+v", after.Note)
	}
}
