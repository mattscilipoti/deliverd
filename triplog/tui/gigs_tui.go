// Gigs in the TUI: watches the exchange file picr appends to, imports newly accepted gigs through
// triplog/core, and says plainly when one started a session or joined the open one, with undo.

package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"triplog/core"
)

// DefaultGigsPath is the exchange file picr writes: <user config dir>/deliverd/exchange/gigs.jsonl.
func DefaultGigsPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "deliverd", "exchange", "gigs.jsonl"), nil
}

// fileStamp identifies the file's current content cheaply; "none" when it does not exist.
func fileStamp(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return "none"
	}
	return fmt.Sprintf("%d-%d", st.ModTime().UnixNano(), st.Size())
}

// importGigs reads the exchange file if it changed since the last look, applies it, and shows what happened.
func (m *model) importGigs() {
	if m.gigsPath == "" {
		return
	}
	stamp := fileStamp(m.gigsPath)
	if stamp == m.gigsStamp {
		return
	}
	// Sync first, so the gig can join a shift opened on another device instead of starting a second one. A round that
	// fails (offline) still lets the import go on.
	if m.sync != nil && !m.sync.gigsSynced {
		m.sync.gigsWaiting = true
		return
	}
	if m.sync != nil {
		m.sync.gigsSynced = false // the next change to the file waits for a fresh round
	}
	m.gigsStamp = stamp
	log, err := core.ReadGigFile(m.gigsPath)
	if err != nil {
		m.fail(fmt.Errorf("gigs file: %w", err))
		return
	}
	plan, err := core.PlanGigs(m.store, log, m.now())
	if err == nil {
		var res core.GigResult
		if res, err = core.ApplyGigs(m.store, plan); err == nil {
			m.showGigResult(res)
			return
		}
	}
	m.fail(fmt.Errorf("gigs: %w", err))
}

func (m *model) showGigResult(res core.GigResult) {
	if !res.Anything() {
		return
	}
	m.reload()
	if len(res.Started)+len(res.Joined)+len(res.Adopted) > 0 {
		m.notice = gigNotice(res)
		m.undo = &res
	}
	if res.Updated+res.Removed > 0 {
		m.say(fmt.Sprintf("picr: %d gig(s) updated, %d removed.", res.Updated, res.Removed))
	}
}

// gigNotice says what a gig did, leading with whether it started a session.
func gigNotice(res core.GigResult) string {
	var parts []string
	describe := func(g core.Gig) string {
		return fmt.Sprintf("%s · %s · %s quoted · %.1f mi", g.Carrier, g.Vendor, fmtMoney(int64(g.PayCents)), g.Miles)
	}
	started := map[string]bool{}
	for _, s := range res.Started {
		started[s.ID] = true
		carrier := "no carrier"
		if s.Carrier != nil {
			carrier = *s.Carrier
		}
		parts = append(parts, fmt.Sprintf("A gig accepted in picr STARTED a new %s session at %s.", carrier, s.StartedAt.Local().Format("15:04")))
	}
	for _, g := range res.Joined {
		if g.SessionID != nil && started[*g.SessionID] {
			parts = append(parts, "  Gig: "+describe(g))
		} else {
			parts = append(parts, "A gig accepted in picr was added to the open session: "+describe(g))
		}
	}
	return strings.Join(parts, "\n") + "\nPress u to undo, esc to keep it."
}

// undoGigs reverses the last gig import's session changes.
func (m *model) undoGigs() {
	if m.undo == nil {
		return
	}
	if err := core.UndoGigs(m.store, *m.undo); err != nil {
		m.fail(err)
		return
	}
	m.undo = nil
	m.notice = "Undone: the session this gig started was removed. The gig stays recorded and will not start it again."
	m.reload()
}

// runGigs is the -gigs command: print what the exchange file would do, and write it only with apply.
func runGigs(st Store, path string, apply bool, out io.Writer, now func() time.Time) error {
	log, err := core.ReadGigFile(path)
	if err != nil {
		return err
	}
	plan, err := core.PlanGigs(st, log, now())
	if err != nil {
		return err
	}
	fmt.Fprint(out, plan.Report())
	if !apply {
		fmt.Fprintln(out, "dry run: nothing written (add -apply to import)")
		return nil
	}
	res, err := core.ApplyGigs(st, plan)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "imported: %d session(s) started, %d gig(s) joined or started one, %d stored, %d updated, %d removed\n",
		len(res.Started), len(res.Joined), res.Stored, res.Updated, res.Removed)
	return nil
}
