// The route clipboard: y copies the highlighted route, X cuts it, P pastes it into the open set,
// so a route can be moved to another set (cut, save, open the other set, paste, save) or repeated.

package main

import "fmt"

// copyRoute puts route i on the clipboard, replacing what was there.
func (m *model) copyRoute(i int) {
	r := m.routes[i]
	r.Set = "" // the set it was shown from in the all-sets view is not part of the route
	m.clipboard = []Route{r}
	m.status = fmt.Sprintf("%s on the clipboard (P pastes it into the open set)", routeName(r, i+1, m.routeMode, m.settings.HomeState))
}

// paste adds a copy of each clipboard route to the open set and highlights the last. The clipboard
// stays, so pasting again makes another copy.
func (m *model) paste() {
	if len(m.clipboard) == 0 {
		m.status = "Nothing on the clipboard: y copies the highlighted route, X cuts it"
		return
	}
	for _, r := range m.clipboard {
		r.Entry = nextEntry(m.routes) // entered here now, whatever number it had in its own set
		r.ID = ""                     // a copy is another gig: it gets its own id when it is accepted or saved
		m.routes = append(m.routes, r)
	}
	m.autoClose() // a route posted on an earlier day closes at once
	m.suggestFields()
	m.follow(len(m.routes) - 1)
	m.status = fmt.Sprintf("Pasted %d %s (P pastes again)", len(m.clipboard), plural(len(m.clipboard), "route", "routes"))
}

// routeName is the Route column's text for a route, without the dimming.
func routeName(r Route, n int, rm routeMode, home string) string {
	name := ""
	for _, s := range routeSegments(r, n, rm, home) {
		name += s.text
	}
	return name
}
