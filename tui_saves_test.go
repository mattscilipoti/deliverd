package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func newSaveModel(t *testing.T) model {
	t.Helper()
	return newModel(options{seatsDown: true, merge: true, storeDir: t.TempDir()})
}

func saveAsName(m model, name string) model {
	m = press(m, "esc", "W")
	m.nameInput.SetValue(name)
	return press(m, "enter")
}

func TestSaveNewLoad(t *testing.T) {
	m := fixedClock(typeSet(newSaveModel(t), "10", "10", "10", "2"))
	m = press(m, "esc", "w") // no name yet, so it prompts, starting with today's date
	if m.mode != modeSave {
		t.Fatalf("mode = %v, want the name prompt", m.mode)
	}
	m = press(m, "Tuesday", "enter")
	if m.loadName != "20261109-Tuesday" || m.dirty() || m.mode != modeCommand {
		t.Errorf("loadName=%q dirty=%v mode=%v", m.loadName, m.dirty(), m.mode)
	}
	got, err := m.store.Load("20261109-Tuesday")
	if err != nil || len(got) != 1 || got[0].Qty != 2 {
		t.Errorf("stored = %v, %v", got, err)
	}
	if !strings.Contains(m.View(), `Saved "20261109-Tuesday"`) {
		t.Errorf("view missing save confirmation:\n%s", m.View())
	}
}

func TestEditThenOverwrite(t *testing.T) {
	m := saveAsName(typeSet(newSaveModel(t), "10", "10", "10", "2"), "run")
	m = press(m, "i")
	m = typeSet(m, "20", "20", "20", "1")
	if !m.dirty() || !strings.Contains(m.View(), "modified") {
		t.Fatalf("dirty=%v, want modified after adding a set", m.dirty())
	}
	m = press(m, "esc", "w") // overwrite, no prompt
	if m.mode != modeCommand || m.dirty() {
		t.Errorf("mode=%v dirty=%v, want saved silently", m.mode, m.dirty())
	}
	got, _ := m.store.Load("run")
	if len(got) != 2 {
		t.Errorf("stored sets = %v, want the edited load", got)
	}
}

func TestSaveAsKeepsOriginal(t *testing.T) {
	m := saveAsName(typeSet(newSaveModel(t), "10", "10", "10", "2"), "original")
	m = press(m, "i")
	m = typeSet(m, "20", "20", "20", "1")
	m = saveAsName(m, "copy")
	if m.loadName != "copy" {
		t.Errorf("loadName = %q, want copy", m.loadName)
	}
	orig, _ := m.store.Load("original")
	cp, _ := m.store.Load("copy")
	if len(orig) != 1 || len(cp) != 2 {
		t.Errorf("original=%v copy=%v, want original untouched", orig, cp)
	}
}

func TestSaveAsExistingNameAsksFirst(t *testing.T) {
	m := saveAsName(typeSet(newSaveModel(t), "10", "10", "10", "1"), "a")
	m = press(m, "i")
	m = typeSet(m, "20", "20", "20", "1")
	m = saveAsName(m, "b")   // b is new, saved without a prompt
	m = press(m, "N", "esc") // a new session (skipping the count): b is no longer open
	m = press(m, "i")
	m = typeSet(m, "5", "5", "5", "9")
	m = saveAsName(m, "a") // a exists and isn't the open load (b is)
	if m.mode != modeConfirm || !strings.Contains(m.View(), `Overwrite the saved load "a"?`) {
		t.Fatalf("mode=%v, want an overwrite confirmation", m.mode)
	}
	m = press(m, "n")
	if got, _ := m.store.Load("a"); len(got) != 1 || got[0].Qty != 1 {
		t.Errorf("a = %v after cancelling, want it unchanged", got)
	}
	m = saveAsName(press(m, "i"), "a")
	m = press(m, "y")
	if got, _ := m.store.Load("a"); len(got) != 1 || got[0].Qty != 9 {
		t.Errorf("a = %v after confirming, want the new content", got)
	}
}

func TestOpenLoad(t *testing.T) {
	m := saveAsName(typeSet(newSaveModel(t), "10", "10", "10", "3"), "first")
	m = press(m, "i") // add another set: now differs from what's saved
	m = typeSet(m, "20", "20", "20", "1")
	m = press(m, "esc", "o")
	if m.mode != modeOpen {
		t.Fatalf("mode = %v, want the open list", m.mode)
	}
	m = press(m, "enter")
	if m.mode != modeConfirm {
		t.Fatalf("mode = %v, want a discard confirmation since the load was changed", m.mode)
	}
	m = press(m, "y")
	if len(m.load.Sets) != 1 || m.load.Sets[0].Qty != 3 || m.dirty() || m.mode != modeCommand {
		t.Errorf("Sets=%v dirty=%v mode=%v", m.load.Sets, m.dirty(), m.mode)
	}
}

func TestOpenCleanLoadNeedsNoConfirm(t *testing.T) {
	m := saveAsName(typeSet(newSaveModel(t), "10", "10", "10", "1"), "x")
	m = press(m, "o", "enter")
	if m.mode != modeCommand || m.err != nil {
		t.Errorf("mode=%v err=%v, want opened straight away", m.mode, m.err)
	}
}

func TestOpenWithNothingSaved(t *testing.T) {
	m := press(newSaveModel(t), "esc", "o")
	if m.mode != modeCommand || !strings.Contains(m.status, "No saved loads") {
		t.Errorf("mode=%v status=%q", m.mode, m.status)
	}
}

func TestSaveErrors(t *testing.T) {
	m := press(newSaveModel(t), "esc", "w")
	if m.err == nil || m.mode != modeCommand {
		t.Errorf("empty save: err=%v mode=%v, want an error", m.err, m.mode)
	}
	m = typeSet(newSaveModel(t), "10", "10", "10", "1")
	m = saveAsName(m, "bad/name")
	if m.err == nil || m.mode != modeSave || len(listOrNil(m)) != 0 {
		t.Errorf("bad name: err=%v mode=%v saved=%v", m.err, m.mode, listOrNil(m))
	}
	noDir := typeSet(newModel(options{seatsDown: true, merge: true}), "10", "10", "10", "1")
	noDir = press(noDir, "esc", "w")
	if noDir.err == nil {
		t.Error("saving with no storage directory should report an error")
	}
}

func listOrNil(m model) []string {
	names, _ := m.store.List()
	return names
}

func TestHeaderShowsSaveDirectory(t *testing.T) {
	m := newSaveModel(t)
	if want := "Saved load: none (" + m.store.Dir + ")"; !strings.Contains(m.View(), want) {
		t.Errorf("view missing %q:\n%s", want, m.View())
	}
	m = saveAsName(typeSet(m, "10", "10", "10", "1"), "Tuesday")
	if want := "Saved load: Tuesday (" + m.store.Dir + ")"; !strings.Contains(m.View(), want) {
		t.Errorf("view missing %q:\n%s", want, m.View())
	}
	m = press(typeSet(press(m, "i"), "20", "20", "20", "1"), "esc")
	if !strings.Contains(m.View(), "Saved load: Tuesday ("+m.store.Dir+") – modified") {
		t.Errorf("modified state should keep the directory:\n%s", m.View())
	}
}

func TestDisplayDirShortensHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	if got := displayDir(filepath.Join(home, ".config", "deliverd", "loads")); got != filepath.Join("~", ".config", "deliverd", "loads") {
		t.Errorf("displayDir = %q", got)
	}
	if got := displayDir("/var/data"); got != "/var/data" {
		t.Errorf("displayDir = %q, want unchanged outside home", got)
	}
	if got := displayDir(""); got != "saving unavailable" {
		t.Errorf("displayDir(\"\") = %q", got)
	}
}

func fixedClock(m model) model {
	m.now = func() time.Time { return time.Date(2026, 11, 9, 14, 30, 0, 0, time.UTC) }
	return m
}

func TestNewSessionClearsAndForgetsTheOpenLoad(t *testing.T) {
	m := saveAsName(typeSet(newSaveModel(t), "10", "10", "10", "2"), "tuesday")
	m = press(m, "N") // saved and unchanged: nothing to lose, so no question; it asks how many items instead
	if m.mode != modeCount || len(m.load.Sets) != 0 || m.loadName != "" || m.dirty() {
		t.Fatalf("mode=%v sets=%v loadName=%q dirty=%v; want a clean new session asking for the count", m.mode, m.load.Sets, m.loadName, m.dirty())
	}
	if !strings.Contains(m.status, "New session") {
		t.Errorf("status = %q", m.status)
	}
	m = press(m, "esc")
	// Saving the new items asks for a name; it can't overwrite the load that was open.
	m = press(m, "i")
	m = typeSet(m, "5", "5", "5", "9")
	m = press(m, "esc", "w")
	if m.mode != modeSave {
		t.Fatalf("mode = %v, want the name prompt, not an overwrite of tuesday", m.mode)
	}
	if got, _ := m.store.Load("tuesday"); len(got) != 1 || got[0].Qty != 2 {
		t.Errorf("tuesday = %v, want it untouched", got)
	}
}

func TestNewSessionAsksBeforeDiscardingUnsavedItems(t *testing.T) {
	m := typeSet(newSaveModel(t), "10", "10", "10", "2")
	m = press(m, "esc", "N")
	if m.mode != modeConfirm || !strings.Contains(m.View(), "start a new session") {
		t.Fatalf("mode=%v, want a confirmation", m.mode)
	}
	m = press(m, "n")
	if len(m.load.Sets) != 1 {
		t.Fatalf("Sets = %v after cancelling, want them kept", m.load.Sets)
	}
	m = press(m, "N", "y")
	if len(m.load.Sets) != 0 || m.loadName != "" || m.mode != modeCount {
		t.Errorf("Sets=%v loadName=%q mode=%v after confirming", m.load.Sets, m.loadName, m.mode)
	}
}

func TestCNoLongerClears(t *testing.T) {
	m := saveAsName(typeSet(newSaveModel(t), "10", "10", "10", "2"), "keep")
	m = press(m, "c")
	if len(m.load.Sets) != 1 || m.loadName != "keep" || m.dirty() {
		t.Errorf("Sets=%v loadName=%q dirty=%v; c should do nothing now", m.load.Sets, m.loadName, m.dirty())
	}
}

func TestFirstSaveOfASessionStartsTheNameWithTodaysDate(t *testing.T) {
	m := fixedClock(typeSet(newSaveModel(t), "10", "10", "10", "1"))
	m = press(m, "esc", "w")
	if m.mode != modeSave || m.nameInput.Value() != "20261109-" {
		t.Fatalf("mode=%v name=%q; want the prompt starting 20261109-", m.mode, m.nameInput.Value())
	}
	if v := m.View(); !strings.Contains(v, "20261109-") || !strings.Contains(v, "starts with today's date") {
		t.Errorf("save screen:\n%s", v)
	}
	// The cursor is at the end, so typing finishes the name.
	m = press(m, "delivery", "enter")
	if m.loadName != "20261109-delivery" || m.err != nil {
		t.Errorf("loadName=%q err=%v", m.loadName, m.err)
	}
	// Save As on an open load starts from its own name, not the date.
	m = press(m, "W")
	if m.nameInput.Value() != "20261109-delivery" {
		t.Errorf("save as starts with %q, want the open load's name", m.nameInput.Value())
	}
	// And a new session starts with the date again.
	m = press(m, "esc", "N", "esc", "i")
	m = typeSet(m, "5", "5", "5", "1")
	m = press(m, "esc", "W")
	if m.nameInput.Value() != "20261109-" {
		t.Errorf("after N, save as starts with %q, want the date", m.nameInput.Value())
	}
}

func TestQuitAsksBeforeDiscardingUnsavedItemsButNotWhenSaved(t *testing.T) {
	m := typeSet(newSaveModel(t), "10", "10", "10", "1")
	m = press(m, "esc")
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	m = next.(model)
	if cmd != nil || m.mode != modeConfirm || !strings.Contains(m.View(), "Quit and discard") {
		t.Fatalf("cmd=%v mode=%v; want a confirmation and no quit yet", cmd != nil, m.mode)
	}
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	m = next.(model)
	if cmd != nil || m.mode != modeCommand {
		t.Fatalf("cancelling: cmd=%v mode=%v", cmd != nil, m.mode)
	}
	m = saveAsName(m, "done")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd == nil || cmd() != tea.Quit() {
		t.Error("q on saved items should quit at once")
	}
	// Ctrl+C always quits, saved or not.
	m = press(m, "i")
	m = typeSet(m, "5", "5", "5", "1")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd == nil || cmd() != tea.Quit() {
		t.Error("ctrl+c should quit from anywhere")
	}
}

var ansiCodes = regexp.MustCompile("\x1b\\[[0-9;]*m")

// plainText is s without its colour and style codes.
func plainText(s string) string { return ansiCodes.ReplaceAllString(s, "") }

func TestANewSessionAsksHowManyItemsAndShowsItWithTheCountSoFar(t *testing.T) {
	m := newSaveModel(t)
	m = press(m, "esc", "N")
	if m.mode != modeCount || !strings.Contains(m.View(), "How many items are you loading?") {
		t.Fatalf("mode=%v, want the count prompt:\n%s", m.mode, m.View())
	}
	if strings.Contains(m.View(), "Items to load") {
		t.Error("a number is shown before one is given")
	}
	m = press(m, "12", "enter")
	if m.target != 12 || m.mode != modeItem {
		t.Fatalf("target=%d mode=%v; want 12 and on to adding items", m.target, m.mode)
	}
	if v := plainText(m.View()); !strings.Contains(v, "Items to load: 12    entered so far: 0") {
		t.Errorf("the count line is missing or wrong:\n%s", v)
	}
	// The count so far is the quantities added up.
	m = typeSet(m, "10", "10", "10", "5")
	m = typeSet(m, "8", "8", "8", "4")
	if v := plainText(m.View()); !strings.Contains(v, "entered so far: 9") {
		t.Errorf("after 5 and 4 items:\n%s", v)
	}
}

func TestTheCountIsABlockOfGreenWhenItMatchesAndRedWhenOver(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	countLine := func(m model) string {
		for _, l := range strings.Split(m.View(), "\n") {
			if strings.Contains(plainText(l), "Items to load") {
				return l
			}
		}
		return ""
	}
	m := press(newSaveModel(t), "esc", "N", "9", "enter")
	m = typeSet(m, "10", "10", "10", "5")
	under := countLine(m)
	if strings.Contains(under, "102m") || strings.Contains(under, "41m") {
		t.Errorf("5 of 9 should have no background: %q", under)
	}
	m = typeSet(m, "8", "8", "8", "4")
	if got := countLine(m); !strings.Contains(got, "102m") || !strings.Contains(got, ";30;") {
		t.Errorf("9 of 9 should be black on bright green: %q", got)
	}
	m = typeSet(m, "6", "6", "6", "1")
	if got := countLine(m); !strings.Contains(got, "41m") || !strings.Contains(got, ";97;") {
		t.Errorf("10 of 9 should be white on red: %q", got)
	}
}

func TestTheCountPromptTakesBlankSkipsAndRejectsBadNumbers(t *testing.T) {
	m := press(newSaveModel(t), "esc", "N", "enter") // blank: no count
	if m.target != 0 || m.mode != modeItem {
		t.Errorf("blank: target=%d mode=%v", m.target, m.mode)
	}
	m = press(m, "esc", "N", "abc", "enter")
	if m.mode != modeCount || m.err == nil {
		t.Errorf("a word: mode=%v err=%v; want the prompt kept with an error", m.mode, m.err)
	}
	m.countInput.SetValue("0")
	if m = press(m, "enter"); m.mode != modeCount || m.err == nil {
		t.Errorf("zero: mode=%v err=%v", m.mode, m.err)
	}
	m = press(m, "esc") // leave it as it was
	if m.mode != modeCommand || m.target != 0 {
		t.Errorf("esc: mode=%v target=%d", m.mode, m.target)
	}
}

func TestNChangesTheCountWithoutClearingAndOpeningALoadForgetsIt(t *testing.T) {
	m := saveAsName(typeSet(press(newSaveModel(t), "esc", "N", "5", "enter"), "10", "10", "10", "2"), "x")
	m = press(m, "esc", "n")
	if m.mode != modeCount || m.countInput.Value() != "5" || len(m.load.Sets) != 1 {
		t.Fatalf("mode=%v value=%q sets=%v; want the prompt on 5 with the items kept", m.mode, m.countInput.Value(), m.load.Sets)
	}
	m.countInput.SetValue("8")
	m = press(m, "enter", "esc")
	if m.target != 8 || len(m.load.Sets) != 1 {
		t.Errorf("target=%d sets=%v", m.target, m.load.Sets)
	}
	m = press(m, "o", "enter")
	if m.target != 0 || strings.Contains(m.View(), "Items to load") {
		t.Errorf("opening a load kept the count: target=%d", m.target)
	}
}

func TestStartingTheProgramAsksHowManyItemsLikeANewSession(t *testing.T) {
	m := startModel(options{seatsDown: true, merge: true, storeDir: t.TempDir()})
	if m.mode != modeCount || !strings.Contains(m.View(), "How many items are you loading?") {
		t.Fatalf("mode=%v; want the count prompt at start:\n%s", m.mode, m.View())
	}
	if m.loadName != "" || len(m.load.Sets) != 0 || m.target != 0 {
		t.Errorf("loadName=%q sets=%v target=%d", m.loadName, m.load.Sets, m.target)
	}
	m = press(m, "6", "enter")
	if m.target != 6 || m.mode != modeItem || !strings.Contains(plainText(m.View()), "Items to load: 6    entered so far: 0") {
		t.Errorf("target=%d mode=%v:\n%s", m.target, m.mode, plainText(m.View()))
	}
	// Esc skips it and leaves the item sets to the command keys, as in a new session.
	if m = press(startModel(options{seatsDown: true, merge: true, storeDir: t.TempDir()}), "esc"); m.mode != modeCommand || m.target != 0 {
		t.Errorf("esc: mode=%v target=%d", m.mode, m.target)
	}
}

func TestTheItemsLineIsJustAboveTheFormAndCountsEveryItem(t *testing.T) {
	m := press(newSaveModel(t), "esc", "N", "3", "enter")
	m = typeSet(m, "10", "10", "10", "2") // 2 of one kind
	m = typeSet(m, "8", "8", "8", "1")    // 1 of another
	lines := strings.Split(plainText(m.View()), "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "Add item set (inches):") {
			if i == 0 || strings.Join(strings.Fields(lines[i-1]), " ") != "Items to load: 3 entered so far: 3" {
				t.Errorf("the line above the form is %q", lines[i-1])
			}
			return
		}
	}
	t.Fatalf("no form heading:\n%s", plainText(m.View()))
}

func TestTheCountSumsQuantitiesAcrossSetsAndEmptyQtyIsOne(t *testing.T) {
	var l Load
	if l.ItemCount() != 0 {
		t.Error("empty load")
	}
	l.Sets = []ItemSet{{Qty: 2}, {Qty: 1}, {Qty: 4}}
	if got := l.ItemCount(); got != 7 {
		t.Errorf("2 + 1 + 4 = %d, want 7", got)
	}
	m := press(newSaveModel(t), "esc", "N", "9", "enter")
	m = typeSet(m, "10", "10", "10", "")
	if got := m.load.ItemCount(); got != 1 {
		t.Errorf("an empty Qty counts as one item, got %d", got)
	}
}

func TestTheCountPromptShowsItsWholePlaceholderNotJustItsFirstLetter(t *testing.T) {
	m := press(newSaveModel(t), "esc", "N")
	if v := plainText(m.View()); !strings.Contains(v, "Items: how many") {
		t.Errorf("the prompt shows a cut-off placeholder:\n%s", v)
	}
	if m.countInput.Value() != "" {
		t.Errorf("the input has a value %q; it should be empty", m.countInput.Value())
	}
}
