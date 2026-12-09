package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNameDateReadsTheDayInAFileName(t *testing.T) {
	for in, want := range map[string]string{
		"261031DB":         "2026-10-31",
		"largo261101am":    "2026-11-01",
		"261101amLargo":    "2026-11-01",
		"testdata/261102x": "2026-11-02",
		"999999 261105":    "2026-11-05", // the first six digits that make a date
	} {
		got, ok := nameDate(in)
		if !ok || got.Format("2006-01-02") != want {
			t.Errorf("nameDate(%q) = %v, %v; want %s", in, got, ok, want)
		}
	}
	for _, none := range []string{"alerts-demo", "monday", "12345", "261345x"} {
		if got, ok := nameDate(none); ok {
			t.Errorf("nameDate(%q) = %v, want none", none, got)
		}
	}
}

func TestFillPostedGivesTheNameDayToRoutesWithNoTimeAndNeverOverwrites(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	have := time.Date(2026, 11, 1, 16, 5, 0, 0, time.Local)
	two := func(withTime bool) []Route {
		a := Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Bowie, MD"}
		b := Route{Pay: 50, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Largo, MD"}
		if withTime {
			b.PostedAt = have
		}
		return []Route{a, b}
	}
	for name, routes := range map[string][]Route{
		"261101Misc":         two(true),
		"261031DB":           two(false),
		"alerts-demo":        two(false),
		"testdata/261102Sub": two(false),
		"261103Done":         {{Pay: 1, Miles: 1, Duration: time.Hour, Deliveries: 1, PostedAt: have}},
	} {
		if err := store.Save(name, routes); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := os.ReadFile(store.path("alerts-demo"))
	now := time.Date(2026, 11, 3, 9, 0, 0, 0, time.Local)

	// Without --write it only reports.
	fills, err := FillPosted(store, now, false)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := store.Load("261031DB"); !got[0].PostedAt.IsZero() {
		t.Fatal("a dry run must not change anything")
	}
	var report bytes.Buffer
	reportFill(&report, fills, false)
	for _, want := range []string{"261031DB", "2 get 2026-10-31 12:00", "1 get 2026-11-01 12:00", "testdata/261102Sub", "left alone: no date in the name", "every route already has a time", "5 routes in 3 files would be filled in", "Nothing was changed"} {
		if !strings.Contains(report.String(), want) {
			t.Errorf("the report should contain %q:\n%s", want, report.String())
		}
	}

	fills, err = FillPosted(store, now, true)
	if err != nil {
		t.Fatal(err)
	}
	noon := func(y int, mo time.Month, d int) time.Time { return time.Date(y, mo, d, 12, 0, 0, 0, time.Local) }
	db, _ := store.Load("261031DB")
	misc, _ := store.Load("261101Misc")
	sub, _ := store.Load("testdata/261102Sub")
	if !db[0].PostedAt.Equal(noon(2026, 10, 31)) || !db[1].PostedAt.Equal(noon(2026, 10, 31)) {
		t.Errorf("261031DB = %+v", db)
	}
	if !misc[0].PostedAt.Equal(noon(2026, 11, 1)) || !misc[1].PostedAt.Equal(have) {
		t.Errorf("an existing time must stay and a missing one be filled: %+v", misc)
	}
	if !sub[0].PostedAt.Equal(noon(2026, 11, 2)) {
		t.Errorf("sets in folders are filled too: %+v", sub)
	}
	if after, _ := os.ReadFile(store.path("alerts-demo")); string(after) != string(before) {
		t.Error("a set with no date in its name must not be rewritten")
	}
	if len(fills) != 5 {
		t.Errorf("fills = %+v", fills)
	}
	// Each changed file was copied first, the untouched ones not.
	backup := filepath.Join(store.Dir, ".backup-20261103-090000")
	for _, name := range []string{"261031DB", "261101Misc", "testdata/261102Sub"} {
		if data, err := os.ReadFile(filepath.Join(backup, filepath.FromSlash(name)+".json")); err != nil || strings.Contains(string(data), "created") && name != "261101Misc" {
			t.Errorf("backup of %s: %v", name, err)
		}
	}
	for _, name := range []string{"alerts-demo", "261103Done"} {
		if _, err := os.Stat(filepath.Join(backup, name+".json")); err == nil {
			t.Errorf("%s was not changed, so it needs no backup", name)
		}
	}
	// Running it again finds nothing to do, and the backup folder is not mistaken for a set.
	again, _ := FillPosted(store, now.Add(time.Hour), true)
	for _, f := range again {
		if f.Filled != 0 {
			t.Errorf("a second run changed %+v", f)
		}
	}
	if names, _ := store.List(); len(names) != 4 {
		t.Errorf("sets = %v", names)
	}
}
