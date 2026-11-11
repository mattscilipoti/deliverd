// Fake data for development: synthetic scanned pages (drawn with a bitmap font and jittered so they look
// hand-made) and the transcriptions of them, so scanin can be tried without any real handwriting or
// personal data. The pages carry the same kinds of trouble as real ones: a smudged time, a struck-out
// time, a missing odometer, a missing time, an X, a toll note, a long gap. Everything is deterministic.

package main

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

const (
	pageW, pageH = 2550, 3510 // 8.5 x 11.7 in at 300 dpi, like the real scans
	glyphScale   = 4          // the 7x13 bitmap font drawn four times larger
)

// fakeRow is one line of a fake page: what is written, and what a careful reader makes of it.
type fakeRow struct {
	// as written
	time, odo, typ, carrier, vendor, pay, note string
	struck                                     string // a time that was written and struck out; time is its replacement
	smudge                                     bool   // a smudge over the time
	// as read
	action, carrierName, vendorName string
	odometer                        int // the full reading; 0 when none was written
	payCents, expenseCents          int
	expenseKind                     string
	conf                            int
	doubt                           []string
	doubtNote                       string
	flags                           []string
}

// fakeDay is one page.
type fakeDay struct {
	date     string // 2026-01-05
	written  string // the date as written at the top, 1/5/26
	startOdo int
	startAt  string
	endAt    string
	endOdo   int
	rows     []fakeRow // after the start line
}

// row builds a plain row; the optional modifiers below add the trouble.
func row(time string, odo int, typ, carrier, vendor, pay string) fakeRow {
	r := fakeRow{time: time, typ: typ, carrier: carrier, vendor: vendor, pay: pay, odometer: odo, conf: 90}
	if odo > 0 {
		r.odo = fmt.Sprintf("%03d", odo%1000)
	}
	r.action = map[string]string{"P": "pickup", "D": "deliver", "B": "break", "G": "gas", "H": "home"}[typ]
	r.carrierName = map[string]string{"R": "roadie", "DD": "doordash"}[carrier]
	r.vendorName = vendor
	if pay != "" {
		f, _ := strconv.ParseFloat(pay, 64)
		r.payCents = int(f*100 + 0.5)
	}
	return r
}

func (r fakeRow) noteIs(written string, expenseCents int, kind string) fakeRow {
	r.note, r.expenseCents, r.expenseKind = written, expenseCents, kind
	if kind == "toll" {
		r.flags = append(r.flags, "toll")
		r.conf = 85
	}
	return r
}

func (r fakeRow) smudged(readAs string) fakeRow {
	r.smudge, r.time, r.conf = true, readAs, 50
	r.doubt, r.doubtNote = []string{"time"}, "the minutes are smudged: read as "+readAs
	return r
}

func (r fakeRow) struckOut(old string) fakeRow {
	r.struck, r.conf = old, 68
	r.doubt, r.doubtNote = []string{"time"}, "a time struck out ("+old+") and written again"
	return r
}

func (r fakeRow) noOdometer() fakeRow {
	r.odo, r.odometer, r.conf = "", 0, 62
	r.flags = append(r.flags, "odometer_missing")
	r.doubt, r.doubtNote = []string{"odometer"}, "no odometer written"
	return r
}

func (r fakeRow) noTime() fakeRow {
	r.time, r.conf = "", 55
	r.flags = append(r.flags, "time_missing")
	r.doubt, r.doubtNote = []string{"time"}, "no time written"
	return r
}

func (r fakeRow) cancelled(why string) fakeRow {
	r.action, r.conf, r.note = "", 45, why
	r.flags = append(r.flags, "x", "needs_review")
	r.doubt, r.doubtNote = []string{"action"}, "an X: a cancellation, or something else?"
	return r
}

// fakeDays are the pages `scanin seed` makes.
func fakeDays() []fakeDay {
	return []fakeDay{
		{date: "2026-01-05", written: "1/5/26", startOdo: 100000, startAt: "09:05", endAt: "17:50", endOdo: 100120, rows: []fakeRow{
			row("09:40", 100012, "P", "R", "Corner Deli", "18.40"),
			row("10:05", 100018, "D", "", "", ""),
			row("10:30", 100024, "P", "DD", "Pizza Place", "9.25"),
			row("10:52", 100031, "D", "", "", ""),
			row("12:40", 100058, "P", "R", "Hardware Co", "44.10").noteIs("TOLL 2.50", 250, "toll"),
			row("13:20", 100071, "D", "", "Hardware", ""),
			row("13:35", 100074, "X", "", "Pharmacy", "").cancelled("closed"),
			row("14:10", 100074, "B", "", "", "").noteIs("NAP", 0, ""),
			row("16:30", 100090, "P", "DD", "Bookshop", "12.00").smudged("16:30"),
			row("17:05", 100099, "D", "", "", ""),
			row("17:50", 100120, "H", "", "Home", ""),
		}},
		{date: "2026-01-06", written: "1/6/26", startOdo: 100131, startAt: "11:30", endAt: "15:45", endOdo: 100200, rows: []fakeRow{
			row("11:55", 100136, "P", "R", "Corner Deli", "15.75"),
			row("12:20", 100141, "D", "", "", ""),
			row("12:35", 100145, "P", "R", "Pharmacy", "22.30").struckOut("12:25"),
			row("13:10", 100158, "D", "", "", ""),
			row("13:11", 0, "P", "DD", "Pizza Place", "8.50").noOdometer(),
			row("13:40", 100163, "D", "", "", ""),
			row("", 100170, "D", "", "", "").noTime(),
			row("15:45", 100200, "H", "", "Home", ""),
		}},
	}
}

// ---- drawing ----

// canvas is a gray page and a pencil: text is drawn glyph by glyph, a little crooked and unevenly dark.
type canvas struct {
	img *image.Gray
	rng *rand.Rand
}

func newCanvas(seed int64) *canvas {
	img := image.NewGray(image.Rect(0, 0, pageW, pageH))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	return &canvas{img: img, rng: rand.New(rand.NewSource(seed))}
}

// text draws s with its top-left at (x, y) and returns the x where it ended.
func (c *canvas) text(x, y int, s string) int {
	for _, r := range s {
		mask := image.NewGray(image.Rect(0, 0, 7, 13))
		for i := range mask.Pix {
			mask.Pix[i] = 255
		}
		d := font.Drawer{Dst: mask, Src: image.Black, Face: basicfont.Face7x13, Dot: fixed.P(0, 11)}
		d.DrawString(string(r))
		jx, jy := c.rng.Intn(7)-3, c.rng.Intn(9)-4 // the hand wanders
		ink := uint8(25 + c.rng.Intn(60))
		for my := 0; my < 13; my++ {
			for mx := 0; mx < 7; mx++ {
				if mask.GrayAt(mx, my).Y > 128 {
					continue
				}
				for dy := 0; dy < glyphScale; dy++ {
					for dx := 0; dx < glyphScale; dx++ {
						if c.rng.Intn(14) == 0 {
							continue // the pencil skips
						}
						c.set(x+jx+mx*glyphScale+dx, y+jy+my*glyphScale+dy, ink)
					}
				}
			}
		}
		x += 7*glyphScale + c.rng.Intn(5) - 1
	}
	return x
}

func (c *canvas) set(x, y int, v uint8) {
	if image.Pt(x, y).In(c.img.Rect) && v < c.img.GrayAt(x, y).Y {
		c.img.SetGray(x, y, color.Gray{Y: v})
	}
}

// strike draws a line through the text that was drawn from x0 to x1.
func (c *canvas) strike(x0, x1, y int) {
	for x := x0; x < x1; x++ {
		for t := 0; t < 4; t++ {
			c.set(x, y+t+int(c.rng.Intn(3)), 40)
		}
	}
}

// smudge rubs a gray patch over a region.
func (c *canvas) smudge(x0, y0, w, h int) {
	for y := y0; y < y0+h; y++ {
		for x := x0; x < x0+w; x++ {
			dx, dy := float64(x-x0-w/2)/float64(w/2), float64(y-y0-h/2)/float64(h/2)
			if dx*dx+dy*dy < 1 {
				c.set(x, y, uint8(95+c.rng.Intn(50)))
			}
		}
	}
}

// pack2 turns the page into 2-bit gray samples, rows padded to whole bytes, as the scanner PDFs have them.
func (c *canvas) pack2() []byte {
	rb := (pageW*2 + 7) / 8
	out := make([]byte, rb*pageH)
	for y := 0; y < pageH; y++ {
		for x := 0; x < pageW; x++ {
			level := c.img.GrayAt(x, y).Y >> 6
			out[y*rb+x/4] |= level << (6 - 2*uint(x%4))
		}
	}
	return out
}

// pdfFromGray2 wraps 2-bit gray samples in a one-page PDF the way a scanner does: one Flate-compressed
// DeviceGray image filling the page.
func pdfFromGray2(w, h int, samples []byte) []byte {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	zw.Write(samples)
	zw.Close()
	var b bytes.Buffer
	offsets := make([]int, 6)
	obj := func(n int, body string, stream []byte) {
		offsets[n] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s", n, body)
		if stream != nil {
			b.WriteString("\nstream\n")
			b.Write(stream)
			b.WriteString("\nendstream")
		}
		b.WriteString("\nendobj\n")
	}
	b.WriteString("%PDF-1.4\n")
	obj(1, "<< /Type /Catalog /Pages 2 0 R >>", nil)
	obj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", nil)
	obj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 842.4] /Resources << /XObject << /Im0 4 0 R >> >> /Contents 5 0 R >>", nil)
	obj(4, fmt.Sprintf("<<\n/Type /XObject\n/Subtype /Image\n/Width %d\n/Height %d\n/ColorSpace /DeviceGray\n/BitsPerComponent 2\n/Length %d\n/Filter /FlateDecode\n>>", w, h, z.Len()), z.Bytes())
	content := []byte("q 612 0 0 842.4 0 0 cm /Im0 Do Q")
	obj(5, fmt.Sprintf("<< /Length %d >>", len(content)), content)
	xref := b.Len()
	b.WriteString("xref\n0 6\n0000000000 65535 f \n")
	for n := 1; n <= 5; n++ {
		fmt.Fprintf(&b, "%010d 00000 n \n", offsets[n])
	}
	fmt.Fprintf(&b, "trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref)
	return b.Bytes()
}

// columns of the page, in pixels from the left
const (
	colTime, colOdo, colType, colCarrier, colVendor, colPay, colNote = 70, 430, 800, 960, 1180, 1900, 2100
	firstRowY, rowStep                                               = 400, 170
)

// render draws a day's page and returns the PDF and each row's vertical centre (the start line first).
func (d fakeDay) render(seed int64) ([]byte, []int) {
	c := newCanvas(seed)
	c.text(colTime, 110, d.written)
	ys := []int{}
	line := func(i int, f func(y int)) {
		y := firstRowY + i*rowStep + c.rng.Intn(30) - 15
		ys = append(ys, y+26) // the centre of a glyph row
		f(y)
	}
	line(0, func(y int) { // the start line: time, the full odometer, S, Home
		c.text(colTime, y, d.startAt)
		c.text(colOdo, y, strconv.Itoa(d.startOdo))
		c.text(colType, y, "S")
		c.text(colCarrier+220, y, "Home")
	})
	for i, r := range d.rows {
		line(i+1, func(y int) {
			if r.struck != "" {
				end := c.text(colTime, y, r.struck)
				c.strike(colTime, end, y+22)
				c.text(colTime+30, y+34, r.time)
			} else if r.time != "" {
				end := c.text(colTime, y, r.time)
				if r.smudge {
					c.smudge(end-80, y-6, 110, 70)
				}
			}
			c.text(colOdo, y, r.odo)
			c.text(colType, y, r.typ)
			c.text(colCarrier, y, r.carrier)
			c.text(colVendor, y, r.vendor)
			c.text(colPay, y, r.pay)
			c.text(colNote, y, r.note)
		})
	}
	return pdfFromGray2(pageW, pageH, c.pack2()), ys
}

// draft is the transcription of the page, in the shape the review page and the export read.
func (d fakeDay) draft(page string, ys []int) map[string]any {
	rows := []any{map[string]any{"id": "r1", "y": ys[0], "raw": map[string]any{"time": d.startAt, "odo": strconv.Itoa(d.startOdo), "type": "S", "vendor": "Home"},
		"time": d.startAt, "odometer": d.startOdo, "action": nil, "note": "session start", "flags": []string{"session_start"}, "confidence": 92}}
	for i, r := range d.rows {
		raw := map[string]any{}
		for k, v := range map[string]string{"time": r.time, "odo": r.odo, "type": r.typ, "carrier": r.carrier, "vendor": r.vendor, "pay": r.pay, "extra": r.note} {
			if v != "" {
				raw[k] = v
			}
		}
		if r.struck != "" {
			raw["time"] = r.struck + " struck, " + r.time
		}
		m := map[string]any{"id": fmt.Sprintf("r%d", i+2), "y": ys[i+1], "raw": raw, "confidence": r.conf}
		set := func(k string, v any) { m[k] = v }
		if r.time != "" {
			set("time", r.time)
		} else {
			set("time", nil)
		}
		if r.odometer > 0 {
			set("odometer", r.odometer)
		} else {
			set("odometer", nil)
		}
		if r.action != "" {
			set("action", r.action)
		} else {
			set("action", nil)
		}
		if r.carrierName != "" {
			set("carrier", r.carrierName)
		}
		if r.vendorName != "" && r.action != "home" {
			set("vendor", r.vendorName)
		}
		if r.payCents > 0 {
			set("pay_cents", r.payCents)
		}
		if r.expenseCents > 0 {
			set("expense_cents", r.expenseCents)
			set("expense_kind", r.expenseKind)
			set("note", strings.ToLower(r.note[:1])+r.note[1:])
		} else if r.note != "" {
			set("note", strings.ToLower(r.note))
		}
		if len(r.flags) > 0 {
			set("flags", r.flags)
		}
		if len(r.doubt) > 0 {
			set("doubt", r.doubt)
			set("doubt_note", r.doubtNote)
		}
		rows = append(rows, m)
	}
	return map[string]any{"page": page, "status": "draft", "transcriber": "fake data (scanin seed)", "date": d.date,
		"header_note": "Fake page for development: columns are time, odometer (last 3 digits), type, carrier, vendor, pay, notes.",
		"session":     map[string]any{"started_at": d.startAt, "start_odometer": d.startOdo, "ended_at": d.endAt, "end_odometer": d.endOdo},
		"rows":        rows}
}

// runSeed writes the fake pages into scansDir and their drafts into draftsDir, skipping any that exist. It
// only runs on development data: the fake pages must never land among real scans.
func runSeed(p paths, out io.Writer) error {
	if !p.dev {
		return fmt.Errorf("seed makes fake data, so it only runs on development data (not with -prod or a release build)")
	}
	for _, d := range fakeDays() {
		page := strings.ReplaceAll(d.date, "-", "") + "_log"
		pdfPath, draftPath := filepath.Join(p.scans, page+".pdf"), filepath.Join(p.drafts, page+".json")
		if _, err := os.Stat(pdfPath); err == nil {
			fmt.Fprintf(out, "already there: %s\n", pdfPath)
			continue
		}
		pdf, ys := d.render(int64(len(page)) + int64(d.startOdo))
		raw, err := json.MarshalIndent(d.draft(page, ys), "", "  ")
		if err != nil {
			return err
		}
		for _, dir := range []string{p.scans, p.drafts} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		if err := os.WriteFile(pdfPath, pdf, 0o644); err != nil {
			return err
		}
		if _, err := os.Stat(draftPath); err != nil {
			if err := os.WriteFile(draftPath, raw, 0o644); err != nil {
				return err
			}
		}
		fmt.Fprintf(out, "fake page: %s and its draft\n", pdfPath)
	}
	fmt.Fprintln(out, "next: scanin serve")
	return nil
}
