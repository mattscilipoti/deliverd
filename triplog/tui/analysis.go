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
	m.ana, m.anaCursor, m.anaBlank = core.Analysis{}, 0, 0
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

// acceptSuggestion puts the suggested value for the selected blank into its entry, as the verified value. The
// entry keeps its blank mark: that it was not on the scan stays on record, and the value is the person's.
func (m *model) acceptSuggestion() {
	if m.anaBlank < 0 || m.anaBlank >= len(m.ana.Suggestions) {
		return
	}
	sg := m.ana.Suggestions[m.anaBlank]
	var e *Entry
	for i := range m.ana.Entries {
		if m.ana.Entries[i].ID == sg.EntryID {
			e = &m.ana.Entries[i]
		}
	}
	if e == nil {
		return
	}
	before := *e
	switch sg.Field {
	case core.BlankAction:
		e.Action = sg.Value
	case core.BlankTime:
		t, err := time.ParseInLocation("15:04", sg.Value, time.Local)
		if err != nil {
			m.fail(err)
			return
		}
		start := m.ana.Session.StartedAt.In(time.Local)
		at := time.Date(start.Year(), start.Month(), start.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
		if at.Before(start) {
			at = at.Add(24 * time.Hour) // the shift ran past midnight
		}
		e.OccurredAt = at
	}
	if err := m.store.PutEntry(*e); err != nil {
		m.fail(err)
		return
	}
	if err := core.RecordFilled(m.store, m.ana.Entries, before, *e); err != nil { // what was suggested, next to what you chose
		m.fail(err)
		return
	}
	m.loadAnalysis("")
	m.say("Saved " + sg.Field + " " + sg.Value + " (verified).")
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
	case "tab":
		m.mode = modeSync // its tab goes on to About, the last page of the ring
		if m.sync != nil {
			m.sync.readSize()
		}
		return m, syncRedraw()
	case "esc":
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
	case "n": // the next blank entry
		m.anaBlank = max(min(m.anaBlank+1, len(m.ana.Suggestions)-1), 0)
	case "p":
		m.anaBlank = max(m.anaBlank-1, 0)
	case "a": // accept the suggestion for the selected blank entry
		m.acceptSuggestion()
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

	if sm.Incomplete > 0 {
		b.WriteString("  " + noticeStyle.Render(fmt.Sprintf("Confidence %d%%: %d of %d entries have no time or no type, so rollups leave out what they would need from them",
			sm.Confidence, sm.Incomplete, sm.Entries)) + "\n")
	}
	if len(a.Suggestions) > 0 {
		b.WriteString("\n  " + titleStyle.Render(fmt.Sprintf("Blank on the scan (%d suggestions: n/p choose, a accepts and verifies)", len(a.Suggestions))) + "\n")
		for i, sg := range a.Suggestions {
			line := fmt.Sprintf("row %d  %s → %s  (%d%% sure: %s)", sg.Row, sg.Field, sg.Value, sg.Conf, sg.Why)
			if i == m.anaBlank {
				b.WriteString(cursorStyle.Render("> ") + titleStyle.Render(line) + "\n")
			} else {
				b.WriteString("  " + line + "\n")
			}
		}
	}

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
			g.Prev.ClockText(), g.Entry.ClockText(), decision)
		switch {
		case i == m.anaCursor:
			b.WriteString(cursorStyle.Render("> ") + titleStyle.Render(line) + "\n")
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
