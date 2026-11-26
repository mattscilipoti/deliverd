// One spelling for each vendor. Vendors that differ only in case ("CVS", "cvs", "Cvs") or in spaces are one vendor; the
// spelling kept is the most used one, in the history (the counts are in Seen.Spell). On entry a typed vendor takes the
// spelling in use (CanonVendor, flashing the ✎ mark before the name); the --vendors report (vendorreport.go) does the same
// to the saved sets once and lists names that look like the same vendor but are not only a case apart. Only case and
// spaces are matched: "CVS AB" and "CVS GB" stay as they are.

package main

import (
	"fmt"
	"strings"
)

// tidyName is a name with its spaces trimmed and runs of them made one.
func tidyName(s string) string { return strings.Join(strings.Fields(s), " ") }

// bestSpelling is the most used of spellings (name to count): on a tie the one that is not all lower case, then the one that
// sorts first, so the answer does not depend on the order of a map. "" when there are none.
func bestSpelling(spellings map[string]int) string {
	best, bestN := "", 0
	for sp, n := range spellings {
		switch {
		case best == "", n > bestN:
		case n < bestN:
			continue
		case (sp != strings.ToLower(sp)) != (best != strings.ToLower(best)):
			if sp == strings.ToLower(sp) {
				continue
			}
		case sp > best:
			continue
		}
		best, bestN = sp, n
	}
	return best
}

// CanonVendor is the spelling a vendor typed as typed is kept under: the most used one in the history, or the typed one
// (tidied) if there is no other. Blank stays blank.
func (h History) CanonVendor(typed string) string {
	typed = tidyName(typed)
	e, ok := h.Vendors[strings.ToLower(typed)]
	if typed == "" || !ok {
		return typed
	}
	if best := bestSpelling(e.Spell); best != "" {
		return best
	}
	if e.Name != "" {
		return e.Name
	}
	return typed
}

// dropSpelling takes one use of a spelling away (a route that was edited to another).
func dropSpelling(kind map[string]Seen, name string) {
	name = tidyName(name)
	e, ok := kind[strings.ToLower(name)]
	if !ok || e.Spell[name] == 0 {
		return
	}
	if e.Spell[name]--; e.Spell[name] == 0 {
		delete(e.Spell, name)
	}
	kind[strings.ToLower(name)] = e
}

// learnSpellings fills in the spellings of vendors whose history entry has none (a file from before they were counted)
// from the saved sets, once. It reports whether it changed anything.
func learnSpellings(h *History, routes func() []Route) bool {
	need := false
	for _, e := range h.Vendors {
		if e.Count > 0 && len(e.Spell) == 0 {
			need = true
			break
		}
	}
	if !need {
		return false
	}
	built := historyFrom(routes()).Vendors
	changed := false
	for key, e := range h.Vendors {
		if len(e.Spell) == 0 && len(built[key].Spell) > 0 {
			e.Spell = built[key].Spell
			h.Vendors[key] = e
			changed = true
		}
	}
	return changed
}

// canonVendorField makes the Vendor field the spelling in use, flashing the mark when that changed what was typed.
func (m *model) canonVendorField() {
	v := m.inputs[fVendor].Value()
	if strings.TrimSpace(v) == "" {
		return
	}
	if c := m.history.CanonVendor(v); c != v {
		m.inputs[fVendor].SetValue(c)
		m.startVendorFlash()
		m.status = info(fmt.Sprintf("Vendor spelled as %s (was %s)", c, strings.TrimSpace(v)))
	}
}

// RespelledMark is the mark that flashes in the leader dots before the Vendor when its spelling was changed (to the one in
// use, or tidied: the spelling can change in more ways than case).
const RespelledMark = "✎"

func (m *model) startVendorFlash() { m.vendorFlash, m.flashAsk = flashFrames, true }

// vendorMark is the mark for the form: blinked out on every other frame, nothing once the flash is over.
func (m model) vendorMark() string {
	switch {
	case m.vendorFlash == 0:
		return ""
	case m.vendorFlash%2 == 1: // hidden on the odd frames, so it starts by going out and ends gone
		return ""
	}
	return RespelledMark
}
