package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"deliverd/common/vehicle"
	tea "github.com/charmbracelet/bubbletea"
)

// buildTime is an RFC 3339 UTC timestamp set at build time by build.sh
// (-ldflags "-X main.buildTime=...").
var buildTime string

// buildLabel is shown on the main screen and in help, in the local time zone.
func buildLabel() string { return buildLabelIn(buildTime, time.Local) }

// buildLabelIn formats raw in loc, adding the UTC time of day when loc isn't UTC.
// A value that isn't RFC 3339 is shown as is.
func buildLabelIn(raw string, loc *time.Location) string {
	if raw == "" {
		return "dev build (not stamped)"
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return "built " + raw
	}
	local := t.In(loc)
	if _, offset := local.Zone(); offset == 0 {
		return "built " + t.UTC().Format("2006-01-02 15:04:05 UTC")
	}
	return "built " + local.Format("2006-01-02 15:04:05 MST") + " (" + t.UTC().Format("15:04 UTC") + ")"
}

func main() {
	var o options
	flag.Float64Var(&o.override.L, "length", 0, "override cargo length in inches")
	flag.Float64Var(&o.override.W, "width", 0, "override cargo width in inches")
	flag.Float64Var(&o.override.H, "height", 0, "override cargo height in inches")
	flag.BoolVar(&o.merge, "merge", true, "combine item sets with identical dimensions")
	seats := flag.String("seats", "down", "rear seats: up or down")
	dollyFlag := flag.String("dolly", "off", `dolly: "off", "seats" (stowed behind the seats, not counted) or "items" (packed with the items)`)
	flag.Float64Var(&o.payload, "payload", 0, "override the combined occupant + cargo weight limit in lb (default: the vehicle's)")
	occupants := flag.Float64("occupants", DefaultOccupantsLb, "weight of the people in the car in lb")
	flag.StringVar(&o.imageDir, "image-dir", "", "directory for exported layout images (default: temp dir)")
	flag.DurationVar(&o.searchBudget, "search-time", defaultSearchBudget, "how long the layout screen's s search runs")
	version := flag.Bool("version", false, "print the build time and exit")
	devFlag := flag.Bool("dev", false, "use development data (the default for go run and any build not made by build.sh)")
	prodFlag := flag.Bool("prod", false, "use real data (the default for a build made by build.sh)")
	dir := flag.String("dir", "", "directory for saved loads (default: user config dir)")
	flag.Parse()

	flag.Visit(func(f *flag.Flag) {
		if f.Name == "occupants" {
			o.occupants, o.occupantsSet = *occupants, true
		}
	})
	if o.searchBudget < time.Second || o.searchBudget > 10*time.Minute {
		fmt.Fprintln(os.Stderr, "-search-time must be between 1s and 10m")
		os.Exit(2)
	}
	if o.payload < 0 || *occupants < 0 {
		fmt.Fprintln(os.Stderr, "-payload and -occupants must not be negative")
		os.Exit(2)
	}
	var err error
	if o.dolly, err = ParseDollyMode(*dollyFlag); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if *version {
		fmt.Println("loadcheck", buildLabel())
		return
	}
	if o.override.L < 0 || o.override.W < 0 || o.override.H < 0 {
		fmt.Fprintln(os.Stderr, "cargo dimensions must be positive")
		os.Exit(2)
	}
	switch *seats {
	case "up":
	case "down":
		o.seatsDown = true
	default:
		fmt.Fprintln(os.Stderr, `-seats must be "up" or "down"`)
		os.Exit(2)
	}

	o.dev = DevMode(*devFlag, *prodFlag)
	o.storeDir = *dir
	if o.storeDir == "" {
		// An error leaves storeDir empty, which disables saving with a message in the TUI.
		if o.dev {
			o.storeDir, _ = DevStoreDir()
			if n, err := SeedDev(Store{Dir: o.storeDir}); err != nil {
				fmt.Fprintln(os.Stderr, "loadcheck: could not seed example loads:", err)
			} else if n > 0 {
				fmt.Fprintf(os.Stderr, "loadcheck: wrote %d example loads\n", n)
			}
		} else {
			o.storeDir, _ = DefaultStoreDir()
		}
	}
	if o.dev {
		fmt.Fprintln(os.Stderr, "loadcheck: DEV DATA in", o.storeDir)
	}
	// The vehicles are shared with picr and the other apps: the dev or real folder, whatever -dir says about saved loads.
	if vdir, err := vehicle.Dir(o.dev); err != nil {
		fmt.Fprintln(os.Stderr, "loadcheck: no vehicles file:", err)
	} else {
		if o.dev {
			fmt.Fprintln(os.Stderr, "loadcheck: DEV DATA vehicles in", vdir)
		}
		if err := UseSharedVehicles(vdir); err != nil {
			fmt.Fprintln(os.Stderr, "loadcheck: vehicles file:", err)
		}
	}

	if _, err := tea.NewProgram(startModel(o)).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
