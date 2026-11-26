// A memo for drawing one screen. View asks for the ranking and the alerts many times (the table, the panel, the form's
// verdict, the counts), and at a hundred routes or more each ask takes a good part of a second, so a screen took seconds and
// the keys queued behind it. View starts a fresh memo each time it draws, so nothing is kept from one screen to the next
// and nothing can go stale; within one screen, an answer is reused only for the same routes (by fingerprint), sort,
// filter and settings, in case a copy of the model made while drawing changes one of them.

package main

// frameMemo holds what one View has worked out; the model's frame points at it only while View runs.
type frameMemo struct {
	ranked   *frameRanked
	warnings *frameWarnings
}

// frameKey is what the ranking and the alerts depend on.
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

func (m model) frameKey() frameKey {
	return frameKey{fp: fingerprint(m.routes), n: len(m.routes), sort: m.sort, filter: m.filter, settings: m.settings}
}

// memoRanked is ranked through the frame's memo, or worked out when there is no memo or it is for something else.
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

// memoWarnings is the alerts for the ranked routes through the frame's memo.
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
