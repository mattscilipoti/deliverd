// Expenses screen: what was spent (gas, tolls, parking) and how much of it has been paid back. A summary at the top,
// then the expenses still to process (to request, or requested and waiting), with keys to record that a
// reimbursement was requested or received, or that an expense is not reimbursable. `a` shows every expense
// instead, where the not reimbursable ones stay marked. Opened with tab from the history screen.

package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"triplog/core"
)

// statusWidth is the room for a status such as "✗ not reimbursable" before the note.
const statusWidth = 18

const wideExpenses = 100 // columns: with this much room the list shows expense, reimbursed and owed; less shows only owed

func (m *model) openExpenses() {
	m.mode, m.expCursor, m.expTop = modeExpenses, 0, 0
	m.reloadExpenses("")
}

// reloadExpenses reads the report again and puts the cursor back on the entry with id (or keeps it in range).
func (m *model) reloadExpenses(id string) {
	m.refreshWriters()
	r, err := core.BuildExpenses(m.store)
	if err != nil {
		m.fail(err)
		return
	}
	m.exp = r
	list := m.expList()
	for i, e := range list {
		if e.ID == id {
			m.expCursor = i
		}
	}
	m.expCursor = max(min(m.expCursor, len(list)-1), 0)
}

// expList is the list shown: the reimbursable expenses (whatever their status), or every expense with a to switch.
func (m model) expList() []Entry {
	if m.expAll {
		return m.exp.All
	}
	var out []Entry
	for i := len(m.exp.All) - 1; i >= 0; i-- { // oldest first, the order to work through
		if e := m.exp.All[i]; !e.NotReimbursable {
			out = append(out, e)
		}
	}
	return out
}

func (m model) selectedExpense() (Entry, bool) {
	list := m.expList()
	if len(list) == 0 {
		return Entry{}, false
	}
	return list[min(m.expCursor, len(list)-1)], true
}

func (m model) updateExpenses(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.status = ""
	key := msg.String()
	switch key {
	case "q":
		return m, tea.Quit
	case "tab":
		m.openAnalysis()
		return m, nil
	case "esc":
		m.mode = modeView
		return m, nil
	case "up", "k":
		m.expCursor = max(m.expCursor-1, 0)
	case "down", "j":
		m.expCursor = min(m.expCursor+1, len(m.expList())-1)
	case "pgup":
		m.expCursor = max(m.expCursor-max(m.expRoom()-1, 1), 0)
	case "pgdown":
		m.expCursor = max(min(m.expCursor+max(m.expRoom()-1, 1), len(m.expList())-1), 0)
	case "home", "g":
		m.expCursor = 0
	case "end", "G":
		m.expCursor = max(len(m.expList())-1, 0)
	case "a":
		m.expAll, m.expCursor, m.expTop = !m.expAll, 0, 0
	case "r", "R":
		if e, ok := m.selectedExpense(); ok {
			m.openReimburse(e, key)
		}
		return m, nil
	case "n", "u":
		if e, ok := m.selectedExpense(); ok {
			m.changeReimbursement(e, key)
		}
	}
	m.expTop = scrollTop(m.expTop, m.expCursor, m.expRoom(), len(m.expList()))
	return m, nil
}

// changeReimbursement applies n (toggle not reimbursable) or u (clear requested and received) to e.
func (m *model) changeReimbursement(e Entry, key string) {
	var out Entry
	var err error
	var said string
	switch {
	case key == "u":
		out, err = core.ClearReimbursement(e)
		said = "cleared: back to to request"
	case e.NotReimbursable:
		out, err = core.SetReimbursable(e, true)
		said = "reimbursable again"
	default:
		out, err = core.SetReimbursable(e, false)
		said = "marked not reimbursable (it stays against net pay)"
	}
	m.saveReimbursement(out, err, m.expenseName(e)+" "+said)
}

func (m *model) saveReimbursement(e Entry, err error, said string) {
	if err == nil {
		err = m.store.PutEntry(e)
	}
	if err != nil {
		m.fail(err)
		return
	}
	m.reloadExpenses(e.ID)
	m.say(said)
}

// expenseWhere is the vendor of the expense: the toll plaza or lot it names, else the vendor of its entry (or of the gas stop itself).
func (m model) expenseWhere(e Entry) string {
	if e.EntryID != nil && e.Vendor == nil {
		if t, ok := m.exp.Entries[*e.EntryID]; ok && t.Vendor != nil {
			return *t.Vendor
		}
		return ""
	}
	return deref(e.Vendor)
}

// expenseName is how an expense is called in messages: "Fri 11-13 CVS gas $25.00".
func (m model) expenseName(e Entry) string {
	name := e.OccurredAt.In(time.Local).Format("Mon 01-02") + " "
	if w := m.expenseWhere(e); w != "" {
		name += w + " "
	}
	return name + expenseKind(e) + " " + fmtMoney(int64(e.ExpenseCents))
}

func expenseKind(e Entry) string {
	if e.ExpenseKind != nil {
		return *e.ExpenseKind
	}
	return "gas"
}

// openReimburse starts the prompt for r (requested) or R (received), with the time set to now and, for
// received, the amount set to the whole expense.
func (m *model) openReimburse(e Entry, key string) {
	if key == "r" && e.ReimbursedAt != nil {
		m.fail(fmt.Errorf("already received: u clears it, R changes when or how much"))
		return
	}
	m.mode, m.reimbEntry, m.reimbFocus = modeReimburse, e, 0
	m.reimb = "requested"
	if key == "R" {
		m.reimb = "received"
		m.pay.SetValue(fmt.Sprintf("%d.%02d", e.ExpenseCents/100, e.ExpenseCents%100))
		if e.ReimbursedAt != nil {
			m.pay.SetValue(fmt.Sprintf("%d.%02d", e.ReimbursedCents/100, e.ReimbursedCents%100))
		}
		m.pay.CursorEnd()
	}
	m.opened = m.now()
	m.when.SetValue(fmtWhen(m.opened, m.opened))
	m.when.CursorEnd()
	m.when.Focus()
	m.pay.Blur()
}

func (m model) updateReimburse(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeExpenses
		m.when.Blur()
		m.pay.Blur()
		return m, nil
	case "tab", "shift+tab", "up", "down":
		if m.reimb == "received" {
			m.reimbFocus = 1 - m.reimbFocus
			if m.reimbFocus == 0 {
				m.when.Focus()
				m.pay.Blur()
			} else {
				m.pay.Focus()
				m.when.Blur()
			}
		}
		return m, nil
	case "enter":
		return m.saveReimburse()
	}
	var cmd tea.Cmd
	if m.reimbFocus == 0 {
		m.when, cmd = m.when.Update(msg)
	} else {
		m.pay, cmd = m.pay.Update(msg)
	}
	return m, cmd
}

func (m model) saveReimburse() (tea.Model, tea.Cmd) {
	at, err := parseWhen(m.when.Value(), m.opened)
	if err == nil && at.After(m.now().Add(time.Minute)) {
		err = fmt.Errorf("that time is in the future")
	}
	if err != nil {
		m.fail(err)
		return m, nil
	}
	e := m.reimbEntry
	var out Entry
	var said string
	if m.reimb == "requested" {
		out, err = core.MarkRequested(e, at)
		said = fmt.Sprintf("%s requested %s", m.expenseName(e), at.In(time.Local).Format("01-02 15:04"))
	} else {
		cents := e.ExpenseCents // a blank amount is the whole expense
		if strings.TrimSpace(m.pay.Value()) != "" {
			if cents, err = parseMoney(m.pay.Value()); err != nil {
				m.fail(err)
				return m, nil
			}
		}
		out, err = core.MarkReceived(e, at, cents)
		said = fmt.Sprintf("%s received %s, %s (net pay no longer includes it)", m.expenseName(e), fmtMoney(int64(cents)), at.In(time.Local).Format("01-02 15:04"))
		if cents < e.ExpenseCents {
			said = fmt.Sprintf("%s received %s of it, %s", m.expenseName(e), fmtMoney(int64(cents)), at.In(time.Local).Format("01-02 15:04"))
		}
	}
	if err != nil {
		m.fail(err)
		return m, nil
	}
	m.mode = modeExpenses
	m.when.Blur()
	m.pay.Blur()
	m.saveReimbursement(out, nil, said)
	return m, nil
}

// scrollTop is the first list row shown: top, moved just enough to keep the cursor in view.
func scrollTop(top, cursor, room, n int) int {
	top = min(top, max(n-room, 0))
	if cursor < top {
		top = cursor
	}
	if cursor >= top+room {
		top = cursor - room + 1
	}
	return max(top, 0)
}

// expTop is everything above the list: the summary and the list's title. It stays put while the list scrolls.
func (m model) expensesTop() string {
	r := m.exp
	var b strings.Builder
	b.WriteString("Expenses\n\n")
	b.WriteString("  " + labeled("Expenses", fmtMoney(r.Total), 0) + " · " + labeled("Reimbursed", fmtMoney(r.Reimbursed), 0) + " · " +
		labeled("Unreimbursed", fmtMoney(r.Unreimbursed), 0) + "\n")
	cell := func(name string, st core.ReimbursementStatus) string {
		return label(name) + fmt.Sprintf(" %s (%d)", fmtMoney(r.Cents[st]), r.Count[st])
	}
	line := "  " + cell("To request", core.ToRequest) + " · " + cell("Requested, waiting", core.Requested) + " · " + cell("Not reimbursable", core.NotReimbursable)
	if r.ShortPaid > 0 {
		line += " · " + label("Short-paid") + " " + fmtMoney(r.ShortPaid)
	}
	b.WriteString(line + "\n")
	title := fmt.Sprintf("Reimbursable expenses (%d)", len(m.expList()))
	other := "a shows every expense, including not reimbursable"
	if m.expAll {
		title, other = fmt.Sprintf("All expenses (%d)", len(r.All)), "a shows only the reimbursable ones"
	}
	b.WriteString("\n  " + titleStyle.Render(title) + "  " + dimStyle.Render(other) + "\n")
	return b.String()
}

// expRoom is how many list rows fit under the top section; every row when the window size is unknown.
func (m model) expRoom() int {
	if m.height == 0 {
		return max(len(m.expList()), 1)
	}
	// Outside the list: the title (2 lines), the help (2), the status (2 when shown), the header line, the
	// "x-y of n" line, and the empty last line the final newline makes.
	used := 2 + 2 + 2 + 2 + strings.Count(m.expensesTop(), "\n")
	if m.status != "" {
		used += 2
	}
	return max(m.height-used, 3)
}

func (m model) wide() bool { return m.width == 0 || m.width >= wideExpenses }

func (m model) expensesView() string {
	var b strings.Builder
	b.WriteString(m.expensesTop())
	if m.mode == modeReimburse {
		b.WriteString(m.reimburseForm())
		return b.String()
	}
	list := m.expList()
	if len(list) == 0 {
		if m.expAll {
			b.WriteString("\n  No expenses yet.\n")
		} else {
			b.WriteString("\n  No reimbursable expenses.\n")
		}
		return b.String()
	}
	room := m.expRoom()
	top := scrollTop(m.expTop, m.expCursor, room, len(list))
	end := min(top+room, len(list))
	w := len(fmt.Sprint(len(list)))
	head := fmt.Sprintf("%*s  %-10s %-5s %-20s ", w, "#", "Date", "Kind", "Vendor")
	if m.wide() {
		head += fmt.Sprintf("%9s %10s %9s  %-*s %s", "Expense", "Reimbursed", "Owed", statusWidth, "Status", "Note")
	} else {
		head += fmt.Sprintf("%9s  %-*s %s", "Owed", statusWidth, "Status", "Note") // tight: just expense less reimbursed
	}
	b.WriteString(dimStyle.Render("    "+head) + "\n")
	for i := top; i < end; i++ {
		b.WriteString(m.expenseRow(list[i], i, w))
	}
	if top > 0 || end < len(list) {
		up, down := " ", " "
		if top > 0 {
			up = "↑"
		}
		if end < len(list) {
			down = "↓"
		}
		b.WriteString(dimStyle.Render(fmt.Sprintf("  %s %d-%d of %d %s", up, top+1, end, len(list), down)) + "\n")
	}
	return b.String()
}

func (m model) expenseRow(e Entry, i, w int) string {
	where := m.expenseWhere(e)
	if r := []rune(where); len(r) > 20 {
		where = string(r[:19]) + "…"
	}
	status := e.ReimbursementStatus().String()
	switch e.ReimbursementStatus() {
	case core.Requested:
		status += " " + e.RequestedAt.In(time.Local).Format("01-02")
	case core.Received:
		status += " " + e.ReimbursedAt.In(time.Local).Format("01-02")
	case core.NotReimbursable:
		status = "✗ " + status
	}
	line := fmt.Sprintf("%*d  %-10s %-5s %-20s ", w, i+1, e.OccurredAt.In(time.Local).Format("Mon 01-02"), expenseKind(e), where)
	if m.wide() {
		got := "-"
		if e.ReimbursedAt != nil {
			got = fmtMoney(int64(e.ReimbursedCents))
		}
		line += fmt.Sprintf("%9s %10s %9s  ", fmtMoney(int64(e.ExpenseCents)), got, fmtMoney(int64(e.Owed())))
	} else {
		line += fmt.Sprintf("%9s  ", fmtMoney(int64(e.Owed())))
	}
	note := clip(strings.TrimSpace(deref(e.Note)), 40)
	pad := strings.Repeat(" ", max(statusWidth-len([]rune(status)), 0))
	if e.NotReimbursable {
		status = errStyle.Render(status)
	}
	if i == m.expCursor {
		return cursorStyle.Render("> ") + titleStyle.Render(line) + status + pad + " " + note + m.writerIcon(e.ID) + "\n"
	}
	return "  " + line + status + pad + " " + note + m.writerIcon(e.ID) + "\n"
}

func (m model) reimburseForm() string {
	e := m.reimbEntry
	var b strings.Builder
	verb := "Reimbursement requested"
	if m.reimb == "received" {
		verb = "Reimbursement received"
	}
	b.WriteString("\n  " + titleStyle.Render(verb) + " " + dimStyle.Render(m.expenseName(e)) + "\n")
	b.WriteString("  " + label("Time:") + "   " + m.when.View() + dimStyle.Render("  (now)") + "\n")
	if m.reimb == "received" {
		b.WriteString("  " + label("Amount:") + " " + m.pay.View() + dimStyle.Render("  (the whole expense unless it paid less)") + "\n")
		if e.RequestedAt == nil {
			b.WriteString("  " + dimStyle.Render("Never marked requested: the request is recorded at the same time.") + "\n")
		}
	}
	return b.String()
}
