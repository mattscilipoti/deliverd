// obdx: explore a BLE ELM327-style OBD adapter (e.g. VeePeak OBDCheck BLE+).
//
// Purpose: scan for the adapter, connect, list its GATT services and
// characteristics, pick a notify and a write characteristic, then give a raw
// command prompt for trying ELM327 / OBD requests (hunting for the Toyota
// odometer request). Go port of tools/obd_explore.py.
//
// Usage:
//
//	obdx                         scan, pick a device
//	obdx -a AA:BB:CC:DD:EE:FF    connect to that address (still scans to find it)
//	obdx -notify fff1 -write fff2
//
// Prompt commands: :init  :hdr <id>  :quit ; anything else is sent as typed.
// Runs on the host (needs BlueZ); it cannot see Bluetooth from the devcontainer.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"obdx/units"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"tinygo.org/x/bluetooth"

	"obdx/carcheck"
	"obdx/ctl"
	"obdx/dialect"
	"obdx/events"
	"obdx/store"
)

var adapter = bluetooth.DefaultAdapter

// quiet suppresses per-command echo; quietNoDevice makes "no adapter in range" a silent exit 0 (for cron).
var quiet, quietNoDevice bool

// quietReplies stops send echoing each adapter reply; the guided experiments (-capabilities, -buswatch)
// write their results to a log file and keep the screen for prompts.
var quietReplies bool

// runLogPath, when set (-runlog), gets one timestamped line per notable event of a
// cold-start run: begin, scan result, connection tries, outcome. It exists so a
// silent exit (no adapter, not a cold start) can still be explained afterwards.
var runLogPath string

func rlog(format string, a ...any) {
	if runLogPath == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(runLogPath), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(runLogPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, a...))
}

// likely lists characteristic UUID fragments BLE ELM327 adapters commonly use.
var likely = []string{"fff1", "fff2", "ffe1", "bef8d6c9"}

var initCmds = []string{"ATZ", "ATE0", "ATL0", "ATH1", "ATSP6"}

func main() {
	addr := flag.String("a", "", "device address to connect to")
	notifyFlag := flag.String("notify", "", "notify characteristic UUID (or fragment)")
	writeFlag := flag.String("write", "", "write characteristic UUID (or fragment)")
	probe := flag.Bool("probe", false, "run the unattended odometer probe, then exit")
	sweeps := flag.Bool("sweep", false, "run phase 2 sweeps (other ECUs, service 1A), then exit")
	scan := flag.Bool("scan", false, "scan CAN IDs 700-7F7 for ECUs, then exit")
	session := flag.Bool("session", false, "try diagnostic sessions on 7C0 and sweep inside them, then exit")
	hdrs := flag.String("hdrs", "", "with -sweep: comma-separated request IDs to sweep with service 21 instead of the defaults")
	svc := flag.String("svc", "21", "with -sweep -hdrs: service to sweep, e.g. 21 or 22")
	canmap := flag.Bool("canmap", false, "map active CAN broadcast IDs with filtered captures, then exit (-secs = seconds per ID)")
	odo := flag.Bool("odo", false, "read the odometer from broadcast CAN ID 611, then exit")
	snapshot := flag.Bool("snapshot", false, "cron-friendly snapshot logger: append a JSONL row when a rule matches, then exit")
	snapFile := flag.String("file", "", "with -snapshot: JSONL file (default <data folder>/snapshots.jsonl)")
	force := flag.Bool("force", false, "with -snapshot: always write a row")
	quietFlag := flag.Bool("quiet", false, "less output; with -snapshot exit silently if no adapter is found")
	minC := flag.Int("minc", 70, "with -snapshot: minimum coolant degC for a warm-engine sample")
	minRun := flag.Int("minrun", 300, "with -snapshot: minimum engine run time (s) for a warm-engine sample")
	maxWarm := flag.Int("maxwarm", 4, "with -snapshot: max warm-engine samples per day")
	warmGap := flag.Int("warmgap", 60, "with -snapshot: minimum minutes between warm-engine samples")
	startup := flag.Bool("startup", false, "cold-start tracker: run just before starting the car")
	every := flag.Int("every", 10, "with -startup: seconds between points")
	maxMin := flag.Int("maxmin", 15, "with -startup: stop after this many minutes of logging")
	waitMin := flag.Int("wait", 10, "with -startup: minutes to wait for the car to wake")
	endC := flag.Int("endc", 85, "with -startup: stop when coolant reaches this degC")
	coldOnly := flag.Bool("coldonly", false, "with -startup: log only if the first reading is a cold start (coolant within 8 degC of ambient)")
	trigger := flag.String("trigger", "manual", "what started this run: cron, wake or manual (recorded in events.jsonl)")
	eventsFile := flag.String("events", "", "events log path (default <data folder>/events.jsonl; \"off\" disables)")
	runlog := flag.String("runlog", "", "append a timestamped line per event of this run to this file (verbose run history)")
	hybridlog := flag.Bool("hybridlog", false, "read-only time-series log of hybrid/engine ECU blocks plus context PIDs, then exit (-rounds, -every, -note, -file)")
	rounds := flag.Int("rounds", 12, "with -hybridlog: number of rounds")
	check := flag.Bool("check", false, "one-shot check of a car you might buy: VIN, lamp, stored/pending/permanent codes, readiness monitors, when the codes were cleared; read only, then exit (-vehicle, -note, -file)")
	record := flag.Bool("record", false, "run the recorder: read the sampling plan while the car is awake and write the database (-dbdir)")
	vehicle := flag.String("vehicle", "", "with -record: vehicle profile ("+strings.Join(dialect.IDs(), ", ")+"; default prius-v, the laptop tools only). A car other than the Prius gets its own database folder unless -dbdir is given")
	dbStatus := flag.Bool("dbstatus", false, "print what the recorder has stored this month (read only; safe while it runs; -dbdir)")
	dbDir := flag.String("dbdir", "", "database directory for -record, -dbstatus, -redecode, -ctl (default <data folder>/db; the data folder is ~/.local/share/obdx for a release build and tools/obdx/devdata for go run)")
	caps := flag.Bool("capabilities", false, "time the adapter's commands (needs ignition ON), then exit")
	busWatch := flag.Bool("buswatch", false, "listen passively for CAN bus activity and log adapter voltage; sends nothing (-watchmin, -file)")
	plain := flag.Bool("plain", false, "with -buswatch: no guided script, just watch and log lines you type as marks; with -record: plain log lines instead of the live screen")
	watchMin := flag.Int("watchmin", 150, "with -buswatch: safety limit in minutes (guided runs end with the script)")
	showcfg := flag.Bool("showconfig", false, "print the settings in effect (temperature unit, sampling plan, request budget) and exit")
	listenMode := flag.Bool("listen", false, "passively monitor CAN broadcast frames (ATMA), then exit")
	secs := flag.Int("secs", 20, "with -listen: seconds to capture")
	out := flag.String("o", "probe.log", "probe log file")
	note := flag.String("note", "", "free text for the log, e.g. dash odometer reading")
	devFlag := flag.Bool("dev", false, "use development data (the default with go run; see -prod)")
	prodFlag := flag.Bool("prod", false, "use the real data folder even when run with go run")
	direct := flag.Bool("direct", false, "connect to the adapter yourself even if a recorder is running (it will normally hold the only connection)")
	flag.BoolVar(&noSleepLock, "no-sleep-lock", false, "with -record: do not hold the machine awake while a session is open (by default a systemd-inhibit lock stops suspend and idle-suspend from the session start to its end)")
	summaries := flag.Int("summaries", 0, "print the totals of the last N recorded sessions (miles, coolant, inverter, engine starts, trouble codes), then exit")
	redecode := flag.String("redecode", "", "rebuild the decoded rows of these channels (comma-separated, e.g. mg1_inv,inv_coolant) in every database file of -dbdir from the stored raw rows, then exit")
	ctlOp := flag.String("ctl", "", "talk to the running recorder and exit: wake | status | mark:<label> (uses -dbdir)")
	nobell := flag.Bool("nobell", false, "no beep when a run finishes, fails or waits for you (also OBDX_NOBELL=1; the beep only happens on a terminal)")
	flag.Parse()
	bellEnabled = bellWanted(*nobell, os.Getenv("OBDX_NOBELL"), stderrIsTerminal())
	events.SetMode(*devFlag, *prodFlag)
	if b := events.Banner(); b != "" && !*quietFlag {
		fmt.Fprintln(os.Stderr, b)
	}
	if err := units.Init(); err != nil {
		fmt.Fprintln(os.Stderr, "warning:", err)
	}
	if *dbStatus {
		dir := *dbDir
		if dir == "" {
			dir = filepath.Join(events.DefaultDir(), "db")
		}
		out, err := store.Report(dir, time.Now())
		if err != nil {
			fmt.Fprintln(os.Stderr, "dbstatus:", err)
			os.Exit(1)
		}
		fmt.Print(out)
		return
	}
	if *summaries > 0 {
		runSummaries(*summaries, *dbDir)
		return
	}
	if *redecode != "" {
		runRedecode(*redecode, *dbDir)
		return
	}
	if *ctlOp != "" {
		runCtl(*ctlOp, *dbDir)
		return
	}
	if *showcfg {
		showConfig()
		return
	}
	var hybridGuide *Guide
	if *hybridlog && *note == "" {
		fmt.Println("No -note given, so a few questions first (Enter skips each).")
		hybridGuide = NewGuide(os.Stdin, os.Stdout)
		*note = "ignition ON engine off; " + hybridGuide.ContextNote(time.Now())
	}
	quiet = *quietFlag
	quietReplies = *caps || (*busWatch && !*plain)
	runLogPath = *runlog
	feature := "interactive"
	switch {
	case *probe:
		feature = "probe"
	case *sweeps:
		feature = "sweep"
	case *scan:
		feature = "scan"
	case *session:
		feature = "session"
	case *listenMode:
		feature = "listen"
	case *canmap:
		feature = "canmap"
	case *odo:
		feature = "odo"
	case *snapshot:
		feature = "snapshot"
	case *startup:
		feature = "startup"
	case *hybridlog:
		feature = "hybridlog"
	case *check:
		feature = "check"
	case *record:
		feature = "record"
	case *caps:
		feature = "capabilities"
	case *busWatch:
		feature = "buswatch"
	}
	evPath := *eventsFile
	if evPath == "" {
		evPath = events.DefaultPath()
	}
	runInit(feature, *trigger, evPath)
	defer runFinish()
	if *record { // handles its own signals and never uses the one-shot connection code below
		runRecord(*addr, *dbDir, *vehicle, *plain)
		return
	}
	// Ctrl-C (how a long experiment such as -buswatch is stopped) still records the run.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		setOutcome(events.ResultOK, "stopped by Ctrl-C", 0)
		runFinish()
		os.Exit(130)
	}()
	if *startup {
		rlog("RUN begin: -startup coldonly=%v wait=%dmin quiet=%v", *coldOnly, *waitMin, *quietFlag)
	}
	quietNoDevice = (*snapshot || *startup) && *quietFlag

	var send func(cmd string, timeout time.Duration) string
	var listen func(d time.Duration) string
	var disconnectOnce sync.Once
	var disconnectFn func()
	disconnect := func() {
		disconnectOnce.Do(func() {
			if disconnectFn != nil {
				disconnectFn()
			}
		})
	}
	defer disconnect()
	// A running recorder owns the adapter: borrow it through its control socket.
	if !*direct {
		if cl, err := ctl.Dial(dbDirOrDefault(*dbDir)); err == nil {
			if *caps || *busWatch || *snapshot || *startup {
				fatal("the recorder is running and these timing/passive measurements would be disturbed by it (or disturb it); stop the recorder first, or use -direct")
			}
			fmt.Println("The recorder is running: borrowing its adapter (recording pauses meanwhile)...")
			if err := cl.Begin(feature, 60*time.Second); err != nil {
				fatal("the recorder did not hand over the adapter: " + err.Error())
			}
			fmt.Println("Got the adapter.")
			run.via = true
			send, listen = socketFuncs(cl)
			disconnectFn = cl.End
		}
	}
	if send == nil {
		must(adapter.Enable(), "enable adapter")
		res := pickDevice(*addr, *probe || *sweeps || *scan || *session || *listenMode || *canmap || *odo || *snapshot || *startup || *hybridlog || *check)
		// The first connect, or service discovery right after it, often fails or times
		// out (especially just after a laptop resume), so retry the whole sequence.
		run.rssi = int(res.RSSI)
		var dev bluetooth.Device
		var notify, write *bluetooth.DeviceCharacteristic
		var err error
		const tries = 4
		for try := 1; try <= tries; try++ {
			if !quiet {
				fmt.Printf("Connecting to %s (try %d) ...\n", res.Address.String(), try)
			}
			dev, err = adapter.Connect(res.Address, bluetooth.ConnectionParams{})
			if err == nil {
				notify, write, err = pickChars(dev, *notifyFlag, *writeFlag)
				if err == nil {
					run.tries = try
					break
				}
				dev.Disconnect()
			}
			fmt.Println(stamped(fmt.Sprintf("connect try %d/%d failed: %v", try, tries, err)))
			rlog("connect try %d/%d failed: %v", try, tries, err)
			time.Sleep(3 * time.Second)
		}
		if err != nil {
			run.tries = tries
			runFail(events.ResultConnectFailed, err.Error())
			if quietNoDevice { // scheduled run: log it and exit cleanly rather than "failed"
				fmt.Println(stamped("giving up: could not connect to the adapter"))
				rlog("RESULT connect-failed: gave up after %d tries (%v)", tries, err)
				os.Exit(0)
			}
			fatal("connect: " + err.Error())
		}
		disconnectFn = func() { dev.Disconnect() }
		rlog("connected to the adapter")
		if notify == nil || write == nil {
			fatal("could not choose notify/write characteristics; use -notify and -write")
		}
		if !quiet {
			fmt.Printf("\nUsing notify=%s write=%s\n", notify.UUID().String(), write.UUID().String())
		}

		var mu sync.Mutex
		var buf []byte
		prompt := make(chan struct{}, 1)
		must(notify.EnableNotifications(func(b []byte) {
			mu.Lock()
			buf = append(buf, b...)
			hasPrompt := strings.Contains(string(buf), ">")
			mu.Unlock()
			if hasPrompt {
				select {
				case prompt <- struct{}{}:
				default:
				}
			}
		}), "enable notifications")

		send = func(cmd string, timeout time.Duration) string {
			mu.Lock()
			buf = nil
			mu.Unlock()
			select { // drain a stale signal
			case <-prompt:
			default:
			}
			data := []byte(cmd + "\r")
			if _, err := write.Write(data); err != nil {
				if _, err2 := write.WriteWithoutResponse(data); err2 != nil {
					fmt.Println("write failed:", err, "/", err2)
					return "WRITE FAILED"
				}
			}
			select {
			case <-prompt:
			case <-time.After(timeout):
				if !quiet {
					fmt.Println("(timeout, no '>' prompt; partial reply follows)")
				}
			}
			mu.Lock()
			text := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(string(buf), "\r", "\n"), ">", ""))
			mu.Unlock()
			if text == "" {
				text = "(empty)"
			}
			if !quiet && !quietReplies {
				fmt.Println(text)
			}
			return text
		}

		// listen starts ATMA (monitor all), captures for d, then sends a CR to stop it.
		listen = func(d time.Duration) string {
			mu.Lock()
			buf = nil
			mu.Unlock()
			select {
			case <-prompt:
			default:
			}
			wr := func(s string) {
				data := []byte(s)
				if _, err := write.Write(data); err != nil {
					write.WriteWithoutResponse(data)
				}
			}
			wr("ATMA\r")
			select {
			case <-prompt:
				// The ELM ended monitoring itself (e.g. BUFFER FULL). Do NOT send a CR:
				// a bare CR repeats the previous command and would restart ATMA.
			case <-time.After(d):
				wr("\r") // any character stops monitoring
				select {
				case <-prompt:
				case <-time.After(5 * time.Second):
				}
			}
			time.Sleep(150 * time.Millisecond) // let trailing frames/STOPPED arrive
			mu.Lock()
			text := strings.ReplaceAll(string(buf), "\r", "\n")
			mu.Unlock()
			return text
		}
		// A one-shot tool that talks to the car: stop now, with advice, if the adapter is out of step.
		if *probe || *sweeps || *scan || *odo || *listenMode || *canmap || *hybridlog || *check {
			if why := adapterProblem(send, 2*time.Second); why != "" {
				fmt.Println()
				fmt.Println(why)
				fmt.Println(adapterAdvice)
				disconnect()
				fatal("adapter out of step: " + why)
			}
		}
	}

	if *hybridlog {
		file := *snapFile
		if file == "" {
			os.MkdirAll("obdx-logs", 0o755) // in the directory you run from, so it can be read without copying
			file = filepath.Join("obdx-logs", "hybrid-"+time.Now().Format("20060102-150405")+".jsonl")
		}
		runHybridLog(send, file, *rounds, *every, *note)
		if hybridGuide != nil {
			// The adapter takes one connection: let go of it so a phone app can read.
			Bell()
			fmt.Println("\nHybrid log written to", file, "\nDisconnecting from the adapter now.")
			disconnect()
			for _, r := range hybridGuide.ReferenceReadings(time.Now()) {
				appendJSON(file, r)
			}
		}
		return
	}

	if *check {
		prof, err := laptopDialect(*vehicle)
		must(err, "vehicle")
		fmt.Println("Checking the car for " + prof.Name + " ...")
		res := carcheck.Run(send, listen, carcheck.Options{Init: prof.Init, Odometer: prof.Odometer != "", Note: *note})
		fmt.Println()
		fmt.Print(res.Report())
		file := *snapFile
		if file == "" {
			file = filepath.Join(events.DefaultDir(), "carchecks.jsonl")
		}
		must(os.MkdirAll(filepath.Dir(file), 0o755), "create folder")
		must(appendJSON(file, res), "save the check")
		fmt.Println("saved to", file)
		return
	}
	if *caps {
		if *out == "probe.log" {
			os.MkdirAll("obdx-logs", 0o755)
			*out = filepath.Join("obdx-logs", "capabilities-"+time.Now().Format("20060102-150405")+".log")
		}
		f, err := os.Create(*out)
		must(err, "create log")
		defer f.Close()
		runCapabilities(io.MultiWriter(os.Stdout, f), send, listen, *note, NewGuide(os.Stdin, os.Stdout))
		Bell()
		fmt.Println("log written to", *out)
		return
	}
	if *busWatch {
		file := *snapFile
		if file == "" {
			home, _ := os.UserHomeDir()
			_ = home
			dir := "obdx-logs" // in the directory you run from, so it can be read without copying
			os.MkdirAll(dir, 0o755)
			file = filepath.Join(dir, "buswatch-"+time.Now().Format("20060102-150405")+".jsonl")
		}
		runBusWatch(os.Stdout, send, listen, file, time.Duration(*watchMin)*time.Minute, 1500*time.Millisecond, *note, os.Stdin, !*plain)
		return
	}
	if *startup {
		file := *snapFile
		if file == "" {
			file = filepath.Join(events.DefaultDir(), "startups.jsonl")
		}
		runStartup(send, listen, file, *every, *maxMin, *waitMin, *endC, *coldOnly)
		return
	}

	if *snapshot {
		file := *snapFile
		if file == "" {
			file = filepath.Join(events.DefaultDir(), "snapshots.jsonl")
		}
		runSnapshot(send, listen, file, *force, *minC, *minRun, *maxWarm, *warmGap)
		return
	}

	if *probe || *sweeps || *scan || *session || *listenMode || *canmap || *odo {
		f, err := os.Create(*out)
		must(err, "create log")
		defer f.Close()
		lw := io.MultiWriter(os.Stdout, f)
		switch {
		case *odo:
			runOdo(lw, send, listen)
		case *canmap:
			runCanMap(lw, send, listen, time.Duration(*secs)*time.Second, *note, func(m string) { fmt.Fprintln(os.Stderr, m) })
		case *listenMode:
			runListen(lw, send, listen, time.Duration(*secs)*time.Second, *note)
		case *scan:
			runScan(lw, send, *note)
		case *session:
			runSession(lw, send, *note)
		case *sweeps:
			if *hdrs != "" {
				runSweepList(lw, send, strings.Split(*hdrs, ","), *svc, *note)
			} else {
				runSweeps(lw, send, *note)
			}
		default:
			runProbe(lw, send, *note)
		}
		Bell()
		fmt.Println("log written to", *out)
		return
	}

	fmt.Println("Ready. Try :init, then 0100, 010C, ATDP. :quit to exit.")
	in := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("obd> ")
		if !in.Scan() {
			break
		}
		line := strings.TrimSpace(in.Text())
		switch {
		case line == "":
		case line == ":quit":
			return
		case line == ":init":
			for _, c := range initCmds {
				fmt.Println("> " + c)
				t := 6 * time.Second
				if c == "ATZ" {
					t = 10 * time.Second
				}
				send(c, t)
			}
		case strings.HasPrefix(line, ":hdr "):
			send("ATSH"+strings.TrimSpace(line[5:]), 6*time.Second)
		default:
			send(line, 6*time.Second)
		}
	}
}

// pickDevice scans 8s, then either matches addr or lets the user choose.
func pickDevice(addr string, auto bool) bluetooth.ScanResult {
	if !quiet {
		fmt.Println("Scanning 8s for BLE devices...")
	}
	seen := map[string]bluetooth.ScanResult{}
	go func() {
		time.Sleep(8 * time.Second)
		adapter.StopScan()
	}()
	must(adapter.Scan(func(_ *bluetooth.Adapter, r bluetooth.ScanResult) {
		seen[r.Address.String()] = r
	}), "scan")

	devs := make([]bluetooth.ScanResult, 0, len(seen))
	for _, r := range seen {
		devs = append(devs, r)
	}
	sort.Slice(devs, func(i, j int) bool { return devs[i].RSSI > devs[j].RSSI })
	if addr != "" {
		for _, r := range devs {
			if strings.EqualFold(r.Address.String(), addr) {
				return r
			}
		}
		fatal("address " + addr + " not seen in scan")
	}
	if len(devs) == 0 {
		rlog("RESULT no-adapter: scan found no BLE devices at all")
		runFail(events.ResultNoAdapter, "scan found no BLE devices")
		if quietNoDevice {
			os.Exit(0)
		}
		fatal("no devices found; is the adapter powered (car ignition on)?")
	}
	if auto { // unattended: first device whose name looks like an OBD adapter
		for _, r := range devs {
			l := strings.ToLower(r.LocalName())
			for _, h := range []string{"obd", "veepeak", "vlink", "elm", "carista"} {
				if strings.Contains(l, h) {
					rlog("scan: adapter %q at %s, rssi %d", r.LocalName(), r.Address.String(), r.RSSI)
					return r
				}
			}
		}
		rlog("RESULT no-adapter: scan found %d BLE devices, none looked like the OBD adapter", len(devs))
		runFail(events.ResultNoAdapter, fmt.Sprintf("%d BLE devices seen, none like the adapter", len(devs)))
		if quietNoDevice {
			os.Exit(0)
		}
		fatal("no OBD-looking device found; pass -a <address>")
	}
	for i, r := range devs {
		name := r.LocalName()
		if name == "" {
			name = "?"
		}
		flag := " "
		l := strings.ToLower(name)
		for _, h := range []string{"obd", "veepeak", "vlink", "elm", "carista"} {
			if strings.Contains(l, h) {
				flag = "*"
			}
		}
		fmt.Printf("%s[%d] %-28s %s  rssi=%d\n", flag, i, name, r.Address.String(), r.RSSI)
	}
	fmt.Print("Pick index: ")
	var s string
	fmt.Scanln(&s)
	i, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || i < 0 || i >= len(devs) {
		fatal("bad index")
	}
	return devs[i]
}

// pickChars prints the GATT table and chooses notify and write characteristics.
// The library does not expose characteristic property flags, so the choice is by
// UUID: explicit flags first, then likely UUIDs, then (for write) the notify one.
func pickChars(dev bluetooth.Device, notifyFrag, writeFrag string) (notify, write *bluetooth.DeviceCharacteristic, err error) {
	svcs, err := dev.DiscoverServices(nil)
	if err != nil {
		return nil, nil, fmt.Errorf("discover services: %w", err)
	}
	var all []bluetooth.DeviceCharacteristic
	if !quiet {
		fmt.Println("\nGATT table:")
	}
	for _, s := range svcs {
		if !quiet {
			fmt.Printf("  service %s\n", s.UUID().String())
		}
		chars, err := s.DiscoverCharacteristics(nil)
		if err != nil {
			fmt.Println("    (characteristics failed:", err, ")")
			continue
		}
		for _, c := range chars {
			if !quiet {
				fmt.Printf("    char %s\n", c.UUID().String())
			}
			all = append(all, c)
		}
	}
	find := func(frags []string) *bluetooth.DeviceCharacteristic {
		for _, f := range frags {
			f = strings.ToLower(f)
			for i := range all {
				if strings.Contains(strings.ToLower(all[i].UUID().String()), f) {
					return &all[i]
				}
			}
		}
		return nil
	}
	if notifyFrag != "" {
		notify = find([]string{notifyFrag})
	} else {
		notify = find([]string{"fff1", "ffe1", "bef8d6c9"})
	}
	if writeFrag != "" {
		write = find([]string{writeFrag})
	} else {
		write = find([]string{"fff2", "ffe1", "bef8d6c9"})
		if write == nil {
			write = notify
		}
	}
	return
}

func must(err error, what string) {
	if err != nil {
		fatal(what + ": " + err.Error())
	}
}

// stamped prefixes a line with a local timestamp in -quiet (cron) mode, so
// cron.log entries can be placed in time. Interactive output stays plain.
func stamped(msg string) string {
	if quiet {
		return time.Now().Format("2006-01-02 15:04:05") + " " + msg
	}
	return msg
}

func fatal(msg string) {
	Bell()
	rlog("RESULT error: %s", msg)
	runFail(events.ResultError, msg)
	fmt.Fprintln(os.Stderr, stamped("error: "+msg))
	os.Exit(1)
}
