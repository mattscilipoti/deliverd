// tui.go: the coolmon dashboard (bubbletea). Tabs: 1 Dashboard, 2 Trip graph,
// 3 Events, 4 Limits. The driver never has to touch it: levels are shown large
// and spoken aloud. Keys: w marks that the car's own engine high-temperature
// warning is on, i marks the hybrid-system overheating warning, m mutes speech,
// q finishes the session and writes the report.
package main

import (
	"fmt"
	"obdx/units"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var (
	stBold = lipgloss.NewStyle().Bold(true)
	stDim  = lipgloss.NewStyle().Faint(true)
	tabOn  = lipgloss.NewStyle().Bold(true).Reverse(true).Padding(0, 1)
	tabOff = lipgloss.NewStyle().Padding(0, 1)
	lvlSt  = [6]lipgloss.Style{
		stDim,
		lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("2")),
		lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("3")),
		lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("208")),
		lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("9")),
		lipgloss.NewStyle().Bold(true).Reverse(true).Foreground(lipgloss.Color("9")),
	}
)

func badge(level int, unavailable string) string {
	if level == 0 {
		return lvlSt[0].Render("[" + unavailable + "]")
	}
	return lvlSt[level].Render(fmt.Sprintf("[ LEVEL %d  %s ]", level, levelNames[level]))
}

func wrap(s string, w int) string {
	if w < 20 {
		w = 20
	}
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && len(line)+1+len(word) > w {
			out = append(out, line)
			line = word
		} else if line == "" {
			line = word
		} else {
			line += " " + word
		}
	}
	if line != "" {
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// temp shows both units, the user's primary unit first (used where there is room).
func temp(c float64) string { return units.Full(c) }

type tuiModel struct {
	m    *Monitor
	sp   *Speaker
	tab  int
	w, h int
	quit bool
}

type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(500*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (t *tuiModel) Init() tea.Cmd { return tick() }

func (t *tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		t.w, t.h = v.Width, v.Height
	case tickMsg:
		t.m.Tick()
		return t, tick()
	case tea.KeyMsg:
		switch v.String() {
		case "q", "ctrl+c":
			t.quit = true
			return t, tea.Quit
		case "1", "2", "3", "4":
			t.tab = int(v.String()[0] - '1')
		case "tab":
			t.tab = (t.tab + 1) % 4
		case "w":
			t.m.ToggleFactory(false)
		case "i":
			t.m.ToggleFactory(true)
		case "m":
			t.sp.muted = !t.sp.muted
		}
	}
	return t, nil
}

func (t *tuiModel) View() string {
	t.m.mu.Lock()
	defer t.m.mu.Unlock()
	w := t.w
	if w < 60 {
		w = 80
	}
	names := []string{"Dashboard", "Trip graph", "Events", "Limits"}
	var tabs []string
	for i, n := range names {
		if i == t.tab {
			tabs = append(tabs, tabOn.Render(fmt.Sprintf("%d %s", i+1, n)))
		} else {
			tabs = append(tabs, tabOff.Render(fmt.Sprintf("%d %s", i+1, n)))
		}
	}
	link := lvlSt[1].Render("connected")
	if !t.m.Connected {
		link = lvlSt[4].Render("DISCONNECTED, reconnecting")
	}
	mute := ""
	if t.sp.muted {
		mute = "  (muted)"
	} else if !t.sp.Available() {
		mute = "  (no speech tool: bell only)"
	}
	head := fmt.Sprintf("%s   service: %s   profile: %s   link: %s%s", strings.Join(tabs, ""), t.m.Meta.Service, t.m.Meta.Profile, link, mute)
	var body string
	switch t.tab {
	case 0:
		body = t.m.dashboard(w)
	case 1:
		body = t.m.tripView(w)
	case 2:
		body = t.m.eventsView(w)
	default:
		body = t.m.limitsView(w)
	}
	foot := stDim.Render("w: car's engine warning is ON   i: hybrid-system warning is ON   m: mute   tab: next   q: finish + report")
	return head + "\n\n" + body + "\n" + foot
}

func (m *Monitor) dashboard(w int) string {
	var b strings.Builder
	now := m.Clock.Now()
	a := m.Assess
	fmt.Fprintf(&b, "%s  ENGINE COOLANT  %s\n", stBold.Render(""), badge(a.Level, "waiting for data"))
	if ect, ok := m.Eng.ect.Last(); ok {
		st := ""
		if m.staleLocked("ect", now) {
			st = lvlSt[3].Render("  STALE")
		}
		fmt.Fprintf(&b, "  Now %s%s   max %s   min %s\n", stBold.Render(temp(ect.V)), st, temp(m.Eng.ect.Max), temp(m.Eng.ect.Min))
		fmt.Fprintf(&b, "  Phase: %s\n", stBold.Render(a.Phase.String()))
		tr := func(ok bool, v float64, label string) string {
			if !ok {
				return label + " --"
			}
			return label + " " + units.RateF(v)
		}
		fmt.Fprintf(&b, "  Trend: %s   %s   %s\n", tr(a.Ok10, a.R10, "10s"), tr(a.Ok30, a.R30, "30s"), tr(a.Ok60, a.R60, "60s"))
		for _, win := range []time.Duration{10 * time.Second, 30 * time.Second, 60 * time.Second} {
			_ = win
		}
		d10, ok10 := m.Eng.ect.Delta(now, 10*time.Second)
		d30, ok30 := m.Eng.ect.Delta(now, 30*time.Second)
		d60, ok60 := m.Eng.ect.Delta(now, 60*time.Second)
		dl := func(ok bool, d float64) string {
			if !ok {
				return "--"
			}
			return units.Delta(d)
		}
		fmt.Fprintf(&b, "  Change: 10 s %s   30 s %s   60 s %s\n", dl(ok10, d10), dl(ok30, d30), dl(ok60, d60))
		if win := m.Eng.ect.window(now, 60*time.Second); len(win) > 1 {
			v := make([]float64, len(win))
			for i, p := range win {
				v[i] = units.Value(p.V)
			}
			lo, hi := minMax(v)
			fmt.Fprintf(&b, "  60 s %s  %.0f-%.0f %s\n", spark(v, 60, lo-1, hi+1), lo, hi, units.Symbol())
		}
		fmt.Fprintf(&b, "  Why: %s\n", a.Reason)
		if a.Level > 0 {
			style := lvlSt[a.Level]
			fmt.Fprintf(&b, "\n%s\n", style.Render(indent(wrap(engineAdvice[a.Level], w-6), "  ")))
		}
		if n := m.BaselineNote(a.Phase); n != "" {
			fmt.Fprintf(&b, "\n  %s\n", stDim.Render(n))
		}
	} else {
		b.WriteString("  waiting for the first coolant reading...\n")
	}
	fmt.Fprintf(&b, "  Other: ")
	for _, n := range []string{"rpm", "speed", "load", "iat", "ambient"} {
		if r, ok := m.Vals[n]; ok {
			if n == "iat" || n == "ambient" {
				fmt.Fprintf(&b, "%s %s  ", n, units.Short(r.V))
			} else {
				fmt.Fprintf(&b, "%s %.0f  ", n, r.V)
			}
		} else {
			fmt.Fprintf(&b, "%s --  ", n)
		}
	}
	b.WriteString("\n\n")

	fmt.Fprintf(&b, "  INVERTER COOLANT  %s\n", badge(m.InvLevel, "UNAVAILABLE"))
	if len(m.InvOrder) == 0 {
		b.WriteString("  No inverter parameters configured: Toyota's hybrid addresses are unverified on this car (Limits tab).\n")
	}
	for _, n := range m.InvOrder {
		ic, cs := m.Inv[n], m.Comm[n]
		tag := ""
		if !ic.Spec.Verified {
			tag = " (unverified, no alerts)"
		}
		switch {
		case cs.Unsupported:
			fmt.Fprintf(&b, "  %-22s unavailable: the ECU rejected the request\n", ic.Spec.Label)
		case func() bool { _, ok := ic.Series.Last(); return !ok }():
			fmt.Fprintf(&b, "  %-22s no reading yet\n", ic.Spec.Label)
		default:
			l, _ := ic.Series.Last()
			fmt.Fprintf(&b, "  %-22s %s%s\n", ic.Spec.Label, temp(l.V), tag)
		}
	}
	fmt.Fprintf(&b, "  %s\n", m.InvReason)
	if m.InvLevel > 0 {
		fmt.Fprintf(&b, "%s\n", lvlSt[m.InvLevel].Render(indent(wrap(inverterAdvice[m.InvLevel], w-6), "  ")))
	}
	if len(m.dtcAll()) > 0 {
		fmt.Fprintf(&b, "  Codes: %s\n", codesText(m.dtcAll()))
	}
	b.WriteString("\n  OBD COMMUNICATION\n")
	fmt.Fprintf(&b, "  %-9s %7s %8s %6s %7s %7s %8s\n", "channel", "target", "actual", "reads", "missed", "delayed", "invalid")
	for _, n := range m.orderedChans() {
		c := m.Comm[n]
		act := "-"
		if x, ok := c.Actual(); ok {
			act = fmt.Sprintf("%.2fs", x.Seconds())
		}
		note := ""
		if c.Unsupported {
			note = " unsupported"
		} else if m.staleLocked(n, now) {
			note = lvlSt[3].Render(" STALE")
		}
		fmt.Fprintf(&b, "  %-9s %6.0fs %8s %6d %7d %7d %8d%s\n", n, c.Target.Seconds(), act, c.Count, c.Missed, c.Delayed, c.Invalid, note)
	}
	fmt.Fprintf(&b, "  Bluetooth disconnections: %d\n", m.Disconnects)
	return b.String()
}

func (m *Monitor) orderedChans() []string {
	out := []string{}
	for _, n := range []string{"ect", "rpm", "speed", "load", "iat", "ambient"} {
		if _, ok := m.Comm[n]; ok {
			out = append(out, n)
		}
	}
	return append(out, m.InvOrder...)
}

func (m *Monitor) tripView(w int) string {
	var b strings.Builder
	b.WriteString("  Engine coolant for this trip (the full trip squeezed into the width)\n\n")
	for _, l := range chart(m.tripVals(), max(20, w-10), 16) {
		b.WriteString("  " + l + "\n")
	}
	b.WriteString(stDim.Render(fmt.Sprintf("  · %s thermostat opens   - %s top of normal   = %s Toyota stop value", units.FullF(176), units.FullF(212), units.FullF(221))) + "\n")
	return b.String()
}

func (m *Monitor) eventsView(w int) string {
	var b strings.Builder
	b.WriteString("  Alerts\n")
	if len(m.Events) == 0 {
		b.WriteString("  none yet\n")
	}
	for _, e := range m.Events {
		fmt.Fprintf(&b, "  %s %-8s %d→%d %-12s %s\n", e.T.Format("15:04:05"), e.System, e.From, e.To, levelNames[e.To], e.Reason)
	}
	b.WriteString("\n  Link events\n")
	if len(m.notes) == 0 {
		b.WriteString("  none\n")
	}
	for _, n := range m.notes {
		b.WriteString("  " + n + "\n")
	}
	return b.String()
}

func (m *Monitor) limitsView(w int) string {
	txt := []string{
		"What this monitor can and cannot do",
		"",
		"- OBD temperatures cannot prove that all trapped air is out of the cooling system or that coolant circulates correctly. Mechanical inspection and Toyota's bleeding procedure are still required.",
		fmt.Sprintf("- Reference values: warmed-up range %s to %s; thermostat opens about %s to %s; Toyota stop value %s. Level 5 triggers at %s on two consecutive readings, or when you press w for the car's own warning.", units.FullF(167), units.FullF(212), units.FullF(176), units.FullF(183), units.FullF(221), units.FullF(221)),
		fmt.Sprintf("- The rise bands (%s) are provisional software heuristics, NOT Toyota specifications. They are ignored during cold warm-up and engine-off, capped below %s and below %s, and relaxed one level under heavy load.", riseBands(), units.FullF(176), units.FullF(203)),
		"- The car's own warning lights cannot be read over OBD here. Press w or i when one comes on.",
		"- Inverter, MG1, MG2 and converter temperatures: no verified Toyota address for this car. They appear only when listed as verified in inverter-pids.json. P0A93 is read as a trouble code.",
		"- Trouble codes are read, never cleared.",
		"- Historical baselines are information only and never lower an alert.",
	}
	var b strings.Builder
	for _, l := range txt {
		b.WriteString("  " + wrap(l, w-6) + "\n")
	}
	return b.String()
}

func indent(s, p string) string {
	return p + strings.ReplaceAll(s, "\n", "\n"+p)
}

func minMax(v []float64) (lo, hi float64) {
	lo, hi = v[0], v[0]
	for _, x := range v {
		lo, hi = min(lo, x), max(hi, x)
	}
	return
}

// riseBands describes the default rise-rate bands (kept in F/min internally) in the primary unit.
func riseBands() string {
	f := func(v float64) string {
		return strings.TrimSuffix(strconv.FormatFloat(units.DeltaValueF(v), 'f', 1, 64), ".0")
	}
	th := DefaultThresholds
	return fmt.Sprintf("%s/%s/%s/%s %s per min", f(th.Watch), f(th.Caution), f(th.High), f(th.Urgent), units.Symbol())
}
