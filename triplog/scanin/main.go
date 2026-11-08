// scanin: turns scanned handwritten trip logs into reviewed triplog data.
// Usage: scanin ingest <file.pdf>...   extracts each page image into data/pages/
//        scanin export [file]          writes the reviewed pages as a file for `triplog -import`
//        scanin serve [addr]           ingests any new scans/*.pdf, then serves the review app
//                                      on http://127.0.0.1:8099 (default)

package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
)

const (
	scansDir  = "scans"      // the scanner PDFs
	pagesDir  = "data/pages" // page images, regenerated from scans/
	draftsDir = "drafts"     // transcriptions and review state
)

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "serve" {
		addr := "127.0.0.1:8099"
		if len(os.Args) > 2 {
			addr = os.Args[2]
		}
		ingestAll(globScans())
		fmt.Println("review app on http://" + addr)
		if err := http.ListenAndServe(addr, (&Server{Scans: scansDir, Pages: pagesDir, Drafts: draftsDir}).Handler()); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) >= 2 && os.Args[1] == "export" {
		path := "export/import.json"
		if len(os.Args) > 2 {
			path = os.Args[2]
		}
		if err := runExport(draftsDir, path); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) < 3 || os.Args[1] != "ingest" {
		fmt.Fprintln(os.Stderr, "usage: scanin ingest <file.pdf>... | scanin serve [addr] | scanin export [file]  (run in triplog/scanin)")
		os.Exit(2)
	}
	failed := !ingestAll(os.Args[2:])
	if failed {
		os.Exit(1)
	}
}

func globScans() []string {
	pdfs, _ := filepath.Glob(filepath.Join(scansDir, "*.pdf"))
	return pdfs
}

// ingestAll ingests each PDF into pagesDir, printing one line each. It reports whether all succeeded.
func ingestAll(pdfs []string) bool {
	ok := true
	for _, p := range pdfs {
		meta, added, err := Ingest(p, pagesDir)
		switch {
		case err != nil:
			fmt.Fprintln(os.Stderr, "error:", err)
			ok = false
		case added:
			fmt.Printf("ingested %s (%dx%d)\n", meta.Name, meta.Width, meta.Height)
		default:
			fmt.Printf("skipped %s (already ingested)\n", meta.Name)
		}
	}
	return ok
}
