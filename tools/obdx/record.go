// record.go: obdx -record, the recorder. It is the one process that talks to the adapter: it
// reads the sampling plan while the car is awake and writes raw and decoded readings to the
// monthly SQLite files (see DATA-STORE.md). Everything else is meant to read the database.
//
// While it runs it holds /tmp/obdx.lock, so the cron snapshot job (flock -n) stands down and
// the wake job (flock -w 60) gives up. It also listens on <dbdir>/obdx.sock (package ctl): the
// one-shot tools (-probe, -sweep, -hybridlog, ...) borrow the adapter through it, pausing the
// recording for the duration, so the recorder need not be stopped. SIGUSR1 means "look for the car now" (the search back-off starts
// over); SIGINT and SIGTERM stop it cleanly.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mattn/go-isatty"

	"obdx/ctl"
	"obdx/dialect"
	"obdx/elmble"
	"obdx/events"
	"obdx/inhibit"
	"obdx/recorder"
	"obdx/sampling"
	"obdx/store"
	"obdx/summary"
	"obdx/units"
)

// noSleepLock is the -no-sleep-lock flag.
var noSleepLock bool

// defaultVehicle is the dialect the laptop tools use when -vehicle is not given: the Prius v, so nothing changes for the laptop recorder.
// The phone never defaults (a vehicle is matched from its VIN), and package dialect has no default.
const defaultVehicle = "prius-v"

// laptopDialect is dialect.Get with the laptop tools' default for a blank name.
func laptopDialect(id string) (dialect.Dialect, error) {
	if id == "" {
		id = defaultVehicle
	}
	return dialect.Get(id)
}

// runRecord runs until stopped. dbdir "" uses ~/.local/share/obdx/db.
func runRecord(addr, dbdir, vehicle string, plainLog bool) {
	prof, err := laptopDialect(vehicle)
	if err != nil {
		fatal(err.Error())
	}
	if dbdir == "" && prof.ID != defaultVehicle {
		// One database folder per car, so one car's channel table never mixes with another's.
		dbdir = dbDirOrDefault("") + "-" + prof.ID
	}
	dbdir = dbDirOrDefault(dbdir)
	if err := os.MkdirAll(dbdir, 0o755); err != nil {
		fatal("create " + dbdir + ": " + err.Error())
	}
	lock, err := os.OpenFile("/tmp/obdx.lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		fatal("open lock: " + err.Error())
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		runFail(events.ResultError, "another obdx run holds /tmp/obdx.lock")
		fatal("another obdx run (or recorder) holds /tmp/obdx.lock; stop it first")
	}
	pid := filepath.Join(dbdir, "recorder.pid")
	os.WriteFile(pid, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644)
	defer os.Remove(pid)

	plan, err := sampling.LoadFromBase(units.ConfigPath(), prof.Plan())
	if err != nil {
		fmt.Println("warning:", err)
	}
	st, err := store.Open(dbdir, buildTime)
	if err != nil {
		fatal("open store: " + err.Error())
	}
	// On a terminal the recorder shows a live screen where number keys and the space bar save marks;
	// otherwise (service, redirected output, -plain) it prints one log line per state change.
	useScreen := !plainLog && isatty.IsTerminal(os.Stdout.Fd())
	logc := make(chan string, 64)
	say := func(msg string) {
		if useScreen {
			select {
			case logc <- msg:
			default:
			}
			return
		}
		fmt.Println(time.Now().Format("15:04:05") + "  " + msg)
	}
	rec, err := recorder.New(nil, st, plan, recorder.RealClock{}, recorder.Config{Log: say, SleepLock: sleepLock(noSleepLock), Init: prof.Init, Dialect: prof.Label(), VoltsLow: prof.VoltsLow, VoltsHigh: prof.VoltsHigh}, func() (recorder.Adapter, error) {
		l, err := elmble.Connect(addr, say)
		if err != nil {
			return nil, err
		}
		return l, nil
	})
	if err != nil {
		fatal("recorder: " + err.Error())
	}
	rate, pct := plan.Budget()
	say(fmt.Sprintf("recorder starting: vehicle %s (%s), database %s, plan %.1f requests/s (%.0f%% of the assumed adapter rate); Ctrl-C to stop, SIGUSR1 to look for the car now", prof.ID, prof.Name, dbdir, rate, pct))

	ctx, cancel := context.WithCancel(context.Background())
	// The control socket lets the one-shot tools borrow the adapter without stopping the recorder.
	go func() {
		if err := ctl.Serve(ctx, ctl.SocketPath(dbdir), rec, say); err != nil {
			say("control socket not available: " + err.Error())
		}
	}()
	var prog *tea.Program
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGUSR1)
	go func() {
		for s := range sig {
			if s == syscall.SIGUSR1 {
				rec.Wake()
				continue
			}
			say("stopping")
			cancel()
			if prog != nil {
				prog.Quit()
			}
			return
		}
	}()
	var runErr error
	if useScreen {
		done := make(chan error, 1)
		go func() { done <- rec.Run(ctx) }()
		prog = tea.NewProgram(newScreen(rec, logc, cancel), tea.WithAltScreen())
		if _, err := prog.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "screen:", err)
		}
		cancel()
		runErr = <-done
	} else {
		runErr = rec.Run(ctx)
	}
	stt := rec.Stats()
	fmt.Println(time.Now().Format("15:04:05") + "  " + fmt.Sprintf("stopped: %d sessions, readings stored %v", stt.Sessions, stt.Reads))
	if runErr != nil {
		runFail(events.ResultError, runErr.Error())
		return
	}
	setOutcome(events.ResultOK, fmt.Sprintf("%d sessions", stt.Sessions), 0)
}

// socketFuncs gives the one-shot tools the same send and listen functions they get from a
// direct Bluetooth connection, but backed by the recorder's control socket.
func socketFuncs(cl *ctl.Client) (func(string, time.Duration) string, func(time.Duration) string) {
	send := func(cmd string, timeout time.Duration) string {
		if ctl.IsInit(cmd) {
			return "OK" // the recorder has already set the adapter up; resetting it would be refused
		}
		text, err := cl.Send(cmd, timeout)
		if err != nil {
			if text == "" {
				text = "(" + err.Error() + ")"
			}
			if !quiet {
				fmt.Println(text)
			}
			return text
		}
		if text == "" {
			text = "(empty)"
		}
		if !quiet && !quietReplies {
			fmt.Println(text)
		}
		return text
	}
	listen := func(d time.Duration) string {
		text, err := cl.Listen(d)
		if err != nil && text == "" {
			fmt.Println("listen failed:", err)
		}
		return text
	}
	return send, listen
}

// runCtl is obdx -ctl: wake, status or mark through a running recorder.
func runCtl(op, dbdir string) {
	cl, err := ctl.Dial(dbDirOrDefault(dbdir))
	if err != nil {
		fatal("no recorder is running for " + dbdir + " (" + err.Error() + ")")
	}
	label := ""
	if strings.HasPrefix(op, "mark:") {
		op, label = "mark", strings.TrimPrefix(op, "mark:")
	}
	switch op {
	case "wake", "status", "mark":
	default:
		fatal("-ctl takes wake, status or mark:<label>")
	}
	text, err := cl.Simple(op, label)
	if err != nil {
		fatal(op + ": " + err.Error())
	}
	if text != "" {
		fmt.Println(text)
	} else {
		fmt.Println("ok")
	}
}

// dbDirOrDefault is the -dbdir value, or the standard database directory when it is empty.
func dbDirOrDefault(d string) string {
	if d == "" {
		return filepath.Join(events.DefaultDir(), "db")
	}
	return d
}

// runRedecode is obdx -redecode: rebuild decoded rows from the raw rows in every monthly file.
// Run it after a decoding is added or corrected (stop the recorder first, or it may find the file busy).
func runRedecode(list, dbdir string) {
	dbdir = dbDirOrDefault(dbdir)
	files, _ := filepath.Glob(filepath.Join(dbdir, "obdx-*.db"))
	if len(files) == 0 {
		fatal("no database files in " + dbdir)
	}
	var names []string
	for _, n := range strings.Split(list, ",") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	for _, f := range files {
		ok, failed, err := store.Redecode(f, names...)
		if err != nil {
			fatal(f + ": " + err.Error())
		}
		fmt.Printf("%s: %d rows decoded, %d could not be\n", filepath.Base(f), ok, failed)
	}
}

// runSummaries is obdx -summaries N: print the totals of the last N sessions, newest first. The
// recorder stores one of these at each session end; this recomputes them from the readings, so it
// also covers sessions recorded before summaries existed. An open session is summarised up to now.
func runSummaries(n int, dbdir string) {
	dbdir = dbDirOrDefault(dbdir)
	rd, err := store.OpenReader(dbdir, time.Now())
	if err != nil {
		fatal("no database for this month in " + dbdir + " (" + err.Error() + ")")
	}
	defer rd.Close()
	sessions, err := rd.RecentSessions(n)
	if err != nil {
		fatal(err.Error())
	}
	temp := func(v *float64) string {
		if v == nil {
			return "-"
		}
		return units.Short(*v)
	}
	num := func(v *float64, f string) string {
		if v == nil {
			return "-"
		}
		return fmt.Sprintf(f, *v)
	}
	fmt.Printf("%s\n%-11s %5s %6s %9s %9s %8s %7s %6s %s\n", dbdir, "start", "min", "miles", "coolant0", "coolmax", "invmax", "starts", "codes", "")
	sums := make([]summary.Summary, len(sessions))
	for i, s := range sessions {
		end := s.End
		if s.Open {
			end = time.Now()
		}
		var err error
		if sums[i], err = summary.Compute(rd, s.Start, end); err != nil {
			fatal(err.Error())
		}
	}
	for i := range sums { // sessions are newest first: the next one is the previous session
		if i+1 < len(sums) {
			summary.MarkChange(&sums[i], &sums[i+1])
		}
	}
	for i, s := range sessions {
		sum := sums[i]
		inv := sum.InvMG1MaxC
		if sum.InvMG2MaxC != nil && (inv == nil || *sum.InvMG2MaxC > *inv) {
			inv = sum.InvMG2MaxC
		}
		note := ""
		if sum.JoinedRunning {
			note = "joined mid-drive"
		}
		if s.Open {
			note += " (open)"
		}
		if len(sum.DTCStored) > 0 {
			note += " codes " + strings.Join(sum.DTCStored, ",")
		}
		if sum.DTCStoredChanged != nil && *sum.DTCStoredChanged {
			note += " (codes changed)"
		}
		fmt.Printf("%-11s %5d %6s %9s %9s %8s %7d %6d %s\n", s.Start.Local().Format("01-02 15:04"), sum.DurS/60,
			num(sum.Miles, "%.1f"), temp(sum.CoolantFirstC), temp(sum.CoolantMaxC), temp(inv), sum.EngineStarts, sum.DTCStoredMax+sum.DTCPendingMax, strings.TrimSpace(note))
	}
}

// sleepLock is the recorder's hook for holding the machine awake during a session, or nil when
// it is turned off (-no-sleep-lock) or systemd-inhibit is not installed.
func sleepLock(off bool) func(string) (func(), error) {
	if off || !inhibit.Available() {
		return nil
	}
	return func(why string) (func(), error) {
		l, err := inhibit.Take(why)
		if err != nil {
			return nil, err
		}
		return l.Release, nil
	}
}
