// coolmon: a terminal monitor for the 2013 Prius v engine and inverter cooling
// systems. It polls the Veepeak BLE+ adapter, follows coolant temperature with
// time-stamped trend analysis, gives progressive driver instructions (shown and
// spoken), logs every reading, and writes a maintenance report after a test
// drive. It is a permanent health monitor too: run it as `coolmon` for ordinary
// driving (normal sampling, per-phase baselines build up over time).
//
//	coolmon -service engine -miles 261919      post-coolant-service test drive
//	coolmon -service both
//	coolmon                                    ordinary driving (normal profile)
//	coolmon -sim climb -simx 10                try it without the car
//	coolmon -discover                          probe the hybrid ECU for candidate inverter data
//
// Build and run on the host (needs BlueZ); the devcontainer has no Bluetooth.
// It reads only: it never clears trouble codes.
package main

import (
	"flag"
	"fmt"
	"obdx/events"
	"obdx/units"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	addr := flag.String("a", "", "adapter address (default: first OBD-looking BLE device)")
	service := flag.String("service", "", "test mode: engine | inverter | both (empty = ordinary driving)")
	profile := flag.String("profile", "", "sampling profile: cold | normal (default: cold in a test, normal otherwise)")
	miles := flag.Int("miles", 0, "mileage to record (default: read from the car, CAN ID 611)")
	dir := flag.String("dir", "", "data directory (default <obdx data folder>/coolmon)")
	devFlag := flag.Bool("dev", false, "use development data (the default with go run; see -prod)")
	prodFlag := flag.Bool("prod", false, "use the real data folder even when run with go run")
	pids := flag.String("pids", "", "inverter parameter table (default <dir>/inverter-pids.json)")
	sim := flag.String("sim", "", "simulate a car instead of using Bluetooth: normal | climb | dropout")
	simx := flag.Float64("simx", 1, "with -sim: run the simulated clock this many times faster")
	discover := flag.Bool("discover", false, "probe candidate hybrid-ECU data blocks and write them to a log, then exit")
	rounds := flag.Int("rounds", 12, "with -discover: number of rounds")
	every := flag.Int("every", 10, "with -discover: seconds between rounds")
	note := flag.String("note", "", "with -discover: a note for the log, e.g. what the car was doing")
	watch := flag.Float64("watch", DefaultThresholds.Watch, "rise in F per minute for level 2 (provisional; always F/min whatever the display unit)")
	caution := flag.Float64("caution", DefaultThresholds.Caution, "rise in F per minute for level 3 (provisional)")
	high := flag.Float64("high", DefaultThresholds.High, "rise in F per minute for level 4 (provisional)")
	urgent := flag.Float64("urgent", DefaultThresholds.Urgent, "rise in F per minute marked urgent (provisional)")
	mute := flag.Bool("mute", false, "no spoken alerts")
	flag.Parse()
	events.SetMode(*devFlag, *prodFlag)
	if b := events.Banner(); b != "" {
		fmt.Fprintln(os.Stderr, b)
	}
	if err := units.Init(); err != nil {
		fmt.Fprintln(os.Stderr, "warning:", err)
	}

	d := *dir
	if d == "" {
		d = filepath.Join(events.DefaultDir(), "coolmon")
	}
	os.MkdirAll(d, 0o755)
	clock := NewClock(1)
	if *sim != "" {
		clock = NewClock(*simx)
	}
	var tr Transport
	var reconnect func() (Transport, error)
	if *sim != "" {
		tr = NewSim(*sim, clock)
	} else {
		fmt.Println("Scanning for the adapter (about 10 s)...")
		connect := func() (Transport, error) {
			b, err := ConnectBLE(*addr, func(s string) { fmt.Println(s) })
			if err != nil {
				return nil, err
			}
			return b, nil
		}
		t, err := connect()
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		tr, reconnect = t, connect
	}
	if *discover {
		runDiscover(tr, d, *rounds, *every, *note)
		tr.Close()
		return
	}

	test := *service != ""
	switch *service {
	case "", "engine", "inverter", "both":
	default:
		fmt.Fprintln(os.Stderr, "error: -service must be engine, inverter or both")
		os.Exit(2)
	}
	prof := *profile
	if prof == "" {
		prof = map[bool]string{true: "cold", false: "normal"}[test]
	}
	plan := NormalPlan
	if prof == "cold" {
		plan = ColdPlan
	}
	label := map[string]string{"engine": "engine coolant replaced", "inverter": "inverter coolant replaced", "both": "engine and inverter coolant replaced", "": "none (ordinary driving)"}[*service]

	specsPath := *pids
	if specsPath == "" {
		specsPath = filepath.Join(d, "inverter-pids.json")
	}
	specs, err := LoadInverterSpecs(specsPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}

	now := clock.Now()
	id := now.Format("20060102-150405")
	meta := SessionMeta{ID: id, Service: label, Profile: prof + " sampling", Start: now, MilesSrc: "entered with -miles"}
	if *miles == 0 {
		if mi := ReadOdometer(tr); mi > 0 {
			*miles, meta.MilesSrc = mi, "read from CAN ID 611"
		}
	} else {
		meta.Miles = *miles
	}
	meta.Miles = *miles
	mon := NewMonitor(clock, Thresholds{*watch, *caution, *high, *urgent}, meta, filepath.Join(d, id+".jsonl"))
	mon.hist = loadBaselines(filepath.Join(d, "baselines.jsonl"))
	chans := StandardChans(plan)
	for _, s := range specs {
		chans = append(chans, s.Chan(plan))
	}
	for _, c := range chans {
		mon.AddChannel(c)
	}
	sp := NewSpeaker()
	sp.muted = *mute
	mon.Speak = func(system string, level int) {
		fmt.Print("\a")
		if system == "inverter" {
			sp.Say(inverterSpeech[level])
		} else {
			sp.Say(engineSpeech[level])
		}
	}
	fmt.Println("Reading trouble codes (read only)...")
	mon.SetDTCs(true, ReadDTCs(tr))

	poller := NewPoller(mon, tr, chans, reconnect)
	go poller.Run()
	p := tea.NewProgram(&tuiModel{m: mon, sp: sp}, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
	}
	poller.Stop()
	mon.SetDTCs(false, ReadDTCs(poller.T))
	poller.T.Close()
	nb := mon.SaveBaselines(filepath.Join(d, "baselines.jsonl"))
	rep := filepath.Join(d, id+"-report.md")
	os.WriteFile(rep, []byte(mon.Report()), 0o644)
	fmt.Printf("report: %s\nlog: %s\nbaseline rows added: %d\n", rep, filepath.Join(d, id+".jsonl"), nb)
}

// runDiscover reads the hybrid ECU's mode-21 blocks (the ones that answered in
// probe2.log, plus 21C3 which forum posts mention) every few seconds and writes
// the raw replies. Run it cold, then warm, then compare which bytes track the
// engine coolant or climb with heat: that is how an inverter address gets
// verified. It decodes nothing and invents nothing.
func runDiscover(t Transport, dir string, rounds, every int, note string) {
	pids := []string{"2101", "2106", "2120", "2121", "2125", "2126", "2140", "2141", "2144", "2146", "2160", "2161", "2162", "2167", "2168",
		"2170", "2171", "2174", "2175", "2178", "2179", "217C", "217D", "2180", "2181", "2187", "218A", "218E", "2192", "2195", "2198", "219B",
		"21A0", "21A2", "21A3", "21A6", "21B0", "21B1", "21B5", "21C0", "21C1", "21C2", "21C3", "21D1", "21D7", "21E0", "21E1", "21E2", "21E3"}
	path := filepath.Join(dir, "discover-"+time.Now().Format("20060102-150405")+".log")
	f, err := os.Create(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "# coolmon -discover; note: %s\n# header 7E2 (hybrid ECU); also 0105 from 7E0 each round for reference\n", note)
	for r := 1; r <= rounds; r++ {
		stamp := time.Now().Format("15:04:05")
		if txt, err := t.Query("7E0", "0105", 3*time.Second); err == nil {
			fmt.Fprintf(f, "%s round %d 0105 -> %s\n", stamp, r, flat(txt))
		}
		for _, p := range pids {
			txt, err := t.Query("7E2", p, 3*time.Second)
			if err != nil {
				txt = "ERR " + err.Error()
			}
			fmt.Fprintf(f, "%s round %d %s -> %s\n", stamp, r, p, flat(txt))
		}
		fmt.Printf("round %d/%d done\n", r, rounds)
		if r < rounds {
			time.Sleep(time.Duration(every) * time.Second)
		}
	}
	fmt.Println("log:", path)
}

func flat(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", " | ")), " ")
}
