package main

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"time"
)

// fillPostedHour is the hour given to a route whose time is only known to the day: noon, so
// that it is plain that it isn't a real time and falls in the middle of its day.
const fillPostedHour = 12

var nameDateRE = regexp.MustCompile(`\d{6}`)

// nameDate reads the day a set is named for, from a six-digit YYMMDD in its file name:
// "261031DB" is 31 October 2026. ok is false when there is none.
func nameDate(name string) (day time.Time, ok bool) {
	for _, digits := range nameDateRE.FindAllString(path.Base(name), -1) {
		if t, err := time.ParseInLocation("060102", digits, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// A postedFill is what FillPosted did, or would do, for one saved set.
type postedFill struct {
	Set     string
	Routes  int    // routes in the set
	Filled  int    // routes given a Posted time
	Day     string // the day they were given, when any were
	Skipped string // why nothing was done for the set, if so
}

// FillPosted gives each route that has no Posted time the day in its set's file name, at fillPostedHour,
// across every saved set in every folder. A route that has a time is never touched. Unless write is
// set it only reports. When writing, each file that changes is first copied into a hidden
// .backup-<time> folder of the sets directory.
func FillPosted(store Store, now time.Time, write bool) ([]postedFill, error) {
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
	if err := walk(""); err != nil {
		return nil, err
	}
	backup := filepath.Join(store.Dir, ".backup-"+now.Format("20060102-150405"))
	var out []postedFill
	for _, set := range sets {
		f := postedFill{Set: set}
		routes, err := store.Load(set)
		if err != nil {
			f.Skipped = err.Error()
			out = append(out, f)
			continue
		}
		f.Routes = len(routes)
		day, ok := nameDate(set)
		if !ok {
			f.Skipped = "no date in the name"
			out = append(out, f)
			continue
		}
		stamp := time.Date(day.Year(), day.Month(), day.Day(), fillPostedHour, 0, 0, 0, time.Local)
		for i := range routes {
			if routes[i].PostedAt.IsZero() {
				routes[i].PostedAt = stamp
				f.Filled++
			}
		}
		if f.Filled == 0 {
			f.Skipped = "every route already has a time"
		} else {
			f.Day = day.Format("2006-01-02")
			if write {
				if err := copyInto(backup, store, set); err != nil {
					return out, fmt.Errorf("backing up %s: %w", set, err)
				}
				if err := store.Save(set, routes); err != nil {
					return out, fmt.Errorf("saving %s: %w", set, err)
				}
			}
		}
		out = append(out, f)
	}
	return out, nil
}

// copyInto copies set's file into the backup folder, keeping its folder path.
func copyInto(backup string, store Store, set string) error {
	dst := filepath.Join(backup, filepath.FromSlash(set)+storeExt)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(store.path(set))
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// reportFill writes what FillPosted did for people to read.
func reportFill(w io.Writer, fills []postedFill, write bool) {
	total, files := 0, 0
	for _, f := range fills {
		switch {
		case f.Skipped != "":
			fmt.Fprintf(w, "  %-28s %2d %-6s left alone: %s\n", f.Set, f.Routes, plural(f.Routes, "route", "routes"), f.Skipped)
		default:
			fmt.Fprintf(w, "  %-28s %2d %-6s %2d get %s %d:00\n", f.Set, f.Routes, plural(f.Routes, "route", "routes"), f.Filled, f.Day, fillPostedHour)
			total += f.Filled
			files++
		}
	}
	verb := "would be filled in"
	if write {
		verb = "filled in"
	}
	fmt.Fprintf(w, "%d %s in %d %s %s.\n", total, plural(total, "route", "routes"), files, plural(files, "file", "files"), verb)
	if !write && total > 0 {
		fmt.Fprintln(w, "Nothing was changed. Run again with --write to do it (each changed file is copied to a .backup folder first).")
	}
}
