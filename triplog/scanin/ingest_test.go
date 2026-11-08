package main

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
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
