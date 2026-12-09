---
name: try-options
description: Prototype several looks or wordings for one piece of the picr/loadcheck TUI behind t/T keys (Alt+t/Alt+T inside forms, where t is text), so the user can flip through them on screen and pick one. Use when the user says "let's try", "show me some options", "try a few", or asks for options with t/T.
---

# Try options with t/T (Alt+t/Alt+T in forms)

The user compares UI options by flipping through them in the running TUI: `t` steps forward, `T` steps back, and a status line names the option. In a form, text field or any mode where letters are typed, `t` is text, so the same stepping is on **`Alt+t` / `Alt+T`** (a terminal sends it as ESC then the letter, so bubbletea reports `alt+t` and `alt+T`). Give every prototype both: `t`/`T` in the table, `Alt+t`/`Alt+T` in the form and the table. Not `Ctrl+T`: it is one key with `Ctrl+t` (no shift), and the costs screen uses it for "checked". This is a prototype, so **do not commit** (see the memory "let's try = prototype"); say so, and say how to keep or drop it.

## Build it (keep it small; reuse this shape)

1. **Pick the keys.** `t`/`T` and `Alt+t`/`Alt+T` unless the user names others. Check the `updateCommand` cases first (`awk '/func \(m model\) updateCommand/,/^}/' tui.go | grep -o 'case "[^:]*:'`) so the key is free. If `t` is already taken by a live prototype, use `m`/`M` and tell the user why.
2. **Add the options as data**, not branches, at the end of `tui.go`:
   ```go
   // choice is which option is shown; t tries each.
   var choice int

   var options = []struct {
       name string
       // ...whatever varies: a style, a string, a flag, a func
   }{ ... }
   ```
3. **Use it where the thing is drawn**, indexed by `choice`.
4. **Add the keys.** Put the stepping in one method, `func (m *model) stepChoice(back bool)`: it moves `choice`, flashes or redraws what is being tried, and sets the status line (`<Thing> 3 of 8: <name> (t/T in the table, Alt+t/Alt+T anywhere)`). Then call it from two places:
   - `updateCommand`, next to `case "N":`: `case "t", "T": m.stepChoice(key.String() == "T"); return m, nil`
   - `step` (the wrapper that calls `m.update`), before that call, for the keys that work where letters are typed (see picr `tui.go`, `alt+t`):
     ```go
     if km, ok := msg.(tea.KeyMsg); ok && (m.mode == modeForm || m.mode == modeCommand) {
         if s := km.String(); s == "alt+t" || s == "alt+T" {
             m.stepChoice(s == "alt+T")
             cmd := m.flashCmd() // when the thing blinks
             return m, cmd
         }
     }
     ```
   Add other modes to that condition if the thing shows there. If the choice changes something set once (like input prompts), re-apply it in `stepChoice` (for example `m.setPrompts()`). If it is something that appears only briefly (a flash), have `stepChoice` start it so each press shows the option at once.
5. **Reset the global in `newModel`** (`choice = 0` before building the model). Tests build many models and some type `t`, so a leaked global makes unrelated tests fail. The hotkey-list test (`hotkeys_test.go`) fails on a key the table answers that the help does not list: skip `t` and `T` there while the prototype lives, and remove that skip when it is finished.
6. `gofmt -l .; go vet ./... && go test ./...`, then build the binary to the scratchpad (`go build -o <scratchpad>/picr .`) so the user can run it.

## Check before you hand over

- Render each option once in a throwaway `zz_test.go` (`t.Log("\n"+m.table())` or the form view) to catch width and alignment problems; delete the file after.
- Display widths: use `runewidth.StringWidth` / `lipgloss.Width`, never `len`. Superscripts and the ring are one cell.
- A reversed colour becomes a block; underline with lipgloss splits every character into its own escape, so tests need `plainText()` (in `alerts_table_test.go`) to look for words.
- Global package variables are fine for a prototype; when kept, move the choice to the model or delete the options.

## Show the option as it is flipped, not only after the action

When the thing tried is **transient or only appears after an action** (a flash or blink, a status message, a mark that shows after saving, an error), make `stepChoice` trigger it, so each key press plays the option at once on something already on screen. Otherwise the user must stage the action (edit a vendor, save a route) once per option, and judges from memory. In picr the respelled-vendor mark flashes on the highlighted route's Vendor line each time a key steps it. This does not apply to something that is always on screen (a column, a colour), which only needs redrawing.

## Report (short)

List the options numbered, one line each, say what keys step through them, that nothing is committed, and that tests/vet pass (and that you have not seen it in a live terminal). Give a recommendation if there is a clear one. End with the two exits: tell me which to keep, or `git checkout <files>` to drop.

## Finish when the user picks one

Delete the options slice, `choice`, the `t`/`T` case and the `newModel` reset; hard-code the winner; update tests (assert the winner, and that removing it fails a test), the README and help text; commit in a logical grouping with the attribution line from the system reminder.
