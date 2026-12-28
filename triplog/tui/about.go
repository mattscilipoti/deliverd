// The About page: where this triplog keeps its data, how it syncs, and what the database holds in all. It is read when the
// page is opened and changes nothing. It never shows the sync key or token, only where the file that holds them is.

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"triplog/core"
	"triplog/core/syncadapter"
)

// aboutData is what the page showed when it was opened.
type aboutData struct {
	report  core.CheckReport
	totals  core.Totals
	err     error // why the summary could not be read
	dbBytes int64 // the database with its write-ahead file
	synced  bool  // a sync settings file exists
}

func (m *model) openAbout() {
	m.mode, m.about = modeAbout, aboutData{}
	a := &m.about
	if m.dbPath == "" {
		return
	}
	for _, p := range []string{m.dbPath, m.dbPath + "-wal"} {
		if st, err := os.Stat(p); err == nil {
			a.dbBytes += st.Size()
		}
	}
	_, err := os.Stat(syncStatePath(m.dbPath))
	a.synced = err == nil
	if a.report, a.err = core.CheckDatabase(m.dbPath); a.err != nil {
		return
	}
	h, err := core.BuildHistory(m.store, m.now())
	a.totals, a.err = h.All, err
}

func (m model) updateAbout(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.status = ""
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "tab", "esc":
		m.mode = modeView
	}
	return m, nil
}

func (m model) aboutView() string {
	var b strings.Builder
	head := func(s string) { fmt.Fprintf(&b, "\n  %s\n", titleStyle.Render(s)) }
	row := func(k, v string) { fmt.Fprintf(&b, "    %-15s %s\n", k, v) }
	a := m.about
	b.WriteString("About\n")

	head("Data on this computer")
	if m.dev {
		row("Data", "DEVELOPMENT data, separate from your real records (-prod for real data)")
	} else {
		row("Data", "your real records")
	}
	row("Database", orDash(m.dbPath)+"  ("+sizeText(a.dbBytes)+")")
	row("Data directory", orDash(m.dataDir))
	if m.dataDir != "" {
		row("Scans", core.ScansDir(m.dataDir))
	}
	row("Car readings", orDash(m.obdxDir))
	row("Gigs from picr", orDash(m.gigsPath))
	row("Back up", "copy the database with its -wal and -shm files while triplog is closed")

	head("Sync")
	switch {
	case m.sync != nil:
		st := m.sync.last
		row("Status", syncadapter.Words(st.Code))
		row("Repository", st.Repo+"  (project "+st.Project+")")
		row("This device", short(st.DeviceID))
		row("Last synced", lastSyncText(st.LastSync, m.now()))
		row("Unsent edits", yesNo(m.sync.unsent))
	case a.synced:
		row("Status", "set up, but not running in this screen: see `triplog sync status`")
	default:
		row("Status", "not set up: the data is only on this computer (`triplog sync help`)")
	}
	if a.synced {
		row("Settings", syncStatePath(m.dbPath))
		row("", "it holds the key and the token: keep it private")
	}

	head("Summary")
	if a.err != nil {
		row("", errStyle.Render("could not be read: "+a.err.Error()))
	} else if m.dbPath != "" {
		r, t := a.report, a.totals
		row("Sessions", fmt.Sprintf("%d finished, %d open", r.ShiftsEnded, r.ShiftsOpen))
		row("From", day(r.FirstShift)+" to "+day(r.LastShift))
		row("Entries", fmt.Sprintf("%d", r.EntriesLive))
		row("Gigs", fmt.Sprintf("%d", r.GigsLive))
		head("Totals of finished sessions")
		row("Time", fmtDuration(t.DurationSec))
		row("Miles", fmtMiles(t.Miles))
		row("Deliveries", fmt.Sprintf("%d, %d canceled", t.Deliveries, t.Cancels))
		row("Gross", fmtMoney(t.GrossCents)+"  ("+fmtRate(t.GrossPerHour, "h")+")")
		row("Expenses", fmtMoney(t.ExpenseCents))
		row("Net", fmtMoney(t.NetCents)+"  ("+fmtRate(t.NetPerHour, "h")+")")
	}

	head("Program")
	kind := "development build"
	if core.Release() {
		kind = "release build"
	}
	if exe, err := os.Executable(); err == nil {
		if st, err := os.Stat(exe); err == nil {
			kind += ", built " + st.ModTime().Format("2006-01-02 15:04")
		}
		row("Running", filepath.Clean(exe))
	}
	row("Build", kind)
	row("Time zone", m.now().In(time.Local).Format("MST (-07:00)")+"; stored in UTC")
	return b.String()
}

// day is the local date of a stored time, "-" when there is none.
func day(stored string) string {
	t, err := time.Parse(time.RFC3339, stored)
	if err != nil {
		return orDash(stored)
	}
	return t.In(time.Local).Format("2006-01-02")
}
