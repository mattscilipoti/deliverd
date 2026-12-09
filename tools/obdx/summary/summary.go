// Package summary turns one recorded session (an engine-ECU-awake period) into one small row of
// totals: how long, how far, how hot, how many engine starts, whether trouble codes appeared.
// It reads only the stored decoded readings, so it never touches the adapter, and the same
// numbers can be rebuilt later for any session still in the database. The recorder writes one at
// each session end; these rows are what will replace the cron snapshot and the wake service.
package summary

import (
	"sort"
	"strings"
	"time"

	"obdx/store"
)

// Source is where the readings come from; store.Reader satisfies it.
type Source interface {
	Series(name string, since time.Time) ([]store.Reading, error)
	Details(name string, since time.Time) ([]store.Detail, error)
}

// Summary is one session. Temperatures are C, speed km/h, distance miles (the units the car and
// the stored channels use). A pointer is nil when the session has no reading of that channel,
// so "not measured" is never confused with zero.
type Summary struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	DurS  int       `json:"duration_s"`

	OdoStartMi *float64 `json:"odometer_start_mi,omitempty"`
	OdoEndMi   *float64 `json:"odometer_end_mi,omitempty"`
	Miles      *float64 `json:"miles,omitempty"` // OdoEnd - OdoStart; nil unless two odometer reads fall in the session

	// Distance without an odometer, for any car whose odometer cannot be read. Each field names its source, and
	// neither is the odometer: MilesFromSpeed is the speed channel integrated over time (an estimate, low by
	// whatever the gaps hid; SpeedCoveredS says how many seconds it counted), DistClearedDeltaKm is the change
	// in "distance since codes cleared" (PID 0131) inside the session, nil if the codes were cleared during it.
	MilesFromSpeed     *float64 `json:"miles_from_speed,omitempty"`
	SpeedCoveredS      int      `json:"speed_covered_s,omitempty"`
	DistClearedDeltaKm *float64 `json:"dist_cleared_delta_km,omitempty"`

	CoolantFirstC  *float64 `json:"coolant_first_c,omitempty"`
	CoolantMaxC    *float64 `json:"coolant_max_c,omitempty"`
	CoolantEndC    *float64 `json:"coolant_end_c,omitempty"`
	AmbientC       *float64 `json:"ambient_c,omitempty"` // first reading of the session
	InvMG1MaxC     *float64 `json:"inv_mg1_max_c,omitempty"`
	InvMG2MaxC     *float64 `json:"inv_mg2_max_c,omitempty"`
	InvCoolantMaxC *float64 `json:"inv_coolant_max_c,omitempty"`

	CoolantHybridMaxC *float64 `json:"coolant_hybrid_max_c,omitempty"` // hybrid-ECU coolant (7EA), a cross-check of coolant
	CoolantHybridEndC *float64 `json:"coolant_hybrid_end_c,omitempty"`
	WarmS             int      `json:"warm_s"`                     // seconds with engine coolant at or above 70 C (a 1 s series: one row, one second)
	RunTimeFirstS     *float64 `json:"run_time_first_s,omitempty"` // engine run time at the first and last reading; a first value far above 0 means the recorder joined a drive in progress
	RunTimeEndS       *float64 `json:"run_time_end_s,omitempty"`
	LoadMaxPct        *float64 `json:"load_max_pct,omitempty"`
	LoadAvgPct        *float64 `json:"load_avg_pct,omitempty"`

	RPMMax      *float64 `json:"rpm_max,omitempty"`
	SpeedMaxKmh *float64 `json:"speed_max_kmh,omitempty"`
	VoltageMinV *float64 `json:"voltage_min_v,omitempty"`

	EngineStarts int `json:"engine_starts"` // rpm going from 0 to above 0 inside the session. Right for the Prius and for a gas car without stop-start (the Miata): a stall and restart count as two. A stop-start car (the Encore, unverified) would count every restart too; that needs its own rule once captured
	// JoinedRunning is true when the engine was already running at the session's first rpm
	// reading: the recorder joined mid-drive and saw no start, so EngineStarts undercounts.
	JoinedRunning bool `json:"joined_running"`

	DTCStoredMax  int `json:"dtc_stored_max"`  // most stored codes seen at any check
	DTCPendingMax int `json:"dtc_pending_max"` // most pending codes seen at any check

	// The codes at the session's last check: null when the session never checked, [] when it checked
	// and found none, else the codes (P0300 and so on).
	DTCStored    []string `json:"dtc_stored"`
	DTCPending   []string `json:"dtc_pending"`
	DTCPermanent []string `json:"dtc_permanent"`
	// DTCStoredChanged compares the stored codes with the previous session's: true when they differ,
	// nil when either session has no check to compare.
	DTCStoredChanged *bool `json:"dtc_stored_changed,omitempty"`

	CoolantRows int `json:"coolant_rows"` // fast samples taken; with DurS this tells how complete the record is
}

// Compute builds the summary of [start, end] from src. A session needs both ends; an open
// session should be summarised with end set to its newest reading.
func Compute(src Source, start, end time.Time) (Summary, error) {
	s := Summary{Start: start.UTC(), End: end.UTC()}
	if end.After(start) {
		s.DurS = int(end.Sub(start).Round(time.Second) / time.Second)
	}
	get := func(name string) ([]store.Reading, error) {
		all, err := src.Series(name, start)
		if err != nil {
			return nil, err
		}
		var in []store.Reading
		for _, r := range all {
			if !r.Time.After(end) {
				in = append(in, r)
			}
		}
		return in, nil
	}
	first := func(rs []store.Reading) *float64 {
		if len(rs) == 0 {
			return nil
		}
		v := rs[0].Value
		return &v
	}
	last := func(rs []store.Reading) *float64 {
		if len(rs) == 0 {
			return nil
		}
		v := rs[len(rs)-1].Value
		return &v
	}
	max := func(rs []store.Reading) *float64 {
		if len(rs) == 0 {
			return nil
		}
		v := rs[0].Value
		for _, r := range rs {
			if r.Value > v {
				v = r.Value
			}
		}
		return &v
	}
	min := func(rs []store.Reading) *float64 {
		if len(rs) == 0 {
			return nil
		}
		v := rs[0].Value
		for _, r := range rs {
			if r.Value < v {
				v = r.Value
			}
		}
		return &v
	}
	series := map[string][]store.Reading{}
	for _, n := range []string{"coolant_hybrid", "run_time", "load", "dtc_permanent", "odometer", "coolant", "ambient", "ambient_ecu", "mg1_inv_max", "mg2_inv_max", "inv_coolant", "rpm", "speed", "voltage", "dtc_stored", "dtc_pending", "dist_cleared"} {
		rs, err := get(n)
		if err != nil {
			return Summary{}, err
		}
		series[n] = rs
	}
	s.OdoStartMi, s.OdoEndMi = first(series["odometer"]), last(series["odometer"])
	if len(series["odometer"]) >= 2 {
		m := *s.OdoEndMi - *s.OdoStartMi
		s.Miles = &m
	}
	if sp := series["speed"]; len(sp) >= 2 {
		km, covered := integrateKm(sp)
		mi := km / 1.609344
		s.MilesFromSpeed, s.SpeedCoveredS = &mi, covered
	}
	if d := series["dist_cleared"]; len(d) >= 2 {
		if delta := d[len(d)-1].Value - d[0].Value; delta >= 0 { // a drop means the codes were cleared mid-session
			s.DistClearedDeltaKm = &delta
		}
	}
	s.CoolantFirstC, s.CoolantMaxC, s.CoolantEndC = first(series["coolant"]), max(series["coolant"]), last(series["coolant"])
	s.CoolantRows = len(series["coolant"])
	// Ambient: the Prius reads it from the hybrid ECU ("ambient"); a gas car has one engine ECU and reads it from there.
	if len(series["ambient"]) > 0 {
		s.AmbientC = first(series["ambient"])
	} else {
		s.AmbientC = first(series["ambient_ecu"])
	}
	s.InvMG1MaxC, s.InvMG2MaxC, s.InvCoolantMaxC = max(series["mg1_inv_max"]), max(series["mg2_inv_max"]), max(series["inv_coolant"])
	s.RPMMax, s.SpeedMaxKmh, s.VoltageMinV = max(series["rpm"]), max(series["speed"]), min(series["voltage"])
	rpm := series["rpm"]
	for i, r := range rpm {
		if i == 0 {
			s.JoinedRunning = r.Value > 0
			continue
		}
		if rpm[i-1].Value == 0 && r.Value > 0 {
			s.EngineStarts++
		}
	}
	s.CoolantHybridMaxC, s.CoolantHybridEndC = max(series["coolant_hybrid"]), last(series["coolant_hybrid"])
	s.RunTimeFirstS, s.RunTimeEndS = first(series["run_time"]), last(series["run_time"])
	s.LoadMaxPct = max(series["load"])
	if ld := series["load"]; len(ld) > 0 {
		sum := 0.0
		for _, r := range ld {
			sum += r.Value
		}
		avg := sum / float64(len(ld))
		s.LoadAvgPct = &avg
	}
	for _, r := range series["coolant"] {
		if r.Value >= 70 {
			s.WarmS++
		}
	}
	var derr error
	if s.DTCStored, derr = codesAtLastCheck(src, "dtc_stored", start, end, series["dtc_stored"]); derr != nil {
		return Summary{}, derr
	}
	if s.DTCPending, derr = codesAtLastCheck(src, "dtc_pending", start, end, series["dtc_pending"]); derr != nil {
		return Summary{}, derr
	}
	if s.DTCPermanent, derr = codesAtLastCheck(src, "dtc_permanent", start, end, series["dtc_permanent"]); derr != nil {
		return Summary{}, derr
	}
	if m := max(series["dtc_stored"]); m != nil {
		s.DTCStoredMax = int(*m)
	}
	if m := max(series["dtc_pending"]); m != nil {
		s.DTCPendingMax = int(*m)
	}
	return s, nil
}

// codesAtLastCheck is the trouble codes found by the session's last check of one code channel.
// The count series says when each check happened and how many codes it found; the codes themselves
// are stored as detail text, only for a check that found some.
func codesAtLastCheck(src Source, name string, start, end time.Time, counts []store.Reading) ([]string, error) {
	if len(counts) == 0 {
		return nil, nil // never checked
	}
	lastCheck := counts[len(counts)-1]
	if lastCheck.Value == 0 {
		return []string{}, nil
	}
	ds, err := src.Details(name, start)
	if err != nil {
		return nil, err
	}
	for _, d := range ds {
		if d.Time.Equal(lastCheck.Time) && !d.Time.After(end) {
			return strings.Fields(d.Text), nil
		}
	}
	return nil, nil // the count says there were codes but their text is missing: unknown, not clean
}

// MarkChange sets cur.DTCStoredChanged by comparing its stored codes with the previous session's.
func MarkChange(cur *Summary, prev *Summary) {
	if cur == nil || prev == nil || cur.DTCStored == nil || prev.DTCStored == nil {
		return
	}
	a, b := append([]string(nil), cur.DTCStored...), append([]string(nil), prev.DTCStored...)
	sort.Strings(a)
	sort.Strings(b)
	changed := strings.Join(a, " ") != strings.Join(b, " ")
	cur.DTCStoredChanged = &changed
}

// maxSpeedGap is the longest gap between two speed readings that is counted: the fast channels read every
// second, so a longer gap is a stall or a pause, and counting it at the last speed would invent distance.
const maxSpeedGap = 5 * time.Second

// MilesFromReadings is the distance in miles that speed readings (km/h) add up to over time, and the seconds that counted: the
// same integral as Summary.MilesFromSpeed, for a caller that has the readings and no session.
func MilesFromReadings(rs []store.Reading) (miles float64, coveredS int) {
	km, covered := integrateKm(rs)
	return km / 1.609344, covered
}

// integrateKm adds up speed (km/h) times the time to the next reading, skipping gaps over maxSpeedGap, and
// returns the distance in km and the seconds it counted. On 2026-12-02 this gave 4.85 mi against +5 on the
// Miata's dash (OBD-NOTES.md 11.1).
func integrateKm(rs []store.Reading) (km float64, coveredS int) {
	var covered time.Duration
	for i := 0; i+1 < len(rs); i++ {
		dt := rs[i+1].Time.Sub(rs[i].Time)
		if dt <= 0 || dt > maxSpeedGap {
			continue
		}
		km += rs[i].Value * dt.Hours()
		covered += dt
	}
	return km, int(covered.Round(time.Second) / time.Second)
}
