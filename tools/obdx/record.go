// record.go: obdx -record, the recorder. It is the one process that talks to the adapter: it
// reads the sampling plan while the car is awake and writes raw and decoded readings to the
// monthly SQLite files (see DATA-STORE.md). Everything else is meant to read the database.
//
// While it runs it holds /tmp/obdx.lock, so the cron snapshot job (flock -n) stands down and
// the wake job (flock -w 60) gives up; stop the recorder before running the experiments, which
// wait for the same lock. SIGUSR1 means "look for the car now" (the search back-off starts
// over); SIGINT and SIGTERM stop it cleanly.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"obdx/elmble"
	"obdx/events"
	"obdx/recorder"
	"obdx/sampling"
	"obdx/store"
	"obdx/units"
)

// runRecord runs until stopped. dbdir "" uses ~/.local/share/obdx/db.
func runRecord(addr, dbdir string) {
	if dbdir == "" {
		dbdir = filepath.Join(events.DefaultDir(), "db")
	}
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

	plan, err := sampling.LoadFrom(units.ConfigPath())
	if err != nil {
		fmt.Println("warning:", err)
	}
	st, err := store.Open(dbdir, buildTime)
	if err != nil {
		fatal("open store: " + err.Error())
	}
	say := func(msg string) { fmt.Println(time.Now().Format("15:04:05") + "  " + msg) }
	rec, err := recorder.New(nil, st, plan, recorder.RealClock{}, recorder.Config{Log: say}, func() (recorder.Adapter, error) {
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
	say(fmt.Sprintf("recorder starting: database %s, plan %.1f requests/s (%.0f%% of the assumed adapter rate); Ctrl-C to stop, SIGUSR1 to look for the car now", dbdir, rate, pct))

	ctx, cancel := context.WithCancel(context.Background())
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
			return
		}
	}()
	runErr := rec.Run(ctx)
	stt := rec.Stats()
	say(fmt.Sprintf("stopped: %d sessions, readings stored %v", stt.Sessions, stt.Reads))
	if runErr != nil {
		runFail(events.ResultError, runErr.Error())
		return
	}
	setOutcome(events.ResultOK, fmt.Sprintf("%d sessions", stt.Sessions), 0)
}
