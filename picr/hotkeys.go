// Every hotkey in one list, sorted A to Z, for the help screen: the keys of the table (after Esc) and of the
// form. The list is data so the help cannot drift from the keys: a test checks it against the keys the
// table's key handler answers.

package main

import (
	"sort"
	"strings"
	"unicode"
)

// A hotkey is a key (or keys that do the same) and what it does.
type hotkey struct {
	keys string // as shown: "j / ↓"
	what string
}

// tableHotkeys are the keys of the table, in command mode (Esc from the form).
var tableHotkeys = []hotkey{
	{"A", "analysis of every saved offer: what to take, what to watch for, when to look, taxes"},
	{"a / i / Enter", "go back to the form to add a route"},
	{"b", "a bid was offered: ask the time, or clear the offer"},
	{"B", "the bid was accepted (also marks it offered)"},
	{"C", "vehicles: add, edit and choose the active one (its cargo box and payload decide what does not fit)"},
	{"c", "compare two routes: mark this one (A), then c on another opens them side by side"},
	{"D", "show only the routes that may be duplicates (a toggle)"},
	{"d", "delete the highlighted route"},
	{"e", "edit the highlighted route in the form"},
	{"F", "confirm a tight fit: it was checked and does fit"},
	{"f", "filter: show only routes posted in the last so long"},
	{"g", "costs: mpg, gas, the IRS rate, wear, home, tax rates and target, time zone and clock"},
	{"j / ↓", "select the next route"},
	{"k / ↑", "select the previous route"},
	{"L", "clear Here: no travel is calculated (the miles go back to the route's own)"},
	{"l", "I am at the highlighted route's destination: set Here to it, so every route worth measuring is measured from there"},
	{"N", "new session: clear the routes and forget the open set; the cursor goes to the form"},
	{"n", "the typical-values row: median, middle half, mean, off"},
	{"O", "open every saved set together, read-only"},
	{"o", "open a set or folder (Space marks several)"},
	{"P", "paste the clipboard's route into the open set"},
	{"p", "fetch this week's gas price from the EIA"},
	{"q", "quit (asks first if there are unsaved routes)"},
	{"r", "switch the Route column's layout"},
	{"S", "rank by the previous column"},
	{"s", "rank by the next column"},
	{"U", "undo the last action that was saved (a bid, fit confirm, delete, cut, paste, or a route added or edited)"},
	{"u", "close the highlighted route (or reopen it)"},
	{"V", "wrong vendor location: look for another shop of the vendor (every drive to the pickup uses the one picked), saved and undoable"},
	{"v", "make the panel under the table taller (again for the usual size)"},
	{"W", "save as a new name"},
	{"w", "save (asks for a name the first time)"},
	{"X", "cut the highlighted route to the clipboard"},
	{"x", "net pay basis (what a mile costs): vehicle + tax (the default), vehicle, IRS rate, gas only"},
	{"H", "Here from the phone: read its location over USB (adb) and use it, measuring the routes that could still be a pick"},
	{"h", "Here: measure this row again, the drive from Here to its origin and from its destination back"},
	{"M", "show the highlighted route's notes on the status line (cut to the screen width; the title line flags them with ✎ when the form has no room for its Notes line)"},
	{"alt+v", "show only the highlighted route's vendor (the same brand), and again for all vendors"},
	{"m", "miles scope, apart from the basis: route only, route + longer leg, route + from home, route + to home"},
	{"y", "copy the highlighted route to the clipboard"},
	{"z", "the bid was denied (also marks it offered)"},
	{"1 / 2 / 3 / 4", "panel tab: Analysis (the verdict), Alerts, Activity, Working (the key of the tab shown goes back to Analysis)"},
	{"/", "search: words and numbers (all must match) in any field; from:city, to:city, vendor:name; blank clears"},
	{":", "the command palette (every command by name)"},
	{"?", "this help"},
	{"Ctrl+A / Alt+A", "turn autosave off and on"},
	{"Ctrl+C", "quit"},
	{"Ctrl+P", "the command palette (not under go run in VS Code, which keeps it)"},
	{"Ctrl+X", "close the highlighted route now and save"},
	{"PgUp / PgDn", "scroll the panel under the table"},
}

// formHotkeys are the keys of the form, where a route is typed.
var formHotkeys = []hotkey{
	{"?", "help, in an empty field (anywhere else it is typed)"},
	{"Ctrl+C", "quit"},
	{"Ctrl+P", "the command palette (not under go run in VS Code, which keeps it)"},
	{"Ctrl+G", "while editing a route: measure it from Here, like h in the table"},
	{"Ctrl+X", "close the route now, add it and save"},
	{"Enter", "next field; past Deliveries it adds (or updates) the route"},
	{"Esc", "while editing, cancel the edit; otherwise go to the table"},
	{"F1", "help"},
	{"Shift+Tab / ↑", "the previous field"},
	{"Space", "on an empty bid or fit flag, set it to now"},
	{"Tab / ↓", "the next field; on a gray suggestion, take it first"},
}

// hotkeyOrder is the sort key of a key label: letters first (a, then A, b, then B, ...), then digits, then
// punctuation, then named keys (Ctrl+A, Enter, Esc, F1, PgUp, ...) by name, ignoring case.
func hotkeyOrder(label string) string {
	first := strings.Fields(label)[0]
	r := []rune(first)
	switch {
	case len(r) == 1 && unicode.IsLetter(r[0]):
		lower := string(unicode.ToLower(r[0]))
		if unicode.IsUpper(r[0]) {
			return "0" + lower + "1"
		}
		return "0" + lower + "0"
	case len(r) == 1 && unicode.IsDigit(r[0]):
		return "1" + first
	case len(r) == 1:
		return "2" + first
	}
	return "3" + strings.ToLower(first)
}

// sortedHotkeys is keys in A to Z order.
func sortedHotkeys(keys []hotkey) []hotkey {
	out := append([]hotkey(nil), keys...)
	sort.SliceStable(out, func(a, b int) bool { return hotkeyOrder(out[a].keys) < hotkeyOrder(out[b].keys) })
	return out
}

// hotkeyHelp is the help screen's list of every hotkey, A to Z, in the table and in the form.
func hotkeyHelp() string {
	var b strings.Builder
	section := func(title string, keys []hotkey) {
		b.WriteString(title + "\n")
		width := 0
		for _, k := range keys {
			width = max(width, len([]rune(k.keys)))
		}
		for _, k := range sortedHotkeys(keys) {
			b.WriteString("  " + k.keys + strings.Repeat(" ", width-len([]rune(k.keys))+2) + k.what + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("All the hotkeys, A to Z (letters first, then digits, symbols and named keys)\n\n")
	section("In the table (Esc from the form):", tableHotkeys)
	section("In the form:", formHotkeys)
	return b.String()
}
