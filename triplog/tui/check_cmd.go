// `triplog check [DATABASE ...]`: print what a database holds (shifts, entries, money, ids) without changing it, and with
// two databases how they overlap by id. It is for before and after an upgrade or the first sync. It opens the file
// read-only: it never creates, migrates or stamps, so it is safe on the real database and on a copy pulled from the phone.

package main

import (
	"fmt"
	"io"

	"triplog/core"
)

// runCheck checks each path (the database triplog would open when none is given) and returns the exit code. With two
// paths it also prints how they overlap and what they would come to merged.
func runCheck(paths []string, defaultPath string, out, errOut io.Writer) int {
	if len(paths) == 0 {
		paths = []string{defaultPath}
	}
	if len(paths) > 2 {
		fmt.Fprintln(errOut, "check takes one or two databases")
		return 2
	}
	var reports []core.CheckReport
	for _, p := range paths {
		r, err := core.CheckDatabase(p)
		if err != nil {
			fmt.Fprintf(errOut, "check %s: %v\n", p, err)
			return 1
		}
		fmt.Fprint(out, r.Text())
		reports = append(reports, r)
	}
	if len(reports) == 2 {
		fmt.Fprintf(out, "overlap (first %s, second %s)\n%s", reports[0].Path, reports[1].Path, core.CheckCompare(reports[0], reports[1]))
	}
	return 0
}
