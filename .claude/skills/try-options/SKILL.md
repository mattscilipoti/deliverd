---
name: try-options
description: Prototype several looks or wordings for one piece of the picr/loadcheck TUI behind t/T keys, so the user can flip through them on screen and pick one. Use when the user says "let's try", "show me some options", "try a few", or asks for options with t/T.
---

# Try options with t/T

The user compares UI options by flipping through them in the running TUI: `t` steps forward, `T` steps back, and a status line names the option. This is a prototype, so **do not commit** (see the memory "let's try = prototype"); say so, and say how to keep or drop it.

## Build it (keep it small; reuse this shape)

1. **Pick the key.** `t`/`T` unless the user names others. Check the `updateCommand` cases first (`awk '/func \(m model\) updateCommand/,/^}/' tui.go | grep -o 'case "[^:]*:'`) so the key is free. If `t` is already taken by a live prototype, use `m`/`M` and tell the user why.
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
4. **Add the key** in `updateCommand`, next to `case "N":`:
   ```go
   case "t", "T":
       step := 1
       if key.String() == "T" {
           step = len(options) - 1
       }
       choice = (choice + step) % len(options)
       m.status = fmt.Sprintf("<Thing> %d of %d: %s (t next, T back)", choice+1, len(options), options[choice].name)
   ```
   If the choice changes something set once (like input prompts), re-apply it here (for example `m.setPrompts()`).
5. **Reset the global in `newModel`** (`choice = 0` before building the model). Tests build many models and some type `t`, so a leaked global makes unrelated tests fail.
6. `gofmt -l .; go vet ./... && go test ./...`, then build the binary to the scratchpad (`go build -o <scratchpad>/picr .`) so the user can run it.

## Check before you hand over

- Render each option once in a throwaway `zz_test.go` (`t.Log("\n"+m.table())` or the form view) to catch width and alignment problems; delete the file after.
- Display widths: use `runewidth.StringWidth` / `lipgloss.Width`, never `len`. Superscripts and the ring are one cell.
- A reversed colour becomes a block; underline with lipgloss splits every character into its own escape, so tests need `plainText()` (in `alerts_table_test.go`) to look for words.
- Global package variables are fine for a prototype; when kept, move the choice to the model or delete the options.

## Report (short)

List the options numbered, one line each, say what keys step through them, that nothing is committed, and that tests/vet pass (and that you have not seen it in a live terminal). Give a recommendation if there is a clear one. End with the two exits: tell me which to keep, or `git checkout <files>` to drop.

## Finish when the user picks one

Delete the options slice, `choice`, the `t`/`T` case and the `newModel` reset; hard-code the winner; update tests (assert the winner, and that removing it fails a test), the README and help text; commit in a logical grouping with the attribution line from the system reminder.
