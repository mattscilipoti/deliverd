package main

import (
	"bytes"
	tea "github.com/charmbracelet/bubbletea"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestTheMostUsedSpellingWinsAndATieGoesToTheOneWithCapitals(t *testing.T) {
	for _, c := range []struct {
		in   map[string]int
		want string
	}{
		{map[string]int{"CVS": 5, "cvs": 2, "Cvs": 1}, "CVS"},
		{map[string]int{"CVS": 1, "cvs": 4}, "cvs"}, // the data's choice, even when it is all lower case
		{map[string]int{"cvs": 2, "Cvs": 2}, "Cvs"}, // a tie: not all lower case
		{map[string]int{"CVS": 2, "Cvs": 2}, "CVS"}, // a tie of two with capitals: the same answer every run
		{nil, ""},
	} {
		for i := 0; i < 20; i++ { // map order must not matter
			if got := bestSpelling(c.in); got != c.want {
				t.Fatalf("bestSpelling(%v) = %q, want %q", c.in, got, c.want)
			}
		}
	}
}

func TestATypedVendorTakesTheSpellingInUseAndOnlyCaseAndSpacesAreMatched(t *testing.T) {
	h := historyFrom([]Route{{Vendor: "CVS"}, {Vendor: "CVS"}, {Vendor: "cvs"}, {Vendor: "CVS AB"}})
	for in, want := range map[string]string{
		"cvs": "CVS", "Cvs": "CVS", "  cvs ": "CVS", "CVS": "CVS",
		"CVS AB": "CVS AB", "cvs  ab": "CVS AB", // spaces collapse
		"CVS GB": "CVS GB", // another vendor: not touched
		"Giant":  "Giant",  // new: as typed
		"":       "",
	} {
		if got := h.CanonVendor(in); got != want {
			t.Errorf("CanonVendor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEditingARouteToAnotherSpellingMovesTheCount(t *testing.T) {
	h := emptyHistory()
	at := time.Now()
	h.Record(Route{Vendor: "cvs"}, nil, at)
	h.Record(Route{Vendor: "CVS"}, nil, at)
	h.Record(Route{Vendor: "CVS"}, nil, at)
	old := Route{Vendor: "cvs"}
	h.Record(Route{Vendor: "CVS"}, &old, at)
	if sp := h.Vendors["cvs"].Spell; sp["CVS"] != 3 || sp["cvs"] != 0 {
		t.Errorf("spellings after the edit: %v", sp)
	}
}

func TestAHistoryFromBeforeSpellingsWereCountedLearnsThemFromTheSetsOnce(t *testing.T) {
	dir := t.TempDir()
	store := Store{Dir: dir}
	if err := store.Save("a", []Route{valid("CVS"), valid("CVS"), valid("cvs")}); err != nil {
		t.Fatal(err)
	}
	old := `{"carriers":{},"vendors":{"cvs":{"name":"cvs","n":3}},"places":{},"vendorOrigins":{}}`
	if err := os.WriteFile(filepath.Join(dir, historyFile), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	h := store.LoadHistory()
	if got := h.CanonVendor("cvs"); got != "CVS" {
		t.Errorf("canonical after learning = %q, spellings %v", got, h.Vendors["cvs"].Spell)
	}
	if h.Vendors["cvs"].Count != 3 {
		t.Errorf("the count changed: %d", h.Vendors["cvs"].Count)
	}
}

func TestAVendorTypedInAnotherCaseIsSavedAsTheOneInUseAndTheMarkFlashes(t *testing.T) {
	m := newModel(Store{})
	m.history = historyFrom([]Route{{Vendor: "Walmart"}, {Vendor: "Walmart"}})
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "walmart"})
	m.submit()
	if len(m.routes) != 1 || m.routes[0].Vendor != "Walmart" {
		t.Fatalf("routes = %+v", m.routes)
	}
	if m.changeFlash == 0 || !m.flashAsk {
		t.Error("the mark does not flash")
	}
	if !strings.Contains(m.status, "Vendor spelled as Walmart (was walmart)") {
		t.Errorf("the status does not say what changed: %q", m.status)
	}
	if got := m.history.Vendors["walmart"].Spell; got["Walmart"] != 3 || len(got) != 1 {
		t.Errorf("spellings counted: %v", got)
	}
	m.changeField, m.changeFlash = fVendor, flashFrames-1 // an even frame: shown
	if v := plainText(m.formView()); !strings.Contains(v, ChangedMark) {
		t.Errorf("the mark is not beside the Vendor:\n%s", v)
	}
	m.changeFlash = 0
	if v := plainText(m.formView()); strings.Contains(v, ChangedMark) {
		t.Error("the mark stays after the flash")
	}
	// A vendor typed as it is kept does not flash.
	m = newModel(Store{})
	m.history = historyFrom([]Route{{Vendor: "Walmart"}})
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "Walmart"})
	m.submit()
	if m.changeFlash != 0 {
		t.Error("flashed for a vendor that was not changed")
	}
}

func TestLeavingTheVendorFieldShowsTheSpellingInUse(t *testing.T) {
	m := newModel(Store{})
	m.history = historyFrom([]Route{{Vendor: "Giant Food"}})
	m.inputs[fVendor].SetValue("giant food")
	m.focus = fVendor
	m.setFocus(fOrigin)
	if got := m.inputs[fVendor].Value(); got != "Giant Food" || m.changeFlash == 0 {
		t.Errorf("field %q, flash %d", got, m.changeFlash)
	}
}

// valid is a route a set can save and read back.
func valid(vendor string) Route {
	return Route{Vendor: vendor, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Fit: FitEasy}
}

func writeSets(t *testing.T) Store {
	t.Helper()
	store := Store{Dir: t.TempDir()}
	for name, vendors := range map[string][]string{
		"261101a":     {"CVS", "cvs", "Giant"},
		"sub/261102b": {"CVS", "CVS AB", "Cvs  "},
		"261103c":     {"CVS GB", "Home Depot", "Home Goods"},
	} {
		var rs []Route
		for i, v := range vendors {
			r := valid(v)
			r.Entry = i + 1
			rs = append(rs, r)
		}
		if err := store.Save(name, rs); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func TestTheVendorReportStartsWithTheCountsOfEachVersionThenOnlyTheSuspects(t *testing.T) {
	store := writeSets(t)
	before, _ := os.ReadFile(store.path("261101a"))
	rep, err := VendorCleanup(store, time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(store.path("261101a")); !bytes.Equal(before, after) {
		t.Error("a report without --write changed a file")
	}
	var out bytes.Buffer
	reportVendors(&out, store, rep, false, false)
	text := out.String()
	counts := strings.Index(text, "Counts:")
	table := strings.Index(text, "Routes to look at")
	if counts < 0 || table < counts {
		t.Fatalf("the counts do not come first, then the table:\n%s", text)
	}
	head := text[counts:table]
	for _, want := range []string{"CVS: 2", "Cvs: 1", "cvs: 1", "CVS AB: 1", "CVS GB: 1", "Giant: 1", "Home Depot: 1"} {
		if !strings.Contains(head, want) {
			t.Errorf("the summary is missing %q:\n%s", want, head)
		}
	}
	for _, want := range []string{
		`"Cvs", "cvs" becomes "CVS"`, "Would change 2 routes in 2 files",
		"case → CVS", store.path("261101a"),
		"№2 (route 2)", "first word", store.path("261103c"),
		"Home Depot", "Home Goods",
	} {
		if !strings.Contains(text[table:], want) && !strings.Contains(text, want) {
			t.Errorf("the report is missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text[table:], "Giant") {
		t.Errorf("a vendor that is no suspect is in the table:\n%s", text)
	}
	var all bytes.Buffer
	reportVendors(&all, store, rep, false, true)
	if !strings.Contains(all.String()[strings.Index(all.String(), "Every route"):], "Giant") {
		t.Errorf("--verbose does not list every vendor:\n%s", all.String())
	}
}

func TestTheVendorCleanupMakesCaseVariantsOneBacksUpAndRebuildsTheHistory(t *testing.T) {
	store := writeSets(t)
	store.SaveHistory(historyFrom(store.savedRoutes()))
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.Local)
	rep, err := VendorCleanup(store, now, true)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Backup == "" || len(rep.Changed) != 2 {
		t.Fatalf("report: %+v", rep)
	}
	for _, set := range []string{"261101a", "sub/261102b"} {
		rs, _ := store.Load(set)
		for _, r := range rs {
			if strings.EqualFold(strings.TrimSpace(r.Vendor), "cvs") && r.Vendor != "CVS" {
				t.Errorf("%s still has %q", set, r.Vendor)
			}
		}
		if _, err := os.Stat(filepath.Join(rep.Backup, filepath.FromSlash(set)+storeExt)); err != nil {
			t.Errorf("no backup of %s: %v", set, err)
		}
	}
	if _, err := os.Stat(store.historyPath()); err == nil {
		t.Error("the history was kept: it still counts the old spellings")
	}
	if got := store.LoadHistory().CanonVendor("cvs"); got != "CVS" {
		t.Errorf("the rebuilt history gives %q", got)
	}
	again, _ := VendorCleanup(store, now.Add(time.Hour), true)
	if len(again.Respelled) != 0 || len(again.Changed) != 0 {
		t.Errorf("a second run still finds work: %+v", again)
	}
}

func TestVendorNamesIsInThePeriodicTableEveryThreeMonths(t *testing.T) {
	for _, p := range PeriodicItems {
		if p.ID == "vendors" {
			next := p.NextDue(time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC))
			if next.Format("2006-01-02") != "2027-02-26" || p.Auto || !strings.Contains(p.Where, "--vendors") {
				t.Errorf("item: next %v, %+v", next, p)
			}
			return
		}
	}
	t.Error("no Vendor names row in the periodic table")
}

func TestASetThatDoesNotReadIsLeftAloneAndSaidSo(t *testing.T) {
	store := writeSets(t)
	if err := os.WriteFile(store.path("bad"), []byte(`{"name":"bad","routes":[{"pay":0}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := VendorCleanup(store, time.Now(), true)
	if err != nil || len(rep.Skipped) != 1 {
		t.Fatalf("skipped %v, err %v", rep.Skipped, err)
	}
	if b, _ := os.ReadFile(store.path("bad")); !strings.Contains(string(b), `"pay":0`) {
		t.Error("the set that did not read was rewritten")
	}
}

func TestTheChangedMarkSitsInTheLeaderDotsJustBeforeTheVendorName(t *testing.T) {
	m := newModel(Store{})
	m.inputs[fVendor].SetValue("Giant Food")
	m.changeField, m.changeFlash = fVendor, 2 // a frame where it shows
	if v := plainText(m.formView()); !strings.Contains(v, "Vendor ·"+"·"+"·"+ChangedMark+"·Giant Food") && !regexp.MustCompile(`Vendor ·+`+ChangedMark+`·Giant Food`).MatchString(v) {
		t.Errorf("the mark is not in the dots before the name:\n%s", v)
	}
	m.changeFlash = 3 // a frame where it is out: the plain dots
	if v := plainText(m.formView()); strings.Contains(v, ChangedMark) || !strings.Contains(v, "Vendor ······Giant Food") {
		t.Errorf("the dots are not back when the mark blinks out:\n%s", v)
	}
}

func TestRunningTheVendorReportMarksItsPeriodicRowChecked(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	at := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	if err := MarkChecked(store, "vendors", at); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.LoadPeriodic(); !got["vendors"].Equal(at) {
		t.Errorf("checked: %v", got)
	}
}

func TestAnEmptyHistoryFileIsRebuiltFromTheSetsSoSuggestionsAndSpellingWork(t *testing.T) {
	dir := t.TempDir()
	store := Store{Dir: dir}
	if err := store.Save("a", []Route{valid("CVS"), valid("CVS")}); err != nil {
		t.Fatal(err)
	}
	empty := `{"carriers":{},"vendors":{},"places":{},"vendorOrigins":{}}`
	if err := os.WriteFile(filepath.Join(dir, historyFile), []byte(empty), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := store.LoadHistory().CanonVendor("cvs"); got != "CVS" {
		t.Errorf("an empty history file was kept: %q", got)
	}
}

func TestTabTakingASuggestionInAnotherCaseFlashesTheMarkToo(t *testing.T) {
	m := newModel(Store{})
	m.history = historyFrom([]Route{{Vendor: "CVS"}})
	m.suggestFields()
	m.focus = fVendor
	m.inputs[fVendor].Focus()
	m = typeInto(m, "cvs")
	m = press(m, tea.KeyTab)                            // takes the gray CVS, in the case in use
	if got := m.inputs[fVendor].Value(); got != "CVS" { // whether Tab took the suggestion or left the field, which corrects it
		t.Fatalf("value %q, focus %d", got, m.focus)
	}
	if m.changeFlash == 0 || !strings.Contains(m.status, "Vendor spelled as CVS (was cvs)") {
		t.Errorf("flash %d, status %q", m.changeFlash, m.status)
	}
	// Typed in the case in use: nothing to say.
	m = newModel(Store{})
	m.history = historyFrom([]Route{{Vendor: "CVS"}})
	m.suggestFields()
	m.focus = fVendor
	m.inputs[fVendor].Focus()
	m = typeInto(m, "CV")
	m = press(m, tea.KeyTab)
	if m.changeFlash != 0 {
		t.Error("flashed for a suggestion that only added letters")
	}
}

func TestNoteChangeSaysWhatChangedAndFlashesOnlyWhenAskedTo(t *testing.T) {
	m := newModel(Store{})
	m.noteChange(fOrigin, "Origin read as", "bwi", "Baltimore, MD", false)
	if !strings.Contains(m.status, "Origin read as Baltimore, MD (was bwi)") || m.changeFlash != 0 {
		t.Errorf("without flash: status %q, flash %d", m.status, m.changeFlash)
	}
	m.noteChange(fOrigin, "Origin read as", "bwi", "Baltimore, MD", true)
	if m.changeFlash == 0 || m.changeField != fOrigin || m.changeMark(fOrigin) != "" && m.changeFlash%2 == 1 || m.changeMark(fVendor) != "" {
		t.Errorf("with flash: field %d, flash %d", m.changeField, m.changeFlash)
	}
}

func TestADurationReadAsHoursIsSaidButTidyingIsNot(t *testing.T) {
	m := newModel(Store{})
	m.inputs[fDuration].SetValue("2")
	m.normalizeField(fDuration)
	if m.inputs[fDuration].Value() != "2h:00m" || !strings.Contains(m.status, "Duration read as 2h:00m (was 2)") || m.changeField != fDuration || m.changeFlash == 0 {
		t.Errorf("value %q, status %q, flash %d on field %d", m.inputs[fDuration].Value(), m.status, m.changeFlash, m.changeField)
	}
	m = newModel(Store{})
	m.inputs[fDuration].SetValue("5 39") // same meaning, tidier: recoverable from what is shown
	m.normalizeField(fDuration)
	if m.inputs[fDuration].Value() != "5h:39m" || m.status != "" || m.changeFlash != 0 {
		t.Errorf("tidying was announced: status %q, flash %d", m.status, m.changeFlash)
	}
}
