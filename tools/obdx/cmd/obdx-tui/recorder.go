// recorder.go: the Recorder tab of obdx-tui. It shows whether the recorder (obdx -record) is running and
// what it is doing, asking it over its control socket, and what it has stored, reading the database
// directly (read only). The view is a pure function of recInfo so it can be tested.

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"obdx/ctl"
	"obdx/recorder"
	"obdx/store"
	"obdx/units"
)

// recInfo is everything the tab shows, gathered off the UI's goroutine.
type recInfo struct {
	Loaded   time.Time
	Running  bool
	St       recorder.Status
	Latest   map[string]recorder.Reading // from the recorder when it runs, else the newest rows in the database
	FromDB   bool
	DBPath   string
	ReadDir  string // the folder this tab reads
	DBSize   int64
	DBErr    string
	Sessions []store.SessionInfo
	Markers  []store.MarkerInfo
}

type recMsg recInfo

// loadRecorder asks the recorder (if one runs for dbdir) and reads the database.
func loadRecorder(dbdir string, now time.Time) recInfo {
	abs, err := filepath.Abs(dbdir)
	if err != nil {
		abs = dbdir
	}
	in := recInfo{Loaded: now, ReadDir: abs, DBPath: filepath.Join(abs, store.MonthFile(now))}
	if cl, err := ctl.Dial(dbdir); err == nil {
		if text, err := cl.Simple("status", ""); err == nil && json.Unmarshal([]byte(text), &in.St) == nil {
			in.Running, in.Latest = true, in.St.Latest
		}
	}
	fi, err := os.Stat(in.DBPath)
	if err != nil {
		in.DBErr = "no database for this month yet"
		return in
	}
	in.DBSize = fi.Size()
	r, err := store.OpenReader(dbdir, now)
	if err != nil {
		in.DBErr = err.Error()
		return in
	}
	defer r.Close()
	if !in.Running {
		if l, err := r.Latest(); err == nil {
			in.Latest, in.FromDB = map[string]recorder.Reading{}, true
			for k, v := range l {
				in.Latest[k] = recorder.Reading{Value: v.Value, At: v.Time}
			}
		}
	}
	in.Sessions, _ = r.RecentSessions(6)
	in.Markers, _ = r.RecentMarkers(14)
	return in
}

func loadRecorderCmd(dbdir string) tea.Cmd {
	return func() tea.Msg { return recMsg(loadRecorder(dbdir, time.Now())) }
}

func recorderView(in recInfo, now time.Time, width int) string {
	var b strings.Builder
	local := func(t time.Time) string { return t.In(now.Location()).Format("01-02 15:04:05") }
	if !in.Loaded.IsZero() && in.Running {
		st := in.St
		state := strings.ToUpper(string(st.State))
		style := dim
		switch st.State {
		case recorder.Recording:
			style = good
		case recorder.Searching:
			style = warn
		}
		sess := "no session"
		if !st.SessionStart.IsZero() {
			sess = "session " + now.Sub(st.SessionStart).Round(time.Second).String()
		}
		bus := "bus quiet"
		if st.BusActive || st.State == recorder.Recording {
			bus = "bus active"
		}
		fmt.Fprintf(&b, "%s  %s  %s  %s  %.1f V\n", title.Render("Recorder running"), style.Render(state), sess, bus, st.Volts)
		fmt.Fprintf(&b, "  %d fast readings stored, %d missed or skipped\n", st.Reads, st.Missed)
		if st.DBDir != "" {
			fmt.Fprintf(&b, "  recording to %s\n", st.DBDir)
			if in.ReadDir != "" && filepath.Clean(st.DBDir) != filepath.Clean(in.ReadDir) {
				fmt.Fprintf(&b, "  %s\n", bad.Render("WARNING: this tab reads "+in.ReadDir+", not the recorder's database. Start obdx-tui with -db "+st.DBDir))
			}
		}
		if st.Boosted {
			left := st.BoostUntil.Sub(now).Round(time.Second)
			fmt.Fprintf(&b, "  %s odometer read every %s, for another %s\n", warn.Render("odometer boost:"), st.BoostEvery.Round(time.Second), max(left, 0))
		} else {
			b.WriteString(dim.Render("  odometer: once per session (no boost)") + "\n")
		}
	} else {
		b.WriteString(title.Render("Recorder not running") + dim.Render("   start it with: obdx -record (a phone app holding the adapter stops it connecting)") + "\n")
	}

	src := "from the recorder, now"
	if in.FromDB {
		src = "newest stored rows (the recorder is not running)"
	}
	b.WriteString("\n" + title.Render("Newest values") + dim.Render("  "+src) + "\n")
	if len(in.Latest) == 0 {
		b.WriteString(dim.Render("  none yet") + "\n")
	}
	temp := func(c string) string {
		if r, ok := in.Latest[c]; ok {
			return units.Full(r.Value)
		}
		return "-"
	}
	line := func(label, value, ch string) {
		age := ""
		if r, ok := in.Latest[ch]; ok && !r.At.IsZero() {
			age = dim.Render("  " + ago(r.At, now))
		}
		fmt.Fprintf(&b, "  %-18s %s%s\n", label, value, age)
	}
	if len(in.Latest) > 0 {
		line("engine coolant", temp("coolant"), "coolant")
		if r, ok := in.Latest["rpm"]; ok {
			line("engine rpm", fmt.Sprintf("%.0f", r.Value), "rpm")
		}
		if r, ok := in.Latest["speed"]; ok {
			line("speed", fmt.Sprintf("%.0f km/h (%.0f mph)", r.Value, r.Value*0.621371), "speed")
		}
		if r, ok := in.Latest["voltage"]; ok {
			line("control voltage", fmt.Sprintf("%.1f V", r.Value), "voltage")
		}
		if r, ok := in.Latest["odometer"]; ok {
			line("odometer", fmt.Sprintf("%.0f mi", r.Value), "odometer")
		}
		line("MG1 inverter", temp("mg1_inv")+"  max "+temp("mg1_inv_max"), "mg1_inv")
		line("MG2 inverter", temp("mg2_inv")+"  max "+temp("mg2_inv_max"), "mg2_inv")
		line("inverter coolant", temp("inv_coolant"), "inv_coolant")
	}

	b.WriteString("\n" + title.Render("Sessions") + dim.Render(" (newest first)") + "\n")
	if len(in.Sessions) == 0 {
		b.WriteString(dim.Render("  none") + "\n")
	}
	for _, s := range in.Sessions {
		end := "open"
		if !s.Open {
			end = local(s.End) + " (" + s.End.Sub(s.Start).Round(time.Second).String() + ")"
		}
		fmt.Fprintf(&b, "  %s to %s  %s\n", local(s.Start), end, dim.Render(s.Note))
	}

	b.WriteString("\n" + title.Render("Markers") + dim.Render(" (newest first)") + "\n")
	if len(in.Markers) == 0 {
		b.WriteString(dim.Render("  none") + "\n")
	}
	for _, m := range in.Markers {
		d := fmt.Sprintf("  %s  %-16s %s", local(m.At), m.Kind, m.Detail)
		if width > 10 && len([]rune(d)) > width-2 {
			d = string([]rune(d)[:width-3]) + "…"
		}
		b.WriteString(d + "\n")
	}

	b.WriteString("\n" + dim.Render("database "+in.DBPath))
	switch {
	case in.DBErr != "":
		b.WriteString(dim.Render("  " + in.DBErr))
	case in.DBSize > 0:
		b.WriteString(dim.Render(fmt.Sprintf("  %.1f MB", float64(in.DBSize)/1e6)))
	}
	return b.String() + "\n"
}
