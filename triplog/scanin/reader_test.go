package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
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
	if actionOf("P") != "pickup" || actionOf("D") != "deliver" || actionOf("Start") != "home" || actionOf("???") != "" {
		t.Error("actions")
	}
	if carrierOf("R") != "roadie" || carrierOf("DD") != "doordash" || carrierOf("") != "" {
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
	ref := `{"rows":[{"time":"09:25","odometer":259541,"action":"pickup","carrier":"roadie","vendor":"Lowes","pay_cents":911},{"time":"09:58","odometer":259548,"action":"deliver","carrier":"roadie"}],"reference":{"reviewed":true}}`
	os.MkdirAll(l.reference, 0o755)
	os.WriteFile(filepath.Join(l.reference, "20261029_log.json"), []byte(ref), 0o644)
	var sc bytes.Buffer
	if err := labScore(l, "fake", &sc); err != nil || !strings.Contains(sc.String(), "every field right 100%") {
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
