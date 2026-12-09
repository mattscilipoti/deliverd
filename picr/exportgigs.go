// picr --export-gigs [--write]: the backfill for gigs accepted before the exchange file existed. It finds every
// route already marked Accepted in every saved set, gives those without an id one (saving the set, after a
// copy into a .backup folder, before anything is written to the exchange file, so an id is never lost) and
// writes their gig records. Without --write it only reports. Running it twice writes nothing the second time,
// because a route whose record is already in the file unchanged is left alone.

package main

import (
	"fmt"
	"io"
	"path"
	"path/filepath"
	"time"
)

// A gigExport is what ExportGigs did, or would do, for one saved set.
type gigExport struct {
	Set       string
	Accepted  int    // routes marked Accepted
	NewIDs    int    // accepted routes given an id
	Written   int    // records written (or that would be)
	NoCarrier int    // accepted routes with no carrier, which cannot be recorded
	Failed    string // why the set could not be read or saved
}

// allSets lists every saved set in every folder, as Open names them.
func allSets(store Store) ([]string, error) {
	var sets []string
	var walk func(dir string) error
	walk = func(dir string) error {
		dirs, here, err := store.ListDir(dir)
		if err != nil {
			return err
		}
		for _, s := range here {
			sets = append(sets, path.Join(dir, s))
		}
		for _, d := range dirs {
			if err := walk(path.Join(dir, d)); err != nil {
				return err
			}
		}
		return nil
	}
	return sets, walk("")
}

// ExportGigs records the accepted routes of every saved set. Unless write is set it only counts.
func ExportGigs(store Store, g *GigLog, now time.Time, write bool) ([]gigExport, error) {
	sets, err := allSets(store)
	if err != nil {
		return nil, err
	}
	backup := filepath.Join(store.Dir, ".backup-"+now.Format("20060102-150405"))
	var out []gigExport
	for _, set := range sets {
		e := gigExport{Set: set}
		routes, err := store.Load(set)
		if err != nil {
			e.Failed = err.Error()
			out = append(out, e)
			continue
		}
		var todo []int
		for i, r := range routes {
			if !r.Accepted() {
				continue
			}
			e.Accepted++
			switch res := g.Plan(r); res.Action {
			case GigSkipped:
				e.NoCarrier++
			case GigRecorded, GigUpdated:
				e.Written++
				if r.ID == "" {
					e.NewIDs++
				}
				todo = append(todo, i)
			}
		}
		if write && len(todo) > 0 {
			assigned := false
			for _, i := range todo {
				if routes[i].ID == "" {
					routes[i].ID = newUUID()
					assigned = true
				}
			}
			if assigned { // the ids are saved before the records that carry them are written
				if err := copyInto(backup, store, set); err != nil {
					return out, fmt.Errorf("backing up %s: %w", set, err)
				}
				if err := store.Save(set, routes); err != nil {
					return out, fmt.Errorf("saving %s: %w", set, err)
				}
			}
			for _, i := range todo {
				if res := g.Sync(&routes[i], now); res.Err != nil {
					return out, fmt.Errorf("writing the record for a gig in %s: %w", set, res.Err)
				}
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// reportExport writes what ExportGigs did for people to read.
func reportExport(w io.Writer, exports []gigExport, file string, write bool) {
	written, ids := 0, 0
	for _, e := range exports {
		if e.Failed != "" {
			fmt.Fprintf(w, "  %-28s left alone: %s\n", e.Set, e.Failed)
			continue
		}
		if e.Accepted == 0 {
			continue
		}
		fmt.Fprintf(w, "  %-28s %2d accepted: %d to record, %d new ids, %d without a carrier (skipped)\n", e.Set, e.Accepted, e.Written, e.NewIDs, e.NoCarrier)
		written += e.Written
		ids += e.NewIDs
	}
	verb := "would be written"
	if write {
		verb = "written"
	}
	fmt.Fprintf(w, "%d gig %s %s to %s (%d new %s).\n", written, plural(written, "record", "records"), verb, file, ids, plural(ids, "id", "ids"))
	if !write && written > 0 {
		fmt.Fprintln(w, "Nothing was changed. Run again with --write to do it (each changed set is copied to a .backup folder first).")
	}
}
