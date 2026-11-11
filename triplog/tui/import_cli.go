// The -import command: reads a file of reviewed sessions, prints what importing it would do, and writes it
// only with -apply. The reading, planning and applying live in triplog/core.

package main

import (
	"fmt"
	"io"
	"os"

	"triplog/core"
)

// runImport is the -import command: it reads the file, prints the plan, and writes only with apply.
func runImport(st Store, path string, apply bool, out io.Writer) error {
	fh, err := os.Open(path)
	if err != nil {
		return err
	}
	defer fh.Close()
	f, err := core.ReadImport(fh)
	if err != nil {
		return err
	}
	p, err := core.PlanImport(st, f)
	if err != nil {
		return err
	}
	fmt.Fprint(out, p.Report())
	if !apply {
		fmt.Fprintln(out, "dry run: nothing written (add -apply to import)")
		return nil
	}
	if err := core.ApplyImport(st, f, p); err != nil {
		return err
	}
	fmt.Fprintf(out, "imported %d new and %d changed entries\n", p.Count("new"), p.Count("changed"))
	return nil
}
