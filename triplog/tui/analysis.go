// Analysis tab: for one session, what the entries say: time and money split, the gaps between entries
// with a guess at what each was (decided here), and the rules the entries break. The logic is in
// triplog/core (analysis.go); this only shows it and records the gap decisions. Opened with tab from
// Expenses; ←/→ pick another session.

package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"triplog/core"
)

// openAnalysis lists the sessions (open ones first, then finished, newest first) and shows the first.
func (m *model) openAnalysis() {
	open, err := m.store.OpenSessions()
	if err == nil {
		var ended []Session
		if ended, err = m.store.EndedSessions(); err == nil {
			m.anaSessions = append(open, ended...)
		}
	}
	if err != nil {
		m.fail(err)
		return
	}
	m.mode, m.anaIdx = modeAnalysis, 0
	m.loadAnalysis("")
}

// loadAnalysis analyzes the chosen session again and keeps the cursor on the gap of entry id (or in range).
func (m *model) loadAnalysis(id string) {
	m.ana, m.anaCursor = core.Analysis{}, 0
	if len(m.anaSessions) == 0 {
		return
	}
	s := m.anaSessions[m.anaIdx]
	entries, err := m.store.Entries(s.ID)
	if err != nil {
		m.fail(err)
		return
	}
	m.ana = core.Analyze(s, entries, m.now())
	for i, g := range m.ana.Gaps {
		if g.Entry.ID == id {
			m.anaCursor = i
		}
	}
}

// setGapKind records what the selected gap was; nil clears the decision.
func (m *model) setGapKind(kind *string) {
	if len(m.ana.Gaps) == 0 {
		return
	}
	e := m.ana.Gaps[m.anaCursor].Entry
	e.GapKind = kind
	if err := m.store.PutEntry(e); err != nil {
		m.fail(err)
		return
	}
	m.loadAnalysis(e.ID)
	m.say("Gap saved.")
}

func (m model) updateAnalysis(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.status = ""
	key := msg.String()
	switch key {
	case "q":
		return m, tea.Quit
	case "tab", "esc":
		m.mode = modeView
	case "left", "h", "[":
		if m.anaIdx > 0 {
			m.anaIdx--
			m.loadAnalysis("")
		}
	case "right", "l", "]":
		if m.anaIdx < len(m.anaSessions)-1 {
			m.anaIdx++
			m.loadAnalysis("")
		}
	case "up", "k":
		m.anaCursor = max(m.anaCursor-1, 0)
	case "down", "j":
		m.anaCursor = max(min(m.anaCursor+1, len(m.ana.Gaps)-1), 0)
	case "enter": // accept the guess
		if len(m.ana.Gaps) > 0 {
			k := m.ana.Gaps[m.anaCursor].Guess.Kind
			m.setGapKind(&k)
		}
	case "u":
		m.setGapKind(nil)
	case "1", "2", "3", "4", "5", "6":
		k := core.GapKinds[int(key[0]-'1')]
		m.setGapKind(&k)
	}
	return m, nil
}

func (m model) analysisView() string {
	if len(m.anaSessions) == 0 {
		return "Analysis: no sessions yet.\n"
	}
	a := m.ana
	s := a.Session
	var b strings.Builder
	end := "open"
	if s.EndedAt != nil {
		end = s.EndedAt.In(time.Local).Format("15:04")
	}
	b.WriteString(fmt.Sprintf("Analysis  %s\n\n", dimStyle.Render(fmt.Sprintf("session %d of %d, newest first", m.anaIdx+1, len(m.anaSessions)))))
	b.WriteString("  " + titleStyle.Render(s.StartedAt.In(time.Local).Format("Mon, 01-02 15:04")+" to "+end) + "\n")

	sm := a.Summary
	kv := func(k, v string) string { return label(k) + " " + v }
	b.WriteString("  " + kv("Duration", fmtDuration(sm.DurationSec)) + " · " + kv("break", fmtDuration(sm.BreakSec)) +
		" · " + kv("off", fmtDuration(sm.GapSec)) + " · " + kv("net time", fmtDuration(sm.ActiveSec)) + "\n")
	b.WriteString("  " + kv("Waiting", fmtDuration(sm.WaitingSec)) + " · " + kv("relocating", fmtDuration(sm.RelocatingSec)) +
		" · " + kv("delay", fmtDuration(sm.DelaySec)) + dimStyle.Render("  (worked time: all counted)") + "\n")
	b.WriteString("  " + kv("Gross", fmtMoney(sm.GrossCents)) + " · " + kv("expenses", fmtMoney(sm.ExpenseCents)) + " · " +
		kv("net", fmtMoney(sm.NetCents)) + " · " + kv("miles", fmtMiles(sm.Miles)) + " · " + kv("net/h", fmtRate(sm.NetPerHour, "h")) +
		" · " + kv("net/mi", fmtRate(sm.NetPerMile, "mi")) + "\n")

	b.WriteString("\n  " + titleStyle.Render(fmt.Sprintf("Gaps (%d, %d undecided)", len(a.Gaps), a.Undecided)) + "\n")
	if len(a.Gaps) == 0 {
		b.WriteString("  " + dimStyle.Render("none: no stretch between entries of 90 minutes or more") + "\n")
	}
	for i, g := range a.Gaps {
		decision := "guess " + g.Guess.Kind + fmt.Sprintf(" %d%%", g.Guess.Conf)
		if k := g.Entry.GapKind; k != nil {
			decision = "it was: " + *k
			if *k == core.GapUnknown {
				decision = "unknown (needs attention)"
			}
		}
		line := fmt.Sprintf("G%d  %dh%02d, %.1f mi, %s → %s: %s", i+1, g.Minutes/60, g.Minutes%60, g.Miles,
			g.Prev.OccurredAt.In(time.Local).Format("15:04"), g.Entry.OccurredAt.In(time.Local).Format("15:04"), decision)
		switch {
		case i == m.anaCursor:
			b.WriteString("> " + titleStyle.Render(line) + "\n")
		case g.Entry.GapKind != nil && *g.Entry.GapKind != core.GapUnknown:
			b.WriteString("  " + dimStyle.Render(line) + "\n")
		default:
			b.WriteString("  " + line + "\n")
		}
	}
	if len(a.Gaps) > 0 && (a.Gaps[m.anaCursor].Entry.GapKind == nil || *a.Gaps[m.anaCursor].Entry.GapKind == core.GapUnknown) {
		b.WriteString("    " + dimStyle.Render("why: "+a.Gaps[m.anaCursor].Guess.Why) + "\n")
	}

	b.WriteString("\n  " + titleStyle.Render(fmt.Sprintf("Checks (%d)", len(a.Findings))) + "\n")
	if len(a.Findings) == 0 {
		b.WriteString("  " + dimStyle.Render("nothing to fix") + "\n")
	}
	for _, f := range a.Findings {
		mark := errStyle.Render("✗")
		if f.Warning {
			mark = noticeStyle.Render("⚠")
		}
		b.WriteString(fmt.Sprintf("  %s row %d: %s\n", mark, f.Row, f.Text))
	}
	if a.FollowUps > 0 {
		b.WriteString(fmt.Sprintf("\n  %s\n", kv("Follow-ups", fmt.Sprint(a.FollowUps))))
	}
	return b.String()
}
