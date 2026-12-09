// Telling the user when the program changed what they typed to something that means something else.
//
// The rule (so changes are neither silent nor noisy): say something only when what was typed can no longer be recovered
// from what is shown.
//   - Same meaning, tidier form ("5 39" to "5h:39m", "e" to "easy", "45.50" to "45.5"): say nothing. The field shows the
//     result on leaving it, and the typed text can be worked out from it.
//   - A different guess about what was meant ("2" read as 2 hours, "cvs" respelled "CVS"): noteChange. The status line
//     says what it was read as and what was typed, which also puts it in the Activity log, and flash asks for the pencil
//     to blink in the field's leader dots, for the changes made as the user is looking at the field.
//   - Changes the user did not make at all (the day ending closes a route): the status line and the log, no flash.
// Every change of the second kind goes through noteChange, so each decides for itself whether to flash.

package main

import (
	"fmt"
	"strings"
)

// ChangedMark is the pencil that blinks in the dots before the value of a field the program changed.
const ChangedMark = "✎"

// noteChange says that field's value was changed from was to now, as "<how> <now> (was <was>)" on the status line (and so in
// the Activity log); with flash it also blinks the pencil in the field's leader dots.
func (m *model) noteChange(field int, how, was, now string, flash bool) {
	m.status = info(fmt.Sprintf("%s %s (was %s)", how, now, strings.TrimSpace(was)))
	if flash {
		m.changeField, m.changeFlash, m.flashAsk = field, flashFrames, true
	}
}

// changeMark is the pencil for field's prompt while it blinks, "" on the frames it is out or when it is another field's.
func (m model) changeMark(field int) string {
	if m.changeFlash == 0 || m.changeField != field || m.changeFlash%2 == 1 { // hidden on the odd frames: it starts by going out and ends gone
		return ""
	}
	return ChangedMark
}
