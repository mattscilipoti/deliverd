// A reader for the lab: one prospective way of turning a page image into draft rows. Today there is one kind,
// "ollama": the page image is cut into overlapping bands (a model reads a few lines at a time better than a whole
// page), each band goes to a local model with a prompt that says to transcribe exactly and never correct, and the
// replies are put back together as a draft in the same format the review page and the score read. A reader's
// directory is readers/NAME/ with reader.json (what it is, so a run can be repeated), drafts/ and run.log.
//
// The prompt asks only for what is written. This file turns that into values (a type letter into an action, 3 or 4
// odometer digits into the full reading from the last full one on the page), and nothing else is guessed here: a
// value the model did not give stays empty, and what it said it was unsure of becomes the draft's doubt list.

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// readerConfig is readers/NAME/reader.json.
type readerConfig struct {
	Kind       string         `json:"kind"`                  // "ollama"
	Model      string         `json:"model"`                 // the model name as Ollama knows it
	Host       string         `json:"host,omitempty"`        // default http://localhost:11434
	Prompt     string         `json:"prompt,omitempty"`      // which prompt text: "v1"
	BandPx     int            `json:"band_px,omitempty"`     // height of a band in image pixels (default 1200)
	OverlapPx  int            `json:"overlap_px,omitempty"`  // how much a band repeats of the one above (default 150)
	TimeoutSec int            `json:"timeout_sec,omitempty"` // per band (default 900: CPU-only models are slow)
	Options    map[string]any `json:"options,omitempty"`     // passed to the model (num_ctx, ...)
	Segment    string         `json:"segment,omitempty"`     // "bands" (default) or "lines": one call per line of writing, found by the gaps between them
}

func (c *readerConfig) fill() error {
	if c.Kind == "" {
		c.Kind = "ollama"
	}
	if c.Kind != "ollama" {
		return fmt.Errorf("reader kind %q: only ollama is built", c.Kind)
	}
	if c.Model == "" {
		return errors.New("reader.json needs a model")
	}
	if c.Host == "" {
		c.Host = "http://localhost:11434"
	}
	if c.Prompt == "" {
		c.Prompt = "v1"
	}
	if _, ok := prompts[c.Prompt]; !ok {
		return fmt.Errorf("unknown prompt %q", c.Prompt)
	}
	if c.BandPx <= 0 {
		c.BandPx = 1200
	}
	if c.OverlapPx < 0 || c.OverlapPx >= c.BandPx {
		c.OverlapPx = 150
	}
	if c.Segment == "" {
		c.Segment = "bands"
	}
	if c.Segment != "bands" && c.Segment != "lines" {
		return fmt.Errorf("segment %q: bands or lines", c.Segment)
	}
	if c.TimeoutSec <= 0 {
		c.TimeoutSec = 900
	}
	return nil
}

// prompt is what a reader asks the model. text means the model is an OCR model that is given its own short
// instruction and answers with the lines as plain text, which parseLines then takes apart; otherwise the model is
// asked for JSON. Prompts are versioned: a score is only comparable between readers when the prompt is named.
type prompt struct {
	text string
	ocr  bool
}

var prompts = map[string]prompt{
	"ocr-glm":    {"Text Recognition:", true}, // GLM-OCR's own instruction
	"ocr-paddle": {"OCR:", true},              // PaddleOCR-VL's
	"v1": {`This image is part of a handwritten delivery driver's log. Each line is one entry, usually: a time, an odometer reading, a type letter (P pickup, D deliver, S start, H home, Stop), a carrier (R or DD), a place, and sometimes an amount of money.
Transcribe every line EXACTLY as written, top to bottom. Never correct, complete or interpret: if a time or number looks wrong, copy it as it looks. If something is not written, use "" for it. Do not invent lines. A number written over another is the one that looks written last.
Reply with only JSON: {"rows":[{"time":"","odo":"","type":"","carrier":"","vendor":"","pay":"","note":"","y":0.0,"unsure":[]}]}
"y" is the line's vertical position in this image, from 0 (top) to 1 (bottom). "unsure" lists the fields ("time","odo","type","carrier","vendor","pay") you could not read with confidence. Put anything else written on the line in "note".`, false},
	"v2": {`This image is part of a handwritten delivery driver's log. Each line is one entry, usually: a time, an odometer reading, a type letter (P pickup, D deliver, S start, H home, Stop), a carrier (R or DD), a place, and sometimes an amount of money.
Transcribe every line EXACTLY as written, top to bottom. Never correct, complete or interpret: if a time or number looks wrong, copy it as it looks. If something is not written, use "" for it. Do not invent lines. A number written over another is the one that looks written last.
If the image shows no handwritten entry (a title, a heading, a blank stripe, or only the page header with the date), reply {"rows":[]}: never make a row up. A page header line (a date, a full odometer and a vehicle name such as Miata) is one row with the date in "time", the number in "odo" and the name in "type". Reply with only JSON: {"rows":[{"time":"","odo":"","type":"","carrier":"","vendor":"","pay":"","note":"","y":0.0,"unsure":[]}]}
"y" is the line's vertical position in this image, from 0 (top) to 1 (bottom). "unsure" lists the fields ("time","odo","type","carrier","vendor","pay") you could not read with confidence. Put anything else written on the line in "note".`, false},
}

func loadReader(l labPaths, name string) (readerConfig, error) {
	var c readerConfig
	raw, err := os.ReadFile(filepath.Join(l.readers, name, "reader.json"))
	if err != nil {
		return c, fmt.Errorf("reader %s: %w (write readers/%s/reader.json: {\"kind\":\"ollama\",\"model\":\"...\"})", name, err, name)
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return c, fmt.Errorf("reader %s: reader.json: %w", name, err)
	}
	return c, c.fill()
}

// band is a slice of the page image.
type band struct {
	top, bottom int
}

// bandsOf cuts a page of height h into bands of bandPx that repeat overlapPx of the one above, so a line cut by one
// edge is whole in the next. The last band ends at the bottom.
func bandsOf(h, bandPx, overlapPx int) []band {
	var out []band
	for top := 0; ; top += bandPx - overlapPx {
		bottom := min(top+bandPx, h)
		out = append(out, band{top, bottom})
		if bottom >= h {
			return out
		}
	}
}

// inkFraction is the share of (sampled) pixels that are dark: a band of blank paper has almost none.
func inkFraction(img image.Image) float64 {
	b := img.Bounds()
	dark, n := 0, 0
	for y := b.Min.Y; y < b.Max.Y; y += 3 {
		for x := b.Min.X; x < b.Max.X; x += 3 {
			g := color.GrayModel.Convert(img.At(x, y)).(color.Gray)
			if g.Y < 140 {
				dark++
			}
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return float64(dark) / float64(n)
}

// minInk is the share of dark pixels below which a band is treated as blank paper and not sent to the model.
const minInk = 0.0005

// bandRow is one line a model read from one band.
type bandRow struct {
	Time, Odo, Type, Carrier, Vendor, Pay, Note string
	Y                                           float64
	Unsure                                      []string
}

func (r *bandRow) UnmarshalJSON(b []byte) error {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	s := func(k string) string {
		switch v := m[k].(type) {
		case nil:
			return ""
		case string:
			return strings.TrimSpace(v)
		case float64:
			return strings.TrimSuffix(strconv.FormatFloat(v, 'f', -1, 64), ".0")
		}
		return strings.TrimSpace(fmt.Sprint(m[k]))
	}
	r.Time, r.Odo, r.Type, r.Carrier, r.Vendor, r.Pay, r.Note = s("time"), s("odo"), s("type"), s("carrier"), s("vendor"), s("pay"), s("note")
	if y, ok := m["y"].(float64); ok {
		r.Y = y
	}
	if us, ok := m["unsure"].([]any); ok {
		for _, u := range us {
			if t, ok := u.(string); ok {
				r.Unsure = append(r.Unsure, t)
			}
		}
	}
	return nil
}

var fenceRe = regexp.MustCompile("(?s)```(?:json)?(.*?)```")

// parseReply reads the rows out of a model's reply: JSON, perhaps in a code fence or after some words, either
// {"rows":[...]} or a bare list. A reply with no rows in it is an error, not an empty band.
func parseReply(reply string) ([]bandRow, error) {
	text := strings.TrimSpace(reply)
	if m := fenceRe.FindStringSubmatch(text); m != nil {
		text = strings.TrimSpace(m[1])
	}
	var wrapped struct {
		Rows []bandRow `json:"rows"`
	}
	if i, j := strings.Index(text, "{"), strings.LastIndex(text, "}"); i >= 0 && j > i {
		if err := json.Unmarshal([]byte(text[i:j+1]), &wrapped); err == nil && wrapped.Rows != nil {
			return wrapped.Rows, nil
		}
	}
	if i, j := strings.Index(text, "["), strings.LastIndex(text, "]"); i >= 0 && j > i && (i < strings.Index(text+"{", "{")) {
		var rows []bandRow
		if err := json.Unmarshal([]byte(text[i:j+1]), &rows); err == nil {
			return rows, nil
		}
	}
	short := text
	if len(short) > 80 {
		short = short[:80] + "..."
	}
	return nil, fmt.Errorf("no rows in the reply: %q", short)
}

var timeRe = regexp.MustCompile(`^(\d{1,2})[:.](\d{2})$`)

// normTime turns what was written ("9:25", "14.45") into HH:MM; "" when it is not a time.
func normTime(s string) string {
	m := timeRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return ""
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	if h > 23 || mi > 59 {
		return ""
	}
	return fmt.Sprintf("%02d:%02d", h, mi)
}

// actionOf maps the written type to an action: the letters of the logs' legend, or a word.
func actionOf(t string) string {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(t), ".")) {
	case "p", "pickup", "pick up":
		return "pickup"
	case "d", "del", "deliver", "delivery":
		return "delivery"
	case "s", "h", "start", "home", "stop", "end":
		return "home"
	case "b", "break", "dinner", "lunch", "breakfast", "meal", "food":
		return "break"
	case "o", "office":
		return "office"
	case "business", "biz", "meeting", "mtg":
		return "business"
	case "a", "accepted", "accepted bid", "offer", "offer accepted":
		return "accepted"
	case "g", "gas":
		return "gas"
	case "x", "c", "cancel", "cancelled", "canceled":
		return "cancel"
	}
	return ""
}

func carrierOf(c string) string {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(c), ".")) {
	case "r", "roadie":
		return "roadie"
	case "dd", "d d", "doordash":
		return "doordash"
	case "ws", "spark":
		return "spark"
	}
	return ""
}

// payCents reads "8.66" or "$12" as cents; false when it is not an amount.
func payCents(s string) (int, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "$"))
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return 0, false
	}
	return int(math.Round(f * 100)), true
}

// expandOdometer turns what was written (the last 3 or 4 digits, or all 6) into the full reading, taking the front
// digits from prev, the last full reading on the page (0 when there is none yet). Without a prev a short reading
// cannot be expanded, and false says so.
func expandOdometer(s string, prev float64) (float64, bool) { return expandOdometerLen(s, prev, 6) }

// expandOdometerLen is expandOdometer for an odometer of fullLen digits (a 5-digit car writes 5 for a full reading).
func expandOdometerLen(s string, prev float64, fullLen int) (float64, bool) {
	d := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	if d == "" {
		return 0, false
	}
	n, _ := strconv.ParseFloat(d, 64)
	if len(d) >= fullLen {
		return n, true
	}
	if prev == 0 {
		return 0, false
	}
	unit := math.Pow10(len(d))
	v := prev - math.Mod(prev, unit) + n
	if v < prev-unit/2 { // the thousands rolled over
		v += unit
	}
	return v, true
}

// plausibleOdometer expands a written odometer, and when the result is far from the last reading (the lined page's tick
// marks are read as an extra leading digit, so 479 comes back as 1479) tries again without the leading digits. fixed
// says the first digits were dropped, so the reading is a doubt.
func plausibleOdometer(s string, prev float64, fullLen int) (v float64, fixed, ok bool) {
	v, ok = expandOdometerLen(s, prev, fullLen)
	if !ok || prev == 0 || (v >= prev-5 && v <= prev+400) {
		return v, false, ok
	}
	d := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	for len(d) > 3 { // at least three digits stay: two digits would fit almost any reading
		d = d[1:]
		if w, ok2 := expandOdometerLen(d, prev, fullLen); ok2 && w >= prev-5 && w <= prev+400 {
			return w, true, true
		}
	}
	return v, false, true
}

// pageRow is a row with its place in the page, before bands are merged.
type pageRow struct {
	bandRow
	y int // in page pixels
}

// mergeBands puts the bands' rows in page order and drops the repeat of a line that two overlapping bands both
// read: the same time and odometer within 60 pixels of each other.
func mergeBands(rows []pageRow) []pageRow {
	var out []pageRow
	for _, r := range rows {
		dup := false
		for _, o := range out {
			if absInt(o.y-r.y) < 60 && o.Time == r.Time && o.Odo == r.Odo && o.Type == r.Type {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, r)
		}
	}
	return out
}

func absInt(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

// draftRows turns merged rows into the draft's rows. Odometers are expanded in order from the last full reading.
func draftRows(rows []pageRow) []obj { return draftRowsFrom(rows, 0) }

// pageHeader is what a lined page writes above the table: the date, the full start odometer and the vehicle.
type pageHeader struct {
	startOdo float64
	vehicle  string
}

// splitHeader takes the page's header out of the rows (a row read from the header line has no time and no action but a
// long number) and joins a row that holds only an amount to the row above it, which the line crop cut off. It
// returns the header, if any, and the rows that are entries.
func splitHeader(rows []pageRow) (*pageHeader, []pageRow) {
	var hdr *pageHeader
	var out []pageRow
	for _, r := range rows {
		r = realign(r)
		digits := strings.Map(func(c rune) rune {
			if c >= '0' && c <= '9' {
				return c
			}
			return -1
		}, r.Odo)
		if hdr == nil && normTime(r.Time) == "" && actionOf(r.Type) == "" && len(digits) >= 5 {
			n, _ := strconv.ParseFloat(digits, 64)
			hdr = &pageHeader{startOdo: n}
			for _, t := range []string{r.Type, r.Vendor, r.Note} {
				if t != "" && strings.IndexFunc(t, func(c rune) bool { return c >= '0' && c <= '9' }) < 0 {
					hdr.vehicle = t
					break
				}
			}
			continue
		}
		if r.Time == "" && r.Odo == "" && r.Type == "" && r.Vendor == "" && r.Pay == "" && r.Note == "" {
			continue // an empty row: nothing was written there
		}
		if _, ok := payCents(r.Pay); !ok && r.Pay != "" && strings.IndexFunc(r.Pay, unicode.IsLetter) >= 0 {
			r.Vendor = strings.TrimSpace(r.Vendor + " " + r.Pay) // the second word of the place, read into the amount's column
			r.Pay = ""
		}
		if r.Time == "" && r.Odo == "" && r.Type == "" && r.Pay != "" && len(out) > 0 && out[len(out)-1].Pay == "" {
			out[len(out)-1].Pay = r.Pay
			continue
		}
		out = append(out, r)
	}
	return hdr, out
}

// realign puts back a row whose columns slipped one place to the left (the date read into the time column, the time
// into the odometer's, the odometer into the type's): a start line such as "Home 9:23 258477". The values are only
// moved, never changed.
func realign(r pageRow) pageRow {
	digits := 0
	for _, c := range r.Type {
		if c >= '0' && c <= '9' {
			digits++
		}
	}
	if normTime(r.Time) == "" && normTime(r.Odo) != "" && digits >= 5 && !strings.ContainsAny(r.Type, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		r.Time, r.Odo = r.Odo, r.Type
		r.Type = ""
		if actionOf(r.Carrier) != "" {
			r.Type, r.Carrier = r.Carrier, ""
		}
	}
	return r
}

// minutesOf is the minutes since midnight of an "HH:MM" time.
func minutesOf(t string) int {
	h, _ := strconv.Atoi(t[:2])
	m, _ := strconv.Atoi(t[3:])
	return h*60 + m
}

// noteText is everything written on a row that has no time, odometer or action, in the order of the columns.
func noteText(r pageRow) string {
	var parts []string
	for _, p := range []string{r.Time, r.Odo, r.Type, r.Carrier, r.Vendor, r.Pay, r.Note} {
		if p = strings.TrimSpace(p); p != "" && !strings.Contains(strings.Join(parts, " "), p) {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " ")
}

// namesAMeal says the written words are a meal break.
func namesAMeal(s string) bool {
	for _, w := range strings.Fields(strings.ToLower(s)) {
		switch strings.Trim(w, ".,:;") {
		case "dinner", "lunch", "breakfast", "meal", "food":
			return true
		}
	}
	return false
}

var countRe = regexp.MustCompile(`^\d+\s*/\s*\d+$`)

// splitType takes a type column that also holds something else: the carrier ("P R"), a place word ("S start"), a stray
// carrier letter ("DK"), the place ("P R T S"), or a delivery count ("1/2"). The action letter stays in Type; the rest goes
// where it belongs, nothing is dropped.
func splitType(r pageRow) pageRow {
	t := strings.TrimSpace(r.Type)
	if t == "" || actionOf(t) != "" {
		return r
	}
	addNote := func(w string) {
		r.Note = strings.TrimSpace(r.Note + " " + w)
	}
	if countRe.MatchString(t) { // "1/2": the delivery's count, written in the wrong column
		r.Type = ""
		addNote(t)
		return r
	}
	f := strings.Fields(t)
	if len(f) > 1 && actionOf(f[0]) != "" {
		r.Type = f[0]
		var rest []string
		for _, w := range f[1:] {
			if r.Carrier == "" && carrierOf(w) != "" {
				r.Carrier = w
			} else {
				rest = append(rest, w)
			}
		}
		if len(rest) > 0 {
			if r.Vendor == "" && actionOf(f[0]) == "pickup" {
				r.Vendor = strings.Join(rest, " ")
			} else {
				addNote(strings.Join(rest, " "))
			}
		}
		return r
	}
	if len(t) == 2 && carrierOf(t) == "" && unicode.IsLetter(rune(t[0])) && unicode.IsLetter(rune(t[1])) && actionOf(t[:1]) != "" {
		r.Type = t[:1] // "DK": a D and a carrier letter written close together
		if r.Carrier == "" {
			r.Carrier = t[1:]
		}
	}
	return r
}

// maxOdometerStep is the most miles between two entries in a row that is believed. Longer is a misreading until a
// person says otherwise.
const maxOdometerStep = 100

func draftRowsFrom(rows []pageRow, start float64) []obj {
	var out []obj
	prev := start
	fullLen := 6
	if start > 0 {
		fullLen = len(strconv.Itoa(int(start)))
	}
	prevTime := ""
	var lastJump obj // the last row whose odometer was too far from the one before it, and what it would have been
	var lastJumpV float64
	for i, r := range rows {
		r = splitType(r)
		timeBefore := prevTime
		rejectedOdo := false
		unsure := map[string]bool{}
		for _, u := range r.Unsure {
			unsure[strings.ToLower(u)] = true
		}
		doubt := []string{}
		row := obj{"id": fmt.Sprintf("r%d", i+1), "y": r.y,
			"raw": obj{"time": r.Time, "odo": r.Odo, "type": r.Type, "carrier": r.Carrier, "vendor": r.Vendor, "pay": r.Pay}}
		mark := func(field, key string) {
			if unsure[key] || unsure[field] {
				doubt = append(doubt, field)
			}
		}
		if t := normTime(r.Time); t != "" {
			if prevTime != "" && t < prevTime {
				pm := func(t string) string { h, _ := strconv.Atoi(t[:2]); return fmt.Sprintf("%02d%s", h+12, t[2:]) }
				if h, _ := strconv.Atoi(t[:2]); h < 12 && pm(t) >= prevTime && minutesOf(pm(t))-minutesOf(prevTime) <= 360 {
					t = pm(t) // written on a 12-hour clock: the day only goes forward, and not by more than a few hours between lines
					doubt = append(doubt, "time")
				}
			}
			row["time"] = t
			prevTime = t
		} else if r.Time != "" {
			doubt = append(doubt, "time")
		}
		mark("time", "time")
		if r.Odo != "" {
			v, fixed, ok := plausibleOdometer(r.Odo, prev, fullLen)
			switch {
			case ok && prev > 0 && (v-prev > maxOdometerStep || v < prev-5):
				// No entry is this far from the one before it, in either direction (an odometer does not go backwards). A misread digit (or a made-up row before it) pushed the
				// thousands up, and every later short reading would be expanded from it: so it is not stored, it does
				// not move the running odometer, and a person looks at what was written (raw). But two readings in a
				// row that agree with each other and not with the running odometer mean the running odometer is the
				// one that was misread (the start): the page is then counted from them, and both stay doubts.
				if lastJump != nil && v >= lastJumpV-5 && v-lastJumpV <= maxOdometerStep {
					lastJump["odometer"] = lastJumpV
					row["odometer"] = v
					prev = v
					lastJump = nil
				} else {
					lastJump, lastJumpV = row, v
					rejectedOdo = true
				}
				doubt = append(doubt, "odometer")
			case ok:
				lastJump = nil
				row["odometer"] = v
				prev = v
				if fixed { // the comb's tick mark in front of the digits was read as a 1: the digits are kept in "raw", and a person looks
					doubt = append(doubt, "odometer")
				}
			default:
				doubt = append(doubt, "odometer")
			}
		}
		mark("odometer", "odo")
		if a := actionOf(r.Type); a != "" {
			row["action"] = a
			if a == "delivery" && r.Odo == "" && namesAMeal(r.Note+" "+r.Vendor+" "+r.Carrier) {
				row["action"] = "break" // "7:30 Dinner" was read as a D: a delivery has an odometer reading, a meal does not
				doubt = append(doubt, "action")
			}
		} else if r.Type != "" {
			doubt = append(doubt, "action")
		}
		mark("action", "type")
		if c := carrierOf(r.Carrier); c != "" {
			row["carrier"] = c
		}
		mark("carrier", "carrier")
		if r.Vendor != "" {
			row["vendor"] = r.Vendor
		}
		mark("vendor", "vendor")
		if r.Pay != "" {
			if c, ok := payCents(r.Pay); ok {
				row["pay_cents"] = c
			} else {
				doubt = append(doubt, "pay")
			}
		}
		mark("pay", "pay")
		if r.Note != "" {
			row["note"] = r.Note
		}
		conf := 85
		if len(doubt) > 0 {
			conf = 55
		}
		if rejectedOdo && row["action"] != nil && (row["time"] == nil || row["time"].(string) < timeBefore) {
			// Its odometer is impossible and its time is missing or earlier than the entry before it: this is arithmetic
			// or a note from the margin that was read as a line. It stays, at its place, as a note entry with all its text.
			for _, k := range []string{"time", "odometer", "action", "vendor", "carrier", "pay_cents", "note", "ended_at"} {
				delete(row, k)
			}
			row["note"] = noteText(r)
			doubt, conf = []string{"note"}, 60
			prevTime = timeBefore
			if lastJump != nil && lastJumpV != 0 {
				lastJump = nil
			}
		}
		if row["time"] == nil && row["odometer"] == nil && row["action"] == nil {
			// Nothing here is an entry (a date, a heading, a margin note), but it was written at this place in the log:
			// it stays as a note entry at its place, with everything that was read on it.
			for _, k := range []string{"vendor", "carrier", "pay_cents", "note"} {
				delete(row, k)
			}
			row["note"] = noteText(r)
			doubt, conf = []string{"note"}, 60
		}
		row["confidence"], row["doubt"] = conf, doubt
		out = append(out, row)
	}
	return out
}

// readPage reads one page image with a reader and returns the draft. say reports progress.
// placeholderNames are the sample names a model writes when a crop has nothing readable and it makes up a table.
var placeholderNames = map[string]bool{"john doe": true, "jane doe": true, "mike smith": true, "lisa johnson": true, "store a": true, "store b": true, "john smith": true, "jane smith": true}

// withoutInvented drops what a one-line crop cannot hold. A line of writing is one entry, so a reply with more than
// two rows is a made-up table (the model had nothing to read); and a row whose vendor is a sample name or whose
// odometer is a counting sequence (12345, 123456) is made up too. Each drop is reported, never silent.
func withoutInvented(rows []bandRow, say func(string)) []bandRow {
	if len(rows) > 2 {
		say(fmt.Sprintf("%d rows from one line: made up, dropped", len(rows)))
		return nil
	}
	var keep []bandRow
	for _, r := range rows {
		o := strings.TrimSpace(r.Odo)
		if placeholderNames[strings.ToLower(strings.TrimSpace(r.Vendor))] || len(o) >= 5 && strings.HasPrefix("1234567890", o) {
			say(fmt.Sprintf("a sample row (%q, odometer %q): made up, dropped", r.Vendor, r.Odo))
			continue
		}
		keep = append(keep, r)
	}
	return keep
}

// readHooks are what readPage needs besides the image: where to save the work so far (called after every band, so a
// stalled model does not lose what was read), and an earlier partial draft to carry on from (its bands are not read again).
type readHooks struct {
	save   func(doc obj)
	resume obj
}

// attempts is how many times one band is asked for before the page is given up on (a stalled model gets one more try).
const attempts = 2

func readPage(c readerConfig, pngPath string, say func(string), hk readHooks) (obj, int, error) {
	f, err := os.Open(pngPath)
	if err != nil {
		return nil, 0, err
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", pngPath, err)
	}
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return nil, 0, errors.New("cannot cut this image into bands")
	}
	b := img.Bounds()
	var all []pageRow
	asked := 0
	cuts := bandsOf(b.Dy(), c.BandPx, c.OverlapPx)
	if c.Segment == "lines" {
		cuts = lineSegments(img)
	}
	done := map[int]bool{}
	var carried obj // the session an earlier partial draft had (its header row is not among the rows any more)
	if hk.resume != nil {
		all, _ = rawRows(hk.resume)
		if p, ok := hk.resume["partial"].(obj); ok {
			for _, d := range anyList(p["done_bands"]) {
				if f, ok := d.(float64); ok {
					done[int(f)] = true
				}
			}
		}
		carried, _ = hk.resume["session"].(obj)
		say(fmt.Sprintf("carrying on from a partial draft: %d of %d bands already read", len(done), len(cuts)))
	}
	build := func(partial bool, failedBand int) obj {
		rows := []any{} // []any, as a draft read back from disk has them
		hdr, entries := splitHeader(mergeBands(all))
		start := 0.0
		if hdr != nil {
			start = hdr.startOdo
		} else if carried != nil {
			start, _ = carried["start_odometer"].(float64)
		}
		for _, r := range draftRowsFrom(entries, start) {
			rows = append(rows, r)
		}
		doc := obj{"rows": rows}
		if hdr != nil {
			sess := obj{"start_odometer": hdr.startOdo}
			if hdr.vehicle != "" {
				sess["vehicle"] = hdr.vehicle
			}
			doc["session"] = sess
		} else if carried != nil {
			doc["session"] = carried
		}
		if partial {
			var d []int
			for i := range cuts {
				if done[i] {
					d = append(d, i)
				}
			}
			p := obj{"done_bands": d, "of": len(cuts)}
			if failedBand >= 0 {
				p["failed_band"] = failedBand
			}
			doc["partial"] = p
		}
		return doc
	}
	for i, bd := range cuts {
		if done[i] {
			continue
		}
		part := sub.SubImage(image.Rect(b.Min.X, b.Min.Y+bd.top, b.Max.X, b.Min.Y+bd.bottom))
		if inkFraction(part) < minInk {
			say(fmt.Sprintf("band %d (y %d-%d): blank, not sent", i+1, bd.top, bd.bottom))
			done[i] = true
			continue
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, part); err != nil {
			return nil, asked, err
		}
		asked++
		pr := prompts[c.Prompt]
		var reply string
		for try := 1; try <= attempts; try++ {
			reply, err = ollamaChat(c.Host, c.Model, pr.text, buf.Bytes(), time.Duration(c.TimeoutSec)*time.Second, c.Options, !pr.ocr)
			if err == nil {
				break
			}
			if try < attempts {
				say(fmt.Sprintf("band %d (y %d-%d): %v: asking again", i+1, bd.top, bd.bottom, err))
			}
		}
		if err != nil { // the work so far is kept as a partial draft, and a run again carries on from it
			doc := build(true, i)
			if hk.save != nil {
				hk.save(doc)
			}
			return doc, asked, fmt.Errorf("band %d (y %d-%d): %w", i+1, bd.top, bd.bottom, err)
		}
		if c.Segment == "lines" {
			reply = strings.ReplaceAll(reply, "\n", " ") // one line of writing is one entry, however the model broke it up
		}
		var rows []bandRow
		if pr.ocr {
			rows, err = parseLines(reply)
		} else {
			rows, err = parseReply(reply)
		}
		if err != nil && c.Segment == "lines" {
			say(fmt.Sprintf("line %d (y %d-%d): not an entry (%v)", i+1, bd.top, bd.bottom, err))
			done[i] = true
			continue // a heading or a note is not an entry: that is not a failure when each call is one line
		}
		if err != nil {
			return nil, asked, fmt.Errorf("band %d (y %d-%d): %w", i+1, bd.top, bd.bottom, err)
		}
		if c.Segment == "lines" {
			rows = withoutInvented(rows, func(m string) { say(fmt.Sprintf("line %d (y %d-%d): %s", i+1, bd.top, bd.bottom, m)) })
		}
		stats, _ := lastChatStats.Load().(string)
		say(fmt.Sprintf("band %d (y %d-%d): %d rows [%s]", i+1, bd.top, bd.bottom, len(rows), stats))
		for _, r := range rows {
			all = append(all, pageRow{r, bd.top + int(r.Y*float64(bd.bottom-bd.top))})
		}
		done[i] = true
		if hk.save != nil {
			hk.save(build(true, -1))
		}
	}
	return build(false, -1), asked, nil
}

func anyList(v any) []any {
	l, _ := v.([]any)
	return l
}

// runReader reads every lab scan (or just only) with the named reader and writes its drafts. A page that fails
// is reported and skipped, so one bad reply does not lose the rest of a long run.
func runReader(l labPaths, name, only string, out io.Writer) error {
	c, err := loadReader(l, name)
	if err != nil {
		return err
	}
	pages, _ := filepath.Glob(filepath.Join(l.pages, "*.png"))
	if len(pages) == 0 {
		return errors.New("no page images in the lab: run scanin lab init first")
	}
	dir := filepath.Join(l.readers, name, "drafts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	logf, err := os.OpenFile(filepath.Join(l.readers, name, "run.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer logf.Close()
	note := func(s string) {
		line := time.Now().Format("2006-01-02 15:04:05") + " " + s
		fmt.Fprintln(out, line)
		fmt.Fprintln(logf, line)
	}
	book, err := loadVendorBook(vendorBookPath(l))
	if err != nil {
		return err
	}
	failed := 0
	for _, p := range pages {
		page := strings.TrimSuffix(filepath.Base(p), ".png")
		if only != "" && page != only {
			continue
		}
		start := time.Now()
		draftPath := filepath.Join(dir, page+".json")
		meta := func(d obj, secs float64) {
			d["page"], d["reader"] = page, obj{"name": name, "model": c.Model, "prompt": c.Prompt, "seconds": math.Round(secs*10) / 10}
		}
		var hk readHooks
		if old, err := readJSONObj(draftPath); err == nil && old["partial"] != nil {
			hk.resume = old
		}
		hk.save = func(d obj) { // after every band: a stalled model, or a stopped run, keeps what was read
			refineDraft(d, book)
			meta(d, time.Since(start).Seconds())
			writeJSON(draftPath, d)
		}
		doc, bands, err := readPage(c, p, func(s string) { note(page + " " + s) }, hk)
		if err == nil {
			refineDraft(doc, book)
		}
		if err != nil {
			if doc != nil {
				note(page + " FAILED, partial draft kept (run again to carry on from it): " + err.Error())
			} else {
				note(page + " FAILED: " + err.Error())
			}
			failed++
			continue
		}
		secs := time.Since(start).Seconds()
		meta(doc, secs)
		if err := writeJSON(draftPath, doc); err != nil {
			return err
		}
		note(fmt.Sprintf("%s: %d rows in %.0fs (%d bands sent)", page, len(rowsOf(doc)), secs, bands))
	}
	if failed > 0 {
		return fmt.Errorf("%d page(s) failed; see %s", failed, filepath.Join(l.readers, name, "run.log"))
	}
	return nil
}

var (
	odoRe   = regexp.MustCompile(`^\d{3,6}$`)
	amtRe   = regexp.MustCompile(`^\$?\d+[.,]\d{2}$`)
	spanRe  = regexp.MustCompile(`^(\d{1,2}[:.]\d{2})\s*[-–]\s*\d{1,2}[:.]\d{2}$`)
	cutRe   = regexp.MustCompile("[|*`#]")
	typeSet = map[string]bool{"p": true, "d": true, "s": true, "h": true, "b": true, "g": true, "x": true, "start": true, "stop": true, "home": true, "del": true, "cancel": true, "cancelled": true}
)

// parseLines takes apart an OCR model's plain-text reply, one entry per line: time, odometer, type letter,
// carrier, place and amount in that order, each optional. It does not repair anything: a line with no time, no
// odometer and no type letter is not an entry (a model writes sentences on blank paper) and is left out, and the
// y of a row is only its line's share of the band, since a text reply has no positions.
func parseLines(reply string) ([]bandRow, error) {
	var rows []bandRow
	lines := strings.Split(reply, "\n")
	for _, line := range lines {
		toks := strings.Fields(cutRe.ReplaceAllString(line, " "))
		if len(toks) == 0 {
			continue
		}
		var r bandRow
		i := 0
		if m := spanRe.FindStringSubmatch(toks[0]); m != nil {
			r.Time, i = m[1], 1
		} else if normTime(toks[0]) != "" || timeRe.MatchString(toks[0]) {
			r.Time, i = toks[0], 1
		}
		if i < len(toks) && odoRe.MatchString(toks[i]) {
			r.Odo, i = toks[i], i+1
		}
		if i < len(toks) && typeSet[strings.ToLower(strings.Trim(toks[i], ".,"))] {
			r.Type, i = toks[i], i+1
		}
		if i < len(toks) && carrierOf(toks[i]) != "" {
			r.Carrier, i = toks[i], i+1
		}
		rest := toks[i:]
		if n := len(rest); n > 0 && amtRe.MatchString(rest[n-1]) {
			r.Pay, rest = strings.ReplaceAll(strings.TrimPrefix(rest[n-1], "$"), ",", "."), rest[:n-1]
		}
		r.Vendor = strings.Join(rest, " ")
		if r.Time == "" && r.Odo == "" && r.Type == "" {
			continue
		}
		rows = append(rows, r)
	}
	if len(rows) == 0 {
		short := strings.TrimSpace(reply)
		if len(short) > 80 {
			short = short[:80] + "..."
		}
		return nil, fmt.Errorf("no entries in the reply: %q", short)
	}
	for i := range rows {
		rows[i].Y = (float64(i) + 0.5) / float64(len(rows))
	}
	return rows, nil
}

// lineSegments finds the lines of writing on a page by the empty stripes between them: a row of pixels with hardly
// any ink is a gap. Each segment is padded a little, and one that is too tall to be a single line (two entries that
// touch) is cut at its emptiest row. A segment is a band whose top and bottom are page pixels.
func lineSegments(img image.Image) []band {
	b := img.Bounds()
	ink := make([]int, b.Dy())
	for y := 0; y < b.Dy(); y++ {
		for x := b.Min.X; x < b.Max.X; x += 2 {
			if g := color.GrayModel.Convert(img.At(x, b.Min.Y+y)).(color.Gray); g.Y < 140 {
				ink[y]++
			}
		}
	}
	const (
		minInkPx = 3   // a row with fewer dark samples than this is empty
		maxGap   = 9   // empty rows inside a line (the white of an i or a o) that do not end it
		minLine  = 20  // shorter than this is a speck, not writing
		maxLine  = 130 // taller than this is two lines
		pad      = 12
	)
	var segs []band
	start, gap := -1, 0
	flush := func(end int) {
		if start >= 0 && end-start >= minLine {
			segs = append(segs, splitTall(ink, band{start, end}, maxLine)...)
		}
		start, gap = -1, 0
	}
	for y, n := range ink {
		switch {
		case n >= minInkPx:
			if start < 0 {
				start = y
			}
			gap = 0
		case start >= 0:
			gap++
			if gap > maxGap {
				flush(y - gap + 1)
			}
		}
	}
	flush(len(ink) - gap)
	for i := range segs {
		segs[i].top, segs[i].bottom = max(segs[i].top-pad, 0), min(segs[i].bottom+pad, len(ink))
	}
	return segs
}

// splitTall cuts a segment taller than max at the emptiest row near its middle, recursively.
func splitTall(ink []int, s band, max int) []band {
	if s.bottom-s.top <= max {
		return []band{s}
	}
	mid, lo, hi := (s.top+s.bottom)/2, s.top+(s.bottom-s.top)/4, s.bottom-(s.bottom-s.top)/4
	cut := mid
	for y := lo; y < hi; y++ {
		if ink[y] < ink[cut] {
			cut = y
		}
	}
	return append(splitTall(ink, band{s.top, cut}, max), splitTall(ink, band{cut, s.bottom}, max)...)
}
