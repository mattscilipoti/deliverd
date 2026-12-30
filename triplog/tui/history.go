// History tab: finished sessions, newest first, with each one's start and end, hours, miles and money,
// and the same totals by carrier and overall. Opened with tab from the session screen.

package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"triplog/core"
)

// openHistory loads the review and switches to it.
func (m *model) openHistory() {
	h, err := core.BuildHistory(m.store, m.now())
	if err != nil {
		m.fail(err)
		return
	}
	m.refreshWriters()
	m.hist, m.histCursor, m.histTop, m.mode = h, 0, 0, modeHistory
}

func (m model) updateHistory(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "enter":
		m.openPast()
		return m, nil
	case "x":
		if len(m.hist.Rows) > 0 {
			m.status = ""
			m.askDeleteSession(m.hist.Rows[m.histCursor].Session)
		}
		return m, nil
	case "tab":
		m.openExpenses()
	case "esc":
		m.mode = modeView
	case "up", "k":
		m.histCursor = max(m.histCursor-1, 0)
	case "down", "j":
		m.histCursor = min(m.histCursor+1, len(m.hist.Rows)-1)
	case "pgup":
		m.histCursor = max(m.histCursor-max(m.historyRoom()-1, 1), 0)
	case "pgdown":
		m.histCursor = min(m.histCursor+max(m.historyRoom()-1, 1), len(m.hist.Rows)-1)
	case "home", "g":
		m.histCursor = 0
	case "end", "G":
		m.histCursor = len(m.hist.Rows) - 1
	}
	if len(m.hist.Rows) > 0 {
		m.histTop = m.historyWindow(m.historyRoom())
	}
	return m, nil
}

// historyTop is everything above the list: the carrier table, the day totals and the selected session's
// details. It stays put while the list scrolls.
func (m model) historyTop() string {
	h := m.hist
	var b strings.Builder
	b.WriteString("History\n\n")
	b.WriteString(dimStyle.Render(fmt.Sprintf("  %-12s %5s  %8s  %9s  %5s  %5s  %10s  %9s  %10s  %9s  %9s",
		"By carrier", "Sess", "Hours", "Miles", "Deliv", "Canc", "Gross", "Expenses", "Net", "Gross/h", "Net/h")) + "\n")
	for _, t := range append(append([]core.Totals{}, h.ByCarrier...), h.All) {
		fmt.Fprintf(&b, "  %-12s %5d  %8s  %9s  %5d  %5d  %10s  %9s  %10s  %9s  %9s\n", t.Label, t.Sessions,
			fmtDuration(t.DurationSec), fmtMiles(t.Miles), t.Deliveries, t.Cancels, fmtMoney(t.GrossCents), fmtMoney(t.ExpenseCents), fmtMoney(t.NetCents),
			fmtRate(t.GrossPerHour, "h"), fmtRate(t.NetPerHour, "h"))
	}
	b.WriteString(m.dayView())
	b.WriteString(m.historyDetail(h.Rows[min(m.histCursor, len(h.Rows)-1)]))
	return b.String()
}

// historyRoom is how many list rows fit under the top section; every row when the window size is unknown.
func (m model) historyRoom() int {
	if m.height == 0 {
		return len(m.hist.Rows)
	}
	// Outside the list: the title (2 lines), the help (2), the status (2 when shown), the blank line and
	// header above the list, the "rows x-y of n" line below it, and the empty last line the final newline makes.
	used := 2 + 2 + 2 + 2 + strings.Count(m.historyTop(), "\n")
	if m.status != "" {
		used += 2
	}
	if m.mode == modeDeleteSession {
		used += 2
	}
	return max(m.height-used, 3)
}

// historyWindow is the first list row shown: the saved top, moved just enough to keep the cursor in view.
func (m model) historyWindow(room int) int {
	return scrollTop(m.histTop, m.histCursor, room, len(m.hist.Rows))
}

func (m model) historyView() string {
	h := m.hist
	if len(h.Rows) == 0 {
		return "History: no finished sessions yet.\n"
	}
	var b strings.Builder
	b.WriteString(m.historyTop())
	room := m.historyRoom()
	top := m.historyWindow(room)
	end := min(top+room, len(h.Rows))
	w := len(fmt.Sprint(len(h.Rows)))
	b.WriteString("\n" + dimStyle.Render(fmt.Sprintf("  %*s  %-17s %-14s %-8s %-9s %5s %-5s %-10s %-9s %-9s %-9s %s",
		w, "#", "Start", "End", "Hours", "Miles", "Deliv", "Canc", "Gross", "Expenses", "Gross/h", "Carrier", "Notes")) + "\n")
	for i := top; i < end; i++ {
		r := h.Rows[i]
		line := fmt.Sprintf("%*d  %-17s %-14s %-8s %-9s %5d %-5s %-10s %-9s %-9s %-9s %s", w, i+1, r.Session.StartedAt.In(time.Local).Format("Mon 01-02 15:04"),
			endText(r), fmtDuration(r.Summary.DurationSec), fmtMiles(r.Summary.Miles), r.Deliveries, cancelMark(len(r.Cancels)), fmtMoney(r.Summary.GrossCents), fmtMoney(r.Summary.ExpenseCents),
			fmtRate(r.Summary.GrossPerHour, "h"), r.Carrier, clip(r.Notes, 40))
		if i == m.histCursor {
			b.WriteString(cursorStyle.Render("> ") + titleStyle.Render(line) + m.writerIcon(r.Session.ID) + "\n")
		} else {
			b.WriteString("  " + line + m.writerIcon(r.Session.ID) + "\n")
		}
	}
	if top > 0 || end < len(h.Rows) { // the list is clipped: say which part, with arrows for more
		up, down := " ", " "
		if top > 0 {
			up = "↑"
		}
		if end < len(h.Rows) {
			down = "↓"
		}
		b.WriteString(dimStyle.Render(fmt.Sprintf("  %s %d-%d of %d %s", up, top+1, end, len(h.Rows), down)) + "\n")
	}
	return b.String()
}

// cancelMark flags a session that had canceled deliveries: ✗ and how many.
func cancelMark(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" ✗%d", n)
}

// endText is the end time, with the day when it is not the start's day.
func endText(r core.SessionRow) string {
	if r.Session.EndedAt == nil {
		return "open"
	}
	end, start := r.Session.EndedAt.In(time.Local), r.Session.StartedAt.In(time.Local)
	if end.YearDay() == start.YearDay() && end.Year() == start.Year() {
		return end.Format("15:04")
	}
	return end.Format("Mon 15:04")
}

// historyDetail spells out the selected session: start and end with place, and the money and time split.
func (m model) historyDetail(r core.SessionRow) string {
	s := r.Summary
	var b strings.Builder
	deliveries := "deliveries"
	if r.Deliveries == 1 {
		deliveries = "delivery"
	}
	b.WriteString("\n  " + titleStyle.Render(fmt.Sprintf("%s · %d %s%s", r.Carrier, r.Deliveries, deliveries, cancelHead(len(r.Cancels)))) + "\n")
	start := r.Session.StartedAt.In(time.Local)
	to := "(open)"
	if r.Session.EndedAt != nil {
		end := r.Session.EndedAt.In(time.Local)
		to = end.Format("15:04")
		if end.Year() != start.Year() || end.YearDay() != start.YearDay() {
			to = end.Format("Mon, 01-02 15:04")
		}
	}
	kv := func(k, v string) string { return label(k) + " " + v }
	gaps := ""
	if s.GapSec > 0 { // stretches marked off (not worked) come out of the net time too
		gaps = " - " + fmtDuration(s.GapSec) + " " + label("(gaps)")
	}
	b.WriteString("  " + kv("From", start.Format("Mon, 01-02 15:04")) + " " + kv("to", to) + ": " + kv("Dur:", fmtDuration(s.DurationSec)) +
		" - " + fmtDuration(s.BreakSec) + " " + label("(break)") + gaps + " = " + fmtDuration(s.ActiveSec) + " " + label("(Net)") + "\n")
	b.WriteString("  " + kv("First origin:", orDash(dropState(r.Origin, m.homeState))) + " · " +
		kv("Final Destination:", orDash(dropState(r.Destination, m.homeState))) + "\n")
	b.WriteString("  " + kv("Gross", fmtMoney(s.GrossCents)) + " · " + kv("expenses", fmtMoney(s.ExpenseCents)) + " · " +
		kv("net", fmtMoney(s.NetCents)) + " · " + kv("net/h", fmtRate(s.NetPerHour, "h")) + " · " + kv("net/mi", fmtRate(s.NetPerMile, "mi")) + reimbursedNote(s) + "\n")
	for _, c := range r.Cancels {
		line := "  " + errStyle.Render("✗ Canceled") + " " + c.ClockText()
		if c.Vendor != nil {
			line += " " + *c.Vendor
		}
		if c.Reason != nil {
			line += ", " + *c.Reason
		} else {
			line += ", no reason given"
		}
		if c.Note != nil && *c.Note != "" {
			line += " (" + *c.Note + ")"
		}
		if c.PayCents > 0 {
			line += ", fee " + fmtMoney(int64(c.PayCents))
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

// dayView totals the day the selected session started on (all of that day's sessions).
func (m model) dayView() string {
	if len(m.hist.Rows) == 0 {
		return ""
	}
	r := m.hist.Rows[min(m.histCursor, len(m.hist.Rows)-1)]
	t := m.hist.ByDay[core.DayKey(r.Session.StartedAt)]
	plural := "s"
	if t.Sessions == 1 {
		plural = ""
	}
	return fmt.Sprintf("\n  %s\n  %d session%s · %s · %s · %d deliveries · %d canceled · gross %s · expenses %s · net %s · %s · %s\n",
		titleStyle.Render("Day "+r.Session.StartedAt.In(time.Local).Format("Mon 01-02")), t.Sessions, plural,
		fmtDuration(t.DurationSec), fmtMiles(t.Miles), t.Deliveries, t.Cancels, fmtMoney(t.GrossCents), fmtMoney(t.ExpenseCents), fmtMoney(t.NetCents),
		fmtRate(t.GrossPerHour, "h gross"), fmtRate(t.GrossPerMile, "mi gross"))
}

func cancelHead(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" · %d canceled", n)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// dropState removes a trailing ", ST" when ST is the home state, so only places away from home name theirs.
func dropState(place, home string) string {
	if home == "" {
		return place
	}
	return strings.TrimSuffix(place, ", "+home)
}

// label dims the name of a figure, so the figure itself stands out.
func label(s string) string { return dimStyle.Render(s) }

// clip cuts text to n runes, ending in an ellipsis when it was longer.
func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
