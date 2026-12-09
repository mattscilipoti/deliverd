package main

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakePDF builds a minimal PDF holding one 2-bit gray image.
func fakePDF(w, h int, rows []byte) []byte {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	zw.Write(rows)
	zw.Close()
	return []byte(fmt.Sprintf("%%PDF-1.4\n1 0 obj\n<<\n/Type /XObject\n/Subtype /Image\n/Width %d\n/Height %d\n/ColorSpace /DeviceGray\n/BitsPerComponent 2\n/Length %d\n/Filter /FlateDecode\n>>\nstream\n%s\nendstream\nendobj\n%%%%EOF", w, h, z.Len(), z.Bytes()))
}

func TestExtractAndPNG(t *testing.T) {
	rows := []byte{0xE4, 0x1B} // 4 pixels per byte at 2 bits: w=4, h=2
	imgs, err := ExtractImages(fakePDF(4, 2, rows))
	if err != nil || len(imgs) != 1 {
		t.Fatalf("ExtractImages: %v, %d images", err, len(imgs))
	}
	if imgs[0].Width != 4 || imgs[0].Height != 2 || !bytes.Equal(imgs[0].Rows, rows) {
		t.Fatalf("decoded %+v", imgs[0])
	}
	im, err := png.Decode(bytes.NewReader(imgs[0].PNG()))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	if b := im.Bounds(); b.Dx() != 4 || b.Dy() != 2 {
		t.Fatalf("png size %v", b)
	}
}

func TestExtractErrors(t *testing.T) {
	for name, pdf := range map[string][]byte{
		"no image": []byte("%PDF-1.4\n%%EOF"),
		"short":    fakePDF(4, 2, []byte{1}),
	} {
		if _, err := ExtractImages(pdf); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestIngestSkipsDuplicate(t *testing.T) {
	dir := t.TempDir()
	pdf := filepath.Join(dir, "20261029_log.pdf")
	os.WriteFile(pdf, fakePDF(4, 2, []byte{0xE4, 0x1B}), 0o644)
	out := filepath.Join(dir, "pages")
	if _, added, err := Ingest(pdf, out); err != nil || !added {
		t.Fatalf("first ingest: added=%v err=%v", added, err)
	}
	copyPath := filepath.Join(dir, "copy.pdf")
	os.WriteFile(copyPath, fakePDF(4, 2, []byte{0xE4, 0x1B}), 0o644)
	if m, added, err := Ingest(copyPath, out); err != nil || added || m.Name != "20261029_log" {
		t.Fatalf("second ingest: %+v added=%v err=%v", m, added, err)
	}
}

func TestIngestRefusesNameCollision(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "pages")
	pdf := filepath.Join(dir, "a_log.pdf")
	os.WriteFile(pdf, fakePDF(4, 2, []byte{0xE4, 0x1B}), 0o644)
	if _, _, err := Ingest(pdf, out); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(pdf, fakePDF(4, 2, []byte{0x00, 0xFF}), 0o644) // same name, different scan
	if _, added, err := Ingest(pdf, out); err == nil || added {
		t.Fatalf("want a name collision error, got added=%v err=%v", added, err)
	}
}

// twoPagePDF is two of fakePDF's images in one file (4 px wide, 2 bits, one row each page).
func twoPagePDF(w1, w2 int) []byte {
	a, b := fakePDF(w1, 1, make([]byte, (w1*2+7)/8)), fakePDF(w2, 1, make([]byte, (w2*2+7)/8))
	i := bytes.Index(b, []byte("1 0 obj"))
	return append(a[:bytes.Index(a, []byte("%%EOF"))], b[i:]...)
}

func TestALogOfSeveralPagesIsStackedIntoOneImageWithTheBreaksRecorded(t *testing.T) {
	dir := t.TempDir()
	pdf := filepath.Join(dir, "20261027_log.pdf")
	os.WriteFile(pdf, twoPagePDF(4, 4), 0o644)
	out := filepath.Join(dir, "pages")
	m, added, err := Ingest(pdf, out)
	if err != nil || !added {
		t.Fatalf("ingest: added=%v err=%v", added, err)
	}
	if m.Pages != 2 || len(m.Breaks) != 1 || m.Breaks[0] != 1 || m.Height != 2 || m.Width != 4 {
		t.Errorf("meta = %+v: want 2 pages stacked 4x2, the second beginning at y=1", m)
	}
	f, _ := os.Open(filepath.Join(out, "20261027_log.png"))
	defer f.Close()
	if im, err := png.Decode(f); err != nil || im.Bounds().Dy() != 2 {
		t.Errorf("png: %v, want a 2-row image", err)
	}
	// a one-page log is as before: no page fields
	one := filepath.Join(dir, "20261028_log.pdf")
	os.WriteFile(one, fakePDF(4, 2, []byte{0xE4, 0x1B}), 0o644)
	if m, _, err := Ingest(one, out); err != nil || m.Pages != 0 || m.Breaks != nil {
		t.Errorf("one page: %+v %v", m, err)
	}
}

func TestPagesScannedAtDifferentSizesAreRefusedNotStretched(t *testing.T) {
	dir := t.TempDir()
	pdf := filepath.Join(dir, "20261027_log.pdf")
	os.WriteFile(pdf, twoPagePDF(4, 8), 0o644)
	if _, _, err := Ingest(pdf, filepath.Join(dir, "pages")); err == nil || !strings.Contains(err.Error(), "scan all the pages the same way") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pages", "20261027_log.png")); err == nil {
		t.Error("a refused log must write nothing")
	}
}
