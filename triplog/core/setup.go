// Setup: the first run. A program that finds its data directory or database missing says exactly what it is
// about to create and waits for a yes, instead of creating folders quietly.

package core

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// SetupItem is something a program needs to exist before it can run.
type SetupItem struct {
	Path string
	Kind string // "directory" or "database"
	Why  string // what it is for, in a few words
}

// MissingItems returns the items that do not exist yet.
func MissingItems(items []SetupItem) []SetupItem {
	var out []SetupItem
	for _, it := range items {
		if _, err := os.Stat(it.Path); err != nil {
			out = append(out, it)
		}
	}
	return out
}

// ConfirmSetup lists what will be created and asks. assumeYes (a -yes flag) answers for you. When it has to
// ask but nobody can answer (interactive is false: input is not a terminal) it refuses, rather than waiting
// forever or creating things unasked.
func ConfirmSetup(in io.Reader, out io.Writer, program string, missing []SetupItem, assumeYes, interactive bool) (bool, error) {
	if len(missing) == 0 {
		return true, nil
	}
	fmt.Fprintf(out, "%s needs to create:\n", program)
	for _, it := range missing {
		fmt.Fprintf(out, "  %-9s %s  (%s)\n", it.Kind, it.Path, it.Why)
	}
	if assumeYes {
		fmt.Fprintln(out, "creating them (-yes)")
		return true, nil
	}
	if !interactive {
		return false, errors.New("these do not exist yet and there is no terminal to confirm on: run it from a terminal, or pass -yes")
	}
	fmt.Fprint(out, "Create them? [y/N] ")
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && line == "" {
		return false, nil
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, nil
	}
	return false, nil
}

// CreateItems makes the missing directories. A database is not made here: opening it creates it.
func CreateItems(missing []SetupItem) error {
	for _, it := range missing {
		if it.Kind == "directory" {
			if err := os.MkdirAll(it.Path, 0o755); err != nil {
				return err
			}
		}
	}
	return nil
}

// IsTerminal reports whether f is a terminal, so a program knows whether it can ask a question. A pipe, a file
// and /dev/null (which is a character device too) are not terminals.
func IsTerminal(f *os.File) bool {
	st, err := f.Stat()
	if err != nil || st.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	if null, err := os.Stat(os.DevNull); err == nil && os.SameFile(st, null) {
		return false
	}
	return true
}
