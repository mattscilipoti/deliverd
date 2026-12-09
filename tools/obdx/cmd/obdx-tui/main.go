// obdx-tui: a terminal dashboard for the obdx tool itself, not the car. It reads
// the events log (and the older cron.log) plus the data files under
// ~/.local/share/obdx and shows which features have been adopted, when each last
// ran, how runs ended (counts, successes, failures), what has been produced, and
// how those numbers trend over days and hours. A Setup tab checks that the cron
// entry and the wake service are actually installed.
//
//	obdx-tui              interactive dashboard (tabs 1-6, r refresh, q quit)
//	obdx-tui -summary     print the same views as plain text and exit
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"obdx/ctl"
	"obdx/events"
	"obdx/units"
)

var (
	title    = lipgloss.NewStyle().Bold(true)
	dim      = lipgloss.NewStyle().Faint(true)
	good     = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	warn     = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	bad      = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	tabOn    = lipgloss.NewStyle().Bold(true).Reverse(true).Padding(0, 1)
	tabOff   = lipgloss.NewStyle().Padding(0, 1)
	headerSt = lipgloss.NewStyle().Bold(true).Underline(true)
)

var tabNames = []string{"Overview", "Trends", "Events", "Setup", "Run", "Recorder"}

type setupItem struct {
	name, state, detail string
	ok                  bool
}

type model struct {
	dir    string
	days   int
	tab    int
	w, h   int
	sum    events.Summary
	evs    []events.Event
	data   events.DataStats
	logs   string // directory of experiment logs (obdx-logs)
	logsFI []events.FileInfo
	setup  []setupItem
	scroll int
	filter int
	loaded time.Time
	run    *runState
	dbdir  string // the recorder's database directory (Recorder tab)
	rec    recInfo
}

var filters = []string{"all", "not ok", "failures", "cron", "wake", "manual"}

func (m *model) load() {
	evs, _ := events.Merged(m.dir)
	m.evs = evs
	m.sum = events.Summarize(evs, time.Now(), m.days)
	m.data = events.ReadDataStats(m.dir)
	m.logsFI = events.ReadLogFiles(m.logs)
	m.loaded = time.Now()
}

type tickMsg time.Time

type setupMsg []setupItem

func tick() tea.Cmd { return tea.Tick(5*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) }) }

func checkSetup(s events.Summary) tea.Cmd {
	return func() tea.Msg { return setupMsg(runSetupChecks(s)) }
}

func (m model) Init() tea.Cmd { return tea.Batch(tick(), checkSetup(m.sum), loadRecorderCmd(m.dbdir)) }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		m.load()
		return m, tea.Batch(tick(), loadRecorderCmd(m.dbdir))
	case recMsg:
		m.rec = recInfo(msg)
	case setupMsg:
		m.setup = msg
	case runLineMsg:
		m.run.add(string(msg))
		return m, m.run.wait()
	case runDoneMsg:
		m.run.finish(msg.err)
		m.load() // the run logged an event; show it
		return m, checkSetup(m.sum)
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			m.run.stop()
			return m, tea.Quit
		case "1", "2", "3", "4", "5", "6":
			m.tab = int(msg.String()[0] - '1')
			m.scroll = 0
		case "tab", "right", "l":
			m.tab = (m.tab + 1) % len(tabNames)
			m.scroll = 0
		case "shift+tab", "left", "h":
			m.tab = (m.tab + len(tabNames) - 1) % len(tabNames)
			m.scroll = 0
		case "r":
			m.load()
			return m, tea.Batch(checkSetup(m.sum), loadRecorderCmd(m.dbdir))
		case "f":
			m.filter = (m.filter + 1) % len(filters)
			m.scroll = 0
		case "enter":
			if m.tab == 4 {
				return m, m.run.start(m.dir, m.dbdir)
			}
		case "esc", "ctrl+x":
			if m.tab == 4 {
				m.run.stop()
			}
		case "down", "j":
			if m.tab == 4 {
				m.run.move(1)
			} else {
				m.scroll++
			}
		case "up", "k":
			if m.tab == 4 {
				m.run.move(-1)
			} else if m.scroll > 0 {
				m.scroll--
			}
		case "pgdown":
			m.scroll += 10
		case "pgup":
			m.scroll = max(0, m.scroll-10)
		case "home", "g":
			m.scroll = 0
		}
	}
	return m, nil
}

func (m model) View() string {
	var tabs []string
	for i, n := range tabNames {
		if i == m.tab {
			tabs = append(tabs, tabOn.Render(fmt.Sprintf("%d %s", i+1, n)))
		} else {
			tabs = append(tabs, tabOff.Render(fmt.Sprintf("%d %s", i+1, n)))
		}
	}
	head := title.Render("obdx system") + warn.Render(devTag()) + dim.Render("  "+m.dir+"  updated "+m.loaded.Format("15:04:05")) + "\n" +
		strings.Join(tabs, "") + "\n\n"
	var body string
	switch m.tab {
	case 0:
		body = overview(m.sum, m.data)
	case 1:
		body = trends(m.sum)
	case 2:
		body = eventsView(m.evs, m.filter, m.scroll, m.h-8, m.w)
	case 3:
		body = setupView(m.setup, m.data, m.sum, m.logs, m.logsFI)
	case 4:
		body = m.run.view(m.h - 8)
	case 5:
		body = recorderView(m.rec, time.Now(), m.w)
	}
	extra := map[int]string{2: " · f filter · j/k scroll", 4: " · j/k select · enter run · esc cancel"}[m.tab]
	help := dim.Render("1-6/tab switch · r refresh · q quit" + extra)
	return head + body + "\n" + help + "\n"
}

// ---- formatting helpers ----

func pad(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		if n > 1 {
			return string(r[:n-1]) + "…"
		}
		return string(r[:n])
	}
	return s + strings.Repeat(" ", n-len(r))
}

func ago(t, now time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh%02dm ago", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func dur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	}
}

func shortDate(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Format("01-02 15:04")
}

func resultStyle(r string) lipgloss.Style {
	switch events.Class(r) {
	case "ok":
		return good
	case "fail":
		return bad
	}
	return dim
}

func pct(p float64) string { return fmt.Sprintf("%.0f%%", p) }

// ---- views ----

func overview(s events.Summary, d events.DataStats) string {
	var b strings.Builder
	b.WriteString(headerSt.Render(pad("Feature", 21)+pad("Adopted", 17)+pad("Last run", 12)+pad("Last result", 15)+
		pad("Runs", 6)+pad("OK", 6)+pad("Skip", 6)+pad("NoAdp", 6)+pad("NoCar", 6)+pad("Fail", 6)+pad("OK%", 6)) + "\n")
	if len(s.Rows) == 0 {
		b.WriteString(dim.Render("no runs recorded yet; run an obdx mode, or reinstall the cron job so runs are logged") + "\n")
	}
	for _, r := range s.Rows {
		name := r.Name
		if r.Indent {
			name = "  " + name
		}
		adopted := "-"
		if !r.Adopted.IsZero() {
			adopted = r.Adopted.Format("01-02") + " " + map[string]string{"install": "installed", "first run": "1st run"}[r.AdoptedFrom]
		}
		last := pad("-", 15)
		if r.LastResult != "" {
			last = resultStyle(r.LastResult).Render(pad(r.LastResult, 15))
		}
		fails := pad(fmt.Sprint(r.Fails()), 6)
		if r.Fails() > 0 {
			fails = bad.Render(fails)
		}
		b.WriteString(pad(name, 21) + pad(adopted, 17) + pad(ago(r.Last, s.Now), 12) + last +
			pad(fmt.Sprint(r.Runs), 6) + pad(fmt.Sprint(r.Counts[events.ResultOK]), 6) + pad(fmt.Sprint(r.Counts[events.ResultSkipped]), 6) +
			pad(fmt.Sprint(r.Counts[events.ResultNoAdapter]), 6) + pad(fmt.Sprint(r.Counts[events.ResultNoCar]), 6) + fails + pad(pct(r.OKPct()), 6) + "\n")
	}
	b.WriteString("\n" + headerSt.Render("System totals") + "\n")
	line := func(k, v string) { b.WriteString("  " + pad(k, 26) + v + "\n") }
	line("Event history", fmt.Sprintf("%d runs since %s (%d imported from cron.log)", s.TotalRuns, shortDate(s.First), s.LegacyRuns))
	line("Last run", ago(s.Last, s.Now))
	line("Last run that wrote data", ago(s.LastOK, s.Now))
	reasons := make([]string, 0, len(d.SnapshotReasons))
	for k, v := range d.SnapshotReasons {
		reasons = append(reasons, fmt.Sprintf("%s %d", k, v))
	}
	sort.Strings(reasons)
	line("Snapshot rows saved", fmt.Sprintf("%d  (%s)", d.Snapshots, strings.Join(reasons, ", ")))
	line("Cold-start sessions", fmt.Sprintf("%d sessions, %d points", d.StartupSessions, d.StartupPoints))
	if s.FoundN > 0 {
		line("Adapter reach (scheduled)", fmt.Sprintf("%s of %d scheduled runs found the adapter", pct(s.FoundPct), s.FoundN))
	}
	if s.FirstTryN > 0 {
		line("Connect reliability", fmt.Sprintf("%s connected on the first try (%d connects, %d retries)", pct(s.FirstTryPct), s.FirstTryN, s.TotalRetries))
	}
	if s.RSSIConnectedN > 0 || s.RSSIFailedN > 0 {
		sig := func(v float64, n int) string {
			if n == 0 {
				return "no readings"
			}
			return fmt.Sprintf("avg %.0f dBm (%d runs)", v, n)
		}
		line("Signal strength", "connected: "+sig(s.RSSIConnected, s.RSSIConnectedN)+"; failed connects: "+sig(s.RSSIFailed, s.RSSIFailedN))
	}
	if s.AvgMS > 0 {
		line("Average run time", fmt.Sprintf("%.1fs", float64(s.AvgMS)/1000))
	}
	if s.LongestGap.Dur() > 0 {
		line("Longest gap (7 days)", fmt.Sprintf("%s, %s to %s", dur(s.LongestGap.Dur()), shortDate(s.LongestGap.From), shortDate(s.LongestGap.To)))
	}
	return b.String()
}

var spark = []rune("▁▂▃▄▅▆▇█")

func sparkline(v [24]int) string {
	mx := 0
	for _, x := range v {
		if x > mx {
			mx = x
		}
	}
	var b strings.Builder
	for _, x := range v {
		if x == 0 || mx == 0 {
			b.WriteString("· ")
			continue
		}
		i := x * (len(spark) - 1) / mx
		b.WriteRune(spark[i])
		b.WriteRune(' ')
	}
	return b.String()
}

func trends(s events.Summary) string {
	var b strings.Builder
	b.WriteString(headerSt.Render("Runs per day") + dim.Render("   █ ok   ░ nothing to do   ▓ failed") + "\n")
	mx := 1
	for _, d := range s.Days {
		if d.Runs > mx {
			mx = d.Runs
		}
	}
	const width = 40
	for _, d := range s.Days {
		scale := func(n int) int { return (n*width + mx - 1) / mx }
		bar := good.Render(strings.Repeat("█", scale(d.OK))) + dim.Render(strings.Repeat("░", scale(d.Neutral))) + bad.Render(strings.Repeat("▓", scale(d.Fail)))
		b.WriteString(fmt.Sprintf("%s  %s %s  %s\n", d.Date.Format("Mon 01-02"), bar, strings.Repeat(" ", max(0, width-lipgloss.Width(bar))),
			dim.Render(fmt.Sprintf("%d runs, %d ok, %d no-adapter, %d failed", d.Runs, d.OK, d.NoAdap, d.Fail))))
	}
	b.WriteString("\n" + headerSt.Render("Time of day (local hour)") + "\n")
	b.WriteString("  hour    " + func() string {
		var h strings.Builder
		for i := 0; i < 24; i += 3 { // each hour is 2 columns wide
			h.WriteString(fmt.Sprintf("%-6d", i))
		}
		return h.String()
	}() + "\n")
	b.WriteString("  all     " + dim.Render(sparkline(s.HoursAll)) + "\n")
	b.WriteString("  adapter " + good.Render(sparkline(s.Hours)) + dim.Render("  (runs where the adapter was in range)") + "\n")
	b.WriteString("\n" + headerSt.Render("Coverage gaps, last 7 days") + dim.Render("   (no scheduled run for over 30 min)") + "\n")
	if len(s.Gaps) == 0 {
		b.WriteString("  none\n")
	}
	for i, g := range s.Gaps {
		if i >= 8 {
			b.WriteString(dim.Render(fmt.Sprintf("  … %d more\n", len(s.Gaps)-8)))
			break
		}
		b.WriteString(fmt.Sprintf("  %s → %s  %s\n", shortDate(g.From), shortDate(g.To), warn.Render(dur(g.Dur()))))
	}
	return b.String()
}

func keep(e events.Event, f int) bool {
	switch f {
	case 1:
		return e.Result != events.ResultOK
	case 2:
		return events.Class(e.Result) == "fail"
	case 3:
		return e.Trigger == events.TriggerCron
	case 4:
		return e.Trigger == events.TriggerWake
	case 5:
		return e.Trigger == events.TriggerManual
	}
	return true
}

func eventsView(evs []events.Event, filter, scroll, rows, width int) string {
	var list []events.Event
	for i := len(evs) - 1; i >= 0; i-- {
		e := evs[i]
		if keep(e, filter) || e.Kind != events.KindRun && filter == 0 {
			list = append(list, e)
		}
	}
	if rows < 5 {
		rows = 15
	}
	if scroll > len(list)-1 {
		scroll = max(0, len(list)-1)
	}
	var b strings.Builder
	b.WriteString(dim.Render(fmt.Sprintf("filter: %s   %d events", filters[filter], len(list))) + "\n")
	b.WriteString(headerSt.Render(pad("When", 12)+pad("Feature", 12)+pad("Trigger", 9)+pad("Result", 16)+pad("Time", 7)+pad("Tries", 6)+pad("dBm", 6)+"Detail") + "\n")
	end := min(len(list), scroll+rows)
	dw := max(20, width-68)
	for _, e := range list[scroll:end] {
		t := e.T()
		res := e.Result
		if e.Kind != events.KindRun {
			res = e.Kind
		}
		tm, tries, sig := "", "", ""
		if e.DurationMS > 0 {
			tm = fmt.Sprintf("%.1fs", float64(e.DurationMS)/1000)
		}
		if e.Tries > 0 {
			tries = fmt.Sprint(e.Tries)
		}
		if e.RSSI != 0 {
			sig = fmt.Sprint(e.RSSI)
		}
		trig := e.Trigger
		if e.Legacy {
			trig += "*"
		}
		b.WriteString(pad(t.Format("01-02 15:04"), 12) + pad(e.Feature, 12) + pad(trig, 9) + resultStyle(res).Render(pad(res, 16)) +
			pad(tm, 7) + pad(tries, 6) + pad(sig, 6) + pad(e.Detail, dw) + "\n")
	}
	if len(list) == 0 {
		b.WriteString(dim.Render("no events match") + "\n")
	}
	b.WriteString(dim.Render("* imported from the older cron.log") + "\n")
	return b.String()
}

func setupView(items []setupItem, d events.DataStats, s events.Summary, logsDir string, logs []events.FileInfo) string {
	var b strings.Builder
	b.WriteString(headerSt.Render("Scheduled components") + "\n")
	if len(items) == 0 {
		b.WriteString(dim.Render("  checking…") + "\n")
	}
	for _, it := range items {
		st := warn
		if it.ok {
			st = good
		}
		b.WriteString("  " + pad(it.name, 22) + st.Render(pad(it.state, 16)) + dim.Render(it.detail) + "\n")
	}
	b.WriteString("\n" + headerSt.Render("Install history") + "\n")
	if len(s.Installs) == 0 {
		b.WriteString(dim.Render("  no install events yet (installers log them once reinstalled)") + "\n")
	}
	for _, f := range []string{"cron", "wake"} {
		if t, ok := s.Installs[f]; ok {
			b.WriteString(fmt.Sprintf("  %s installed %s\n", pad(f, 6), t.Format("2006-01-02 15:04")))
		}
		if t, ok := s.Removed[f]; ok {
			b.WriteString(fmt.Sprintf("  %s removed   %s\n", pad(f, 6), t.Format("2006-01-02 15:04")))
		}
	}
	b.WriteString("\n" + headerSt.Render("Data files") + "\n")
	b.WriteString(dim.Render("  "+pad("File", 20)+pad("Lines", 8)+pad("Size", 10)+"Updated") + "\n")
	for _, f := range d.FileInfo {
		if !f.Exists {
			b.WriteString(dim.Render("  "+pad(f.Name, 20)+"(missing)") + "\n")
			continue
		}
		b.WriteString("  " + pad(f.Name, 20) + pad(fmt.Sprint(f.Lines), 8) + pad(fmt.Sprintf("%.1f KB", float64(f.Size)/1024), 10) + ago(f.Updated, s.Now) + "\n")
	}
	b.WriteString("\n" + headerSt.Render("Experiment logs, newest first") + dim.Render("   "+logsDir) + "\n")
	if len(logs) == 0 {
		b.WriteString(dim.Render("  none (the experiments write here: hybrid-*.jsonl, buswatch-*.jsonl, capabilities-*.log)") + "\n")
	}
	for i, f := range logs {
		if i == 12 {
			b.WriteString(dim.Render(fmt.Sprintf("  ... and %d older", len(logs)-12)) + "\n")
			break
		}
		b.WriteString("  " + pad(f.Name, 34) + pad(fmt.Sprint(f.Lines), 8) + pad(fmt.Sprintf("%.1f KB", float64(f.Size)/1024), 10) + ago(f.Updated, s.Now) + "\n")
	}
	return b.String()
}

// runSetupChecks asks cron and systemd whether the scheduled parts are installed.
func runSetupChecks(s events.Summary) []setupItem {
	out := func(name string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		b, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
		return strings.TrimSpace(string(b)), err
	}
	var items []setupItem
	if ct, err := out("crontab", "-l"); err != nil && !strings.Contains(ct, "no crontab") {
		items = append(items, setupItem{"cron entry", "n/a", "crontab not available here", false})
	} else {
		line := ""
		for _, l := range strings.Split(ct, "\n") {
			if strings.Contains(l, "# obdx-snapshot") {
				line = l
			}
		}
		if line == "" {
			items = append(items, setupItem{"cron entry", "not installed", "run tools/obdx/install-cron.sh", false})
		} else {
			f := strings.Fields(line)
			items = append(items, setupItem{"cron entry", "installed", "schedule: " + strings.Join(f[:min(5, len(f))], " "), true})
		}
	}
	en, err := out("systemctl", "is-enabled", "obdx-resume")
	en = strings.SplitN(en, "\n", 2)[0]
	if err != nil && (en == "" || strings.Contains(en, "not running")) {
		items = append(items, setupItem{"wake service", "n/a", "systemd is not available here", false})
	} else if en != "enabled" {
		items = append(items, setupItem{"wake service", "not installed", "systemctl says: " + en, false})
	} else {
		detail := "runs after each resume"
		if st, err := out("systemctl", "show", "obdx-resume", "-p", "Result", "--value"); err == nil && st != "" && st != "success" {
			detail = "last result: " + st
		}
		items = append(items, setupItem{"wake service", "enabled", detail, true})
	}
	items = append(items, recorderServiceCheck(out))
	return items
}

// recorderServiceCheck reports the recorder's systemd user service (install-recorder.sh).
func recorderServiceCheck(out func(name string, args ...string) (string, error)) setupItem {
	en, err := out("systemctl", "--user", "is-enabled", "obdx-recorder")
	en = strings.SplitN(en, "\n", 2)[0]
	switch {
	case err != nil && (en == "" || strings.Contains(en, "not running") || strings.Contains(en, "Failed to connect")):
		return setupItem{"recorder service", "n/a", "systemd user services are not available here", false}
	case en != "enabled":
		return setupItem{"recorder service", "not installed", "run tools/obdx/install-recorder.sh", false}
	}
	act, _ := out("systemctl", "--user", "is-active", "obdx-recorder")
	act = strings.SplitN(act, "\n", 2)[0]
	return setupItem{"recorder service", "enabled", "now " + act + " (journalctl --user -u obdx-recorder)", act == "active"}
}

// ---- Run tab: force a run of each process from the dashboard ----

type runItem struct {
	name, desc string
	args       func(dir string) []string
}

func dataFile(dir, name string) string { return filepath.Join(dir, name) }

var runItems = []runItem{
	{"Snapshot now (forced)", "Reads the car and always saves a row, whatever the rules say.",
		func(d string) []string {
			return []string{"-snapshot", "-force", "-file", dataFile(d, "snapshots.jsonl"), "-events", dataFile(d, "events.jsonl")}
		}},
	{"Snapshot as cron would", "Same check cron runs every 10 min: saves a row only if a rule matches.",
		func(d string) []string {
			return []string{"-snapshot", "-file", dataFile(d, "snapshots.jsonl"), "-events", dataFile(d, "events.jsonl")}
		}},
	{"Cold-start tracker (manual)", "Waits up to 10 min for the car to wake, then logs warm-up for up to 15 min. Start the car after you press enter.",
		func(d string) []string {
			return []string{"-startup", "-file", dataFile(d, "startups.jsonl"), "-events", dataFile(d, "events.jsonl"), "-runlog", dataFile(d, "startup-runs.log")}
		}},
	{"Cold-start as wake would", "What the wake service runs: only a true cold start is logged; waits up to 5 min.",
		func(d string) []string {
			return []string{"-startup", "-coldonly", "-wait", "5", "-file", dataFile(d, "startups.jsonl"), "-events", dataFile(d, "events.jsonl"), "-runlog", dataFile(d, "startup-runs.log")}
		}},
	{"Read odometer", "Reads the odometer from the broadcast frame and prints it (about 15 s).",
		func(d string) []string { return []string{"-odo", "-events", dataFile(d, "events.jsonl")} }},
}

type runLineMsg string
type runDoneMsg struct{ err error }

// runState is shared by pointer so the model copies bubbletea makes still see it.
type runState struct {
	obdx    string // path to the obdx binary ("" = not found)
	flock   string // path to flock ("" = run directly)
	cursor  int
	running bool
	title   string
	lines   []string
	started time.Time
	status  string
	ch      chan tea.Msg
	cancel  context.CancelFunc
}

func newRunState(obdx string) *runState {
	r := &runState{obdx: obdx}
	r.flock, _ = exec.LookPath("flock")
	return r
}

// findObdx looks for the obdx binary beside this one (obdx-tui-X becomes obdx-X), then on PATH.
func findObdx(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), strings.Replace(filepath.Base(exe), "obdx-tui", "obdx", 1))
		if st, err := os.Stat(cand); err == nil && !st.IsDir() && cand != exe {
			return cand
		}
	}
	if p, err := exec.LookPath("obdx"); err == nil {
		return p
	}
	return ""
}

func (r *runState) move(d int) {
	if r.running {
		return
	}
	r.cursor = (r.cursor + d + len(runItems)) % len(runItems)
}

func (r *runState) add(line string) {
	r.lines = append(r.lines, line)
	if len(r.lines) > 300 {
		r.lines = r.lines[len(r.lines)-300:]
	}
}

func (r *runState) stop() {
	if r != nil && r.running && r.cancel != nil {
		r.add("(cancelling…)")
		r.cancel()
	}
}

func (r *runState) finish(err error) {
	r.running = false
	took := time.Since(r.started).Round(time.Second)
	if err != nil {
		r.status = fmt.Sprintf("finished with error after %s: %v", took, err)
	} else {
		r.status = fmt.Sprintf("finished OK after %s", took)
	}
}

// wait returns a command that delivers the next line, or the end of the run.
func (r *runState) wait() tea.Cmd {
	ch := r.ch
	return func() tea.Msg { return <-ch }
}

// start launches the selected process (under flock, so it never runs at the same
// time as cron or the wake service) and returns the command that streams output.
func (r *runState) start(dir, dbdir string) tea.Cmd {
	if r.running {
		return nil
	}
	if r.obdx == "" {
		r.status = "obdx binary not found: build it, or start the dashboard with -obdx PATH"
		return nil
	}
	it := runItems[r.cursor]
	argv := append([]string{r.obdx}, it.args(dir)...)
	viaRecorder := false
	if cl, err := ctl.Dial(dbdir); err == nil {
		cl.Close() // a recorder answers: the tool borrows its adapter, so it must not wait for the recorder's lock
		viaRecorder = true
	}
	if r.flock != "" && !viaRecorder {
		argv = append([]string{r.flock, "-w", "60", "/tmp/obdx.lock"}, argv...)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) } // flock and its child
	cmd.WaitDelay = 5 * time.Second
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		cancel()
		r.status = "could not start: " + err.Error()
		return nil
	}
	r.running, r.title, r.lines, r.status, r.started, r.cancel = true, it.name, nil, "", time.Now(), cancel
	r.add("$ " + strings.Join(argv, " "))
	if viaRecorder {
		r.add("(the recorder is running: this borrows its adapter and recording pauses meanwhile)")
	} else if r.flock != "" {
		r.add("(waits up to 60 s if cron or the wake service holds the adapter)")
	}
	r.ch = make(chan tea.Msg, 64)
	ch := r.ch
	go func() {
		waitErr := make(chan error, 1)
		go func() { err := cmd.Wait(); pw.Close(); waitErr <- err }()
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			ch <- runLineMsg(sc.Text())
		}
		err := <-waitErr
		cancel()
		ch <- runDoneMsg{err}
	}()
	return r.wait()
}

func (r *runState) view(rows int) string {
	var b strings.Builder
	b.WriteString(headerSt.Render("Run a process now") + dim.Render("   (runs the real obdx; the result shows up in Events)") + "\n")
	for i, it := range runItems {
		mark, name := "  ", it.name
		if i == r.cursor {
			mark, name = "▸ ", title.Render(it.name)
		}
		b.WriteString(mark + pad2(name, it.name, 30) + dim.Render(it.desc) + "\n")
	}
	b.WriteString("\n")
	switch {
	case r.running:
		b.WriteString(warn.Render("running: "+r.title) + dim.Render(fmt.Sprintf("  %s  (esc cancels)", time.Since(r.started).Round(time.Second))) + "\n")
	case r.status != "":
		st := good
		if strings.Contains(r.status, "error") || strings.Contains(r.status, "could not") || strings.Contains(r.status, "not found") {
			st = bad
		}
		b.WriteString(st.Render(r.status) + "\n")
	default:
		b.WriteString(dim.Render("pick a process and press enter") + "\n")
	}
	if rows < 6 {
		rows = 10
	}
	lines := r.lines
	if len(lines) > rows {
		lines = lines[len(lines)-rows:]
	}
	for _, l := range lines {
		b.WriteString("  " + l + "\n")
	}
	return b.String()
}

// pad2 pads a possibly styled string to n columns using the plain text's width.
func pad2(styled, plain string, n int) string {
	return styled + strings.Repeat(" ", max(0, n-len([]rune(plain))))
}

func main() {
	dir := flag.String("dir", "", "obdx data folder (default ~/.local/share/obdx for a release build, tools/obdx/devdata for go run)")
	devFlag := flag.Bool("dev", false, "use development data (the default with go run; see -prod)")
	prodFlag := flag.Bool("prod", false, "use the real data folder even when run with go run")
	days := flag.Int("days", 14, "days of daily trend")
	summary := flag.Bool("summary", false, "print the views as plain text and exit")
	logsDir := flag.String("logs", "obdx-logs", "directory of experiment logs (where obdx -hybridlog, -buswatch and -capabilities write)")
	dbDir := flag.String("db", "", "the recorder's database directory (default <dir>/db)")
	obdxPath := flag.String("obdx", "", "obdx binary the Run tab starts (default: the one beside this binary, else PATH)")
	flag.Parse()
	events.SetMode(*devFlag, *prodFlag)
	if *dir == "" {
		*dir = events.DefaultDir()
	}
	if b := events.Banner(); b != "" {
		fmt.Fprintln(os.Stderr, b)
	}
	if err := units.Init(); err != nil {
		fmt.Fprintln(os.Stderr, "warning:", err)
	}
	if *dbDir == "" {
		*dbDir = filepath.Join(*dir, "db")
	}
	m := model{dbdir: *dbDir, logs: *logsDir, dir: *dir, days: max(1, *days), tab: 0, w: 110, h: 40, run: newRunState(findObdx(*obdxPath))}
	m.load()
	if *summary {
		fmt.Println(title.Render("obdx system") + "  " + *dir + "\n")
		fmt.Println(overview(m.sum, m.data))
		fmt.Println(trends(m.sum))
		fmt.Println(setupView(runSetupChecks(m.sum), m.data, m.sum, m.logs, m.logsFI))
		fmt.Println(recorderView(loadRecorder(m.dbdir, time.Now()), time.Now(), m.w))
		return
	}
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// devTag marks the title when development data is in use, so it cannot be mistaken for the real records.
func devTag() string {
	if events.DevMode() {
		return " DEV"
	}
	return ""
}
