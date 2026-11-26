// The history store: the carriers, vendors and places you have used, with how often and when last,
// kept in a small hidden file (.history.json) beside the saved sets. The fields suggest from it, so
// the suggestions do not depend on reading every saved set, and survive deleting an old set. A new
// file is built once from the saved sets.

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// A Seen is one name in the history: as it was last typed, how many routes used it, and when last.
type Seen struct {
	Name  string    `json:"name"`
	Count int       `json:"n"`
	Last  time.Time `json:"last,omitzero"`
	// Spell is how many routes used each spelling (they differ only in case), so the most used one can be kept.
	Spell map[string]int `json:"spell,omitempty"`
}

// History is what the suggestions come from. Keys are the names in lower case, so spellings that
// differ only in case are one entry.
type History struct {
	Carriers    map[string]Seen `json:"carriers"`
	Vendors     map[string]Seen `json:"vendors"`
	Places      map[string]Seen `json:"places"` // origins and destinations together
	LastCarrier string          `json:"lastCarrier,omitempty"`
	// VendorOrigins is, for each vendor, the origin it was last picked up from: a new route for that
	// vendor starts with it.
	VendorOrigins map[string]Seen `json:"vendorOrigins"`
}

const historyFile = ".history.json"

// maxHistory is the most names kept of each kind, the least recently used dropped first.
var maxHistory = 500

func (s Store) historyPath() string { return filepath.Join(s.Dir, historyFile) }

func emptyHistory() History {
	return History{Carriers: map[string]Seen{}, Vendors: map[string]Seen{}, Places: map[string]Seen{}, VendorOrigins: map[string]Seen{}}
}

// noteUse adds one use of name to kind at time at.
func noteUse(kind map[string]Seen, name string, at time.Time) {
	if name = tidyName(name); name == "" {
		return
	}
	key := strings.ToLower(name)
	e := kind[key]
	e.Count++
	if e.Spell == nil {
		e.Spell = map[string]int{}
	}
	e.Spell[name]++
	if !at.Before(e.Last) {
		e.Name, e.Last = name, at // the spelling and time of the latest use
	}
	if e.Name == "" {
		e.Name = name
	}
	kind[key] = e
}

// noteVendorOrigin remembers that vendor was picked up from origin at time at, keeping the latest.
func (h *History) noteVendorOrigin(vendor, origin string, at time.Time) {
	vendor, origin = strings.TrimSpace(vendor), strings.TrimSpace(origin)
	if vendor == "" || origin == "" {
		return
	}
	key := strings.ToLower(vendor)
	e := h.VendorOrigins[key]
	e.Count++
	if e.Name == "" || !at.Before(e.Last) {
		e.Name, e.Last = origin, at
	}
	h.VendorOrigins[key] = e
}

// OriginFor is the origin vendor was last picked up from, or "" if it is not known.
func (h History) OriginFor(vendor string) string {
	return h.VendorOrigins[strings.ToLower(strings.TrimSpace(vendor))].Name
}

// Record counts the carrier, vendor and places of a route entered at time at. For an edit, old is the
// route as it was and only what changed counts, so editing a pay does not make a vendor look busier.
func (h *History) Record(r Route, old *Route, at time.Time) {
	if old == nil || r.Carrier != old.Carrier {
		noteUse(h.Carriers, r.Carrier, at)
	}
	if old == nil || r.Vendor != old.Vendor {
		noteUse(h.Vendors, r.Vendor, at)
		if old != nil {
			dropSpelling(h.Vendors, old.Vendor) // the edit moved the route off its old spelling
		}
	}
	if old == nil || r.Origin != old.Origin {
		noteUse(h.Places, r.Origin, at)
	}
	if old == nil || r.Destination != old.Destination {
		noteUse(h.Places, r.Destination, at)
	}
	if old == nil || r.Vendor != old.Vendor || r.Origin != old.Origin {
		h.noteVendorOrigin(r.Vendor, r.Origin, at)
	}
	if r.Carrier != "" && (old == nil || r.Carrier != old.Carrier) {
		h.LastCarrier = strings.TrimSpace(r.Carrier)
	}
	h.trim()
}

// trim keeps the newest maxHistory names of each kind.
func (h *History) trim() {
	for _, kind := range []map[string]Seen{h.Carriers, h.Vendors, h.Places, h.VendorOrigins} {
		if len(kind) <= maxHistory {
			continue
		}
		keys := make([]string, 0, len(kind))
		for k := range kind {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(a, b int) bool { return kind[keys[a]].Last.After(kind[keys[b]].Last) })
		for _, k := range keys[maxHistory:] {
			delete(kind, k)
		}
	}
}

// ranked lists a kind's names, the most used first, then the most recent, then alphabetically.
func ranked(kind map[string]Seen) []string {
	all := make([]Seen, 0, len(kind))
	for _, e := range kind {
		all = append(all, e)
	}
	sort.Slice(all, func(a, b int) bool {
		x, y := all[a], all[b]
		switch {
		case x.Count != y.Count:
			return x.Count > y.Count
		case !x.Last.Equal(y.Last):
			return x.Last.After(y.Last)
		}
		return strings.ToLower(x.Name) < strings.ToLower(y.Name)
	})
	out := make([]string, len(all))
	for i, e := range all {
		out[i] = e.Name
	}
	return out
}

// historyFrom builds a history from routes, as when there is no history file yet.
func historyFrom(routes []Route) History {
	h := emptyHistory()
	for _, r := range routes {
		h.Record(r, nil, r.PostedAt)
	}
	h.LastCarrier = latestCarrier(routes)
	return h
}

// LoadHistory reads the history file. With none (or one that does not read) it is built from the saved
// sets and written, so deleting the file rebuilds it from what the sets say.
func (s Store) LoadHistory() History {
	if s.Dir == "" {
		return emptyHistory()
	}
	if data, err := os.ReadFile(s.historyPath()); err == nil {
		h := emptyHistory()
		var probe map[string]json.RawMessage
		json.Unmarshal(data, &probe)
		// A file with nothing in it is no history: it was written before there were sets (or by an empty start), so the
		// sets are read for it, as if it were not there.
		if json.Unmarshal(data, &h) == nil && (len(h.Vendors) > 0 || len(h.Carriers) > 0 || len(h.Places) > 0) {
			if _, has := probe["vendorOrigins"]; !has { // a file from before vendors had origins: learn them from the sets once
				h.VendorOrigins = historyFrom(s.savedRoutes()).VendorOrigins
				defer s.SaveHistory(h)
			}
			if learnSpellings(&h, s.savedRoutes) {
				defer s.SaveHistory(h)
			}
			if h.Carriers == nil || h.Vendors == nil || h.Places == nil || h.VendorOrigins == nil {
				h = History{Carriers: orEmpty(h.Carriers), Vendors: orEmpty(h.Vendors), Places: orEmpty(h.Places), VendorOrigins: orEmpty(h.VendorOrigins), LastCarrier: h.LastCarrier}
			}
			return h
		}
	}
	h := historyFrom(s.savedRoutes())
	s.SaveHistory(h)
	return h
}

func orEmpty(m map[string]Seen) map[string]Seen {
	if m == nil {
		return map[string]Seen{}
	}
	return m
}

// SaveHistory writes the history file; a failure to write is not worth interrupting for.
func (s Store) SaveHistory(h History) {
	if s.Dir == "" {
		return
	}
	for _, kind := range []*map[string]Seen{&h.Carriers, &h.Vendors, &h.Places, &h.VendorOrigins} {
		cp := make(map[string]Seen, len(*kind))
		for k, e := range *kind {
			e.Last = e.Last.UTC()
			cp[k] = e
		}
		*kind = cp
	}
	data, err := json.MarshalIndent(h, "", " ")
	if err != nil || os.MkdirAll(s.Dir, 0o755) != nil {
		return
	}
	tmp := s.historyPath() + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		os.Rename(tmp, s.historyPath())
	}
}
