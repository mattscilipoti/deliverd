// Migrate: copies the old in-repository scans/ and drafts/ folders into the data directory. It only copies:
// a file already there with the same bytes is left alone, a file already there with different bytes is
// reported and not overwritten, and nothing in the old folders is touched, so they can be deleted once
// the move has been checked.

package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// copyAll copies the files matching glob (under src) into dstDir. It returns how many were copied and how
// many conflicted.
func copyAll(src, glob, dstDir string, out io.Writer) (copied, conflicts int, err error) {
	files, _ := filepath.Glob(filepath.Join(src, glob))
	if len(files) == 0 {
		return 0, 0, nil
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return 0, 0, err
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return copied, conflicts, err
		}
		dst := filepath.Join(dstDir, filepath.Base(f))
		switch existing, err := os.ReadFile(dst); {
		case err == nil && bytes.Equal(existing, data):
			fmt.Fprintf(out, "already there: %s\n", dst)
		case err == nil:
			fmt.Fprintf(out, "CONFLICT: %s exists and is different; left alone (compare it with %s)\n", dst, f)
			conflicts++
		default:
			if err := os.WriteFile(dst, data, 0o644); err != nil {
				return copied, conflicts, err
			}
			fmt.Fprintf(out, "copied: %s\n", dst)
			copied++
		}
	}
	return copied, conflicts, nil
}

// runMigrate copies scans/*.pdf and drafts/*.json from the old locations under oldBase.
func runMigrate(oldBase string, out io.Writer) error {
	a, ac, err := copyAll(filepath.Join(oldBase, "scans"), "*.pdf", P.scans, out)
	if err != nil {
		return err
	}
	b, bc, err := copyAll(filepath.Join(oldBase, "drafts"), "*.json", P.drafts, out)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%d scans and %d drafts copied to %s; %d conflicts\n", a, b, P.dir, ac+bc)
	if ac+bc > 0 {
		return fmt.Errorf("%d files were left alone because they differ from what is already there", ac+bc)
	}
	return nil
}
