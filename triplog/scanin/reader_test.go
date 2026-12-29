package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBandsOverlapSoALineCutByOneEdgeIsWholeInTheNext(t *testing.T) {
	got := bandsOf(3000, 1200, 150)
	want := []band{{0, 1200}, {1050, 2250}, {2100, 3000}}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("band %d = %v, want %v", i, got[i], want[i])
		}
	}
	if g := bandsOf(500, 1200, 150); len(g) != 1 || g[0] != (band{0, 500}) {
		t.Errorf("a short page is one band: %v", g)
	}
}

func TestAReplyIsReadWhetherOrNotTheModelWrappedItInWordsOrAFence(t *testing.T) {
	for name, reply := range map[string]string{
		"plain":   `{"rows":[{"time":"9:25","odo":"9541","type":"P"}]}`,
		"fenced":  "Here you go:\n```json\n{\"rows\":[{\"time\":\"9:25\",\"odo\":\"9541\",\"type\":\"P\"}]}\n```",
		"list":    `[{"time":"9:25","odo":9541,"type":"P"}]`,
		"numbers": `{"rows":[{"time":"9:25","odo":9541,"type":"P","y":0.5}]}`,
	} {
		rows, err := parseReply(reply)
		if err != nil || len(rows) != 1 || rows[0].Time != "9:25" || rows[0].Odo != "9541" {
			t.Errorf("%s: %+v, %v", name, rows, err)
		}
	}
	for _, bad := range []string{"", "I cannot read this.", `{"lines":[]}`} {
		if rows, err := parseReply(bad); err == nil {
			t.Errorf("%q should be an error, got %+v", bad, rows)
		}
	}
}

func TestWhatIsWrittenBecomesValuesAndNothingIsGuessed(t *testing.T) {
	if normTime("9:25") != "09:25" || normTime("14.45") != "14:45" || normTime("25:00") != "" || normTime("noon") != "" {
		t.Error("times")
	}
	if actionOf("P") != "pickup" || actionOf("D") != "delivery" || actionOf("Start") != "home" || actionOf("???") != "" {
		t.Error("actions")
	}
	if carrierOf("R") != "roadie" || carrierOf("DD") != "doordash" || carrierOf("WS") != "spark" || carrierOf("") != "" {
		t.Error("carriers")
	}
	if c, ok := payCents("8.66"); !ok || c != 866 {
		t.Error("pay")
	}
	if _, ok := payCents("4."); !ok {
		t.Error("4. is 4 dollars")
	}
	for _, c := range []struct {
		in   string
		prev float64
		want float64
		ok   bool
	}{
		{"259191", 0, 259191, true}, {"9200", 259191, 259200, true}, {"205", 259200, 259205, true},
		{"003", 259998, 260003, true}, // the thousands rolled over
		{"205", 0, 0, false},          // nothing to take the front digits from
	} {
		v, ok := expandOdometer(c.in, c.prev)
		if ok != c.ok || v != c.want {
			t.Errorf("expandOdometer(%q, %v) = %v, %v; want %v, %v", c.in, c.prev, v, ok, c.want, c.ok)
		}
	}
}

// pageWithInk writes a PNG whose top has ink and whose bottom is blank paper.
func pageWithInk(t *testing.T, path string, h int) {
	img := image.NewGray(image.Rect(0, 0, 300, h))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for y := 20; y < 60; y++ {
		for x := 10; x < 250; x++ {
			img.SetGray(x, y, color.Gray{0})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fakeOllama(t *testing.T, reply func(call int) string) (*httptest.Server, *[]map[string]any) {
	var mu sync.Mutex
	var seen []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		seen = append(seen, req)
		n := len(seen)
		mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"message": map[string]any{"content": reply(n)}})
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

func TestARunReadsOnlyBandsWithInkAndWritesTheDraftInTheReadersOwnDirectory(t *testing.T) {
	l := labPathsOf(paths{dir: t.TempDir()})
	for _, d := range []string{l.pages, filepath.Join(l.readers, "fake")} {
		os.MkdirAll(d, 0o755)
	}
	pageWithInk(t, filepath.Join(l.pages, "20261029_log.png"), 2500) // 3 bands: only the first has ink
	srv, seen := fakeOllama(t, func(int) string {
		return `{"rows":[{"time":"9:25","odo":"259541","type":"P","carrier":"R","vendor":"Lowes","pay":"9.11","y":0.5,"unsure":["vendor"]},{"time":"9:58","odo":"548","type":"D","carrier":"R","y":0.7}]}`
	})
	cfg, _ := json.Marshal(readerConfig{Model: "m", Host: srv.URL})
	os.WriteFile(filepath.Join(l.readers, "fake", "reader.json"), cfg, 0o644)
	var out bytes.Buffer
	if err := runReader(l, "fake", "", &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if len(*seen) != 1 {
		t.Fatalf("%d bands sent, want only the one with ink", len(*seen))
	}
	req := (*seen)[0]
	imgs := req["messages"].([]any)[0].(map[string]any)["images"].([]any)
	if req["model"] != "m" || req["stream"] != false || len(imgs) != 1 {
		t.Errorf("request %+v", req)
	}
	if raw, err := base64.StdEncoding.DecodeString(imgs[0].(string)); err != nil || !bytes.HasPrefix(raw, []byte("\x89PNG")) {
		t.Error("the image is not a PNG")
	}
	doc, err := readJSONObj(filepath.Join(l.readers, "fake", "drafts", "20261029_log.json"))
	if err != nil {
		t.Fatal(err)
	}
	rows := rowsOf(doc)
	if len(rows) != 2 || rows[0]["time"] != "09:25" || rows[0]["odometer"] != 259541.0 || rows[0]["action"] != "pickup" ||
		rows[0]["carrier"] != "roadie" || rows[0]["pay_cents"] != 911.0 || rows[1]["odometer"] != 259548.0 {
		t.Fatalf("rows %+v", rows)
	}
	if d, _ := rows[0]["doubt"].([]any); len(d) != 1 || d[0] != "vendor" {
		t.Errorf("what the reader was unsure of becomes the doubt list: %v", rows[0]["doubt"])
	}
	if _, err := os.Stat(filepath.Join(l.readers, "fake", "run.log")); err != nil {
		t.Error("no run.log")
	}
	for _, d := range []string{filepath.Join(l.dir, "..", "drafts"), filepath.Join(l.reference)} {
		if m, _ := filepath.Glob(filepath.Join(d, "*")); len(m) != 0 {
			t.Errorf("a run wrote outside its reader's directory: %v", m)
		}
	}
	// and it scores against a reference
	ref := `{"rows":[{"time":"09:25","odometer":259541,"action":"pickup","carrier":"roadie","vendor":"Lowes","pay_cents":911},{"time":"09:58","odometer":259548,"action":"delivery"}],"reference":{"reviewed":true}}`
	os.MkdirAll(l.reference, 0o755)
	os.WriteFile(filepath.Join(l.reference, "20261029_log.json"), []byte(ref), 0o644)
	var sc bytes.Buffer
	if err := labScore(l, "fake", "", &sc); err != nil || !strings.Contains(sc.String(), "every field right 100%") {
		t.Errorf("%v\n%s", err, sc.String())
	}
}

func TestABadReplyFailsThatPageAndTheRunSaysSoWithoutLosingTheOthers(t *testing.T) {
	l := labPathsOf(paths{dir: t.TempDir()})
	os.MkdirAll(l.pages, 0o755)
	os.MkdirAll(filepath.Join(l.readers, "fake"), 0o755)
	pageWithInk(t, filepath.Join(l.pages, "20261029_log.png"), 200)
	pageWithInk(t, filepath.Join(l.pages, "20261030_log.png"), 200)
	srv, _ := fakeOllama(t, func(n int) string {
		if n == 1 {
			return "I cannot read this."
		}
		return `{"rows":[{"time":"9:25","type":"P"}]}`
	})
	cfg, _ := json.Marshal(readerConfig{Model: "m", Host: srv.URL})
	os.WriteFile(filepath.Join(l.readers, "fake", "reader.json"), cfg, 0o644)
	var out bytes.Buffer
	err := runReader(l, "fake", "", &out)
	if err == nil || !strings.Contains(out.String(), "FAILED") {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if _, err := os.Stat(filepath.Join(l.readers, "fake", "drafts", "20261030_log.json")); err != nil {
		t.Error("the page after the failure was not read")
	}
	if _, err := os.Stat(filepath.Join(l.readers, "fake", "drafts", "20261029_log.json")); err == nil {
		t.Error("a failed page must not leave a draft")
	}
}

func TestAReaderNeedsAModelAndAKnownPrompt(t *testing.T) {
	for _, c := range []readerConfig{{}, {Model: "m", Prompt: "v9"}, {Kind: "tesseract", Model: "m"}} {
		if err := c.fill(); err == nil {
			t.Errorf("%+v should be refused", c)
		}
	}
	c := readerConfig{Model: "m"}
	if err := c.fill(); err != nil || c.Host != "http://localhost:11434" || c.BandPx != 1200 {
		t.Errorf("%+v %v", c, err)
	}
}

func TestAPlainTextReplyIsTakenApartOneLineAtATimeWithoutRepairingIt(t *testing.T) {
	reply := "12:40 259191 Start Home\n| 13:10 | 9200 | P | R | Pet Smart |\n11:06-11:15 561 P R Tire Hub 15.80\nMake sure the next one is missed.\n\n15:25 239 D DD Stop"
	rows, err := parseLines(reply)
	if err != nil || len(rows) != 4 {
		t.Fatalf("%+v, %v", rows, err)
	}
	if r := rows[0]; r.Time != "12:40" || r.Odo != "259191" || r.Type != "Start" || r.Vendor != "Home" {
		t.Errorf("row 1 %+v", r)
	}
	if r := rows[1]; r.Time != "13:10" || r.Odo != "9200" || r.Type != "P" || r.Carrier != "R" || r.Vendor != "Pet Smart" {
		t.Errorf("a table row %+v", r)
	}
	if r := rows[2]; r.Time != "11:06" || r.Pay != "15.80" || r.Vendor != "Tire Hub" {
		t.Errorf("a time span and an amount %+v", r)
	}
	if rows[3].Carrier != "DD" || rows[3].Vendor != "Stop" {
		t.Errorf("row 4 %+v", rows[3])
	}
	if _, err := parseLines("Nothing to read here."); err == nil {
		t.Error("a reply with no entry in it is an error")
	}
}

func TestAnOcrReaderIsAskedForPlainTextWithItsOwnInstruction(t *testing.T) {
	l := labPathsOf(paths{dir: t.TempDir()})
	os.MkdirAll(l.pages, 0o755)
	os.MkdirAll(filepath.Join(l.readers, "ocr"), 0o755)
	pageWithInk(t, filepath.Join(l.pages, "20261029_log.png"), 200)
	srv, seen := fakeOllama(t, func(int) string { return "09:25 259541 P R Lowes 9.11\n09:58 548 D R" })
	cfg, _ := json.Marshal(readerConfig{Model: "m", Host: srv.URL, Prompt: "ocr-glm"})
	os.WriteFile(filepath.Join(l.readers, "ocr", "reader.json"), cfg, 0o644)
	var out bytes.Buffer
	if err := runReader(l, "ocr", "", &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	req := (*seen)[0]
	if _, has := req["format"]; has || req["messages"].([]any)[0].(map[string]any)["content"] != "Text Recognition:" {
		t.Errorf("request %+v", req)
	}
	doc, _ := readJSONObj(filepath.Join(l.readers, "ocr", "drafts", "20261029_log.json"))
	if rows := rowsOf(doc); len(rows) != 2 || rows[1]["odometer"] != 259548.0 || rows[0]["pay_cents"] != 911.0 {
		t.Errorf("rows %+v", rowsOf(doc))
	}
}

func TestLinesOfWritingAreFoundByTheGapsBetweenThem(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 300, 700))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	ink := func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			for x := 20; x < 200; x++ {
				img.SetGray(x, y, color.Gray{0})
			}
		}
	}
	ink(50, 90)   // a line
	ink(150, 190) // a line
	ink(250, 252) // a speck
	ink(300, 360) // two lines that touch ...
	ink(360, 420) // ... 120 tall, under the limit: one segment
	ink(500, 700) // 200 tall: cut in two
	segs := lineSegments(img)
	if len(segs) != 5 {
		t.Fatalf("%d segments: %v", len(segs), segs)
	}
	if segs[0].top > 50 || segs[0].bottom < 90 || segs[1].top > 150 || segs[1].bottom < 190 {
		t.Errorf("a segment must hold its line: %v", segs[:2])
	}
	if segs[3].bottom-segs[3].top > 140 || segs[4].top >= segs[3].bottom+13 {
		t.Errorf("the tall block is cut in two: %v", segs[3:])
	}
}

func TestActionOfOfficeAndOffer(t *testing.T) {
	for in, want := range map[string]string{"O": "office", "office": "office", "A": "accepted", "H": "home", "P": "pickup"} {
		if got := actionOf(in); got != want {
			t.Errorf("actionOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRenameActionsMapsOldNames(t *testing.T) {
	doc := obj{"rows": []any{obj{"action": "deliver"}, obj{"action": "offer"}, obj{"action": "pickup", "raw": obj{"type": "D"}}},
		"orig": obj{"rows": []any{obj{"action": "deliver"}}}}
	renameActions(doc)
	rows := doc["rows"].([]any)
	if rows[0].(obj)["action"] != "delivery" || rows[1].(obj)["action"] != "accepted" || rows[2].(obj)["action"] != "pickup" ||
		doc["orig"].(obj)["rows"].([]any)[0].(obj)["action"] != "delivery" {
		t.Errorf("not renamed: %v", doc)
	}
}

func TestHeaderAndFragmentsAreSplitOut(t *testing.T) {
	rows := []pageRow{
		{bandRow: bandRow{Time: "1/21/26", Odo: "26447", Type: "Miata"}, y: 100},
		{bandRow: bandRow{Time: "15:37", Odo: "457", Type: "P", Carrier: "R", Vendor: "BB"}, y: 300},
		{bandRow: bandRow{Pay: "16.47"}, y: 310},
		{bandRow: bandRow{Time: "16:12", Odo: "475", Type: "D"}, y: 380},
	}
	hdr, entries := splitHeader(rows)
	if hdr == nil || hdr.startOdo != 26447 || hdr.vehicle != "Miata" {
		t.Fatalf("header: %+v", hdr)
	}
	if len(entries) != 2 || entries[0].Pay != "16.47" {
		t.Fatalf("entries: %+v", entries)
	}
	out := draftRowsFrom(entries, hdr.startOdo)
	if out[0]["odometer"] != 26457.0 || out[1]["odometer"] != 26475.0 || out[0]["pay_cents"] != 1647 {
		t.Errorf("rows: %v", out)
	}
}

func TestPlausibleOdometerDropsATickMarkDigit(t *testing.T) {
	v, fixed, ok := plausibleOdometer("1479", 26475, 5)
	if !ok || !fixed || v != 26479 {
		t.Errorf("1479 after 26475: %v %v %v", v, fixed, ok)
	}
	if v, fixed, _ := plausibleOdometer("479", 26475, 5); v != 26479 || fixed {
		t.Errorf("479 after 26475: %v %v", v, fixed)
	}
	if v, fixed, _ := plausibleOdometer("26500", 26475, 5); v != 26500 || fixed {
		t.Errorf("a full reading is kept: %v %v", v, fixed)
	}
}

func TestVendorSplit(t *testing.T) {
	b := &vendorBook{Names: []string{"Home Depot", "CVS", "Best Buy"}, Aliases: map[string]string{"HD": "Home Depot", "BB": "Best Buy"}}
	for _, c := range []struct {
		in, vendor, note string
		known            bool
	}{
		{"CVS Annap", "CVS", "Annap", true},
		{"Cvs", "CVS", "", true},
		{"HD Annap", "Home Depot", "Annap", true},
		{"BB", "Best Buy", "", true},
		{"Home Depot, Shrewsbury PA", "Home Depot", "Shrewsbury PA", true},
		{"Giant Eagle Annap", "Giant Eagle Annap", "", false},
		{"Casa Della Nonna / Annap", "Casa Della Nonna", "Annap", true},
		{"hd / Annap", "Home Depot", "Annap", true},
		{"2/2", "2/2", "", false},
		{"", "", "", true},
	} {
		v, n, k := b.split(c.in)
		if v != c.vendor || n != c.note || k != c.known {
			t.Errorf("split(%q) = %q, %q, %v; want %q, %q, %v", c.in, v, n, k, c.vendor, c.note, c.known)
		}
	}
}

func TestTidyMovesPayToThePickupAndQuestionsIt(t *testing.T) {
	doc := obj{"rows": []any{
		obj{"id": "r1", "action": "pickup", "carrier": "roadie"},
		obj{"id": "r2", "action": "delivery", "carrier": "roadie", "pay_cents": 1647},
		obj{"id": "r3", "action": "delivery", "carrier": "doordash", "pay_cents": 500},
	}}
	tidyDraft(doc)
	rows := rowsOf(doc)
	if rows[0]["pay_cents"] != 1647 || rows[1]["pay_cents"] != nil {
		t.Errorf("pay not moved: %v %v", rows[0], rows[1])
	}
	if n, _ := rows[0]["note"].(string); !strings.Contains(n, "$16.47 was written on line r2") {
		t.Errorf("pickup note: %q", n)
	}
	if n, _ := rows[2]["note"].(string); !strings.Contains(n, "no pickup to give it to") || rows[2]["pay_cents"] != nil {
		t.Errorf("no pickup left: %v", rows[2])
	}
	if rows[1]["carrier"] != nil || rows[2]["carrier"] != "doordash" {
		t.Errorf("carriers: %v %v", rows[1]["carrier"], rows[2]["carrier"])
	}
	tidyDraft(doc) // again: nothing changes
	if rows[0]["pay_cents"] != 1647 {
		t.Errorf("second run: %v", rows[0])
	}
}

func TestWithoutInventedRowsDropsMadeUpTables(t *testing.T) {
	var said []string
	say := func(m string) { said = append(said, m) }
	table := []bandRow{{Odo: "12345"}, {Odo: "12345"}, {Odo: "12345"}}
	if got := withoutInvented(table, say); len(got) != 0 {
		t.Errorf("a table from one line should be dropped, got %d rows", len(got))
	}
	rows := []bandRow{{Odo: "12345", Vendor: "John Doe"}, {Odo: "26512", Vendor: "CVS"}}
	got := withoutInvented(rows, say)
	if len(got) != 1 || got[0].Vendor != "CVS" {
		t.Errorf("only the real row should stay, got %+v", got)
	}
	if len(said) != 2 {
		t.Errorf("each drop is reported, got %v", said)
	}
}

func TestSlippedStartRowIsPutBack(t *testing.T) {
	r := realign(pageRow{bandRow: bandRow{Time: "10/25", Odo: "9:23", Type: "258477", Carrier: "Home"}})
	if r.Time != "9:23" || r.Odo != "258477" || r.Type != "Home" {
		t.Errorf("got %+v", r.bandRow)
	}
	same := realign(pageRow{bandRow: bandRow{Time: "10:20", Odo: "497", Type: "P"}})
	if same.Time != "10:20" || same.Odo != "497" {
		t.Errorf("a good row must not move: %+v", same.bandRow)
	}
}

func TestTwelveHourTimesAreReadAs24Hour(t *testing.T) {
	rows := []pageRow{
		{bandRow: bandRow{Time: "12:17", Odo: "258550", Type: "D"}},
		{bandRow: bandRow{Time: "2:14", Odo: "258599", Type: "P"}},
		{bandRow: bandRow{Time: "3:36", Odo: "258634", Type: "D"}},
	}
	got := draftRowsFrom(rows, 258477)
	if got[1]["time"] != "14:14" || got[2]["time"] != "15:36" {
		t.Errorf("times %v %v", got[1]["time"], got[2]["time"])
	}
	if ds, _ := got[1]["doubt"].([]string); !hasString(ds, "time") {
		t.Errorf("a time changed to 24-hour is a doubt, got %v", ds)
	}
}

func TestSevenDigitOdometerIsPulledBackToTheNeighbours(t *testing.T) {
	rows := []pageRow{
		{bandRow: bandRow{Time: "9:23", Odo: "258477", Type: "H"}},
		{bandRow: bandRow{Time: "10:20", Odo: "2580497", Type: "D"}},
		{bandRow: bandRow{Time: "10:45", Odo: "507", Type: "P"}},
	}
	got := draftRowsFrom(rows, 0)
	if got[1]["odometer"] != 258497.0 || got[2]["odometer"] != 258507.0 {
		t.Errorf("odometers %v %v", got[1]["odometer"], got[2]["odometer"])
	}
}

func TestARowWithNoTimeOdometerOrActionIsANoteEntryAtItsPlace(t *testing.T) {
	rows := []pageRow{
		{bandRow: bandRow{Time: "10:20", Odo: "258497", Type: "D"}, y: 100},
		{bandRow: bandRow{Time: "Toll", Vendor: "Bay Bridge"}, y: 200},
		{bandRow: bandRow{Time: "10:45", Odo: "258507", Type: "P"}, y: 300},
	}
	got := draftRowsFrom(rows, 0)
	if len(got) != 3 || got[1]["note"] != "Toll Bay Bridge" || got[1]["time"] != nil || got[1]["vendor"] != nil {
		t.Errorf("the middle row should be a note entry, got %+v", got[1])
	}
}

func TestRebuildKeepsRowsWhoseYIsAnIntAndDoesNotTakeThemForAMadeUpTable(t *testing.T) {
	doc := obj{"rows": []any{
		obj{"y": 100, "raw": obj{"time": "9:00", "odo": "258872", "type": "Home"}},
		obj{"y": 200, "raw": obj{"time": "9:10", "odo": "258880", "type": "P", "vendor": "CVS"}},
		obj{"y": 300, "raw": obj{"time": "9:20", "odo": "258890", "type": "D"}},
	}}
	refineDraft(doc, &vendorBook{})
	if n := len(rowsOf(doc)); n != 3 {
		t.Errorf("3 rows should stay, got %d", n)
	}
}

func TestOdometerJumpDoesNotMoveTheRunningOdometer(t *testing.T) {
	rows := []pageRow{
		{bandRow: bandRow{Time: "9:00", Odo: "258872", Type: "H"}},
		{bandRow: bandRow{Time: "10:00", Odo: "000", Type: "P"}}, // would be 259000: 128 miles on
		{bandRow: bandRow{Time: "10:20", Odo: "882", Type: "D"}}, // still counted from 258872
	}
	got := draftRowsFrom(rows, 0)
	if got[1]["odometer"] != nil {
		t.Errorf("a 128-mile step should not be stored, got %v", got[1]["odometer"])
	}
	if ds, _ := got[1]["doubt"].([]string); !hasString(ds, "odometer") {
		t.Errorf("it should be a doubt, got %v", ds)
	}
	if got[2]["odometer"] != 258882.0 {
		t.Errorf("the next reading should expand from the last good one, got %v", got[2]["odometer"])
	}
}

func TestTwoJumpsThatAgreeMeanTheStartWasMisread(t *testing.T) {
	rows := []pageRow{
		{bandRow: bandRow{Time: "9:00", Odo: "259559", Type: "H"}}, // really 259859
		{bandRow: bandRow{Time: "9:15", Odo: "869", Type: "P"}},
		{bandRow: bandRow{Time: "9:47", Odo: "871", Type: "D"}},
		{bandRow: bandRow{Time: "10:07", Odo: "874", Type: "P"}},
	}
	got := draftRowsFrom(rows, 0)
	for i, want := range []float64{259559, 259869, 259871, 259874} {
		if got[i]["odometer"] != want {
			t.Errorf("row %d odometer %v, want %v", i, got[i]["odometer"], want)
		}
	}
	if ds, _ := got[1]["doubt"].([]string); !hasString(ds, "odometer") {
		t.Errorf("the first jump stays a doubt, got %v", ds)
	}
}

func TestDinnerIsABreak(t *testing.T) {
	if actionOf("Dinner") != "break" {
		t.Error("Dinner as the type is a break")
	}
	got := draftRowsFrom([]pageRow{{bandRow: bandRow{Time: "7:30", Type: "D", Note: "Dinner"}}}, 258000)
	if got[0]["action"] != "break" {
		t.Errorf("a D with no odometer and the word Dinner is a break, got %v", got[0]["action"])
	}
	if ds, _ := got[0]["doubt"].([]string); !hasString(ds, "action") {
		t.Errorf("the changed action is a doubt, got %v", ds)
	}
	del := draftRowsFrom([]pageRow{{bandRow: bandRow{Time: "7:30", Odo: "258010", Type: "D", Note: "Dinner"}}}, 258000)
	if del[0]["action"] != "delivery" {
		t.Errorf("with an odometer it stays a delivery, got %v", del[0]["action"])
	}
}

func TestRebuildDropsOldTidySentencesAndNeverWritesNil(t *testing.T) {
	doc := obj{"rows": []any{
		obj{"y": 100, "raw": obj{"time": "9:00", "odo": "258872", "type": "H"}},
		obj{"y": 200, "time": "09:10", "raw": obj{"time": "9:10", "odo": "258880", "type": "P", "vendor": "CVS"}, "note": "$3.00 was written on line r9 (<nil>) DD"},
		obj{"y": 300, "raw": obj{"time": "9:20", "odo": "258890", "type": "D", "pay": "3.00"}},
	}}
	for i := 0; i < 2; i++ {
		refineDraft(doc, &vendorBook{})
	}
	n, _ := rowsOf(doc)[1]["note"].(string)
	if strings.Count(n, "was written") != 1 || strings.Contains(n, "nil") || !strings.Contains(n, "DD") || !strings.Contains(n, "(delivery)") {
		t.Errorf("note %q", n)
	}
}

func TestKnownVendorInTheCarrierColumnIsSwappedIn(t *testing.T) {
	doc := obj{"rows": []any{
		obj{"y": 100, "time": "07:55", "action": "pickup", "raw": obj{"time": "7:55", "odo": "258372", "type": "P", "carrier": "Home Depot", "vendor": "Shrew"}},
	}}
	refineDraft(doc, &vendorBook{Names: []string{"Home Depot"}})
	r := rowsOf(doc)[0]
	if r["vendor"] != "Home Depot" || !strings.Contains(r["note"].(string), "Shrew") || r["carrier"] != nil {
		t.Errorf("got %v", r)
	}
	if ds, _ := r["doubt"].([]string); !hasString(ds, "carrier") || !hasString(ds, "vendor") {
		t.Errorf("doubts %v", ds)
	}
}

func TestCarrierCodeAfterTheVendorMovesToABlankCarrierOnly(t *testing.T) {
	mk := func(carrier string) obj {
		return obj{"rows": []any{obj{"y": 100, "time": "11:35", "action": "pickup", "raw": obj{"time": "11:35", "odo": "258885", "type": "P", "carrier": carrier, "vendor": "Univ Flow DD"}}}}
	}
	blank := mk("")
	refineDraft(blank, &vendorBook{})
	r := rowsOf(blank)[0]
	if r["carrier"] != "doordash" || r["vendor"] != "Univ Flow" {
		t.Errorf("got %v", r)
	}
	if ds, _ := r["doubt"].([]string); !hasString(ds, "carrier") {
		t.Errorf("doubts %v", ds)
	}
	set := mk("R")
	refineDraft(set, &vendorBook{})
	if r := rowsOf(set)[0]; r["carrier"] != "roadie" || r["vendor"] != "Univ Flow DD" {
		t.Errorf("a written carrier is not overruled: %v", r)
	}
}

// pageWithInkAt writes a PNG with a strip of ink at each of the given tops, and blank paper elsewhere.
func pageWithInkAt(t *testing.T, path string, h int, tops ...int) {
	img := image.NewGray(image.Rect(0, 0, 300, h))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for _, top := range tops {
		for y := top; y < top+40; y++ {
			for x := 10; x < 250; x++ {
				img.SetGray(x, y, color.Gray{0})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAStalledBandKeepsWhatWasReadAndARunAgainCarriesOn(t *testing.T) {
	l := labPathsOf(paths{dir: t.TempDir()})
	for _, d := range []string{l.pages, filepath.Join(l.readers, "fake")} {
		os.MkdirAll(d, 0o755)
	}
	pageWithInkAt(t, filepath.Join(l.pages, "20261029_log.png"), 2500, 20, 1300, 2430)
	var mu sync.Mutex
	calls := 0
	healthy := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		n, ok := calls, healthy
		mu.Unlock()
		if !ok && n >= 2 { // the first band is read; then the model stalls (it is asked twice for the second)
			http.Error(w, "model busy", http.StatusInternalServerError)
			return
		}
		row := fmt.Sprintf(`{"rows":[{"time":"9:%02d","odo":"2595%02d","type":"P","carrier":"R","vendor":"CVS","y":0.5}]}`, n, n)
		json.NewEncoder(w).Encode(map[string]any{"message": map[string]any{"content": row}})
	}))
	t.Cleanup(srv.Close)
	cfg, _ := json.Marshal(readerConfig{Model: "m", Host: srv.URL})
	os.WriteFile(filepath.Join(l.readers, "fake", "reader.json"), cfg, 0o644)
	draft := filepath.Join(l.readers, "fake", "drafts", "20261029_log.json")

	var out bytes.Buffer
	if err := runReader(l, "fake", "", &out); err == nil {
		t.Fatalf("a stalled page is reported as failed\n%s", out.String())
	}
	if calls != 3 {
		t.Errorf("the stalled band is asked for twice: %d calls", calls)
	}
	doc, err := readJSONObj(draft)
	if err != nil {
		t.Fatalf("the work so far must be kept: %v\n%s", err, out.String())
	}
	if doc["partial"] == nil || len(rowsOf(doc)) != 1 {
		t.Fatalf("one row read, marked partial: %+v", doc)
	}

	mu.Lock()
	healthy = true
	calls = 0
	mu.Unlock()
	out.Reset()
	if err := runReader(l, "fake", "", &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if calls != 2 {
		t.Errorf("only the two bands not yet read are asked for again: %d calls\n%s", calls, out.String())
	}
	doc, _ = readJSONObj(draft)
	if doc["partial"] != nil || len(rowsOf(doc)) != 3 {
		t.Errorf("a finished page has all its rows and is not partial: %+v", doc)
	}
}

func TestTypeColumnThatAlsoHoldsTheCarrierIsSplit(t *testing.T) {
	cases := []struct {
		in              pageRow
		action, carrier string
		note, vendor    string
	}{
		{pageRow{bandRow: bandRow{Type: "P R", Vendor: "Petsmart"}}, "pickup", "roadie", "", "Petsmart"},
		{pageRow{bandRow: bandRow{Type: "S start"}}, "home", "", "start", ""},
		{pageRow{bandRow: bandRow{Type: "P R T S"}}, "pickup", "roadie", "", "T S"},
		{pageRow{bandRow: bandRow{Type: "DK"}}, "delivery", "", "", ""},
		{pageRow{bandRow: bandRow{Type: "1/2"}}, "", "", "1/2", ""},
		{pageRow{bandRow: bandRow{Type: "D"}}, "delivery", "", "", ""},
	}
	for _, c := range cases {
		got := draftRowsFrom([]pageRow{{bandRow: bandRow{Time: "9:00", Odo: "258872", Type: "H"}}, {bandRow: bandRow{Time: "9:10", Odo: "258880", Type: c.in.Type, Carrier: c.in.Carrier, Vendor: c.in.Vendor}}}, 0)[1]
		a, _ := got["action"].(string)
		cr, _ := got["carrier"].(string)
		n, _ := got["note"].(string)
		v, _ := got["vendor"].(string)
		if a != c.action || cr != c.carrier || n != c.note || v != c.vendor {
			t.Errorf("type %q: action %q carrier %q note %q vendor %q; want %q %q %q %q", c.in.Type, a, cr, n, v, c.action, c.carrier, c.note, c.vendor)
		}
	}
}

func TestMarginArithmeticReadAsLinesBecomesNoteEntries(t *testing.T) {
	rows := []pageRow{
		{bandRow: bandRow{Time: "9:00", Odo: "260464", Type: "H"}},
		{bandRow: bandRow{Time: "23:38", Odo: "476", Type: "D"}},
		{bandRow: bandRow{Time: "11:00", Odo: "618", Type: "P"}},  // 142 miles on, and earlier in the day
		{bandRow: bandRow{Odo: "90210", Type: "P", Vendor: "DC"}}, // backwards (the digits after the first two would be 210), no time
		{bandRow: bandRow{Time: "23:40", Odo: "478", Type: "D"}},  // a real line after them
	}
	got := draftRowsFrom(rows, 0)
	for _, i := range []int{2, 3} {
		if got[i]["action"] != nil || got[i]["odometer"] != nil || got[i]["note"] == nil {
			t.Errorf("row %d should be a note entry: %+v", i, got[i])
		}
	}
	if got[4]["odometer"] != 260478.0 || got[4]["action"] != "delivery" {
		t.Errorf("the real line after them must read normally: %+v", got[4])
	}
	if got[1]["time"] != "23:38" {
		t.Errorf("a real line is untouched: %+v", got[1])
	}
}

func TestDateLinesAreMarkersAndRowsBelowTakeTheirDate(t *testing.T) {
	mk := func() obj {
		return obj{"page": "20261108_log", "rows": []any{
			obj{"y": 100, "raw": obj{"time": "10:53", "odo": "261324", "type": "Start"}},
			obj{"y": 200, "raw": obj{"time": "18:10", "odo": "", "type": "end"}},
			obj{"y": 300, "raw": obj{"time": "11/8/26"}},
			obj{"y": 400, "raw": obj{"time": "19:26", "odo": "261428", "type": "Start"}},
			obj{"y": 500, "raw": obj{"time": "11/9/76"}},
			obj{"y": 600, "raw": obj{"time": "12:45", "odo": "260", "type": "D"}},
		}}
	}
	doc := mk()
	for i := 0; i < 3; i++ { // again changes nothing
		refineDraft(doc, &vendorBook{})
		rows := rowsOf(doc)
		if len(rows) != 4 {
			t.Fatalf("pass %d: %d rows, want 4 (the date lines are not entries)", i, len(rows))
		}
		if rows[0]["date"] != nil || rows[1]["date"] != nil {
			t.Errorf("rows above the first date line have no date of their own: %v %v", rows[0]["date"], rows[1]["date"])
		}
		if rows[2]["date"] != "2026-11-08" || rows[3]["date"] != "2026-11-09" {
			t.Errorf("dates %v %v", rows[2]["date"], rows[3]["date"])
		}
		lines, _ := doc["date_lines"].([]any)
		if len(lines) != 2 {
			t.Fatalf("%d date lines", len(lines))
		}
		second := lines[1].(obj)
		if ds, _ := second["doubt"].([]string); second["date"] != "2026-11-09" || !hasString(ds, "year") {
			t.Errorf("a year far from the page's is the page's, with a doubt: %v", second)
		}
	}
}

func TestALineWithOtherWritingIsNotADateLine(t *testing.T) {
	doc := obj{"page": "20261108_log", "rows": []any{
		obj{"y": 100, "raw": obj{"time": "11/8/26", "odo": "500", "type": "D"}},
	}}
	refineDraft(doc, &vendorBook{})
	if len(rowsOf(doc)) != 1 || doc["date_lines"] != nil {
		t.Errorf("rows %d, date lines %v", len(rowsOf(doc)), doc["date_lines"])
	}
}

func TestDateLinesRaiseQuestionsAndExportStampsEntries(t *testing.T) {
	doc := obj{"date": "2026-11-08", "page": "20261108_log",
		"session": obj{"started_at": "10:53", "ended_at": "22:32"},
		"date_lines": []any{
			obj{"id": "d1", "y": 300, "date": "2026-11-08", "raw": "11/8/26", "doubt": []string{}},
			obj{"id": "d2", "y": 500, "date": "2026-11-12", "raw": "11/12/26", "doubt": []string{}},
			obj{"id": "d3", "y": 600, "date": "2026-11-01", "raw": "11/01/26", "doubt": []string{}},
		},
		"rows": []any{
			obj{"id": "r1", "time": "10:53", "action": "home", "odometer": 261324.0, "flags": []any{"session_start"}},
			obj{"id": "r2", "time": "18:10", "action": "staging_zone", "flags": []any{"session_end"}},
			obj{"id": "r3", "time": "19:26", "action": "home", "odometer": 261428.0, "date": "2026-11-08"},
			obj{"id": "r4", "time": "00:20", "action": "pickup", "odometer": 261500.0, "date": "2026-11-09"},
		}}
	qs := dateLineQuestions(doc)
	if len(qs) != 2 || !strings.Contains(qs[0].Text, "jumps 4 days") || !strings.Contains(qs[1].Text, "goes back") {
		t.Errorf("questions %v", qs)
	}
	loc := time.UTC
	s, err := exportSessionOf("p", doc, loc, PageCheck{})
	if err != nil {
		t.Fatal(err)
	}
	// r2 (the end entry, 18:10) has timed entries after it: the entry after it says the page goes on
	if len(s.Entries) != 3 || s.Entries[1].FollowUp == nil || !strings.Contains(*s.Entries[1].FollowUp, "goes on after the end entry at 18:10") {
		t.Errorf("entries %+v", s.Entries)
	}
	if got := s.Entries[2].OccurredAt.Format("2006-01-02 15:04"); got != "2026-11-09 00:20" {
		t.Errorf("an entry takes the date of the date line above it, got %s", got)
	}
	// the page's checks do not call 00:20 on the next day "before the row above"
	for _, q := range CheckPage(doc).Questions {
		if strings.Contains(q.Text, "before the row above") {
			t.Errorf("unexpected: %s", q.Text)
		}
	}
}

func TestAPageWithTwoDatesExportsOneSessionPerDate(t *testing.T) {
	doc := obj{"date": "2026-11-08", "page": "20261108_log",
		"session": obj{"started_at": "10:53", "start_odometer": 261324.0, "ended_at": "22:32", "end_odometer": 261510.0},
		"days":    obj{"2026-11-09": obj{"session": obj{"ended_at": "22:22", "end_odometer": 261658.0}}},
		"rows": []any{
			obj{"id": "r1", "time": "10:53", "action": "home", "odometer": 261324.0, "flags": []any{"session_start"}},
			obj{"id": "r2", "time": "11:08", "action": "pickup", "odometer": 261326.0},
			obj{"id": "r3", "time": "22:32", "action": "home", "odometer": 261510.0, "flags": []any{"session_end"}},
			obj{"id": "r4", "time": "12:45", "action": "delivery", "odometer": 261560.0, "date": "2026-11-09"},
			obj{"id": "r5", "time": "22:22", "action": "staging_zone", "odometer": 261658.0, "date": "2026-11-09", "flags": []any{"session_end"}},
		}}
	ss, check, err := exportPages("20261108_log", doc, time.UTC)
	if err != nil || len(ss) != 2 {
		t.Fatalf("%d sessions, err %v, blocking %v", len(ss), err, check.Blocking)
	}
	if ss[0].SourceRef != "20261108_log" || ss[1].SourceRef != "20261108_log@2026-11-09" || ss[0].ID == ss[1].ID {
		t.Errorf("source refs %q %q", ss[0].SourceRef, ss[1].SourceRef)
	}
	if len(ss[0].Entries) != 2 || len(ss[1].Entries) != 2 {
		t.Errorf("entries %d %d (the session's own start row is not an entry)", len(ss[0].Entries), len(ss[1].Entries))
	}
	if got := ss[1].EndedAt.Format("2006-01-02 15:04"); got != "2026-11-09 22:22" {
		t.Errorf("day 2 ends %s", got)
	}
	if ss[0].EndedAt.Format("2006-01-02 15:04") != "2026-11-08 22:32" || *ss[0].EndOdometer != 261510 {
		t.Errorf("day 1 ends %v %v", ss[0].EndedAt, ss[0].EndOdometer)
	}
	// the second date has no start on the page: it starts at its first entry, flagged
	if ss[1].StartFrom == nil || *ss[1].StartFrom != "first entry" {
		t.Errorf("start_from %v", ss[1].StartFrom)
	}
}

func TestOneDateStaysOnePage(t *testing.T) {
	doc := obj{"date": "2026-11-08", "rows": []any{obj{"id": "r1", "time": "10:53", "action": "home"}, obj{"id": "r2", "time": "11:00", "date": "2026-11-08", "action": "pickup"}}}
	if d := splitByDate("20261108_log", doc); len(d) != 1 || d[0].Name != "20261108_log" {
		t.Errorf("%v", d)
	}
}
