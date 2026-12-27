// The sync settings file has no lock of its own, and each process holds all of it in memory and rewrites all of it on
// every save. So one triplog at a time may change it: the TUI while it is syncing, or one sync command.

package main

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

var errSyncBusy = errors.New("another triplog has this database's sync open (close the TUI, or wait for the other command)")

// lockSync takes the lock on this database's sync settings, without waiting. The lock is held on a file beside them
// (the settings file itself is replaced on every save) and goes with the process if it dies.
func lockSync(dbPath string) (release func(), err error) {
	f, err := os.OpenFile(syncStatePath(dbPath)+".lock", os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errSyncBusy
		}
		return nil, fmt.Errorf("locking the sync settings: %w", err)
	}
	return func() { f.Close() }, nil
}

// syncWrites says whether a sync command changes the settings file.
func syncWrites(args []string) bool {
	switch args[0] {
	case "setup", "join", "now", "stop", "replace", "token":
		return true
	case "record":
		return len(args) > 1 && args[1] == "restore"
	}
	return false
}
