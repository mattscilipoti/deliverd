// Odometer from the obdx recorder's database: the recorder owns the adapter and writes the odometer
// to a monthly SQLite file, so a recent reading is a quick local query instead of a Bluetooth session.
// A reading older than maxAge is not used; the live read (obdx -odo) takes over when there is one.

package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// defaultObdxDB is the recorder's database directory (obdx -dbdir default).
func defaultObdxDB() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "obdx", "db")
}

// RecordedOdometer returns the newest odometer in the recorder's database under dir, and when it was recorded.
// It looks in the current month's file and then the previous one (files are named by UTC month).
func RecordedOdometer(dir string, now time.Time) (miles float64, at time.Time, err error) {
	for _, t := range []time.Time{now, now.UTC().AddDate(0, -1, 0)} {
		path := filepath.Join(dir, "obdx-"+t.UTC().Format("2006-01")+".db")
		if _, statErr := os.Stat(path); statErr != nil {
			continue
		}
		if miles, at, err = readRecorded(path); err == nil {
			return miles, at, nil
		}
	}
	if err == nil {
		err = errors.New("no recorder database in " + dir)
	}
	return 0, time.Time{}, err
}

func readRecorded(path string) (float64, time.Time, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(2000)")
	if err != nil {
		return 0, time.Time{}, err
	}
	defer db.Close()
	var ms int64
	var v float64
	err = db.QueryRow(`SELECT d.ts, d.value FROM decoded d JOIN channels c ON c.id = d.ch
		WHERE c.name = 'odometer' ORDER BY d.ts DESC LIMIT 1`).Scan(&ms, &v)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("recorder database: %w", err)
	}
	return v, time.UnixMilli(ms), nil
}

// RecorderReader reads the odometer from the recorder's database when it is at most maxAge old, else
// from live (nil: there is no live reader, so an old reading is an error saying how old).
func RecorderReader(dir string, maxAge time.Duration, live OdoReader, now func() time.Time) OdoReader {
	return func(ctx context.Context) (float64, error) {
		miles, at, err := RecordedOdometer(dir, now())
		if err == nil && now().Sub(at) <= maxAge {
			return miles, nil
		}
		if live != nil {
			return live(ctx)
		}
		if err == nil {
			err = fmt.Errorf("recorded odometer is %s old", now().Sub(at).Round(time.Minute))
		}
		return 0, err
	}
}
