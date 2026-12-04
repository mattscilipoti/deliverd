// odometer.go: the newest odometer the app knows for one car's database, and how far to trust it. The phone shows it so the person
// can tell a number read from the car from one they typed in, and from an estimate.
//
// Two sources, newest wins: a reading from the car (channel "odometer", Prius only so far) and a reading the person typed in (a
// marker "odometer typed: N mi", see Engine.SetOdometer). Driving since that reading is added from the speed channel integrated
// over time (summary.MilesFromSpeed), which makes the figure an estimate: it counts only what was recorded, so it runs low if the
// car was driven with the recorder off or the bus quiet.
package mobile

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"obdx/store"
	"obdx/summary"
)

// OdometerInfo reads the database folder dir (read only) and returns JSON:
//
//	kind        "read" (from the car), "typed" (by the person) or "none"; the newest of the two is the base
//	base_mi     the base reading, base_ms when it was taken (epoch ms)
//	read_mi, read_ms, typed_mi, typed_ms   each source's newest value, present when there is one
//	driven_mi   miles driven since the base, from the speed readings; covered_s the seconds of speed that counted
//	estimate_mi base_mi + driven_mi
//	approx      true when driving since the base makes estimate_mi an estimate rather than the reading itself
//
// A folder with no database, or none of either source, gives kind "none".
func OdometerInfo(dir string) string {
	out := map[string]any{"kind": "none"}
	now := time.Now()
	rd, err := store.OpenReader(dir, now)
	if err != nil { // a new month with nothing recorded yet: the previous month's file
		rd, err = store.OpenReader(dir, now.AddDate(0, -1, 0))
	}
	if err != nil {
		b, _ := json.Marshal(out)
		return string(b)
	}
	defer rd.Close()
	since := now.AddDate(0, -2, 0)
	var readMi float64
	var readAt, typedAt time.Time
	if rs, err := rd.Series("odometer", since); err == nil && len(rs) > 0 {
		last := rs[len(rs)-1]
		readMi, readAt = last.Value, last.Time
		out["read_mi"], out["read_ms"] = readMi, readAt.UnixMilli()
	}
	var typedMi float64
	if ms, err := rd.RecentMarkers(2000); err == nil { // newest first
		for _, m := range ms {
			if mi, ok := parseTyped(m.Detail); ok && m.Kind == "mark" {
				typedMi, typedAt = mi, m.At
				out["typed_mi"], out["typed_ms"] = typedMi, typedAt.UnixMilli()
				break
			}
		}
	}
	baseMi, baseAt := readMi, readAt
	switch {
	case !readAt.IsZero() && (typedAt.IsZero() || readAt.After(typedAt)):
		out["kind"] = "read"
	case !typedAt.IsZero():
		out["kind"], baseMi, baseAt = "typed", typedMi, typedAt
	default:
		b, _ := json.Marshal(out)
		return string(b)
	}
	out["base_mi"], out["base_ms"] = baseMi, baseAt.UnixMilli()
	driven, covered := 0.0, 0
	if sp, err := rd.Series("speed", baseAt); err == nil && len(sp) > 1 {
		driven, covered = summary.MilesFromReadings(sp)
	}
	out["driven_mi"], out["covered_s"], out["estimate_mi"] = driven, covered, baseMi+driven
	out["approx"] = driven >= 0.5 // under half a mile the whole-mile reading is as good as exact
	b, _ := json.Marshal(out)
	return string(b)
}

// parseTyped reads "odometer typed: 26871 mi" (OdometerTypedPrefix); the number is miles.
func parseTyped(label string) (float64, bool) {
	rest, ok := strings.CutPrefix(label, OdometerTypedPrefix)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "mi")), 64)
	return n, err == nil
}
