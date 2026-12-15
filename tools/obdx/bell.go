// bell.go: an audible alert (the terminal bell) for the moments a person has to act: a question or step waiting for Enter, a run
// finished, an error that stopped the run. Off unless main turns it on (so tests are silent), and only when stderr is a terminal,
// so a redirected or scheduled run never writes control characters into a log. -nobell or OBDX_NOBELL=1 turns it off.
package main

import "os"

var bellEnabled bool

// bellWanted says whether to ring: stderr is a terminal and the person has not turned the bell off.
func bellWanted(nobellFlag bool, env string, stderrIsTerminal bool) bool {
	return !nobellFlag && env == "" && stderrIsTerminal
}

func stderrIsTerminal() bool {
	fi, err := os.Stderr.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// Bell rings the terminal bell once when enabled. Terminals show it as a beep or a flash, depending on their settings.
func Bell() {
	if bellEnabled {
		os.Stderr.WriteString("\a")
	}
}
