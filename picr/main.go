// Entry point: reads flags, picks the directory for saved sets and the gig exchange file, builds the model with the OSM
// travel lookup, and runs the Bubble Tea program.

package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"deliverd/common/vehicle"
	tea "github.com/charmbracelet/bubbletea"
	_ "time/tzdata" // zone names work where the system has none (a container)
)

func main() {
	dir := flag.String("dir", "", "directory for saved sets (default: development data under go run, else the user config dir)")
	devFlag := flag.Bool("dev", false, "use development data (the default for go run and any build not made by build.sh)")
	prodFlag := flag.Bool("prod", false, "use real data (the default for a build made by build.sh)")
	fill := flag.Bool("fill-posted", false, "give routes with no Posted time the day in their set's file name, then exit")
	write := new(bool)
	flag.BoolVar(write, "write", false, "with --fill-posted, --export-gigs, --pay-limits or --vendors, change the files (otherwise only report)")
	gigsPath := flag.String("gigs", "", `gig exchange file for triplog (default: <config dir>/deliverd/exchange/gigs.jsonl); "off" turns it off`)
	exportGigs := flag.Bool("export-gigs", false, "give routes already marked Accepted an id and write their gig records, then exit (reports only without --write)")
	payLimits := flag.Bool("pay-limits", false, "work out the realistic pay limits from the saved sets and report them, then exit (add --write to save them)")
	pace := flag.Bool("pace", false, "report the minutes per delivery in the saved sets against the pace floor, then exit (changes nothing)")
	vendors := new(bool)
	flag.BoolVar(vendors, "vendors", false, "list vendors saved in more than one case, and names that may be one vendor, then exit (add --write to make the case variants the most used spelling)")
	verbose := new(bool)
	flag.BoolVar(verbose, "verbose", false, "with --vendors, list the routes of every vendor, not only the suspects")
	flag.BoolVar(write, "w", false, "short for --write")
	flag.BoolVar(vendors, "N", false, "short for --vendors (Names)")
	flag.BoolVar(verbose, "v", false, "short for --verbose")
	seedDev := flag.Bool("seed-dev", false, "put demo sets and a second vehicle into the development data, then exit (reports only without --write; leaves existing demo sets and vehicles alone unless --force)")
	force := flag.Bool("force", false, "with --seed-dev: replace the demo sets and the demo vehicles that already exist")
	flag.Parse()

	dev := DevMode(*devFlag, *prodFlag)
	storeDir := *dir
	if storeDir == "" {
		// An error leaves storeDir empty, which disables saving with a message in the TUI.
		if dev {
			storeDir, _ = DevStoreDir()
		} else {
			storeDir, _ = DefaultStoreDir()
		}
	}
	// The vehicles are shared with the other apps (common/vehicle), in the shared dev or real folder; with --dir they stay in
	// that directory, as given.
	vehiclesDir := ""
	if *dir == "" {
		vehiclesDir, _ = vehicle.Dir(dev)
	}
	store := Store{Dir: storeDir, VehiclesDir: vehiclesDir}
	if dev {
		fmt.Fprintln(os.Stderr, "picr: DEV DATA in", storeDir)
	}
	if l, ok, err := (store).LoadPayLimits(); err != nil {
		fmt.Fprintln(os.Stderr, err)
	} else if ok {
		l.Apply()
	}
	if v, ok, err := store.LoadVendorUsual(); err != nil {
		fmt.Fprintln(os.Stderr, err)
	} else if ok {
		v.Apply()
	}
	if *seedDev {
		report, err := SeedDev(store, dev, time.Now(), *write, *force)
		for _, l := range report {
			fmt.Println(l)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if !*write {
			fmt.Println("nothing written: add --write")
		}
		return
	}
	if *payLimits {
		old, next, err := RefreshPayLimits(store, time.Now(), *write)
		reportPayLimits(os.Stdout, old, next, err, *write)
		if err != nil {
			os.Exit(1)
		}
		return
	}
	if *vendors {
		rep, err := VendorCleanup(store, time.Now(), *write)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		reportVendors(os.Stdout, store, rep, *write, *verbose)
		if err := MarkChecked(store, "vendors", time.Now()); err != nil { // looking at the report is the check: the periodic table's row is done
			fmt.Fprintln(os.Stderr, "could not note the check in the periodic table:", err)
		}
		return
	}
	if *pace {
		offers, sets, err := savedOffersFrom(store)
		reportPace(os.Stdout, ComputePace(offers, sets, MinMinutesPerDelivery), MinMinutesPerDelivery, err)
		if err != nil {
			os.Exit(1)
		}
		return
	}
	if *fill {
		fills, err := FillPosted(store, time.Now(), *write)
		reportFill(os.Stdout, fills, *write)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	var gigs *GigLog
	if *gigsPath != "off" {
		path := *gigsPath
		if path == "" && dev {
			path = DevGigsPath(storeDir)
		} else if path == "" {
			path, _ = DefaultGigsPath()
		}
		if path != "" {
			var err error
			if gigs, err = OpenGigLog(path, storeDir); err != nil {
				fmt.Fprintln(os.Stderr, "gig file unavailable, accepted gigs will not be recorded for triplog:", err)
			}
		}
	}
	if *exportGigs {
		if gigs == nil {
			fmt.Fprintln(os.Stderr, "--export-gigs needs the gig file: leave --gigs unset or give a path")
			os.Exit(2)
		}
		exports, err := ExportGigs(store, gigs, time.Now(), *write)
		reportExport(os.Stdout, exports, gigs.Path, *write)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	m := newModel(store)
	m.gigs = gigs
	m.dev = dev
	if err := ApplyTimezone(m.settings.Timezone); err != nil {
		m.status = err.Error()
	}
	SetClock(m.settings.TimeFormat)
	m.periodicOn = true
	geo := NewGeo(storeDir)
	geo.Pins = HomePins(m.settings.Home()) // the home's own entries are never forgotten
	m.travel = geo
	m.phoneRead = readPhoneFix
	eia := NewEIA()
	eia.Lookup = func() string { v, _ := m.store.SecretValue(EIAKey); return v }
	m.gas = eia
	m.specs = VPIC{Client: &http.Client{Timeout: 30 * time.Second}}
	m.pages = HTTPPages{Client: &http.Client{Timeout: 30 * time.Second}}
	exe, _ := os.Executable()
	m.noCtrlP = devInVSCode(os.Getenv("TERM_PROGRAM"), exe)
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// devInVSCode is true when picr was started with go run from VS Code's terminal,
// which keeps Ctrl+P for its own file picker: the palette is then only on ":".
// A go run binary is built under a temporary go-build directory.
func devInVSCode(termProgram, exe string) bool {
	return termProgram == "vscode" && strings.Contains(filepath.ToSlash(exe), "/go-build")
}
