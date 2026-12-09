// Package coldstart finds engine starts in the recorder's readings and labels
// each one by the protocol in COLDSTART.md: cold, cool, restart, missed or
// unclear. It only reads stored readings (never the car) and every threshold
// is a provisional value in Params, not a Toyota figure.
//
// How it works: run_time resets at each new ready cycle, so it splits the
// readings into drives. The first engine start of a drive is cold or cool
// (coolant against ambient); later starts in the same drive are restarts. A
// drive whose first run_time reading is already large was joined mid-drive by
// the recorder, so its start is reported as missed, never as cold.
package coldstart

import (
	"sort"
	"time"

	"obdx/store"
)

// Kind labels one engine start.
type Kind string

const (
	Cold    Kind = "cold"    // first start of a drive, coolant within ColdDeltaC of ambient
	Cool    Kind = "cool"    // first start of a drive, warmer than that (cutoff to a warm start is still open)
	Restart Kind = "restart" // the engine restarted inside a drive
	Missed  Kind = "missed"  // the recorder joined this drive after it began; the start was not seen
	Unclear Kind = "unclear" // the start was seen but coolant or ambient is missing near it
)

// Params are the protocol's numbers. All are provisional (COLDSTART.md).
type Params struct {
	ColdDeltaC    float64       // cold when coolant - ambient <= this (8 C = 14 F, same as startup.go)
	JoinedSlack   time.Duration // run_time this far beyond expectation means the recorder joined mid-drive
	CoolantMaxAge time.Duration // coolant reading must be this close to the start
	AmbientMaxAge time.Duration // ambient reading must be this close to the start
	RpmMaxGap     time.Duration // a gap longer than this between rpm samples hides whether the engine stopped
}

// Default returns the draft-1 values.
func Default() Params {
	return Params{
		ColdDeltaC:    8,
		JoinedSlack:   60 * time.Second,
		CoolantMaxAge: 2 * time.Second,
		AmbientMaxAge: 120 * time.Second,
		RpmMaxGap:     5 * time.Second,
	}
}

// Input is the stored readings the protocol needs, oldest first.
type Input struct {
	Rpm, Coolant, Ambient, RunTime []store.Reading
}

// Start is one labelled engine start.
type Start struct {
	At          time.Time
	Kind        Kind
	CoolantC    float64 // valid when HaveCoolant
	AmbientC    float64 // valid when HaveAmbient
	HaveCoolant bool
	HaveAmbient bool
	DriveBegan  time.Time // estimated from run_time; zero when no run_time was available
	Reason      string    // one plain sentence saying why this label was chosen
}

// Load reads the series the protocol needs from since onward.
func Load(r *store.Reader, since time.Time) (Input, error) {
	var in Input
	var err error
	for _, f := range []struct {
		name string
		dst  *[]store.Reading
	}{{"rpm", &in.Rpm}, {"coolant", &in.Coolant}, {"ambient", &in.Ambient}, {"run_time", &in.RunTime}} {
		if *f.dst, err = r.Series(f.name, since); err != nil {
			return Input{}, err
		}
	}
	if len(in.Ambient) == 0 { // a gas car has no hybrid ECU: its ambient reading is the engine ECU's
		if in.Ambient, err = r.Series("ambient_ecu", since); err != nil {
			return Input{}, err
		}
	}
	return in, nil
}

type drive struct {
	first  time.Time // first run_time sample of the drive
	began  time.Time // first - run_time at that sample
	caught bool      // the recorder saw the drive begin
}

// drives splits run_time into drives. Two consecutive samples belong to the same
// drive when the second is about where the first would have counted to.
func drives(rt []store.Reading, slack time.Duration) []drive {
	var out []drive
	for i, s := range rt {
		same := false
		if i > 0 {
			p := rt[i-1]
			expect := p.Value + s.Time.Sub(p.Time).Seconds()
			d := s.Value - expect
			if d < 0 {
				d = -d
			}
			same = d <= slack.Seconds()
		}
		if same {
			continue
		}
		out = append(out, drive{
			first:  s.Time,
			began:  s.Time.Add(-time.Duration(s.Value * float64(time.Second))),
			caught: s.Value <= slack.Seconds(),
		})
	}
	return out
}

// nearest returns the reading closest in time to t, if one lies within max.
func nearest(s []store.Reading, t time.Time, max time.Duration) (store.Reading, bool) {
	i := sort.Search(len(s), func(i int) bool { return !s[i].Time.Before(t) })
	var best store.Reading
	found := false
	for _, j := range []int{i - 1, i} {
		if j < 0 || j >= len(s) {
			continue
		}
		d := s[j].Time.Sub(t)
		if d < 0 {
			d = -d
		}
		if d <= max && (!found || d < best.Time.Sub(t).Abs()) {
			best, found = s[j], true
		}
	}
	return best, found
}

// Detect returns every engine start in the input, oldest first, plus one
// "missed" entry for each drive the recorder joined late.
func Detect(in Input, p Params) []Start {
	dr := drives(in.RunTime, p.JoinedSlack)
	var out []Start

	// Missed drives are reported once, at the first run_time sample.
	for _, d := range dr {
		if !d.caught {
			out = append(out, Start{At: d.first, Kind: Missed, DriveBegan: d.began,
				Reason: "the recorder joined this drive after it began (run_time was already large), so the start was not seen"})
		}
	}

	// Engine-on edges: rpm above 0 right after a reading of 0 with no data gap.
	driveOf := func(t time.Time) int { // index of the drive whose span holds t, or -1
		idx := -1
		for i, d := range dr {
			if !t.Before(d.began.Add(-p.JoinedSlack)) {
				idx = i
			}
		}
		return idx
	}
	seenFirst := map[int]bool{}
	for i := 1; i < len(in.Rpm); i++ {
		prev, cur := in.Rpm[i-1], in.Rpm[i]
		if !(cur.Value > 0 && prev.Value <= 0 && cur.Time.Sub(prev.Time) <= p.RpmMaxGap) {
			continue
		}
		st := Start{At: cur.Time}
		di := driveOf(cur.Time)
		if di >= 0 {
			st.DriveBegan = dr[di].began
		}
		switch {
		case di < 0:
			st.Kind, st.Reason = Unclear, "no run_time reading near this start, so the drive cannot be identified"
		case seenFirst[di] || !dr[di].caught:
			st.Kind, st.Reason = Restart, "the engine restarted inside a drive"
		default:
			seenFirst[di] = true
			co, okC := nearest(in.Coolant, cur.Time, p.CoolantMaxAge)
			am, okA := nearest(in.Ambient, cur.Time, p.AmbientMaxAge)
			st.HaveCoolant, st.HaveAmbient = okC, okA
			st.CoolantC, st.AmbientC = co.Value, am.Value
			switch {
			case !okC || !okA:
				st.Kind, st.Reason = Unclear, "first start of the drive, but coolant or ambient is missing near it"
			case co.Value-am.Value <= p.ColdDeltaC:
				st.Kind, st.Reason = Cold, "first start of the drive with coolant within the cold limit of ambient"
			default:
				st.Kind, st.Reason = Cool, "first start of the drive, coolant above the cold limit"
			}
		}
		out = append(out, st)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}
