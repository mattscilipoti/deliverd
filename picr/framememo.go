// The ranking and the alerts the screen is drawn from, kept from one screen to the next. View asks for them many times (the
// table, the panel, the form's verdict, the counts), and at a hundred routes or more each ask takes a good part of a second;
// worked out once per screen, they still cost a fifth of drawing it, and most screens change nothing they depend on (a blink,
// the cursor, a flash, scrolling). So they are kept until something they depend on changes: the routes (every field,
// saved or not: viewKey), the sort, the filter, the settings, the saved offers the verdicts compare with, or the minute (the
// posted filter and the Posted column read the clock).
//
// Two checks guard it. Each View works out the key once (viewKey, about a third of a millisecond at a hundred routes) and
// reuses the last screen's memo only when it matches. Within a screen, each ask also checks a cheap fingerprint, in case a
// copy of the model made while drawing changes the routes, sort, filter or settings.

package main

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
)

// frameMemo holds what the screens have worked out; the model's frame points at it only while View runs.
type frameMemo struct {
	ranked   *frameRanked
	warnings *frameWarnings
	marks    *frameMarks
}

// viewCache is the memo kept between screens and the key it was made for. It is a pointer shared by every copy of the model.
type viewCache struct {
	key  viewKeyT
	memo *frameMemo
}

// viewKeyT is everything the ranking and the alerts depend on, for reusing them from one screen to the next.
type viewKeyT struct {
	routes   uint64 // a hash of every field of every route (viewKey)
	n        int
	sort     SortKey
	filter   Filter
	settings Settings
	offers   *Route // the first of the saved offers, and how many, as in verdictCache
	offersN  int
	minute   int64
}

// frameKey is the cheap check made on every ask within one screen.
type frameKey struct {
	fp       uint64
	n        int
	sort     SortKey
	filter   Filter
	settings Settings
}

type frameRanked struct {
	key   frameKey
	order []int
}

type frameWarnings struct {
	key frameKey
	ws  []Warning
}

// frameMarks are the table's rank marks: each column's top routes (¹ ² ³) and the routes the tie rule moved (*).
type frameMarks struct {
	key      frameKey
	tops     []map[int]int // by sort key; nil for the verdict, which has no column
	affected map[int]bool
}

// tableMarks works out the rank marks, or takes them from the memo. The maps are shared: read them, do not change them.
func (m model) tableMarks(order []int) (tops []map[int]int, affected map[int]bool) {
	work := func() *frameMarks {
		fm := &frameMarks{tops: make([]map[int]int, numSortKeys+1)} // the last, for columns with no sort, stays nil
		for k := SortKey(0); k < numSortKeys; k++ {
			if k == SortVerdict {
				continue // no column of its own
			}
			fm.tops[k] = TopBy(m.routes, k, m.filter, m.settings)
		}
		fm.affected = TiebreakAffected(m.routes, order, m.sort, m.settings)
		return fm
	}
	if m.frame == nil {
		fm := work()
		return fm.tops, fm.affected
	}
	k := m.frameKey()
	if mk := m.frame.marks; mk == nil || mk.key != k {
		m.frame.marks = work()
		m.frame.marks.key = k
	}
	return m.frame.marks.tops, m.frame.marks.affected
}

// routesHash hashes every field of every route: the saved ones as JSON, and the two that are not saved (Set, Here).
// TestTheViewKeyCoversEveryRouteField fails if a route gets another field that JSON leaves out.
// savedHash is routesHash for what is saved with a set: every route as it is written (Route.Here is not saved), and the
// set it is shown from. It is what tells whether the routes have unsaved changes.
func savedHash(routes []Route) uint64 {
	type row struct {
		R   Route
		Set string
	}
	rows := make([]row, len(routes))
	for i, r := range routes {
		rows[i] = row{r, r.Set}
	}
	h := fnv.New64a()
	if err := json.NewEncoder(h).Encode(rows); err != nil {
		h.Reset()
		fmt.Fprint(h, rows)
	}
	return h.Sum64()
}

func routesHash(routes []Route) uint64 {
	type row struct {
		R    Route
		Set  string
		Here HereLegs
	}
	rows := make([]row, len(routes))
	for i, r := range routes {
		rows[i] = row{r, r.Set, r.Here}
	}
	h := fnv.New64a()
	if err := json.NewEncoder(h).Encode(rows); err != nil { // a NaN or infinite number, which JSON cannot hold: print them instead
		h.Reset()
		fmt.Fprint(h, rows)
	}
	return h.Sum64()
}

func (m model) viewKey() viewKeyT {
	k := viewKeyT{routes: routesHash(m.routes), n: len(m.routes), sort: m.sort, filter: m.filter, settings: m.settings,
		offersN: len(m.allOffers), minute: filterNow().Unix() / 60}
	if len(m.allOffers) > 0 {
		k.offers = &m.allOffers[0]
	}
	return k
}

// viewMemo is the memo for the screen about to be drawn: the last screen's when nothing it depends on has changed, else a
// fresh one, which is kept for the next screen.
func (m model) viewMemo() *frameMemo {
	if m.vview == nil { // a model built without newModel (a test): a memo for this screen only
		return &frameMemo{}
	}
	k := m.viewKey()
	if m.vview.memo != nil && m.vview.key == k {
		return m.vview.memo
	}
	*m.vview = viewCache{key: k, memo: &frameMemo{}}
	return m.vview.memo
}

func (m model) frameKey() frameKey {
	return frameKey{fp: fingerprint(m.routes), n: len(m.routes), sort: m.sort, filter: m.filter, settings: m.settings}
}

// memoRanked is ranked through the memo, or worked out when there is no memo or it is for something else.
func (m model) memoRanked(work func() []int) []int {
	if m.frame == nil {
		return work()
	}
	k := m.frameKey()
	if r := m.frame.ranked; r == nil || r.key != k {
		m.frame.ranked = &frameRanked{key: k, order: work()}
	}
	return append([]int(nil), m.frame.ranked.order...) // a copy: callers sort and cut what they get
}

// memoWarnings is the alerts for the ranked routes through the memo.
func (m model) memoWarnings() []Warning {
	work := func() []Warning { return Warnings(m.routes, m.ranked(), m.settings) }
	if m.frame == nil {
		return work()
	}
	k := m.frameKey()
	if w := m.frame.warnings; w == nil || w.key != k {
		m.frame.warnings = &frameWarnings{key: k, ws: work()}
	}
	return append([]Warning(nil), m.frame.warnings.ws...)
}
