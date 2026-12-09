// picr --vendors: the one-time (then quarterly) cleanup of vendor names in the saved sets. Names that differ only in case or
// spaces are made the most used spelling (with --write; the files that change are first copied into a hidden .backup-<time>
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
	"text/tabwriter"
	"time"
)

// A vendorSpot is one route that has a vendor, and where it is.
type vendorSpot struct {
	Set    string // the saved set's name, as Load takes it
	Pos    int    // the route's place in the file, from 1
	Entry  int    // its № in the set, 0 if it has none
	Vendor string // the name as saved
	Canon  string // the spelling it becomes
	Why    string // "case" (the same name in another case), "first word" (a different name with the same first word), or "": not a suspect
}

// A respelling is a vendor kept under several spellings: the one chosen and how many routes use each.
type respelling struct {
	Chosen string
	Counts map[string]int
	Tied   bool // the top two spellings are used equally, so the choice is not the data's
}

// A version is one spelling of a vendor as saved, with how many routes use it.
type version struct {
	Name  string
	Count int
}

// A vendorReport is what the cleanup found, and (with write) did.
type vendorReport struct {
	Sets      int
	Routes    int // routes with a vendor
	Versions  []version
	Spots     []vendorSpot // every route with a vendor, brand first, so the suspects of a brand sit together
	Respelled []respelling
	Changed   map[string]int // routes changed, by set
	Backup    string         // the folder the changed files were copied to, when written
	Skipped   []string       // sets that did not read, with why: left alone, and not in the lists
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
	brandNames := map[string]map[string]bool{} // first word to the chosen names under it
	for key := range counts {
		if w := vendorBrand(chosen[key]); w != "" {
			if brandNames[w] == nil {
				brandNames[w] = map[string]bool{}
			}
			brandNames[w][chosen[key]] = true
		}
	}
	backup := filepath.Join(store.Dir, ".backup-"+now.Format("20060102-150405"))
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
			key := strings.ToLower(v)
			canon := chosen[key]
			why := ""
			switch {
			case len(counts[key]) > 1:
				why = "case"
			case len(brandNames[vendorBrand(canon)]) > 1:
				why = "first word"
			}
			rep.Spots = append(rep.Spots, vendorSpot{Set: set, Pos: i + 1, Entry: routes[i].Entry, Vendor: v, Canon: canon, Why: why})
			if routes[i].Vendor != canon {
				routes[i].Vendor = canon
				changed++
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
	for _, sp := range counts {
		for name, n := range sp {
			rep.Versions = append(rep.Versions, version{name, n})
		}
	}
	sort.Slice(rep.Versions, func(a, b int) bool {
		x, y := rep.Versions[a], rep.Versions[b]
		if lx, ly := strings.ToLower(x.Name), strings.ToLower(y.Name); lx != ly {
			return lx < ly
		}
		return x.Name < y.Name
	})
	sort.SliceStable(rep.Spots, func(a, b int) bool {
		x, y := rep.Spots[a], rep.Spots[b]
		if bx, by := vendorBrand(x.Canon), vendorBrand(y.Canon); bx != by {
			return bx < by
		}
		if lx, ly := strings.ToLower(x.Vendor), strings.ToLower(y.Vendor); lx != ly {
			return lx < ly
		}
		if x.Vendor != y.Vendor {
			return x.Vendor < y.Vendor
		}
		if x.Set != y.Set {
			return x.Set < y.Set
		}
		return x.Pos < y.Pos
	})
	return rep, nil
}

// reportVendors writes what VendorCleanup found for people to read: a summary of every version of every vendor with its
// count, what the case fix did or would do, then a table of the routes of the suspect vendors (all of them with verbose).
func reportVendors(w io.Writer, store Store, rep vendorReport, write, verbose bool) {
	suspects := 0
	for _, sp := range rep.Spots {
		if sp.Why != "" {
			suspects++
		}
	}
	fmt.Fprintf(w, "%d %s, %d routes with a vendor, %d %s; %d %s to look at\n", rep.Sets, plural(rep.Sets, "set", "sets"), rep.Routes,
		len(rep.Versions), plural(len(rep.Versions), "version of a vendor name", "versions of vendor names"), suspects, plural(suspects, "route", "routes"))
	for _, s := range rep.Skipped {
		fmt.Fprintf(w, "  left alone, it did not read: %s\n", s)
	}
	fmt.Fprintln(w, "\nCounts:")
	line := " "
	for i, v := range rep.Versions { // wrapped between versions, never inside a name
		item := fmt.Sprintf(" %s: %d", v.Name, v.Count)
		if i < len(rep.Versions)-1 {
			item += " ·"
		}
		if len(line)+len(item) > 78 && strings.TrimSpace(line) != "" {
			fmt.Fprintln(w, line)
			line = " "
		}
		line += item
	}
	if strings.TrimSpace(line) != "" {
		fmt.Fprintln(w, line)
	}
	total := 0
	for _, n := range rep.Changed {
		total += n
	}
	fmt.Fprintln(w)
	for _, r := range rep.Respelled {
		tie := ""
		if r.Tied {
			tie = "  (tied: check the choice)"
		}
		fmt.Fprintf(w, "Same name, different case: %s becomes %q%s\n", otherSpellings(r), r.Chosen, tie)
	}
	switch {
	case total == 0:
		fmt.Fprintln(w, "No case variants to change.")
	case write:
		fmt.Fprintf(w, "Changed %d %s in %d %s; the files as they were are in %s\n", total, plural(total, "route", "routes"), len(rep.Changed), plural(len(rep.Changed), "file", "files"), rep.Backup)
	default:
		fmt.Fprintf(w, "Would change %d %s in %d %s: add --write\n", total, plural(total, "route", "routes"), len(rep.Changed), plural(len(rep.Changed), "file", "files"))
	}
	title := "Routes to look at (the same name in another case, or the same first word as another vendor); --verbose lists every vendor"
	if verbose {
		title = "Every route with a vendor"
	}
	fmt.Fprintf(w, "\n%s:\n", title)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "  Vendor\tRoute\tWhy\tFile")
	shown, prev := 0, ""
	for _, sp := range rep.Spots {
		if sp.Why == "" && !verbose {
			continue
		}
		brand := vendorBrand(sp.Canon)
		if prev != "" && brand != prev {
			fmt.Fprintln(tw, "\t\t\t") // a blank line between brands
		}
		prev = brand
		why := sp.Why
		if why == "case" {
			why = "case → " + sp.Canon
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", sp.Vendor, routeWhere(sp), why, store.path(sp.Set))
		shown++
	}
	tw.Flush()
	if shown == 0 {
		fmt.Fprintln(w, "  none")
	}
}

// otherSpellings is the spellings of a respelling that are not the chosen one, joined for the report.
func otherSpellings(r respelling) string {
	var out []string
	for sp := range r.Counts {
		if sp != r.Chosen {
			out = append(out, sp)
		}
	}
	sort.Strings(out)
	return strings.Join(quoted(out), ", ")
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
