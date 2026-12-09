// Package sampling defines which channels the planned recorder reads and how
// often, in three categories, and checks the plan against what the adapter can do.
// The defaults are the plan agreed on 2026-11-11 (see ../DATA-STORE.md); every
// part can be overridden in the "sampling" section of ~/.config/obdx/config.json:
//
//	{"sampling": {"slow": {"interval_s": 20}, "fast": {"channels": ["coolant", "rpm"]}}}
//
// A key that is present replaces the default for that key only. A "channels" list
// replaces the whole default list for its category.
package sampling

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// AdapterReqPerS is the request rate the Veepeak OBDCheck BLE+ is assumed to sustain. It is a
// conservative figure: obdx -capabilities on 2026-11-12 measured 95 ms mean for an engine-ECU
// request (10.5 per second), 60 ms for a hybrid-ECU request and 46 ms inside a fast cycle (16 to
// 22 per second); the hybridlog run did about 16 per second. The earlier 6.1 per second (three
// timed sweeps) included requests that got no answer, which are slower [hypothesis]. Sustained
// rates over hours are not measured yet.
const AdapterReqPerS = 10.5

// MinFastIntervalS is the shortest interval accepted: one request takes about 0.16 s.
const MinFastIntervalS = 0.5

// Kinds of channel.
const (
	KindPID     = "pid"     // a mode 01 request
	KindBlock   = "block"   // a service 21 block, stored raw until its decoding is verified
	KindPassive = "passive" // read from a broadcast CAN frame, not requested
	KindDTC     = "dtc"     // trouble codes (services 03, 07, 0A)
	KindDerived = "derived" // one value read out of another channel's raw bytes; never requested
)

// Channel is something the recorder can read.
type Channel struct {
	Name     string
	Label    string
	Kind     string
	Header   string // request ID the adapter is set to (blank for passive and DTC)
	Request  string // e.g. 0105; blank for passive
	Decode   string // how the raw reply becomes a value; "raw only" when not yet verified
	Verified bool   // decoding verified on this car
}

// Registry lists every channel the recorder knows. Only verified or standard
// (SAE J1979) decodings are marked as decoded; the hybrid-ECU blocks are raw only.
var Registry = []Channel{
	{"coolant", "Engine coolant", KindPID, "7E0", "0105", "A - 40 (C)", true},
	{"rpm", "Engine rpm", KindPID, "7E0", "010C", "(256A + B) / 4", true},
	{"speed", "Vehicle speed", KindPID, "7E0", "010D", "A (km/h)", true},
	{"load", "Calculated load", KindPID, "7E0", "0104", "100A / 255 (%)", true},
	{"throttle", "Throttle position", KindPID, "7E0", "0111", "100A / 255 (%)", true},
	{"ambient", "Ambient temperature", KindPID, "7E2", "0146", "A - 40 (C)", true},
	{"voltage", "Control module voltage", KindPID, "7E0", "0142", "(256A + B) / 1000 (V)", true},
	{"intake_air", "Intake air temperature", KindPID, "7E0", "010F", "A - 40 (C)", true},
	{"run_time", "Run time since start", KindPID, "7E0", "011F", "256A + B (s)", true},
	{"coolant_hybrid", "Coolant per the hybrid ECU", KindPID, "7E2", "0105", "A - 40 (C)", true},
	{"odometer", "Odometer", KindPassive, "", "", "CAN ID 611, bytes 5-7 big-endian (miles)", true},
	{"dtc_stored", "Stored trouble codes", KindDTC, "7DF", "03", "SAE J1979 code pairs", true},
	{"dtc_pending", "Pending trouble codes", KindDTC, "7DF", "07", "SAE J1979 code pairs", true},
	{"dtc_permanent", "Permanent trouble codes", KindDTC, "7DF", "0A", "SAE J1979 code pairs", true},
	// Candidate hybrid-ECU temperature blocks (OBD-NOTES.md section 9): raw only, unverified.
	{"hv_2101", "Hybrid ECU block 2101", KindBlock, "7E2", "2101", "raw only", false},
	{"hv_2161", "Hybrid ECU block 2161", KindBlock, "7E2", "2161", "raw only", false},
	{"hv_2162", "Hybrid ECU block 2162", KindBlock, "7E2", "2162", "raw only", false},
	{"hv_2170", "Hybrid ECU block 2170", KindBlock, "7E2", "2170", "raw only", false},
	{"hv_2171", "Hybrid ECU block 2171", KindBlock, "7E2", "2171", "raw only", false},
	{"hv_2174", "Hybrid ECU block 2174", KindBlock, "7E2", "2174", "raw only", false},
	{"hv_2175", "Hybrid ECU block 2175", KindBlock, "7E2", "2175", "raw only", false},
	// Derived channels: decoded from the raw bytes of a hybrid-ECU block (see decode/ for which block).
	// Verified against Car Scanner on 2026-11-14 and 2026-11-16 (OBD-NOTES.md, section 9).
	{"mg1_inv", "MG1 inverter temperature", KindDerived, "", "", "block 2170 byte 0 - 40 (C)", true},
	{"mg1_inv_max", "MG1 inverter temperature, maximum seen", KindDerived, "", "", "block 2170 byte 2 - 40 (C)", true},
	{"mg2_inv", "MG2 inverter temperature", KindDerived, "", "", "block 2171 byte 0 - 40 (C)", true},
	{"mg2_inv_max", "MG2 inverter temperature, maximum seen", KindDerived, "", "", "block 2171 byte 2 - 40 (C)", true},
	{"inv_coolant", "Inverter coolant temperature", KindDerived, "", "", "block 2175 last byte - 40 (C)", true},
	// Added for gas cars (profile package). Standard SAE J1979 decodings, all on the engine ECU. Whether a
	// car answers them is found per car (supported-PID bitmaps), not assumed. Append only: ids are stored.
	{"ambient_ecu", "Ambient temperature per the engine ECU", KindPID, "7E0", "0146", "A - 40 (C)", true},
	{"map", "Intake manifold pressure", KindPID, "7E0", "010B", "A (kPa)", true},
	{"fuel_trim_st", "Short-term fuel trim, bank 1", KindPID, "7E0", "0106", "100A / 128 - 100 (%)", true},
	{"fuel_trim_lt", "Long-term fuel trim, bank 1", KindPID, "7E0", "0107", "100A / 128 - 100 (%)", true},
	{"timing", "Ignition timing advance", KindPID, "7E0", "010E", "A / 2 - 64 (deg)", true},
	{"maf", "Mass air flow", KindPID, "7E0", "0110", "(256A + B) / 100 (g/s)", true},
	// Odometer fallback for a car whose odometer cannot be read (the Miata): distance since the trouble codes were
	// last cleared. It is NOT the odometer (a code clear resets it), so it has its own name and is never shown as one.
	{"dist_cleared", "Distance since codes cleared", KindPID, "7E0", "0131", "256A + B (km)", true},
}

// Lookup finds a channel by name.
func Lookup(name string) (Channel, bool) {
	for _, c := range Registry {
		if c.Name == name {
			return c, true
		}
	}
	return Channel{}, false
}

// Group is one category: how often (blank for the session category) and which channels.
type Group struct {
	IntervalS float64  `json:"interval_s,omitempty"`
	Channels  []string `json:"channels"`
}

// Plan is the three categories.
type Plan struct {
	Fast    Group `json:"fast"`    // read every interval while the car is awake
	Slow    Group `json:"slow"`    // read every interval while the car is awake
	Session Group `json:"session"` // read at the start of a session; interval_s, when set, re-reads the trouble-code channels that often during a session
}

// Default is the agreed plan: five fast channels every second; the other standard
// channels and the hybrid-ECU candidate blocks every 30 seconds; odometer and
// trouble codes once per session.
func Default() Plan {
	return Plan{
		Fast: Group{IntervalS: 1, Channels: []string{"coolant", "rpm", "speed", "load", "throttle"}},
		Slow: Group{IntervalS: 30, Channels: []string{"ambient", "voltage", "intake_air", "run_time", "coolant_hybrid",
			"hv_2101", "hv_2161", "hv_2162", "hv_2170", "hv_2171", "hv_2174", "hv_2175"}},
		// Trouble codes are re-read hourly during a session (user, 2026-11-12: 15 minutes is too
		// often); the ECU is silent at the end of a session, so an end-of-session read is not possible.
		Session: Group{IntervalS: 3600, Channels: []string{"odometer", "dtc_stored", "dtc_pending", "dtc_permanent"}},
	}
}

// Has reports whether any category of the plan reads the named channel.
func (p Plan) Has(name string) bool {
	for _, g := range []Group{p.Fast, p.Slow, p.Session} {
		for _, c := range g.Channels {
			if c == name {
				return true
			}
		}
	}
	return false
}

// Budget is the plan's steady request rate while the car is awake (requests per
// second), as a share of what the adapter can do. Passive and session channels do
// not count; they are read at session start.
func (p Plan) Budget() (reqPerS, pct float64) {
	if p.Fast.IntervalS > 0 {
		reqPerS += float64(len(p.Fast.Channels)) / p.Fast.IntervalS
	}
	if p.Slow.IntervalS > 0 {
		reqPerS += float64(len(p.Slow.Channels)) / p.Slow.IntervalS
	}
	return reqPerS, 100 * reqPerS / AdapterReqPerS
}

// Verdict describes the budget in words.
func Verdict(pct float64) string {
	switch {
	case pct <= 70:
		return "comfortable"
	case pct <= 90:
		return "tight: expect an occasional late reading"
	default:
		return "over: readings will be skipped to keep up"
	}
}

// Validate checks names, categories and intervals.
func (p Plan) Validate() error {
	var problems []string
	seen := map[string]string{}
	check := func(cat string, g Group, kinds ...string) {
		for _, n := range g.Channels {
			c, ok := Lookup(n)
			if !ok {
				problems = append(problems, fmt.Sprintf("%s: unknown channel %q (known: %s)", cat, n, strings.Join(Names(), ", ")))
				continue
			}
			if prev, dup := seen[n]; dup {
				problems = append(problems, fmt.Sprintf("channel %q is in both %s and %s", n, prev, cat))
			}
			seen[n] = cat
			ok = false
			for _, k := range kinds {
				if c.Kind == k {
					ok = true
				}
			}
			if !ok {
				problems = append(problems, fmt.Sprintf("%s: %q is a %s channel, which cannot be sampled this way", cat, n, c.Kind))
			}
		}
	}
	check("fast", p.Fast, KindPID, KindBlock)
	check("slow", p.Slow, KindPID, KindBlock)
	check("session", p.Session, KindPassive, KindDTC, KindPID, KindBlock)
	if len(p.Fast.Channels) > 0 && p.Fast.IntervalS < MinFastIntervalS {
		problems = append(problems, fmt.Sprintf("fast.interval_s %g is below the minimum %g", p.Fast.IntervalS, MinFastIntervalS))
	}
	if len(p.Slow.Channels) > 0 && p.Slow.IntervalS < MinFastIntervalS {
		problems = append(problems, fmt.Sprintf("slow.interval_s %g is below the minimum %g", p.Slow.IntervalS, MinFastIntervalS))
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	return nil
}

// Names lists the registry's channel names, sorted.
func Names() []string {
	var n []string
	for _, c := range Registry {
		n = append(n, c.Name)
	}
	sort.Strings(n)
	return n
}

// LoadFrom reads the "sampling" section of a config file on top of the defaults.
// A missing file or section gives the defaults. Any problem returns the defaults
// together with an error, so a mistake in the file never silences the recorder.
func LoadFrom(path string) (Plan, error) { return LoadFromBase(path, Default()) }

// LoadFromBase is LoadFrom on top of another plan (a vehicle profile's) instead of the Prius defaults.
func LoadFromBase(path string, def Plan) (Plan, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	var raw struct {
		Sampling *struct {
			Fast, Slow, Session *struct {
				IntervalS *float64 `json:"interval_s"`
				Channels  []string `json:"channels"`
			}
		} `json:"sampling"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return def, fmt.Errorf("%s: %w", path, err)
	}
	if raw.Sampling == nil {
		return def, nil
	}
	merge := func(dst *Group, src *struct {
		IntervalS *float64 `json:"interval_s"`
		Channels  []string `json:"channels"`
	}) {
		if src == nil {
			return
		}
		if src.IntervalS != nil {
			dst.IntervalS = *src.IntervalS
		}
		if src.Channels != nil {
			dst.Channels = src.Channels
		}
	}
	p := def
	merge(&p.Fast, raw.Sampling.Fast)
	merge(&p.Slow, raw.Sampling.Slow)
	merge(&p.Session, raw.Sampling.Session)
	if err := p.Validate(); err != nil {
		return def, fmt.Errorf("%s: %w; using the defaults", path, err)
	}
	return p, nil
}
