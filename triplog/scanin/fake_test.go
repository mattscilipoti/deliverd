// Tests for the fake data: the pages must decode as real scans and the drafts must work with the rest of scanin.

package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFakePagesAreDecodableScansWithInkOnThem(t *testing.T) {
	day := fakeDays()[0]
	pdf, ys := day.render(1)
	imgs, err := ExtractImages(pdf)
	if err != nil || len(imgs) != 1 || imgs[0].Width != pageW || imgs[0].Height != pageH || imgs[0].Bits != 2 {
		t.Fatalf("extract: %v, %d images; want one 2550x3510 2-bit page", err, len(imgs))
	}
	if _, err := png.Decode(bytes.NewReader(imgs[0].PNG())); err != nil {
		t.Fatalf("the page does not make a PNG: %v", err)
	}
	ink := 0
	for _, b := range imgs[0].Rows {
		if b != 0xFF { // 0xFF is four white samples
			ink++
		}
	}
	if ink < 2000 {
		t.Errorf("only %d bytes carry ink; the page looks blank", ink)
	}
	if len(ys) != len(day.rows)+1 {
		t.Errorf("%d row positions for %d rows and a start line", len(ys), len(day.rows))
	}
}

func TestFakeRenderingIsDeterministic(t *testing.T) {
	a, _ := fakeDays()[0].render(7)
	b, _ := fakeDays()[0].render(7)
	if !bytes.Equal(a, b) {
		t.Error("the same day rendered twice gave different bytes")
	}
}

func devPaths(t *testing.T) paths {
	t.Helper()
	p, err := resolvePaths(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSeedWritesPagesAndDraftsAndLeavesWhatIsAlreadyThere(t *testing.T) {
	p := devPaths(t)
	var out bytes.Buffer
	if err := runSeed(p, &out); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"20260105_log.pdf", "20260106_log.pdf"} {
		if _, err := os.Stat(filepath.Join(p.scans, f)); err != nil {
			t.Errorf("no %s: %v", f, err)
		}
	}
	for _, f := range []string{"20260105_log.json", "20260106_log.json"} {
		if _, err := os.Stat(filepath.Join(p.drafts, f)); err != nil {
			t.Errorf("no %s: %v", f, err)
		}
	}
	// a draft the reviewer has already worked on is never overwritten
	draft := filepath.Join(p.drafts, "20260105_log.json")
	if err := os.WriteFile(draft, []byte(`{"mine":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runSeed(p, &out); err != nil || !strings.Contains(out.String(), "already there") {
		t.Fatalf("second seed: %v\n%s", err, out.String())
	}
	if got, _ := os.ReadFile(draft); string(got) != `{"mine":true}` {
		t.Errorf("seed overwrote a draft: %s", got)
	}
}

func TestSeedRefusesToRunOnRealData(t *testing.T) {
	p, _ := resolvePaths(t.TempDir(), false)
	if err := runSeed(p, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "development") {
		t.Errorf("seed on real data: %v", err)
	}
	if _, err := os.Stat(p.scans); err == nil {
		t.Error("a refused seed created the scans folder")
	}
}

// The seeded drafts must work with scanin's own logic: checks are generated from the doubts and flags, rows
// are placed on the page in order, and the trouble that was drawn is the trouble that was recorded.
func TestSeededDraftsCarryTheTroubleThatWasDrawn(t *testing.T) {
	p := devPaths(t)
	if err := runSeed(p, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, name := range []string{"20260105_log", "20260106_log"} {
		raw, err := os.ReadFile(filepath.Join(p.drafts, name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var doc obj
		if err := jsonUnmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		EnsureChecks(doc)
		rows, _ := doc["rows"].([]any)
		last := 0.0
		for i, r := range rows {
			m := r.(obj)
			y, _ := m["y"].(float64)
			if y <= last || y > pageH {
				t.Errorf("%s row %d: y %v is not below the row above (%v) and on the page", name, i+1, y, last)
			}
			last = y
		}
		for _, c := range doc["checks"].([]any) {
			kinds[str(c.(obj), "kind")] = true
		}
	}
	for _, want := range []string{"doubt", "x", "toll", "time_missing", "odometer_missing"} {
		if !kinds[want] {
			t.Errorf("no %q check came from the fake pages; got %v", want, kinds)
		}
	}
}

func TestSeededScansIngestAndRegisterLikeRealOnes(t *testing.T) {
	p := devPaths(t)
	oldP, oldE := P, evidence
	P = p
	if err := runSeed(p, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var err error
	if evidence, err = openForTest(p.db); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { evidence.Close(); P, evidence = oldP, oldE })
	if !ingestAll(globScans()) {
		t.Fatal("the fake scans did not ingest")
	}
	if docs, _ := evidence.Documents(); len(docs) != 2 {
		t.Errorf("%d documents registered, want 2", len(docs))
	}
}
