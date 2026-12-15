// guide.go: a script that talks to the person at the keyboard during an
// experiment: it says what to do to the car, waits for Enter, and logs what was
// said. Used by -capabilities and -buswatch (see experiments.go).
package main

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"obdx/units"
)

// holdSleep is how a new Guide waits; tests replace it.
var holdSleep = time.Sleep

// Guide reads lines from the person and prints instructions.
type Guide struct {
	w     io.Writer
	lines chan string
	Sleep func(time.Duration) // replaced in tests
	Now   func() time.Time    // replaced in tests
}

// NewGuide starts reading r in the background.
func NewGuide(r io.Reader, w io.Writer) *Guide {
	g := &Guide{w: w, lines: make(chan string, 16), Sleep: func(d time.Duration) { holdSleep(d) }, Now: time.Now}
	go func() {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			g.lines <- strings.TrimSpace(sc.Text())
		}
		close(g.lines)
	}()
	return g
}

// Say prints a line.
func (g *Guide) Say(format string, a ...any) { fmt.Fprintf(g.w, format+"\n", a...) }

// Step prints the instruction and waits for Enter. Anything typed before Enter is
// returned (a note). ok is false if input ended or the person typed "skip".
func (g *Guide) Step(instruction string) (text string, ok bool) {
	Bell()
	g.Say("\n>>> %s\n    Press Enter when done (type a note first if you like; \"skip\" skips this step).", instruction)
	l, open := <-g.lines
	if !open || strings.EqualFold(l, "skip") {
		return "", false
	}
	return l, true
}

// Ask prints a question and returns the answer ("" when skipped).
func (g *Guide) Ask(question string) string {
	Bell()
	g.Say("\n>>> %s", question)
	l, _ := <-g.lines
	return l
}

// Hold waits d, telling the person what is being watched.
func (g *Guide) Hold(d time.Duration, what string) {
	g.Say("    %s (%s) ...", what, d.Round(time.Second))
	g.Sleep(d)
}

// AskValid asks a question with a format hint and keeps asking (up to three
// times) until check accepts the answer. check returns the cleaned-up text to
// keep. An empty answer skips the question and returns "".
func (g *Guide) AskValid(question, hint string, check func(string) (string, error)) string {
	for try := 0; try < 3; try++ {
		Bell()
		g.Say("\n>>> %s\n    Format: %s (Enter to skip)", question, hint)
		l, open := <-g.lines
		if !open || l == "" {
			return ""
		}
		out, err := check(l)
		if err == nil {
			g.Say("    Recorded: %s", out)
			return out
		}
		g.Say("    Not understood: %v", err)
	}
	g.Say("    Skipping.")
	return ""
}

// parseParked reads "YYYY-MM-DD HH:MM" (24 h, local time), "HH:MM" (today, or
// yesterday if that time is still ahead) or "yesterday HH:MM", and returns a note
// such as "parked since 2026-11-11 18:30 (13h 45m ago)".
func parseParked(in string, now time.Time) (string, error) {
	in = strings.TrimSpace(strings.ToLower(in))
	var t time.Time
	var err error
	switch {
	case strings.HasPrefix(in, "yesterday"):
		var hm time.Time
		hm, err = time.ParseInLocation("15:04", strings.TrimSpace(strings.TrimPrefix(in, "yesterday")), now.Location())
		if err == nil {
			y := now.AddDate(0, 0, -1)
			t = time.Date(y.Year(), y.Month(), y.Day(), hm.Hour(), hm.Minute(), 0, 0, now.Location())
		}
	case len(in) <= 5:
		var hm time.Time
		hm, err = time.ParseInLocation("15:04", in, now.Location())
		if err == nil {
			t = time.Date(now.Year(), now.Month(), now.Day(), hm.Hour(), hm.Minute(), 0, 0, now.Location())
			if t.After(now) {
				t = t.AddDate(0, 0, -1)
			}
		}
	default:
		t, err = time.ParseInLocation("2006-01-02 15:04", strings.ReplaceAll(in, "t", " "), now.Location())
	}
	if err != nil {
		return "", fmt.Errorf("use YYYY-MM-DD HH:MM in 24-hour local time, for example 2026-11-11 18:30, or HH:MM, or yesterday HH:MM")
	}
	if t.After(now) {
		return "", fmt.Errorf("%s is in the future", t.Format("2006-01-02 15:04"))
	}
	ago := now.Sub(t)
	if ago > 14*24*time.Hour {
		return "", fmt.Errorf("more than 14 days ago; check the date")
	}
	return fmt.Sprintf("parked since %s (%dh %02dm ago)", t.Format("2006-01-02 15:04"), int(ago.Hours()), int(ago.Minutes())%60), nil
}

// parseOutdoor reads a temperature in the user's unit and returns "outdoor 40 F (4 C)".
func parseOutdoor(in string) (string, error) {
	v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.ToUpper(in)), strings.ToUpper(units.Symbol()))), 64)
	if err != nil {
		return "", fmt.Errorf("enter a number in %s, for example %s", units.Symbol(), map[bool]string{true: "40", false: "4"}[units.Primary() == units.F])
	}
	c := v
	if units.Primary() == units.F {
		c = units.FtoC(v)
	}
	if c < -40 || c > 50 {
		return "", fmt.Errorf("%.0f %s is outside the plausible range (-40 to 50 C)", v, units.Symbol())
	}
	return "outdoor " + units.Full(c), nil
}

// ContextNote asks how long the car has been parked and the outdoor temperature.
// It returns a note like "parked since 2026-11-11 18:30 (13h 45m ago), outdoor 40 F (4 C)".
func (g *Guide) ContextNote(now time.Time) string {
	var parts []string
	if p := g.AskValid("When was the car last driven (parked since)?", "YYYY-MM-DD HH:MM, 24-hour local time (or HH:MM, or yesterday HH:MM)",
		func(s string) (string, error) { return parseParked(s, now) }); p != "" {
		parts = append(parts, p)
	}
	hint := "a number in " + units.Symbol()
	if o := g.AskValid("Outdoor temperature?", hint, parseOutdoor); o != "" {
		parts = append(parts, o)
	}
	return strings.Join(parts, ", ")
}

// capabilitiesIntro gets the car into IG-ON and checks the ECU answers.
// probe sends 0105 and reports whether a reply came back.
func (g *Guide) capabilitiesIntro(probe func() bool) (note string) {
	g.Say("This takes about 2 minutes and sends only read requests. You need to be in the car.")
	for {
		if _, ok := g.Step("Press START twice WITHOUT the brake: first ACC, then IG-ON (dash lit, no READY light, engine off)."); !ok {
			return ""
		}
		if probe() {
			g.Say("    The car answers.")
			break
		}
		g.Say("    No answer from the engine ECU. Is the dash lit (IG-ON, not just ACC)?")
	}
	return g.ContextNote(time.Now())
}

// parseMarkTime splits an optional leading clock time off a typed mark: "09:32 unlock" gives
// 09:32 today (or yesterday if that is still ahead) and "unlock". Without one it returns now.
func parseMarkTime(line string, now time.Time) (time.Time, string) {
	f := strings.Fields(line)
	if len(f) > 0 {
		for _, layout := range []string{"15:04:05", "15:04"} {
			if hm, err := time.ParseInLocation(layout, f[0], now.Location()); err == nil {
				t := time.Date(now.Year(), now.Month(), now.Day(), hm.Hour(), hm.Minute(), hm.Second(), 0, now.Location())
				if t.After(now) {
					t = t.AddDate(0, 0, -1)
				}
				return t, strings.Join(f[1:], " ")
			}
		}
	}
	return now, strings.TrimSpace(line)
}

// busScript walks the person through the wake experiment. The laptop stays in the car, so the
// person cannot type while away: the away period runs on a timer (Enter ends it early), and
// during the return they type marks as soon as they can, with a clock time in front when they
// could not ("09:32 unlock"). mark logs a labelled event at a time.
func busScript(g *Guide, mark func(at time.Time, label, text string), away time.Duration) {
	g.Say("Wake experiment. Nothing is sent to the car; I only listen. Safety: parking brake on; start the engine (READY) only outdoors or somewhere ventilated.")
	text, _ := g.Step("Turn the car fully OFF (READY light out).")
	mark(time.Now(), "off", text)
	text, _ = g.Step(fmt.Sprintf("LEAVE THE LAPTOP IN THE CAR, lid open (it must stay within range of the adapter). Close all doors, take the fob and walk away, out of sight if you can. Press Enter AS YOU LEAVE. I will then wait %s on my own clock; you cannot type from out there. If you come back sooner, press Enter on the laptop.", away.Round(time.Minute)))
	mark(time.Now(), "left", text)
	t0 := time.Now()
	g.Say("    Watching until %s (Enter ends it early).", t0.Add(away).Format("15:04"))
	select {
	case l, ok := <-g.lines:
		mark(time.Now(), "back-early", fmt.Sprintf("after %s %s", time.Since(t0).Round(time.Second), l))
		_ = ok
	case <-time.After(away):
		mark(time.Now(), "away-over", "timer ended; the person is expected back from now on")
	}
	g.Say(`
>>> Come back and do these, in order, about a minute apart if you can:
      unlock       touch the door handle or unlock with the fob
      dooropen     open the driver door
      doorclosed   sit down and close the door
      acc          START once WITHOUT the brake (ACC)
      ignition     START again WITHOUT the brake (IG-ON: dash lit, no READY light)
      ready        brake + START (READY). Only outdoors or ventilated; skip it otherwise
      off2         turn the car OFF
    Type each word and Enter as soon as you can after doing it. If you could not type it at
    the time, put the clock time first: "09:32 unlock". Add notes after the word if you like
    (a light, a click). Type "done" after off2. Anything else typed is logged as a note.`)
	for {
		l, ok := <-g.lines
		if !ok {
			return
		}
		at, rest := parseMarkTime(l, time.Now())
		if rest == "" {
			continue
		}
		if strings.EqualFold(strings.Fields(rest)[0], "done") {
			mark(at, "done", rest)
			break
		}
		fields := strings.Fields(rest)
		mark(at, fields[0], strings.Join(fields[1:], " "))
	}
	g.Hold(10*time.Minute, "watching the bus go quiet")
	g.Say("\nDone. Thank you.")
}

// RefReading is one value read from a third-party app (Dr. Prius, Car Scanner, ...).
type RefReading struct {
	Time   string  `json:"time"`
	Kind   string  `json:"kind"` // always "reference"
	App    string  `json:"app"`
	Name   string  `json:"name"`
	Shown  float64 `json:"shown"` // as the app displayed it
	Unit   string  `json:"unit"`  // F or C, the unit of Shown (the configured unit)
	ValueC float64 `json:"value_c"`
}

// parseRefLine reads "MG1 inverter 104" into a name and a number in the user's unit.
func parseRefLine(in string) (name string, shown float64, err error) {
	f := strings.Fields(in)
	if n := len(f); n > 2 { // a separate unit word at the end ("95 F") is allowed
		switch strings.ToUpper(strings.TrimPrefix(f[n-1], "\u00b0")) {
		case "F", "C":
			f = f[:n-1]
		}
	}
	if len(f) < 2 {
		return "", 0, fmt.Errorf("type the name, then the number, for example: MG1 inverter 104")
	}
	last := strings.TrimSuffix(strings.TrimSuffix(strings.ToUpper(f[len(f)-1]), "F"), "C")
	last = strings.TrimSuffix(last, "\u00b0")
	shown, err = strconv.ParseFloat(last, 64)
	if err != nil {
		return "", 0, fmt.Errorf("the last word must be the number, for example: MG1 inverter 104")
	}
	c := shown
	if units.Primary() == units.F {
		c = units.FtoC(shown)
	}
	if c < -40 || c > 200 {
		return "", 0, fmt.Errorf("%.0f %s is outside the plausible range", shown, units.Symbol())
	}
	return strings.Join(f[:len(f)-1], " "), shown, nil
}

// ReferenceReadings asks for what third-party apps show, one app after another, so the log
// can say which hybrid bytes match each. The caller must have disconnected the laptop from
// the adapter first (it takes one connection, so the phone can only run one app at a time).
func (g *Guide) ReferenceReadings(now time.Time) []RefReading {
	g.Say("\nReference readings from other apps. The laptop is disconnected from the adapter, so your phone can connect.\nThe adapter takes one connection at a time: finish with one app, close it, then open the next.")
	var out []RefReading
	prompt := "Which app first? (Dr. Prius or Car Scanner; Enter to skip the reference readings)"
	for {
		app := g.Ask(prompt)
		if app == "" {
			return out
		}
		prompt = "Another app? (Dr. Prius or Car Scanner; Enter to finish)"
		out = append(out, g.readApp(app, now)...)
	}
}

// readApp collects one app's readings.
func (g *Guide) readApp(app string, now time.Time) []RefReading {
	at := now
	if s := g.AskValid("When did you read the values in "+app+"?", "HH:MM, 24-hour local time", func(in string) (string, error) {
		// Judge the clock time against the moment it is typed, not the start of the step: a time a
		// minute after the step began is not "yesterday".
		t, rest := parseMarkTime(in+" x", g.now())
		if rest != "x" {
			return "", fmt.Errorf("use HH:MM, for example 10:42")
		}
		at = t
		return t.Format("15:04:05"), nil
	}); s == "" {
		at = now
	}
	g.Say("\n>>> %s: type each temperature as: name value  (value in %s, for example: MG1 inverter 104).\n    Use the app's own names. Blank line to finish. Include the engine coolant too if the app shows it, so I can check the app against the car.", app, units.Symbol())
	var out []RefReading
	for {
		l, open := <-g.lines
		if !open || l == "" {
			return out
		}
		name, shown, err := parseRefLine(l)
		if err != nil {
			g.Say("    Not understood: %v", err)
			continue
		}
		c := shown
		if units.Primary() == units.F {
			c = units.FtoC(shown)
		}
		out = append(out, RefReading{Time: at.Format(time.RFC3339), Kind: "reference", App: app, Name: name, Shown: shown, Unit: units.Symbol(), ValueC: float64(int(c*10+0.5*sign(c))) / 10})
		g.Say("    Recorded: %s = %s", name, units.FullF(units.CtoF(c)))
	}
}

func sign(x float64) float64 {
	if x < 0 {
		return -1
	}
	return 1
}

func (g *Guide) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}
