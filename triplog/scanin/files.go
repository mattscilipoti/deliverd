// Files: `scanin files` lists every page scanin knows of in one table: the scan PDFs available, which are
// registered as evidence, which have page images in the cache (and whether the cache still matches the scan),
// and which have a draft. Read-only: it changes nothing.

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"

	"triplog/core"
)

// FileRow is one page (file stem, e.g. 20261029_log) and where it shows up.
type FileRow struct {
	Name       string
	Scan       bool   // the PDF is in scans/
	Registered string // "yes", "CHANGED" (file differs from the registered bytes), "MISSING" (registered, file gone), or "no"
	Cache      string // "yes", "STALE" (cached from different bytes), "orphan" (no scan), "no png", or "no"
	Draft      string // the draft's status ("draft", "reviewed", ...), or "no"
}

// listFiles compares the scans, the evidence registry (docs; nil if there is no database), the page cache and
// the drafts, one row per page name, sorted by name.
func listFiles(scansDir, pagesDir, draftsDir string, docs []core.Document) []FileRow {
	rows := map[string]*FileRow{}
	row := func(n string) *FileRow {
		if rows[n] == nil {
			rows[n] = &FileRow{Name: n, Registered: "no", Cache: "no", Draft: "no"}
		}
		return rows[n]
	}
	stem := func(p string) string { return strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)) }

	hashes := map[string]string{} // stem -> sha256 of the scan in scans/
	pdfs, _ := filepath.Glob(filepath.Join(scansDir, "*.pdf"))
	for _, p := range pdfs {
		row(stem(p)).Scan = true
		if data, err := os.ReadFile(p); err == nil {
			hashes[stem(p)] = sha(data)
		}
	}
	for _, d := range docs {
		r := row(stem(d.Name))
		switch h, there := hashes[stem(d.Name)]; {
		case !there:
			r.Registered = "MISSING"
		case h != d.SHA256:
			r.Registered = "CHANGED"
		default:
			r.Registered = "yes"
		}
	}
	metas, _ := filepath.Glob(filepath.Join(pagesDir, "*.json"))
	for _, mp := range metas {
		var m PageMeta
		raw, err := os.ReadFile(mp)
		if err != nil || json.Unmarshal(raw, &m) != nil {
			continue
		}
		r := row(stem(mp))
		h, there := hashes[stem(mp)]
		switch {
		case !there:
			r.Cache = "orphan"
		case h != m.SHA256:
			r.Cache = "STALE"
		case !fileExists(filepath.Join(pagesDir, stem(mp)+".png")):
			r.Cache = "no png"
		default:
			r.Cache = "yes"
		}
	}
	drafts, _ := filepath.Glob(filepath.Join(draftsDir, "*.json"))
	for _, dp := range drafts {
		var d struct {
			Status string `json:"status"`
		}
		status := "yes"
		if raw, err := os.ReadFile(dp); err == nil && json.Unmarshal(raw, &d) == nil && d.Status != "" {
			status = d.Status
		}
		row(stem(dp)).Draft = status
	}
	out := make([]FileRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// runFiles prints the table and a one-line summary of what needs attention.
func runFiles(w io.Writer, p paths, docs []core.Document, haveDB bool) {
	rows := listFiles(p.scans, p.pages, p.drafts, docs)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "PAGE\tSCAN\tREGISTERED\tCACHED\tDRAFT")
	var notRegistered, cacheBad, registryBad int
	for _, r := range rows {
		scan := "no"
		if r.Scan {
			scan = "yes"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.Name, scan, r.Registered, r.Cache, r.Draft)
		if r.Scan && r.Registered == "no" {
			notRegistered++
		}
		if r.Cache == "STALE" || r.Cache == "orphan" || r.Cache == "no png" {
			cacheBad++
		}
		if r.Registered == "CHANGED" || r.Registered == "MISSING" {
			registryBad++
		}
	}
	tw.Flush()
	fmt.Fprintf(w, "\n%d pages. scans: %s\n", len(rows), p.scans)
	fmt.Fprintf(w, "not yet registered: %d (serve or ingest does it) · cache problems: %d (safe to delete the cache) · registry problems: %d\n", notRegistered, cacheBad, registryBad)
	if !haveDB {
		fmt.Fprintf(w, "no database at %s yet, so REGISTERED is \"no\" for everything\n", p.db)
	}
}
