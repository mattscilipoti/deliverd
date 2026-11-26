// picr -vendors: the one-time (then quarterly) cleanup of vendor names in the saved sets. Names that differ only in case or
// spaces are made the most used spelling (with -write; the files that change are first copied into a hidden .backup-<time>
// folder, and the history file is dropped so it is rebuilt from the cleaned sets). Names that look like the same vendor but
// are not just a case apart ("CVS AB", "CVS GB": the same first word) are only listed, with the file and route each is in,
// for you to fix by hand if they are one vendor. Only case and spaces are matched here (vendorcanon.go).

package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// A vendorSpot is one route that has a vendor, and where it is.
type vendorSpot struct {
	Set    string // the saved set's name, as Load takes it
	Pos    int    // the route's place in the file, from 1
	Entry  int    // its № in the set, 0 if it has none
	Vendor string // the name as saved
}

// A respelling is a vendor kept under several spellings: the one chosen and how many routes use each.
type respelling struct {
	Chosen string
	Counts map[string]int
	Tied   bool // the top two spellings are used equally, so the choice is not the data's
}

// A lookalike is a first word shared by several vendor names that are not a case apart.
type lookalike struct {
	Word  string
	Names []string // the spellings in use after the cleanup, most used first
	Spots []vendorSpot
}

// A vendorReport is what the cleanup found, and (with write) did.
type vendorReport struct {
	Sets       int
	Routes     int // routes with a vendor
	Respelled  []respelling
	Lookalikes []lookalike
	Changed    map[string]int // routes changed, by set
	Backup     string         // the folder the changed files were copied to, when written
	Skipped    []string       // sets that did not read, with why: left alone, and not in the lists
}

// VendorCleanup reads every saved set, finds vendors saved under more than one spelling and, with write, makes each the
// most used one. It always works out the lookalikes, from the names as they would be after.
func VendorCleanup(store Store, now time.Time, write bool) (vendorReport, error) {
	rep := vendorReport{Changed: map[string]int{}}
	sets := store.setNames()
	loaded := map[string][]Route{}
	counts := map[string]map[string]int{} // lower-case name to spelling to routes
	for _, set := range sets {
		routes, err := store.Load(set)
		if err != nil {
			rep.Skipped = append(rep.Skipped, err.Error())
			continue
		}
		loaded[set] = routes
		for _, r := range routes {
			if v := tidyName(r.Vendor); v != "" {
				key := strings.ToLower(v)
				if counts[key] == nil {
					counts[key] = map[string]int{}
				}
				counts[key][v]++
				rep.Routes++
			}
		}
	}
	rep.Sets = len(loaded)
	chosen := map[string]string{}
	for key, sp := range counts {
		chosen[key] = bestSpelling(sp)
		if len(sp) > 1 {
			rs := respelling{Chosen: chosen[key], Counts: sp}
			top := 0
			for _, n := range sp {
				if n == sp[chosen[key]] {
					top++
				}
			}
			rs.Tied = top > 1
			rep.Respelled = append(rep.Respelled, rs)
		}
	}
	sort.Slice(rep.Respelled, func(a, b int) bool {
		return strings.ToLower(rep.Respelled[a].Chosen) < strings.ToLower(rep.Respelled[b].Chosen)
	})
	backup := filepath.Join(store.Dir, ".backup-"+now.Format("20060102-150405"))
	byWord := map[string]*lookalike{}
	names := map[string]map[string]int{} // first word to chosen name to routes
	for _, set := range sets {
		routes, ok := loaded[set]
		if !ok {
			continue
		}
		changed := 0
		for i := range routes {
			v := tidyName(routes[i].Vendor)
			if v == "" {
				continue
			}
			canon := chosen[strings.ToLower(v)]
			if routes[i].Vendor != canon {
				routes[i].Vendor = canon
				changed++
			}
			if w := vendorBrand(canon); w != "" {
				if byWord[w] == nil {
					byWord[w] = &lookalike{Word: w}
					names[w] = map[string]int{}
				}
				names[w][canon]++
				byWord[w].Spots = append(byWord[w].Spots, vendorSpot{Set: set, Pos: i + 1, Entry: routes[i].Entry, Vendor: canon})
			}
		}
		if changed == 0 {
			continue
		}
		rep.Changed[set] = changed
		if write {
			if err := copyInto(backup, store, set); err != nil {
				return rep, fmt.Errorf("backing up %s: %w", set, err)
			}
			if err := store.Save(set, routes); err != nil {
				return rep, fmt.Errorf("saving %s: %w", set, err)
			}
			rep.Backup = backup
		}
	}
	if write && len(rep.Changed) > 0 && store.Dir != "" {
		os.Remove(store.historyPath()) // rebuilt from the cleaned sets the next time it is read
	}
	for w, l := range byWord {
		if len(names[w]) < 2 {
			continue
		}
		for n := range names[w] {
			l.Names = append(l.Names, n)
		}
		sort.Slice(l.Names, func(a, b int) bool {
			if x, y := names[w][l.Names[a]], names[w][l.Names[b]]; x != y {
				return x > y
			}
			return l.Names[a] < l.Names[b]
		})
		rep.Lookalikes = append(rep.Lookalikes, *l)
	}
	sort.Slice(rep.Lookalikes, func(a, b int) bool { return rep.Lookalikes[a].Word < rep.Lookalikes[b].Word })
	return rep, nil
}

// reportVendors writes what VendorCleanup found for people to read.
func reportVendors(w io.Writer, store Store, rep vendorReport, write bool) {
	fmt.Fprintf(w, "%d %s, %d routes with a vendor\n", rep.Sets, plural(rep.Sets, "set", "sets"), rep.Routes)
	for _, s := range rep.Skipped {
		fmt.Fprintf(w, "  left alone, it did not read: %s\n", s)
	}
	fmt.Fprintf(w, "\nSame vendor, different case or spaces: %d\n", len(rep.Respelled))
	for _, r := range rep.Respelled {
		var parts []string
		for sp, n := range r.Counts {
			parts = append(parts, fmt.Sprintf("%q ×%d", sp, n))
		}
		sort.Strings(parts)
		tie := ""
		if r.Tied {
			tie = "  (tied: check the choice)"
		}
		fmt.Fprintf(w, "  → %q  from %s%s\n", r.Chosen, strings.Join(parts, ", "), tie)
	}
	total := 0
	for set, n := range rep.Changed {
		total += n
		_ = set
	}
	switch {
	case total == 0:
		fmt.Fprintln(w, "  nothing to change")
	case write:
		fmt.Fprintf(w, "  changed %d %s in %d %s; the files as they were are in %s\n", total, plural(total, "route", "routes"), len(rep.Changed), plural(len(rep.Changed), "file", "files"), rep.Backup)
	default:
		fmt.Fprintf(w, "  would change %d %s in %d %s: add -write\n", total, plural(total, "route", "routes"), len(rep.Changed), plural(len(rep.Changed), "file", "files"))
	}
	fmt.Fprintf(w, "\nMay be the same vendor (the same first word), for you to fix by hand if they are: %d\n", len(rep.Lookalikes))
	for _, l := range rep.Lookalikes {
		fmt.Fprintf(w, "  %s: %s\n", l.Word, strings.Join(quoted(l.Names), ", "))
		for _, s := range l.Spots {
			fmt.Fprintf(w, "    %s  %s  %q\n", store.path(s.Set), routeWhere(s), s.Vendor)
		}
	}
}

// routeWhere says which route of a file: its № when it has one, and its place in the file.
func routeWhere(s vendorSpot) string {
	if s.Entry > 0 {
		return fmt.Sprintf("№%d (route %d)", s.Entry, s.Pos)
	}
	return fmt.Sprintf("route %d", s.Pos)
}

func quoted(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = fmt.Sprintf("%q", n)
	}
	return out
}
