// screen.go: the recorder's live screen (obdx -record on a terminal). It shows what the recorder
// sees and lets the person press a key at each step of a test (1 to 7, or the space bar) so the time
// of the step is written to the database as a "mark" marker, to be compared later with the bus
// activity, the voltage and the readings. Plain log lines are used instead when there is no
// terminal or -plain is given.
package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"obdx/recorder"
	"obdx/units"
)

// markKeys are the labels the number keys write. Space writes a plain "mark".
var markKeys = []struct{ key, label, hint string }{
	{"1", "door-open", "door"},
	{"2", "acc", "ACC"},
	{"3", "ig-on", "IG-ON"},
	{"4", "ready", "READY"},
	{"5", "off", "off"},
	{"6", "leaving", "leaving"},
	{"7", "returning", "returning"},
}

var (
	scTitle = lipgloss.NewStyle().Bold(true)
	scDim   = lipgloss.NewStyle().Faint(true)
	scGood  = lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Bold(true)
	scWarn  = lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true)
	scKey   = lipgloss.NewStyle().Reverse(true)
)

type screenTick time.Time
type logMsg string

type screenModel struct {
	rec    *recorder.Recorder
	logc   <-chan string
	logs   []string // newest last
	status recorder.Status
	w      int
	quit   func()
}

func newScreen(rec *recorder.Recorder, logc <-chan string, quit func()) screenModel {
	return screenModel{rec: rec, logc: logc, w: 100, quit: quit}
}

func tickScreen() tea.Cmd {
	return tea.Tick(500*time.Millisecond, func(t time.Time) tea.Msg { return screenTick(t) })
}

func (m screenModel) waitLog() tea.Cmd {
	return func() tea.Msg {
		s, ok := <-m.logc
		if !ok {
			return nil
		}
		return logMsg(s)
	}
}

func (m screenModel) Init() tea.Cmd { return tea.Batch(tickScreen(), m.waitLog()) }

func (m screenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.w = v.Width
	case screenTick:
		m.status = m.rec.Status()
		return m, tickScreen()
	case logMsg:
		m.logs = append(m.logs, time.Now().Format("15:04:05")+"  "+string(v))
		if len(m.logs) > 40 {
			m.logs = m.logs[len(m.logs)-40:]
		}
		return m, m.waitLog()
	case tea.KeyMsg:
		switch k := v.String(); k {
		case "ctrl+c", "q":
			m.quit()
			return m, tea.Quit
		case " ":
			m.rec.Mark("mark")
		case "w":
			m.rec.Wake() // look for the adapter now, skipping the back-off wait
		default:
			for _, mk := range markKeys {
				if k == mk.key {
					m.rec.Mark(mk.label)
				}
			}
		}
		m.status = m.rec.Status()
	}
	return m, nil
}

func (m screenModel) View() string { return renderScreen(m.status, m.logs, time.Now(), m.w) }

// renderScreen draws the status. It is pure so it can be tested.
func renderScreen(st recorder.Status, logs []string, now time.Time, width int) string {
	var b strings.Builder
	state := string(st.State)
	style := scDim
	switch st.State {
	case recorder.Recording:
		style = scGood
	case recorder.Searching:
		style = scWarn
	}
	sess := "no session"
	if !st.SessionStart.IsZero() {
		sess = "session " + now.Sub(st.SessionStart).Round(time.Second).String()
	}
	bus := "bus quiet"
	if st.BusActive || st.State == recorder.Recording {
		bus = "bus active"
	}
	fmt.Fprintf(&b, "%s   %s   %s   %s   %s\n", scTitle.Render("obdx recorder"), now.Format("15:04:05"), style.Render(strings.ToUpper(state)), sess, bus)
	if st.DBDir != "" {
		b.WriteString(scDim.Render("recording to "+st.DBDir) + "\n")
	}
	b.WriteString("\n")

	val := func(name string) (recorder.Reading, bool) { r, ok := st.Latest[name]; return r, ok }
	num := func(name, format string, f func(float64) string) string {
		if r, ok := val(name); ok {
			return fmt.Sprintf(format, f(r.Value))
		}
		return "-"
	}
	plain := func(v float64) string { return fmt.Sprintf("%.0f", v) }
	var l strings.Builder
	line := func(label, value string) { fmt.Fprintf(&l, "  %-16s %s\n", label, value) }
	line("engine coolant", num("coolant", "%s", units.Full))
	line("hybrid coolant", num("coolant_hybrid", "%s", units.Full))
	line("rpm", num("rpm", "%s", plain))
	speed := "-"
	if r, ok := val("speed"); ok {
		speed = fmt.Sprintf("%.0f km/h (%.0f mph)", r.Value, r.Value*0.621371)
	}
	line("speed", speed)
	line("load / throttle", num("load", "%s %%", plain)+" / "+num("throttle", "%s %%", plain))
	volts := "-"
	if st.Volts > 0 {
		volts = fmt.Sprintf("%.1f V", st.Volts)
		switch {
		case st.Volts >= 13.5:
			volts += "  (ready)"
		case st.Volts <= 12.25 && st.Volts > 0:
			volts += "  (ignition on)"
		}
	}
	line("adapter voltage", volts)
	ambient := "ambient"
	if _, ok := val("ambient"); !ok {
		ambient = "ambient_ecu" // a gas car reads ambient from the engine ECU
	}
	line("ambient / intake", num(ambient, "%s", units.Full)+" / "+num("intake_air", "%s", units.Full))
	line("run time", num("run_time", "%s s", plain))
	line("odometer", num("odometer", "%s mi", plain))
	codes := "-"
	if r, ok := val("dtc_stored"); ok {
		codes = "none stored"
		if r.Value > 0 {
			codes = r.Text
		}
	}
	line("trouble codes", codes)
	line("readings", fmt.Sprintf("%d fast rows, %d missed or skipped", st.Reads, st.Missed))
	b.WriteString(l.String())

	b.WriteString("\n" + scTitle.Render("Press a key at each step") + scDim.Render("   (the time is saved with the recording)") + "\n  ")
	for _, mk := range markKeys {
		b.WriteString(scKey.Render(" "+mk.key+" ") + " " + mk.hint + "   ")
	}
	b.WriteString(scKey.Render(" space ") + " mark   " + scKey.Render(" w ") + " look for adapter now   " + scKey.Render(" q ") + " quit\n")

	b.WriteString("\n" + scTitle.Render("Marks") + scDim.Render(" (newest first)") + "\n")
	if len(st.Marks) == 0 {
		b.WriteString(scDim.Render("  none yet") + "\n")
	}
	marks := append([]recorder.Mark(nil), st.Marks...)
	sort.Slice(marks, func(i, j int) bool { return marks[i].At.After(marks[j].At) })
	for i, mk := range marks {
		if i == 6 {
			break
		}
		fmt.Fprintf(&b, "  %s  %s\n", mk.At.Format("15:04:05"), mk.Label)
	}

	b.WriteString("\n" + scTitle.Render("Log") + scDim.Render(" (newest first)") + "\n")
	if len(logs) == 0 {
		b.WriteString(scDim.Render("  nothing yet") + "\n")
	}
	for i := len(logs) - 1; i >= 0 && len(logs)-1-i < 8; i-- {
		s := logs[i]
		if width > 10 && len(s) > width-4 {
			s = s[:width-4]
		}
		b.WriteString("  " + s + "\n")
	}
	return b.String()
}
