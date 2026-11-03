// The entry number: the order routes were entered in a set, shown in its own table column so a
// route is easy to find again in the source material (the Roadie list, a screenshot).

package main

import "strconv"

// EntryHeader is the entry column's heading: one cell, so the column starts one cell wide.
const EntryHeader = "№"

// nextEntry is the number for a route entered now: one past the highest in the set.
func nextEntry(routes []Route) int {
	n := 0
	for _, r := range routes {
		n = max(n, r.Entry)
	}
	return n + 1
}

// numberEntries gives a route saved before entry numbers were kept the next number, in the order the
// routes are stored (which is the order they were entered, unless some were cut). It reports whether
// it changed any.
func numberEntries(routes []Route) bool {
	changed := false
	for i := range routes {
		if routes[i].Entry == 0 {
			routes[i].Entry = nextEntry(routes)
			changed = true
		}
	}
	return changed
}

// entryWidth is the cells the entry column needs for the routes shown: the digits of the biggest
// number, and at least the one cell of its heading.
func entryWidth(routes []Route, order []int) int {
	w := 1
	for _, i := range order {
		w = max(w, len(strconv.Itoa(routes[i].Entry)))
	}
	return w
}

// entryText is a route's entry number, blank for none.
func entryText(r Route) string {
	if r.Entry == 0 {
		return ""
	}
	return strconv.Itoa(r.Entry)
}
