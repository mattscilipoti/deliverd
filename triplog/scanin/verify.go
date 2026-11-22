// Verify: re-checks the chain of evidence and that every registered scan is still the file that was
// registered, and says which files in scanin/scans/ were never registered.

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"triplog/core"
)

// runVerify reports on the evidence log and the scans. It returns an error if anything is wrong.
func runVerify(st *core.SQLiteStore, dataDir, scansDir string, out io.Writer) error {
	problems := 0
	n, err := st.VerifyEvidence()
	if err != nil {
		fmt.Fprintf(out, "EVIDENCE LOG: %v\n", err)
		problems++
	} else {
		fmt.Fprintf(out, "evidence log: %d entries, chain intact\n", n)
	}
	docs, err := st.Documents()
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, d := range docs {
		path := d.RelPath
		if !filepath.IsAbs(path) {
			path = filepath.Join(dataDir, path)
		}
		data, err := os.ReadFile(path)
		// Scans were registered as scans/NAME before they moved to scanin/scans/NAME (2026-11-21).
		if err != nil && !filepath.IsAbs(d.RelPath) && strings.HasPrefix(d.RelPath, "scans"+string(filepath.Separator)) {
			if moved := filepath.Join(dataDir, "scanin", d.RelPath); fileExists(moved) {
				path = moved
				data, err = os.ReadFile(path)
			}
		}
		known[path] = true
		switch {
		case err != nil:
			fmt.Fprintf(out, "MISSING: %s (registered %s)\n", d.RelPath, d.ImportedAt.Local().Format("2006-01-02"))
			problems++
		case sha(data) != d.SHA256:
			fmt.Fprintf(out, "CHANGED: %s no longer matches the scan registered on %s\n", d.RelPath, d.ImportedAt.Local().Format("2006-01-02"))
			problems++
		default:
			fmt.Fprintf(out, "ok: %s\n", d.RelPath)
		}
	}
	loose, _ := filepath.Glob(filepath.Join(scansDir, "*.pdf"))
	for _, f := range loose {
		if !known[f] {
			fmt.Fprintf(out, "NOT REGISTERED: %s (run scanin ingest or serve)\n", f)
			problems++
		}
	}
	fmt.Fprintf(out, "%d scans registered, %d problems\n", len(docs), problems)
	if problems > 0 {
		return fmt.Errorf("%d problems", problems)
	}
	return nil
}

func sha(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }
