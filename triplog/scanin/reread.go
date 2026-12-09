// reread.go: lab reread, which reads only some stretches of one page again (a line the first reading cut in half, or
// made a table from) and puts what comes back in place of the rows that were there. The rest of the draft is kept.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type yRange struct{ top, bottom int }

// parseRanges reads "2083-2129,295-375" into ranges.
func parseRanges(s string) ([]yRange, error) {
	var out []yRange
	for _, part := range strings.Split(s, ",") {
		var a, b int
		if _, err := fmt.Sscanf(strings.TrimSpace(part), "%d-%d", &a, &b); err != nil || a >= b || a < 0 {
			return nil, fmt.Errorf("%q: a range is TOP-BOTTOM in page pixels", part)
		}
		out = append(out, yRange{a, b})
	}
	return out, nil
}

// labReread reads each range of the page as one line, and replaces the draft's rows whose y falls in it. When the
// new reading comes back with nothing usable the old rows stay, and the log says so.
func labReread(l labPaths, name, page string, ranges []yRange, out io.Writer) error {
	c, err := loadReader(l, name)
	if err != nil {
		return err
	}
	draftPath := filepath.Join(l.readers, name, "drafts", page+".json")
	doc, err := readJSONObj(draftPath)
	if err != nil {
		return fmt.Errorf("%s has no draft from reader %s to patch: %w", page, name, err)
	}
	f, err := os.Open(filepath.Join(l.pages, page+".png"))
	if err != nil {
		return err
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		return err
	}
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return errors.New("cannot cut this image")
	}
	book, err := loadVendorBook(vendorBookPath(l))
	if err != nil {
		return err
	}
	logf, err := os.OpenFile(filepath.Join(l.readers, name, "run.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer logf.Close()
	say := func(s string) {
		line := time.Now().Format("2006-01-02 15:04:05") + " " + page + " reread " + s
		fmt.Fprintln(out, line)
		fmt.Fprintln(logf, line)
	}
	pr := prompts[c.Prompt]
	b := img.Bounds()
	rows, _ := doc["rows"].([]any)
	for _, rg := range ranges {
		part := sub.SubImage(image.Rect(b.Min.X, b.Min.Y+rg.top, b.Max.X, b.Min.Y+rg.bottom))
		var buf bytes.Buffer
		if err := png.Encode(&buf, part); err != nil {
			return err
		}
		reply, err := ollamaChat(c.Host, c.Model, pr.text, buf.Bytes(), time.Duration(c.TimeoutSec)*time.Second, c.Options, !pr.ocr)
		if err != nil {
			return err
		}
		reply = strings.ReplaceAll(reply, "\n", " ")
		got, err := parseReply(reply)
		if err != nil {
			say(fmt.Sprintf("y %d-%d: not an entry (%v), old rows kept", rg.top, rg.bottom, err))
			continue
		}
		got = withoutInvented(got, func(m string) { say(fmt.Sprintf("y %d-%d: %s", rg.top, rg.bottom, m)) })
		if len(got) == 0 {
			say(fmt.Sprintf("y %d-%d: nothing usable, old rows kept", rg.top, rg.bottom))
			continue
		}
		var add []pageRow
		for _, r := range got {
			add = append(add, pageRow{r, rg.top + int(r.Y*float64(rg.bottom-rg.top))})
		}
		var keep []any
		replaced := 0
		for _, r := range rows {
			if row, ok := r.(obj); ok {
				if y := int(yOf(row)); y >= rg.top && y <= rg.bottom {
					replaced++
					continue
				}
			}
			keep = append(keep, r)
		}
		for _, r := range draftRowsFrom(add, 0) {
			keep = append(keep, r)
		}
		rows = keep
		say(fmt.Sprintf("y %d-%d: %d row(s) replaced by %d", rg.top, rg.bottom, replaced, len(got)))
	}
	sort.SliceStable(rows, func(i, j int) bool { return yOf(rows[i]) < yOf(rows[j]) })
	doc["rows"] = rows
	refineDraft(doc, book)
	return writeJSON(draftPath, doc)
}

func yOf(r any) float64 {
	switch m := r.(type) {
	case obj:
		switch y := m["y"].(type) {
		case float64:
			return y
		case int:
			return float64(y)
		}
	}
	return 0
}
