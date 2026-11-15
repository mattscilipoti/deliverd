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
	m.hist, m.histCursor, m.mode = h, 0, modeHistory
}

func (m model) updateHistory(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "tab", "esc":
		m.mode = modeView
	case "up", "k":
		m.histCursor = max(m.histCursor-1, 0)
	case "down", "j":
		m.histCursor = min(m.histCursor+1, len(m.hist.Rows)-1)
	}
	return m, nil
}

func (m model) historyView() string {
	h := m.hist
	var b strings.Builder
	if len(h.Rows) == 0 {
		return "History: no finished sessions yet.\n"
	}
	b.WriteString("History\n\n")
	b.WriteString(dimStyle.Render(fmt.Sprintf("  %-12s %5s  %-8s %-9s %-10s %-10s %-9s %s",
		"By carrier", "Sess", "Hours", "Miles", "Gross", "Net", "Gross/h", "Net/h")) + "\n")
	for _, t := range append(append([]core.Totals{}, h.ByCarrier...), h.All) {
		fmt.Fprintf(&b, "  %-12s %5d  %-8s %-9s %-10s %-10s %-9s %s\n", t.Label, t.Sessions,
			fmtDuration(t.DurationSec), fmtMiles(t.Miles), fmtMoney(t.GrossCents), fmtMoney(t.NetCents),
			fmtRate(t.GrossPerHour, "h"), fmtRate(t.NetPerHour, "h"))
	}
	b.WriteString(m.dayView())
	b.WriteString("\n" + dimStyle.Render(fmt.Sprintf("  %-17s %-14s %-8s %-9s %-10s %-9s %s",
		"Start", "End", "Hours", "Miles", "Gross", "Gross/h", "Carrier")) + "\n")
	for i, r := range h.Rows {
		line := fmt.Sprintf("%-17s %-14s %-8s %-9s %-10s %-9s %s", r.Session.StartedAt.In(time.Local).Format("Mon 01-02 15:04"),
			endText(r), fmtDuration(r.Summary.DurationSec), fmtMiles(r.Summary.Miles), fmtMoney(r.Summary.GrossCents),
			fmtRate(r.Summary.GrossPerHour, "h"), r.Carrier)
		if i == m.histCursor {
			b.WriteString("> " + titleStyle.Render(line) + "\n")
		} else {
			b.WriteString("  " + line + "\n")
		}
	}
	b.WriteString(m.historyDetail(h.Rows[min(m.histCursor, len(h.Rows)-1)]))
	return b.String()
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
	place := func(p string) string {
		if p == "" {
			return ""
		}
		return " at " + p
	}
	var b strings.Builder
	end := "open"
	if r.Session.EndedAt != nil {
		end = r.Session.EndedAt.In(time.Local).Format("Mon 01-02 15:04")
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "  Started %s%s\n", r.Session.StartedAt.In(time.Local).Format("Mon 01-02 15:04"), place(r.StartPlace))
	fmt.Fprintf(&b, "  Ended   %s%s\n", end, place(r.EndPlace))
	fmt.Fprintf(&b, "  Gross %s · expenses %s · net %s · net %s, %s\n", fmtMoney(s.GrossCents),
		fmtMoney(s.ExpenseCents), fmtMoney(s.NetCents), fmtRate(s.NetPerHour, "h"), fmtRate(s.NetPerMile, "mi"))
	fmt.Fprintf(&b, "  Break %s, active %s\n", fmtDuration(s.BreakSec), fmtDuration(s.ActiveSec))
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
	return fmt.Sprintf("\n  %s\n  %d session%s · %s · %s · gross %s · net %s · %s · %s\n",
		titleStyle.Render("Day "+r.Session.StartedAt.In(time.Local).Format("Mon 01-02")), t.Sessions, plural,
		fmtDuration(t.DurationSec), fmtMiles(t.Miles), fmtMoney(t.GrossCents), fmtMoney(t.NetCents),
		fmtRate(t.GrossPerHour, "h gross"), fmtRate(t.GrossPerMile, "mi gross"))
}
