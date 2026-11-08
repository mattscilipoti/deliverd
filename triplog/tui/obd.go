// OBD: reads the car's odometer by running obdx (tools/obdx) as a subprocess, so the TUI needs no
// Bluetooth code. obdx -odo connects over BLE, listens to CAN frame 611 for a few seconds and
// prints a line like "odometer: 261324 mi (about 420560 km) from 5 frames at ...".

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// OdoReader returns the odometer in miles, or an error. It can take many seconds.
type OdoReader func(ctx context.Context) (float64, error)

var odoLine = regexp.MustCompile(`(?m)^odometer: (\d+) mi`)

// parseObdxOutput finds the odometer line in obdx's output. When there is none it returns the last
// non-blank line as the error, which is obdx's own explanation ("no 611 frames seen ...").
func parseObdxOutput(out string) (float64, error) {
	if m := odoLine.FindStringSubmatch(out); m != nil {
		v, err := strconv.ParseFloat(m[1], 64)
		return v, err
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return 0, errors.New(last)
	}
	return 0, errors.New("no output")
}

// ObdxReader runs "<path> -odo". The log it insists on writing goes to the null device.
func ObdxReader(path string) OdoReader {
	return func(ctx context.Context) (float64, error) {
		var out bytes.Buffer
		cmd := exec.CommandContext(ctx, path, "-odo", "-o", os.DevNull)
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Run(); err != nil && !odoLine.Match(out.Bytes()) {
			if ctx.Err() != nil {
				return 0, errors.New("timed out")
			}
			if _, perr := parseObdxOutput(out.String()); perr != nil && out.Len() > 0 {
				return 0, perr
			}
			return 0, fmt.Errorf("obdx: %w", err)
		}
		return parseObdxOutput(out.String())
	}
}

// findObdx resolves the -obdx flag: "off" disables, a path is used as given, and empty looks for
// obdx on PATH and then beside the triplog executable. It returns "" when there is none.
func findObdx(flagValue, exeDir string) string {
	switch flagValue {
	case "off":
		return ""
	case "":
		if p, err := exec.LookPath("obdx"); err == nil {
			return p
		}
		for _, name := range []string{"obdx", "obdx-linux-amd64", "obdx-linux-arm64"} {
			p := filepath.Join(exeDir, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
		return ""
	}
	return flagValue
}
