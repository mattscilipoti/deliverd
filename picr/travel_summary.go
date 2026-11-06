package main

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// travelBatch is what the travel lookups since the last summary found.
type travelBatch struct {
	total  int             // lookups sent, retries not counted again
	found  int             // origins looked up
	filled int             // routes given travel
	sets   map[string]bool // the sets those routes are in ("" outside the all-sets view)
	failed []string        // origins given up on, with why
	shops  []string        // the vendor shops measured to, with their addresses
	wraps  []string        // vendors with no other shop to try: back to the first
}

func (b travelBatch) empty() bool { return b.found == 0 && len(b.failed) == 0 && len(b.wraps) == 0 }

// progressCounts is how far along the lookups are while any are under way, else "": how many
// are done of those sent, and how many are waiting to try again.
func (m model) progressCounts() string {
	if m.travelBusy == 0 && m.travelWaiting == 0 {
		return ""
	}
	done := m.batch.found + len(m.batch.failed)
	s := fmt.Sprintf("%d of %d places done", done, max(m.batch.total, done+m.travelBusy+m.travelWaiting))
	if m.travelWaiting > 0 {
		s += fmt.Sprintf(", %d waiting to try again", m.travelWaiting)
	}
	return s
}

// travelProgress is the line shown while lookups are under way, whatever else was on the
// status line, so they can be watched: "" when none are.
func (m model) travelProgress() string {
	c := m.progressCounts()
	if c == "" {
		return ""
	}
	s := "Looking up travel: " + c
	if m.viewAll {
		s += " (read-only: the table fills in as they arrive)"
	}
	return s
}

// travelOffer is the question about saving what the lookups found, held until the
// command mode, so that it never interrupts typing in the form.
type travelOffer struct {
	prompt string
	action func(*model) tea.Cmd
}

// finishTravel, once no lookup is under way or waiting to be tried again, says what they
// found and, when that can be kept in a file, offers to save it.
func (m *model) finishTravel() {
	if m.travelBusy > 0 || m.travelWaiting > 0 || m.batch.empty() {
		return
	}
	b := m.batch
	m.batch = travelBatch{}
	m.travelTries = map[string]int{}
	var names []string
	for n := range b.sets {
		if n != "" {
			names = append(names, n)
		}
	}
	sort.Strings(names)

	var parts []string
	if b.found > 0 {
		s := fmt.Sprintf("looked up the travel to %d %s and filled in %d %s", b.found, plural(b.found, "place", "places"),
			b.filled, plural(b.filled, "route", "routes"))
		if len(names) > 0 {
			s += fmt.Sprintf(" in %d %s (%s)", len(names), plural(len(names), "set", "sets"), strings.Join(names, ", "))
		}
		parts = append(parts, s)
	}
	if len(b.shops) > 0 {
		parts = append(parts, "measured to "+VendorMark+" "+strings.Join(b.shops, "; ")+" (V if one is the wrong shop)")
	}
	for _, w := range b.wraps {
		parts = append(parts, w)
	}
	if len(b.failed) > 0 {
		shown := b.failed
		if len(shown) > 3 {
			shown = append(append([]string(nil), shown[:3]...), fmt.Sprintf("and %d more", len(b.failed)-3))
		}
		parts = append(parts, fmt.Sprintf("couldn't find %d: %s", len(b.failed), strings.Join(shown, "; ")))
	}
	m.status = info("Travel lookups done: " + strings.Join(parts, "; ") + ".")

	switch {
	case b.filled == 0:
	case m.viewAll && len(names) > 0:
		m.offer = &travelOffer{
			prompt: fmt.Sprintf("Save the travel into %d %s? (y/n)", len(names), plural(len(names), "set", "sets")),
			action: func(m *model) tea.Cmd { m.saveTravelToSets(names); return nil },
		}
	case !m.viewAll && m.setName != "":
		set := m.setName
		m.offer = &travelOffer{
			prompt: fmt.Sprintf("Save the travel into %q? (y/n)", set),
			action: func(m *model) tea.Cmd { m.err = m.saveTo(set); return nil },
		}
	default:
		m.status += " w saves it."
	}
	m.askTravelSave()
}

// askTravelSave puts the question if there is one and nothing else is being typed.
func (m *model) askTravelSave() {
	if m.offer == nil || m.mode != modeCommand {
		return
	}
	o := m.offer
	m.offer = nil
	m.askConfirm(o.prompt, o.action)
}

// saveTravelToSets writes each named set from the all-sets view back to its file, with the
// travel the lookups filled in and nothing else changed.
func (m *model) saveTravelToSets(names []string) {
	var failed []string
	for _, name := range names {
		var routes []Route
		for _, r := range m.routes {
			if r.Set == name {
				r.Set = ""
				routes = append(routes, r)
			}
		}
		if err := m.store.Save(name, routes); err != nil {
			failed = append(failed, fmt.Sprintf("%s (%v)", name, err))
		}
	}
	if len(failed) > 0 {
		m.err = fmt.Errorf("couldn't save %s", strings.Join(failed, "; "))
		return
	}
	m.status = fmt.Sprintf("Saved the travel into %d %s in %s", len(names), plural(len(names), "set", "sets"), displayDir(m.store.Dir))
}

// plural is one for 1, else many.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
