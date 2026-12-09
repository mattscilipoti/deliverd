// showconfig.go: obdx -showconfig prints the settings in effect (temperature
// unit and the sampling plan) with the plan's request budget, then exits. It
// never touches the adapter.
package main

import (
	"fmt"
	"os"
	"strings"

	"obdx/sampling"
	"obdx/units"
)

func showConfig() {
	path := units.ConfigPath()
	state := "present"
	if _, err := os.Stat(path); err != nil {
		state = "not present, so the defaults are in use"
	}
	fmt.Printf("config file: %s (%s)\n", path, state)
	fmt.Printf("temperature unit: %s first (set \"temp_unit\" to F or C)\n\n", units.Primary())

	plan, err := sampling.LoadFrom(path)
	if err != nil {
		fmt.Println("warning:", err)
	}
	row := func(cat, when string, g sampling.Group) {
		list := strings.Join(g.Channels, ", ")
		if list == "" {
			list = "(none)"
		}
		fmt.Printf("  %-8s %-18s %s\n", cat, when, list)
	}
	fmt.Println("sampling plan (the recorder's sample rates; override under \"sampling\" in the config file):")
	row("fast", fmt.Sprintf("every %g s", plan.Fast.IntervalS), plan.Fast)
	row("slow", fmt.Sprintf("every %g s", plan.Slow.IntervalS), plan.Slow)
	when := "once per session"
	if plan.Session.IntervalS > 0 {
		when = fmt.Sprintf("start, codes every %g min", plan.Session.IntervalS/60)
	}
	row("session", when, plan.Session)
	rate, pct := plan.Budget()
	fmt.Printf("\nrequest budget: %.1f requests/s while the car is awake = %.0f%% of the %.1f/s the adapter is assumed to sustain (%s)\n",
		rate, pct, sampling.AdapterReqPerS, sampling.Verdict(pct))

	fmt.Println("\nchannels:")
	fmt.Printf("  %-15s %-8s %-6s %-6s %s\n", "name", "how", "ECU", "id", "decoding")
	for _, c := range sampling.Registry {
		dec := c.Decode
		if !c.Verified {
			dec += " (unverified)"
		}
		fmt.Printf("  %-15s %-8s %-6s %-6s %s\n", c.Name, c.Kind, c.Header, c.Request, dec)
	}
}
