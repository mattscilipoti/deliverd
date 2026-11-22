// Ingest: pulls the scanned page image out of a scanner PDF (one Flate-compressed grayscale image per
// page) and writes it as a PNG, plus a small JSON record with the source name and SHA-256 so a page is
// never imported twice.

package main

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// PageImage is one decoded image: raw rows of packed gray samples, each row padded to a whole byte.
type PageImage struct {
	Width, Height, Bits int
	Rows                []byte
}

var (
	imageObj = regexp.MustCompile(`(?s)<<([^>]*?/Subtype\s*/Image[^>]*?)>>\s*stream\r?\n`)
	dictInt  = func(key string) *regexp.Regexp { return regexp.MustCompile(`/` + key + `\s+(\d+)`) }
)

// ExtractImages returns every image in a PDF whose stream is Flate-compressed DeviceGray.
func ExtractImages(pdf []byte) ([]PageImage, error) {
	var out []PageImage
	for _, m := range imageObj.FindAllSubmatchIndex(pdf, -1) {
		dict := string(pdf[m[2]:m[3]])
		if !strings.Contains(dict, "/DeviceGray") || !strings.Contains(dict, "/FlateDecode") {
			return nil, errors.New("unsupported image encoding (want Flate DeviceGray)")
		}
		get := func(k string) (int, error) {
			s := dictInt(k).FindStringSubmatch(dict)
			if s == nil {
				return 0, fmt.Errorf("image has no /%s", k)
			}
			return strconv.Atoi(s[1])
		}
		w, err1 := get("Width")
		h, err2 := get("Height")
		bits, err3 := get("BitsPerComponent")
		n, err4 := get("Length")
		if err := errors.Join(err1, err2, err3, err4); err != nil {
			return nil, err
		}
		start := m[1]
		if start+n > len(pdf) {
			return nil, errors.New("image stream runs past end of file")
		}
		zr, err := zlib.NewReader(bytes.NewReader(pdf[start : start+n]))
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(zr)
		if err != nil {
			return nil, err
		}
		if want := (w*bits + 7) / 8 * h; len(raw) != want {
			return nil, fmt.Errorf("image data is %d bytes, want %d", len(raw), want)
		}
		out = append(out, PageImage{w, h, bits, raw})
	}
	if len(out) == 0 {
		return nil, errors.New("no images found")
	}
	return out, nil
}

// PNG encodes the image as a grayscale PNG (1, 2, 4 or 8 bits, which PNG supports natively).
func (p PageImage) PNG() []byte {
	rb := (p.Width*p.Bits + 7) / 8
	var idat bytes.Buffer
	zw := zlib.NewWriter(&idat)
	for y := 0; y < p.Height; y++ {
		zw.Write([]byte{0}) // filter: none
		zw.Write(p.Rows[y*rb : (y+1)*rb])
	}
	zw.Close()
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	chunk := func(t string, data []byte) {
		binary.Write(&b, binary.BigEndian, uint32(len(data)))
		body := append([]byte(t), data...)
		b.Write(body)
		binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(body))
	}
	var ihdr bytes.Buffer
	binary.Write(&ihdr, binary.BigEndian, uint32(p.Width))
	binary.Write(&ihdr, binary.BigEndian, uint32(p.Height))
	ihdr.Write([]byte{byte(p.Bits), 0, 0, 0, 0}) // gray, deflate, no filter, no interlace
	chunk("IHDR", ihdr.Bytes())
	chunk("IDAT", idat.Bytes())
	chunk("IEND", nil)
	return b.Bytes()
}

// stack joins the pages of one log into a single tall image, first page on top, so one log is one image whatever
// its length and every position on it is a single y. It also returns where the second and later pages begin.
// The pages must have the same width and depth (one scanner, one setting): it refuses rather than stretch or pad
// a page, because a stretched scan is not the original.
func stack(imgs []PageImage) (PageImage, []int, error) {
	if len(imgs) == 1 {
		return imgs[0], nil, nil
	}
	out := PageImage{Width: imgs[0].Width, Bits: imgs[0].Bits}
	var breaks []int
	for i, im := range imgs {
		if im.Width != out.Width || im.Bits != out.Bits {
			return PageImage{}, nil, fmt.Errorf("page %d is %d px wide at %d bits, page 1 is %d px at %d bits: scan all the pages the same way",
				i+1, im.Width, im.Bits, out.Width, out.Bits)
		}
		if i > 0 {
			breaks = append(breaks, out.Height)
		}
		out.Height += im.Height
		out.Rows = append(out.Rows, im.Rows...)
	}
	return out, breaks, nil
}

// PageMeta is written beside each page image.
type PageMeta struct {
	Name   string `json:"name"`   // file stem, e.g. 20261029_log
	Source string `json:"source"` // original PDF path
	SHA256 string `json:"sha256"` // of the PDF, to refuse a second import of the same scan
	Width  int    `json:"width"`
	Height int    `json:"height"`
	// Pages and Breaks are set only for a log of more than one page: the pages are stacked into the one image,
	// first page at the top, and Breaks are the y (pixels from the top) where the second page, the third and so on
	// begin. Everything read from the image, a row's y included, is a position in the stacked image.
	Pages  int   `json:"pages,omitempty"`
	Breaks []int `json:"breaks,omitempty"`
}

// Ingest converts one PDF (one log, of one page or several) into <dir>/<stem>.png and <stem>.json, and returns the meta. A PDF whose
// hash is already present under dir is skipped (second result false).
func Ingest(pdfPath, dir string) (PageMeta, bool, error) {
	data, err := os.ReadFile(pdfPath)
	if err != nil {
		return PageMeta{}, false, err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	metas, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, mp := range metas {
		var old PageMeta
		if raw, err := os.ReadFile(mp); err == nil && json.Unmarshal(raw, &old) == nil && old.SHA256 == hash {
			return old, false, nil
		}
	}
	stem := strings.TrimSuffix(filepath.Base(pdfPath), filepath.Ext(pdfPath))
	if _, err := os.Stat(filepath.Join(dir, stem+".json")); err == nil {
		return PageMeta{}, false, fmt.Errorf("%s: a different scan is already ingested as %q; rename this file", pdfPath, stem)
	}
	imgs, err := ExtractImages(data)
	if err != nil {
		return PageMeta{}, false, fmt.Errorf("%s: %w", pdfPath, err)
	}
	img, breaks, err := stack(imgs)
	if err != nil {
		return PageMeta{}, false, fmt.Errorf("%s: %w", pdfPath, err)
	}
	meta := PageMeta{Name: stem, Source: pdfPath, SHA256: hash, Width: img.Width, Height: img.Height}
	if len(imgs) > 1 {
		meta.Pages, meta.Breaks = len(imgs), breaks
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return meta, false, err
	}
	if err := os.WriteFile(filepath.Join(dir, stem+".png"), img.PNG(), 0o644); err != nil {
		return meta, false, err
	}
	mj, _ := json.MarshalIndent(meta, "", "  ")
	return meta, true, os.WriteFile(filepath.Join(dir, stem+".json"), mj, 0o644)
}
