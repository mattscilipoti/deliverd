// Reset: start fresh on development data. It deletes the database (the sessions, entries and the evidence
// log), the drafts, the page cache and the export file, and keeps the scanned originals in scanin/scans/ (they are
// evidence: programs read them and never change them). Development data only, after a confirmation.

package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// resetTargets are the files that a reset deletes, each inside the data directory.
func resetTargets(p paths) ([]string, error) {
	var out []string
	add := func(path string) error {
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		dir, err := filepath.Abs(p.dir)
		if err != nil {
			return err
		}
		if dir == string(filepath.Separator) || !strings.HasPrefix(abs, dir+string(filepath.Separator)) {
			return fmt.Errorf("refusing to delete %s: it is not inside the data directory %s", path, p.dir)
		}
		if _, err := os.Stat(abs); err == nil {
			out = append(out, abs)
		}
		return nil
	}
	for _, f := range []string{p.db, p.db + "-wal", p.db + "-shm", p.export} {
		if err := add(f); err != nil {
			return nil, err
		}
	}
	for _, dir := range []string{p.drafts, p.pages} {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if err := add(filepath.Join(dir, e.Name())); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// runReset lists what it will delete, asks (unless yes), and deletes it.
func runReset(p paths, in io.Reader, out io.Writer, yes, interactive bool) error {
	if !p.dev {
		return fmt.Errorf("reset deletes the database and drafts, so it only runs on development data (not with -prod or a release build)")
	}
	targets, err := resetTargets(p)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		fmt.Fprintln(out, "nothing to reset: the development data is already empty (the scans are kept)")
		return nil
	}
	fmt.Fprintf(out, "Reset the development data in %s? This deletes the database (sessions, entries and the evidence log), %d file(s) in all, and keeps the scans in %s.\n", p.dir, len(targets), p.scans)
	fmt.Fprintln(out, "Close triplog and scanin first.")
	if yes {
		fmt.Fprintln(out, "resetting (-yes)")
	} else {
		if !interactive {
			return fmt.Errorf("no terminal to confirm on: run it from a terminal, or pass -yes")
		}
		fmt.Fprint(out, "Delete them? [y/N] ")
		line, _ := bufio.NewReader(in).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			return fmt.Errorf("nothing was deleted")
		}
	}
	for _, t := range targets {
		if err := os.Remove(t); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	fmt.Fprintf(out, "deleted %d file(s). The scans are kept: scanin serve reads them again.\n", len(targets))
	return nil
}
