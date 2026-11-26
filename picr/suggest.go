// Suggestions for the Vendor, Origin, Destination and Fit fields: the vendors and places in every
// saved set, most used first, and the four fits, offered as grayed text after what you have typed.
// Tab takes the suggestion; with none showing it moves on.

package main

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

// setNames lists every saved set (all folders), as the names Load takes.
func (s Store) setNames() []string {
	if s.Dir == "" {
		return nil
	}
	var names []string
	filepath.WalkDir(s.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") && path != s.Dir {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), storeExt) {
			if rel, err := filepath.Rel(s.Dir, path); err == nil {
				names = append(names, filepath.ToSlash(strings.TrimSuffix(rel, storeExt)))
			}
		}
		return nil
	})
	return names
}

// savedRoutes loads every route in every saved set (all folders).
func (s Store) savedRoutes() []Route {
	names := s.setNames()
	var all []Route
	for _, name := range names {
		if routes, err := s.Load(name); err == nil {
			all = append(all, routes...)
		}
	}
	return all
}

// Vendors lists the vendors named in the saved sets, the most used first and then alphabetically.
// Two spellings that differ only in case are one vendor, shown as most often typed.
func (s Store) Vendors() []string { return vendorsOf(s.savedRoutes()) }

// Carriers lists the delivery companies in the saved sets, the most used first.
func (s Store) Carriers() []string { return carriersOf(s.savedRoutes()) }

// Places lists the origins and destinations in the saved sets, together, most used first.
func (s Store) Places() []string { return placesOf(s.savedRoutes()) }

func vendorsOf(routes []Route) []string {
	var all []string
	for _, r := range routes {
		all = append(all, r.Vendor)
	}
	return rankVendors(all)
}

func carriersOf(routes []Route) []string {
	var all []string
	for _, r := range routes {
		all = append(all, r.Carrier)
	}
	return rankVendors(all)
}

// latestCarrier is the carrier of the most recently posted route that has one ("" if none).
func latestCarrier(routes []Route) string {
	var best Route
	for _, r := range routes {
		if r.Carrier != "" && (best.Carrier == "" || r.PostedAt.After(best.PostedAt)) {
			best = r
		}
	}
	return best.Carrier
}

func placesOf(routes []Route) []string {
	var all []string
	for _, r := range routes {
		all = append(all, r.Origin, r.Destination)
	}
	return rankVendors(all)
}

// rankVendors is the distinct non-blank vendors in all, most frequent first (ties alphabetical).
func rankVendors(all []string) []string {
	type tally struct {
		count   int
		spell   map[string]int
		display string
	}
	byKey := map[string]*tally{}
	for _, v := range all {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		key := strings.ToLower(v)
		t := byKey[key]
		if t == nil {
			t = &tally{spell: map[string]int{}}
			byKey[key] = t
		}
		t.count++
		t.spell[v]++
		if t.display == "" || t.spell[v] > t.spell[t.display] {
			t.display = v
		}
	}
	out := make([]string, 0, len(byKey))
	for _, t := range byKey {
		out = append(out, t.display)
	}
	sort.Slice(out, func(a, b int) bool {
		ca, cb := byKey[strings.ToLower(out[a])].count, byKey[strings.ToLower(out[b])].count
		if ca != cb {
			return ca > cb
		}
		return strings.ToLower(out[a]) < strings.ToLower(out[b])
	})
	return out
}

// PickupSuggestion is what the empty Multi-pickup field offers in gray when it has the keys: no, the usual answer. Tab takes it;
// left blank it saves as no all the same.
const PickupSuggestion = "n"

// fitSuggestions are the fits the Fit field offers.
var fitSuggestions = []string{"easy", "tight", "no", "?"}

// loadSuggestions reads the vendors and places of the saved sets, for the fields to suggest.
func (m *model) loadSuggestions() {
	m.history = m.store.LoadHistory()
	m.rankHistory()
	if m.lastCarrier == "" {
		m.lastCarrier = m.history.LastCarrier
		m.prefill()
	}
	m.suggestFields()
}

// rankHistory orders the history's names for the suggestions.
func (m *model) rankHistory() {
	m.savedVendors, m.savedPlaces, m.savedCarriers = ranked(m.history.Vendors), ranked(m.history.Places), ranked(m.history.Carriers)
}

// suggestFields gives the fields their suggestions: the saved vendors and places plus those of the
// routes on screen and on the clipboard (not saved yet), so a value typed once is offered next time.
func (m *model) suggestFields() {
	routes := append(append([]Route(nil), m.routes...), m.clipboard...)
	var carriers, vendors, places []string
	for _, r := range routes {
		carriers = append(carriers, r.Carrier)
		vendors = append(vendors, r.Vendor)
		places = append(places, r.Origin, r.Destination)
	}
	m.inputs[fCarrier].SetSuggestions(mergeDistinct(m.savedCarriers, carriers))
	m.inputs[fVendor].SetSuggestions(mergeDistinct(m.savedVendors, vendors))
	places = mergeDistinct(m.savedPlaces, places)
	m.inputs[fOrigin].SetSuggestions(places)
	m.inputs[fDestination].SetSuggestions(places)
	m.inputs[fFit].SetSuggestions(fitSuggestions)
}

// mergeDistinct is a followed by the values in b that a doesn't have (ignoring case and blanks).
func mergeDistinct(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range append(append([]string(nil), a...), b...) {
		if v = strings.TrimSpace(v); v != "" && !seen[strings.ToLower(v)] {
			seen[strings.ToLower(v)] = true
			out = append(out, v)
		}
	}
	return out
}

// acceptSuggestion takes the suggestion showing in the focused field, if there is one.
func (m *model) acceptSuggestion() bool {
	switch m.focus {
	case fCarrier, fVendor, fOrigin, fDestination, fFit, fPickups:
	default:
		return false
	}
	in := &m.inputs[m.focus]
	if m.focus == fPickups {
		if strings.TrimSpace(in.Value()) != "" {
			return false
		}
		in.SetValue(PickupSuggestion)
		in.CursorEnd()
		return true
	}
	if m.focus == fOrigin && strings.TrimSpace(in.Value()) == "" && m.originSuggest != "" {
		in.SetValue(m.originSuggest) // shown gray in the empty field: Tab takes it
		in.CursorEnd()
		m.originSuggest = ""
		return true
	}
	s := in.CurrentSuggestion()
	// The field remembers the suggestions from the last key typed in it, which may be for a value it no
	// longer holds (a carried-over or accepted one): only a suggestion that continues what is there is taken.
	if s == "" || s == in.Value() || !strings.HasPrefix(strings.ToLower(s), strings.ToLower(in.Value())) {
		return false
	}
	typed := in.Value()
	in.SetValue(s)
	in.CursorEnd()
	if m.focus == fVendor && !strings.HasPrefix(s, typed) { // the suggestion is the spelling in use: what was typed changed case
		m.startVendorFlash()
		m.status = info(fmt.Sprintf("Vendor spelled as %s (was %s)", s, strings.TrimSpace(typed)))
	}
	return true
}

// cueFor says whether the form draws the Tab cue after field's value, and the width to cut the field to so the
// cue follows closely: while the field has the keys and shows a suggestion Tab would take, either the gray
// one in an empty Origin or the rest of what is being typed. The width is the typed value's, or for Origin's
// suggestion the prompt and the suggestion (the prompt counts for a placeholder).
func (m model) cueFor(field int, in textinput.Model) (width int, ok bool) {
	if m.mode != modeForm || m.focus != field {
		return 0, false
	}
	if field == fOrigin && m.originGhostShown() && strings.TrimSpace(in.Value()) == "" {
		return lipgloss.Width(in.Prompt) + runewidth.StringWidth(m.originSuggest), true
	}
	if field == fPickups && strings.TrimSpace(in.Value()) == "" {
		return lipgloss.Width(in.Prompt) + runewidth.StringWidth(PickupSuggestion), true
	}
	if in.Value() == "" {
		return 0, false
	}
	s := in.CurrentSuggestion()
	if s == "" || s == in.Value() || !strings.HasPrefix(strings.ToLower(s), strings.ToLower(in.Value())) {
		return 0, false
	}
	return runewidth.StringWidth(in.Value()), true
}
