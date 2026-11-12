// Tests for the help screen's list of hotkeys: its A to Z order, and that it matches the keys the table answers.

package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func labels(keys []hotkey) []string {
	var out []string
	for _, k := range keys {
		out = append(out, k.keys)
	}
	return out
}

func TestHotkeysAreSortedAToZLettersFirstLowerBeforeUpper(t *testing.T) {
	got := strings.Join(labels(sortedHotkeys([]hotkey{
		{"Ctrl+X", ""}, {"?", ""}, {"Z", ""}, {"2", ""}, {"a / i", ""}, {"Esc", ""}, {"A", ""}, {"b", ""}, {"B", ""}, {":", ""}, {"1", ""}, {"Enter", ""}, {"PgUp / PgDn", ""}, {"Ctrl+A", ""},
	})), "|")
	want := "a / i|A|b|B|Z|1|2|:|?|Ctrl+A|Ctrl+X|Enter|Esc|PgUp / PgDn"
	if got != want {
		t.Errorf("order = %s\nwant    %s", got, want)
	}
	for _, keys := range [][]hotkey{tableHotkeys, formHotkeys} {
		sorted := labels(sortedHotkeys(keys))
		for i := 1; i < len(sorted); i++ {
			if hotkeyOrder(sorted[i-1]) > hotkeyOrder(sorted[i]) {
				t.Errorf("%q comes before %q", sorted[i-1], sorted[i])
			}
		}
	}
}

func TestTheHelpScreenListsEveryHotkeyAToZ(t *testing.T) {
	help := helpText("/x")
	if !strings.Contains(help, "All the hotkeys, A to Z") {
		t.Fatal("the help has a hotkeys section")
	}
	i := strings.Index(help, "In the table (Esc from the form):")
	j := strings.Index(help, "In the form:")
	if i < 0 || j < i {
		t.Fatal("the table's keys, then the form's")
	}
	at := i
	for _, k := range sortedHotkeys(tableHotkeys) {
		line := "  " + k.keys
		n := strings.Index(help[at:j], line)
		if n < 0 {
			t.Errorf("%q is missing from the table's list, or out of order", k.keys)
			continue
		}
		at += n + len(line)
	}
	for _, k := range formHotkeys {
		if !strings.Contains(help[j:], "  "+k.keys) || !strings.Contains(help[j:], k.what) {
			t.Errorf("the form's list lacks %q", k.keys)
		}
	}
}

// goKey turns a displayed key into the string the key handler switches on.
func goKey(shown string) string {
	switch shown {
	case "↑":
		return "up"
	case "↓":
		return "down"
	case "PgDn":
		return "pgdown"
	}
	if len([]rune(shown)) == 1 {
		return shown
	}
	return strings.ToLower(shown)
}

// caseKeys are the keys of the `case "a", "b":` lines in the named function of tui.go.
func caseKeys(t *testing.T, fn string) map[string]bool {
	t.Helper()
	src, err := os.ReadFile("tui.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	i := strings.Index(s, "func (m model) "+fn+"(")
	if i < 0 {
		t.Fatalf("no %s", fn)
	}
	body := s[i:]
	if j := strings.Index(body[1:], "\nfunc "); j > 0 {
		body = body[:j+1]
	}
	out := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^\s*case ((?:"[^"]*"(?:, )?)+):`).FindAllStringSubmatch(body, -1) {
		for _, k := range regexp.MustCompile(`"([^"]*)"`).FindAllStringSubmatch(m[1], -1) {
			out[k[1]] = true
		}
	}
	return out
}

func TestTheTableHotkeyListMatchesTheKeysTheTableAnswers(t *testing.T) {
	answered := caseKeys(t, "updateCommand")
	// Keys the table answers that come with the global handler, not its own switch.
	for _, k := range []string{"ctrl+c", "ctrl+p"} {
		answered[k] = true
	}
	listed := map[string]bool{}
	for _, hk := range tableHotkeys {
		for _, shown := range strings.Split(hk.keys, " / ") {
			k := goKey(strings.TrimSpace(shown))
			listed[k] = true
			if !answered[k] {
				t.Errorf("the help lists %q but the table does not answer it", shown)
			}
		}
	}
	for k := range answered {
		if !listed[k] {
			t.Errorf("the table answers %q but the help does not list it", k)
		}
	}
}

func TestTheFormHotkeyListMatchesTheKeysTheFormAnswers(t *testing.T) {
	answered := caseKeys(t, "updateForm")
	answered["ctrl+c"], answered["ctrl+p"], answered[" "] = true, true, true // the global handler, and Space on a flag
	listed := map[string]bool{}
	for _, hk := range formHotkeys {
		for _, shown := range strings.Split(hk.keys, " / ") {
			k := goKey(strings.TrimSpace(shown))
			if k == "space" {
				k = " "
			}
			listed[k] = true
			if !answered[k] {
				t.Errorf("the help lists %q but the form does not answer it", shown)
			}
		}
	}
	for k := range answered {
		if !listed[k] {
			t.Errorf("the form answers %q but the help does not list it", k)
		}
	}
}
