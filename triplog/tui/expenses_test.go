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
		e := Entry{ID: NewID(), SessionID: sid, OccurredAt: at(30 + i*60), Action: ActionGas, ExpenseCents: x.cents, Vendor: sp(x.vendor), ExpenseKind: sp(x.kind), Note: sp("memo " + strings.ToLower(x.kind))}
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
	for _, want := range []string{"Expenses", "Reimbursed", "Unreimbursed", "$47.00", "Reimbursable expenses (3)", "CVS", "E-ZPass", "toll", "Expense", "Owed", "to request", "Note", "memo toll"} {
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
	if !strings.Contains(v, "Reimbursable expenses (3)") || strings.Count(v, "CVS") != 2 || !strings.Contains(v, "net pay no longer includes it") { // CVS in the list (received stays) and the message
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
	if !strings.Contains(ss.m.View(), "requested") || !strings.Contains(ss.m.View(), "Reimbursable expenses (3)") {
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
	if strings.Count(v, "CVS") != 1 || !strings.Contains(v, "Reimbursable expenses (2)") || !strings.Contains(v, "Not reimbursable $25.00 (1)") || !strings.Contains(v, "stays against net pay") {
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

// entrySession has an open session with a delivery to CVS ($45 pay) selected, ready for expenses.
func entrySession(t *testing.T) (*session, Entry) {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.at(30)
	ss.press("d")
	ss.m.vendor.SetValue("CVS")
	ss.m.pay.SetValue("45.00")
	ss.press("enter")
	if ss.m.statusIn || len(ss.m.entries) != 1 {
		t.Fatalf("setup: %q %d", ss.m.status, len(ss.m.entries))
	}
	return ss, ss.m.entries[0]
}

func (ss *session) expensesOf(id string) []Entry {
	all, err := ss.s.ExpenseEntries()
	if err != nil {
		ss.t.Fatal(err)
	}
	var out []Entry
	for _, e := range all {
		if e.EntryID != nil && *e.EntryID == id {
			out = append(out, e)
		}
	}
	return out
}

func TestGasIsItsOwnActionAndNeverReimbursed(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter", "g")
	v := ss.m.View()
	if !strings.Contains(v, "Expense $") || strings.Contains(v, "Kind") || strings.Contains(v, "Reimburse") {
		t.Fatalf("gas form should have just the amount:\n%s", v)
	}
	ss.m.expense.SetValue("31.40")
	ss.press("enter")
	all, _ := ss.s.ExpenseEntries()
	if len(all) != 1 || all[0].Action != ActionGas || all[0].ExpenseKind == nil || *all[0].ExpenseKind != "gas" || !all[0].NotReimbursable {
		t.Fatalf("stored gas: %+v", all)
	}
	rep, _ := core.BuildExpenses(ss.s)
	if len(rep.ToProcess) != 0 || rep.Count[core.NotReimbursable] != 1 {
		t.Errorf("gas should not be to process: %v", rep.Count)
	}
	if strings.Contains(ss.m.View(), "not reimbursable") {
		t.Errorf("the session list should not tag every gas entry:\n%s", ss.m.View())
	}
}

func TestEntryFormHasExpenseRowsAndSavesAnExpenseWithTheTrip(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.at(30)
	ss.press("d")
	v := ss.m.View()
	if !strings.Contains(v, "Pay $") || !strings.Contains(v, "Expense") || !strings.Contains(v, "none") {
		t.Fatalf("a delivery form should have the pay and expense rows:\n%s", v)
	}
	ss.m.vendor.SetValue("CVS")
	ss.m.pay.SetValue("45")
	ss.m.expense.SetValue("4.50") // an amount with no kind: a toll
	ss.press("enter")
	if ss.m.statusIn {
		t.Fatal(ss.m.status)
	}
	entry := ss.m.entries[0]
	exp := ss.expensesOf(entry.ID)
	if len(ss.m.entries) != 2 || len(exp) != 1 || exp[0].ExpenseCents != 450 || *exp[0].ExpenseKind != "toll" || exp[0].NotReimbursable || !exp[0].OccurredAt.Equal(entry.OccurredAt) {
		t.Fatalf("entries %d, expenses %+v", len(ss.m.entries), exp)
	}
	v = ss.m.View()
	if !strings.Contains(v, "↳ toll") || !strings.Contains(v, "Net $40.50") {
		t.Errorf("session screen:\n%s", v)
	}
	// It is to be reimbursed, and the Expenses screen says which entry it was for.
	ss.press("tab", "tab")
	if v = ss.m.View(); !strings.Contains(v, "Reimbursable expenses (1)") || !strings.Contains(v, "CVS") || !strings.Contains(v, "toll") {
		t.Errorf("expenses screen:\n%s", v)
	}
}

func TestEntryExpenseKindAndBlankHandling(t *testing.T) {
	for _, c := range []struct {
		keys   []string
		amount string
		kind   string // "" no expense
	}{
		{nil, "", ""},
		{[]string{"p"}, "12", "parking"},
		{[]string{"o"}, "7.25", "other"},
		{nil, "3", "toll"},
	} {
		ss := newSession(t)
		ss.press("s", "enter")
		ss.at(30)
		ss.press("d")
		ss.m.setFocus(fExpenseKind)
		ss.press(c.keys...)
		ss.m.expense.SetValue(c.amount)
		ss.press("enter")
		if ss.m.statusIn {
			t.Fatalf("%v %q: %s", c.keys, c.amount, ss.m.status)
		}
		exp := ss.expensesOf(ss.m.entries[0].ID)
		switch {
		case c.kind == "" && len(exp) != 0:
			t.Errorf("blank rows made an expense: %+v", exp)
		case c.kind != "" && (len(exp) != 1 || *exp[0].ExpenseKind != c.kind):
			t.Errorf("%v %q: stored %+v, want %s", c.keys, c.amount, exp, c.kind)
		}
	}
	// A kind with no amount is refused.
	ss := newSession(t)
	ss.press("s", "enter")
	ss.at(30)
	ss.press("d")
	ss.m.setFocus(fExpenseKind)
	ss.press("t")
	ss.press("enter")
	if !ss.m.statusIn || !strings.Contains(ss.m.status, "needs an amount") || ss.m.mode != modeEntry {
		t.Errorf("a kind without an amount: %q", ss.m.status)
	}
}

func TestEAddsAnotherExpenseToTheSelectedTrip(t *testing.T) {
	ss, entry := entrySession(t)
	ss.press("E")
	if ss.m.mode != modeEntry || ss.m.action != ActionExpense || ss.m.focus != fExpense || ss.m.expKind != "toll" || !strings.Contains(ss.m.View(), "New expense for delivery CVS") {
		t.Fatalf("E form: mode %v action %q focus %v\n%s", ss.m.mode, ss.m.action, ss.m.focus, ss.m.View())
	}
	ss.m.expense.SetValue("4")
	ss.press("enter")
	ss.press("E") // the cursor is on the new expense now: it adds to the same entry
	ss.m.setFocus(fExpenseKind)
	ss.press("p")
	ss.m.expense.SetValue("18.00")
	ss.press("enter")
	exp := ss.expensesOf(entry.ID)
	if len(exp) != 2 || exp[0].ExpenseCents+exp[1].ExpenseCents != 2200 {
		t.Fatalf("expenses: %+v", exp)
	}
	if v := ss.m.View(); !strings.Contains(v, "Net $23.00") || strings.Count(v, "↳") != 2 {
		t.Errorf("session screen:\n%s", v)
	}
	// Select something that is not an entry: refused.
	ss.press("S")
	ss.press("esc")
}

func TestEOnABreakIsRefused(t *testing.T) {
	ss := newSession(t)
	ss.press("s", "enter")
	ss.at(10)
	ss.press("b", "enter")
	ss.press("E")
	if ss.m.mode != modeView || !ss.m.statusIn || !strings.Contains(ss.m.status, "pickup, delivery or cancel") {
		t.Errorf("E on a break: mode %v status %q", ss.m.mode, ss.m.status)
	}
}

func TestEditingAnEntryShowsAndChangesItsFirstExpense(t *testing.T) {
	ss, entry := entrySession(t)
	ss.press("E")
	ss.m.expense.SetValue("4")
	ss.press("enter")
	ss.press("E")
	ss.m.setFocus(fExpenseKind)
	ss.press("p")
	ss.m.expense.SetValue("10")
	ss.press("enter") // the entry now has a toll and a parking expense

	ss.m.cursor = 0
	ss.press("e")
	if ss.m.expKind != "toll" || ss.m.expense.Value() != "4.00" || ss.m.entryMore != 1 || !strings.Contains(ss.m.View(), "+1 more on this entry") {
		t.Fatalf("edit form: kind %q amount %q more %d\n%s", ss.m.expKind, ss.m.expense.Value(), ss.m.entryMore, ss.m.View())
	}
	ss.m.expense.SetValue("5.25")
	ss.press("enter")
	exp := ss.expensesOf(entry.ID)
	var cents []int
	for _, e := range exp {
		cents = append(cents, e.ExpenseCents)
	}
	if len(exp) != 2 || cents[0]+cents[1] != 1525 {
		t.Fatalf("after changing the first expense: %v", cents)
	}
	// Clearing the rows removes the first one only.
	ss.m.cursor = 0
	ss.press("e")
	ss.m.setFocus(fExpenseKind)
	ss.press("left") // toll -> none
	ss.m.expense.SetValue("")
	ss.press("enter")
	if exp = ss.expensesOf(entry.ID); len(exp) != 1 || *exp[0].ExpenseKind != "parking" {
		t.Errorf("clearing should remove the first expense only: %+v", exp)
	}
}

func TestEditingAnExpenseDirectlyKeepsItsReimbursement(t *testing.T) {
	ss, entry := entrySession(t)
	ss.press("E")
	ss.m.expense.SetValue("4")
	ss.press("enter")
	e := ss.expensesOf(entry.ID)[0]
	got, _ := core.MarkReceived(e, ss.cur, 400)
	if err := ss.s.PutEntry(got); err != nil {
		t.Fatal(err)
	}
	ss.m.reload()
	ss.m.cursor = 1 // the expense row
	ss.press("e")
	if ss.m.action != ActionExpense || !strings.Contains(ss.m.View(), "Edit expense for delivery CVS") {
		t.Fatalf("edit form:\n%s", ss.m.View())
	}
	ss.m.note.SetValue("E-ZPass, Bay Bridge")
	ss.press("enter")
	after := ss.expensesOf(entry.ID)[0]
	if ss.m.statusIn || after.ReimbursedAt == nil || after.ReimbursedCents != 400 || after.Note == nil || *after.Note != "E-ZPass, Bay Bridge" {
		t.Errorf("status %q, stored %+v", ss.m.status, after)
	}
}

func TestDeletingAnEntryDeletesItsExpenses(t *testing.T) {
	ss, entry := entrySession(t)
	ss.press("E")
	ss.m.expense.SetValue("4")
	ss.press("enter")
	ss.m.cursor = 0
	ss.press("x")
	if !strings.Contains(ss.m.View(), "and its 1 expense(s)") {
		t.Errorf("the prompt should name the expenses:\n%s", ss.m.View())
	}
	ss.press("y")
	if len(ss.m.entries) != 0 || len(ss.expensesOf(entry.ID)) != 0 {
		t.Errorf("entries %d, expenses %d", len(ss.m.entries), len(ss.expensesOf(entry.ID)))
	}
}

func TestNextActionIgnoresExpenseEntries(t *testing.T) {
	pickup := Entry{Action: ActionPickup}
	expense := Entry{Action: ActionExpense}
	if got := nextAction([]Entry{pickup, expense}); got != ActionDelivery {
		t.Errorf("after a pickup and its expense: %s, want deliver", got)
	}
	if got := nextAction([]Entry{{Action: ActionDelivery}, expense}); got != ActionPickup {
		t.Errorf("after a delivery and its expense: %s, want pickup", got)
	}
}
