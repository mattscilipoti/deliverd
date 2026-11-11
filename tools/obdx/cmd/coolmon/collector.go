// collector.go: the poller. It asks the adapter for each channel when that
// channel is due (target interval from the plan), timestamps the reply when it
// arrives, hands it to the Monitor, and reconnects after a Bluetooth drop. While
// the engine alert is above Normal it polls coolant temperature first and at
// least once a second ("prioritize engine coolant when abnormal").
package main

import (
	"strings"
	"time"
)

type Poller struct {
	M         *Monitor
	T         Transport
	Chans     []Chan
	Reconnect func() (Transport, error)
	stop      chan struct{}
	done      chan struct{}
}

func NewPoller(m *Monitor, t Transport, chans []Chan, re func() (Transport, error)) *Poller {
	return &Poller{M: m, T: t, Chans: chans, Reconnect: re, stop: make(chan struct{}), done: make(chan struct{})}
}

func (p *Poller) Stop() { close(p.stop); <-p.done }

// plausible rejects values no real sensor would report, so they count as invalid.
func plausible(name string, v float64) bool {
	switch name {
	case "ect", "iat", "ambient":
		return v >= -40 && v <= 150
	case "rpm":
		return v >= 0 && v <= 8000
	case "speed":
		return v >= 0 && v <= 250
	case "load":
		return v >= 0 && v <= 100.5
	}
	return v >= -40 && v <= 250
}

func (p *Poller) Run() {
	defer close(p.done)
	last := map[string]time.Time{}
	errs := 0
	for {
		select {
		case <-p.stop:
			return
		default:
		}
		now := p.M.Clock.Now()
		if !p.T.Connected() || errs >= 4 {
			p.M.SetConnected(false)
			p.T.Close()
			if p.Reconnect == nil {
				p.M.Clock.Sleep(time.Second)
				continue
			}
			t, err := p.Reconnect()
			if err != nil {
				p.M.Note("reconnect failed: " + err.Error())
				select {
				case <-p.stop:
					return
				case <-time.After(5 * time.Second):
				}
				continue
			}
			p.T, errs = t, 0
			p.M.SetConnected(true)
			continue
		}
		abnormal := p.M.AbnormalEngine()
		var pick *Chan
		best := 1.0
		for i := range p.Chans {
			c := &p.Chans[i]
			p.M.mu.Lock()
			skip := p.M.Comm[c.Name].Unsupported
			p.M.mu.Unlock()
			if skip {
				continue
			}
			tgt := c.Target
			w := 1.0
			if c.Name == "ect" && abnormal {
				tgt, w = min(tgt, time.Second), 2
			}
			r := float64(now.Sub(last[c.Name])) / float64(tgt) * w
			if last[c.Name].IsZero() {
				r = 1e6 - float64(i)
			}
			if r >= best {
				best, pick = r, c
			}
		}
		if pick == nil {
			p.M.Tick()
			p.M.Clock.Sleep(20 * time.Millisecond)
			continue
		}
		last[pick.Name] = now
		text, err := p.T.Query(pick.Header, pick.Cmd, 2*time.Second)
		at := p.M.Clock.Now() // the reading's time is when the reply arrived
		if err != nil {
			errs++
			p.M.Fail(pick.Name, at, err.Error(), false)
			continue
		}
		data, perr := Positive(text, pick.Svc, pick.PID)
		if perr != nil {
			neg := strings.Contains(perr.Error(), "negative") || perr == ErrNoData || strings.Contains(perr.Error(), "no data")
			p.M.Fail(pick.Name, at, perr.Error(), neg)
			continue
		}
		errs = 0
		v, ok := readVal(data, pick.Off, pick.N, pick.Scale, pick.Add)
		if !ok || !plausible(pick.Name, v) {
			p.M.Fail(pick.Name, at, "implausible or short reply", false)
			continue
		}
		p.M.Ingest(pick.Name, at, v)
	}
}

// ReadDTCs reads stored (03), pending (07) and permanent (0A) codes from the
// engine and hybrid ECUs. It only reads; clearing codes is never done here.
func ReadDTCs(t Transport) []string {
	set := map[string]bool{}
	for _, hdr := range []string{"7E0", "7E2"} {
		for _, q := range []struct {
			cmd  string
			resp int
		}{{"03", 0x43}, {"07", 0x47}, {"0A", 0x4A}} {
			text, err := t.Query(hdr, q.cmd, 3*time.Second)
			if err != nil {
				continue
			}
			codes, _ := ParseDTCs(text, q.resp)
			for _, c := range codes {
				set[c] = true
			}
		}
	}
	out := []string{}
	for c := range set {
		out = append(out, c)
	}
	return out
}

// ReadOdometer reads miles from broadcast CAN ID 611 (bytes 5-7, big-endian),
// the method found in OBD-NOTES.md section 4. Returns 0 if not seen.
func ReadOdometer(t Transport) int {
	text, err := t.Listen("611", 4*time.Second)
	if err != nil {
		return 0
	}
	miles := 0
	for _, p := range framesAll(text) {
		if len(p) == 8 {
			miles = int(p[5])<<16 | int(p[6])<<8 | int(p[7])
		}
	}
	return miles
}

// framesAll returns the raw 8-byte data of every "611 .." monitor line.
func framesAll(text string) [][]byte {
	var out [][]byte
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n") {
		f := strings.Fields(l)
		if len(f) != 9 || f[0] != "611" {
			continue
		}
		var b []byte
		for _, x := range f[1:] {
			var n int
			if _, err := sscanHex(x, &n); err != nil {
				b = nil
				break
			}
			b = append(b, byte(n))
		}
		if b != nil {
			out = append(out, b)
		}
	}
	return out
}
