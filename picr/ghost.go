// The expected value of a field, shown gray in the empty field while it has the cursor: Tab takes it, any other key types over it
// (it is a placeholder, not text), and a field left empty stays empty. One table says which fields have one and what it is, so a
// new field with an expected value (the TODO's delivery details) is one entry: Fit expects easy, Multi-pickup n, and Origin the
// place the vendor was last picked up from (originSuggest, see defaultOriginFromVendor).

package main

import "strings"

// ghosts maps a field to the function that gives its expected value, "" when there is none just now.
var ghosts = map[int]func(m model) string{
	fFit:     func(model) string { return DefaultFit },
	fPickups: func(model) string { return PickupSuggestion },
	fOrigin:  func(m model) string { return m.originSuggest },
}

// ghostFor is the expected value field shows now: only while the form is open on that field and it is empty. "" otherwise.
func (m model) ghostFor(field int) string {
	f, ok := ghosts[field]
	if !ok || m.mode != modeForm || m.focus != field || strings.TrimSpace(m.inputs[field].Value()) != "" {
		return ""
	}
	return f(m)
}
