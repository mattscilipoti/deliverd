// Reader lab: a place to compare ways of reading the handwriting, apart from the import process. It keeps its own
// directories under the data directory (scanin/lab/), never opens the database or the evidence log, and never
// writes to scanin/drafts or scanin/scans. The answer key is the reference drafts (read by Claude, corrected by a
// person); each prospective reader gets a directory of its own for what it produced. See README.md, "Reader lab".
//
//	scanin lab init [-ref DIR] FILE.pdf...   copy scans (and the drafts that read them) into the lab
//	scanin lab serve [-open] [addr]          review and correct the reference drafts (nothing imports)
//	scanin lab run -reader NAME [-page P]    have a reader (readers/NAME/reader.json) read the lab's scans
//	scanin lab refine [-reader NAME]         apply the vendor book (scanin/vendors.json) to a reader's drafts again
//	scanin lab score [-reader NAME] [-page P] [-lined] [-misses]  compare each reader's drafts with the reference

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// labPaths are the lab's directories, all inside <data dir>/scanin/lab.
type labPaths struct {
	dir       string // the lab
	scans     string // copies of the logs under test
	pages     string // page images made from them (a cache)
	reference string // the answer key
	readers   string // one directory per prospective reader: reader.json, drafts/, run.log
	reports   string // score tables
}

func labPathsOf(p paths) labPaths {
	d := filepath.Join(p.dir, "scanin", "lab")
	return labPaths{dir: d, scans: filepath.Join(d, "scans"), pages: filepath.Join(d, "cache", "pages"),
		reference: filepath.Join(d, "reference"), readers: filepath.Join(d, "readers"), reports: filepath.Join(d, "reports")}
}

// runLab runs one lab command. It never touches the database: it is called before the database is opened.
func runLab(p paths, args []string, out io.Writer) error {
	l := labPathsOf(p)
	if len(args) == 0 {
		return errors.New("usage: scanin lab init [-ref DIR] FILE.pdf... | serve [-open] [addr] | run -reader NAME [-page P] | reread -reader NAME -page P -y TOP-BOTTOM,... | refine [-reader NAME] | score [-reader NAME] [-page P]")
	}
	switch args[0] {
	case "init":
		fs := flag.NewFlagSet("lab init", flag.ContinueOnError)
		ref := fs.String("ref", p.drafts, "folder with drafts that already read these scans, copied in as reference drafts (by name)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return labInit(l, *ref, fs.Args(), out)
	case "serve":
		return labServe(p, l, args[1:], out)
	case "run":
		fs := flag.NewFlagSet("lab run", flag.ContinueOnError)
		reader := fs.String("reader", "", "the reader to run (a directory under readers/ with a reader.json)")
		page := fs.String("page", "", "read only this log (default: every log in the lab)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *reader == "" {
			return errors.New("lab run needs -reader NAME")
		}
		return runReader(l, *reader, *page, out)
	case "reread":
		fs := flag.NewFlagSet("lab reread", flag.ContinueOnError)
		reader := fs.String("reader", "", "the reader to use (its model and prompt)")
		page := fs.String("page", "", "the log whose draft is patched")
		ys := fs.String("y", "", "stretches of the page to read again, as TOP-BOTTOM pixels, comma separated")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *reader == "" || *page == "" || *ys == "" {
			return errors.New("lab reread needs -reader NAME -page LOG -y TOP-BOTTOM[,TOP-BOTTOM...]")
		}
		ranges, err := parseRanges(*ys)
		if err != nil {
			return err
		}
		return labReread(l, *reader, *page, ranges, out)
	case "refine":
		fs := flag.NewFlagSet("lab refine", flag.ContinueOnError)
		reader := fs.String("reader", "", "the reader whose drafts get the vendor book applied again (default: every reader)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return labRefine(l, *reader, out)
	case "score":
		fs := flag.NewFlagSet("lab score", flag.ContinueOnError)
		reader := fs.String("reader", "", "score only this reader (default: every reader)")
		page := fs.String("page", "", "score only this log (default: every reference)")
		lined := fs.Bool("lined", false, "score only the logs written on lined paper (reference: {lined: true})")
		misses := fs.Bool("misses", false, "also list the wrong values the reader had not flagged as doubts")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		showMisses, onlyLined = *misses, *lined
		return labScore(l, *reader, *page, out)
	}
	return fmt.Errorf("unknown lab command %q", args[0])
}

// labInit makes the lab's directories and copies each PDF in, makes its page image, and copies in the draft of the
// same name from refDir as a reference draft, marked as read by Claude and not yet reviewed. Nothing already in the
// lab is overwritten, and the originals are only read.
func labInit(l labPaths, refDir string, pdfs []string, out io.Writer) error {
	for _, d := range []string{l.scans, l.pages, l.reference, l.readers, l.reports} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	if len(pdfs) == 0 {
		fmt.Fprintln(out, "lab directories are ready in", l.dir, "(name the PDFs to copy in: scanin lab init FILE.pdf...)")
		return nil
	}
	for _, src := range pdfs {
		name := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
		if !nameRe.MatchString(name) {
			return fmt.Errorf("%s: a log is named like 20261029_log.pdf", src)
		}
		dst := filepath.Join(l.scans, name+".pdf")
		if _, err := os.Stat(dst); err == nil {
			fmt.Fprintf(out, "kept     %s (already in the lab)\n", name)
		} else if err := copyFile(src, dst); err != nil {
			return err
		} else {
			fmt.Fprintf(out, "copied   %s\n", name)
		}
		if _, _, err := Ingest(dst, l.pages); err != nil {
			return err
		}
		refDst := filepath.Join(l.reference, name+".json")
		if _, err := os.Stat(refDst); err == nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(refDir, name+".json"))
		if err != nil {
			fmt.Fprintf(out, "         no draft for %s in %s: it still needs a reference reading\n", name, refDir)
			continue
		}
		var doc obj
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("%s: %w", filepath.Join(refDir, name+".json"), err)
		}
		doc["reference"] = obj{"by": "claude", "reviewed": false}
		if err := writeJSON(refDst, doc); err != nil {
			return err
		}
		fmt.Fprintf(out, "         reference draft for %s copied from %s (read by Claude, not reviewed)\n", name, refDir)
	}
	return nil
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// labServe serves the review page on the reference drafts. The server has no database and no import: it is the
// same page, for correcting the answer key.
func labServe(p paths, l labPaths, args []string, out io.Writer) error {
	addr, open := "127.0.0.1:8098", false
	for _, a := range args {
		if a == "-open" {
			open = true
		} else {
			addr = a
		}
	}
	if _, err := os.Stat(l.reference); err != nil {
		return fmt.Errorf("no lab yet: run scanin lab init first (%w)", err)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	url := "http://" + ln.Addr().String()
	fmt.Fprintln(out, "reader lab (reference drafts, nothing imports) on "+url+"  (lab "+l.dir+")")
	if open {
		if err := openBrowser(url); err != nil {
			fmt.Fprintln(os.Stderr, "could not open a browser ("+err.Error()+"): open "+url+" yourself")
		}
	}
	srv := &Server{Lab: true, Scans: l.scans, Pages: l.pages, Drafts: l.reference, Store: nil, Dev: p.dev, Dir: l.dir, WebDir: sourceWebDir()}
	return http.Serve(ln, srv.Handler())
}

// readerNames lists the reader directories in the lab, sorted.
func readerNames(l labPaths) []string {
	es, _ := os.ReadDir(l.readers)
	var out []string
	for _, e := range es {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// labScore scores each reader's drafts against the reference and prints the table (and keeps it in reports/).
func labScore(l labPaths, only, onlyPage string, out io.Writer) error {
	refs, _ := filepath.Glob(filepath.Join(l.reference, "*.json"))
	if len(refs) == 0 {
		return errors.New("no reference drafts: run scanin lab init first")
	}
	names := readerNames(l)
	if only != "" {
		names = []string{only}
	}
	if len(names) == 0 {
		return errors.New("no readers yet: each one is a directory under " + l.readers)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "reader lab score %s\n", time.Now().Format("2006-01-02 15:04"))
	for _, name := range names {
		reviewed, unreviewed := newScore(), newScore()
		var left []string // references the user set aside: they are not an answer key for readers
		for _, rp := range refs {
			page := strings.TrimSuffix(filepath.Base(rp), ".json")
			if onlyPage != "" && page != onlyPage {
				continue
			}
			ref, err := readJSONObj(rp)
			if err != nil {
				return err
			}
			got, err := readJSONObj(filepath.Join(l.readers, name, "drafts", page+".json"))
			if err != nil {
				continue // this reader has not read this log
			}
			if r, _ := ref["reference"].(obj); r != nil {
				if why, _ := r["exclude_from_score"].(string); why != "" {
					left = append(left, page+": "+why)
					continue
				}
			}
			if r, _ := ref["reference"].(obj); onlyLined && (r == nil || r["lined"] != true) {
				continue
			}
			sc := unreviewed
			if r, _ := ref["reference"].(obj); r != nil && r["reviewed"] == true {
				sc = reviewed
			}
			sc.page = page
			sc.add(rowsOf(ref), rowsOf(got))
			sc.pages++
		}
		fmt.Fprintf(&b, "\nreader %s\n", name)
		for _, l := range left {
			fmt.Fprintln(&b, "  left out, "+l)
		}
		if reviewed.pages+unreviewed.pages == 0 {
			fmt.Fprintln(&b, "  has not read any reference log")
			continue
		}
		reviewed.write(&b, "against reviewed references")
		if showMisses {
			for _, m := range reviewed.misses {
				fmt.Fprintln(&b, "      not flagged: "+m)
			}
		}
		unreviewed.write(&b, "against UNREVIEWED references (read by Claude: not independent evidence)")

	}
	fmt.Fprint(out, b.String())
	if err := os.MkdirAll(l.reports, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(l.reports, "score-"+time.Now().Format("20060102-150405")+".txt"), []byte(b.String()), 0o644)
}

// showMisses and onlyLined are set by lab score -misses and -lined.
var showMisses, onlyLined bool

func readJSONObj(path string) (obj, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var o obj
	if err := json.Unmarshal(raw, &o); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	renameActions(o)
	return o, nil
}

func rowsOf(doc obj) []obj {
	var out []obj
	rs, _ := doc["rows"].([]any)
	for _, r := range rs {
		if m, ok := r.(obj); ok {
			out = append(out, m)
		}
	}
	return out
}

// labRefine applies the vendor book again to the drafts a reader already made (no model is run: the vendor as written
// is kept in each row's raw values).
func labRefine(l labPaths, only string, out io.Writer) error {
	book, err := loadVendorBook(vendorBookPath(l))
	if err != nil {
		return err
	}
	names := readerNames(l)
	if only != "" {
		names = []string{only}
	}
	for _, name := range names {
		drafts, _ := filepath.Glob(filepath.Join(l.readers, name, "drafts", "*.json"))
		for _, f := range drafts {
			doc, err := readJSONObj(f)
			if err != nil {
				return err
			}
			refineDraft(doc, book)
			if err := writeJSON(f, doc); err != nil {
				return err
			}
		}
		fmt.Fprintf(out, "%s: %d draft(s) refined\n", name, len(drafts))
	}
	return nil
}
