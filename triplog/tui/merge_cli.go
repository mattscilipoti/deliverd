// `triplog merge FROM INTO`: moves everything in one shift into another (core.PlanMerge). Without -apply it only says
// what it would do. With sync set up, applying syncs first and afterwards.

package main

import (
	"fmt"
	"io"

	"triplog/core"
)

func runMerge(st *SQLiteStore, from, into string, apply bool, out io.Writer) error {
	m, err := core.PlanMerge(st, from, into)
	if err != nil {
		return err
	}
	when := "01-02 15:04"
	fmt.Fprintf(out, "move %d entries from shift %.8s into shift %.8s, then delete %.8s:\n", len(m.Entries), m.From.ID, m.Into.ID, m.From.ID)
	for _, e := range m.Entries {
		vendor := ""
		if e.Vendor != nil {
			vendor = *e.Vendor
		}
		fmt.Fprintf(out, "  %s %-12s %s\n", e.OccurredAt.Local().Format(when), e.Action, vendor)
	}
	fmt.Fprintf(out, "start of %.8s: %s -> %s (its first entry)\n", m.Into.ID, m.Into.StartedAt.Local().Format(when), m.Result.StartedAt.Local().Format(when))
	if !apply {
		fmt.Fprintln(out, "dry run: nothing written (put -apply before the word merge to do it)")
		return nil
	}
	if err := core.ApplyMerge(st, m); err != nil {
		return err
	}
	fmt.Fprintln(out, "merged")
	return nil
}
