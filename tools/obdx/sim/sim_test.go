// sim_test.go: the simulated car gives replies the real parser and decoders accept, and moves through its phases.
package sim

import (
	"strings"
	"testing"
	"time"

	"obdx/decode"
	"obdx/elm"
	"obdx/profile"
	"obdx/sampling"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time        { return c.now }
func (c *clock) Sleep(d time.Duration) { c.now = c.now.Add(d) }

func newCar(codes ...string) (*Car, *clock) {
	clk := &clock{now: time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)}
	return New(Options{Latency: -1, Now: clk.Now, Sleep: clk.Sleep, Codes: codes}), clk
}

// payload sends a channel's request the way the recorder does and returns the reassembled bytes of the reply.
func payload(t *testing.T, c *Car, ch sampling.Channel) []byte {
	t.Helper()
	c.Send("ATSH"+ch.Header, time.Second)
	text, _ := c.Send(ch.Request, time.Second)
	resp := "7E8"
	if ch.Header == "7E2" {
		resp = "7EA"
	}
	b := elm.Assemble(text)[resp]
	if len(b) == 0 {
		t.Fatalf("%s: no reply from %s in %q", ch.Name, resp, text)
	}
	p := make([]byte, len(b))
	for i, x := range b {
		p[i] = byte(x)
	}
	return p
}

func TestEveryRequestedChannelDecodesWhenAwake(t *testing.T) {
	c, clk := newCar()
	clk.now = clk.now.Add(c.o.Asleep + c.o.Wake + 90*time.Second) // well into the drive
	for _, ch := range sampling.Registry {
		if ch.Kind != sampling.KindPID && ch.Kind != sampling.KindDTC {
			continue
		}
		p := payload(t, c, ch)
		d, ok := decode.For(ch.Name)
		if !ok {
			t.Fatalf("%s has no decoder", ch.Name)
		}
		if _, err := d.Fn(p); err != nil {
			t.Errorf("%s: % X does not decode: %v", ch.Name, p, err)
		}
	}
	for _, ch := range sampling.Registry {
		if ch.Kind != sampling.KindDerived {
			continue
		}
		src, _ := decode.Source(ch.Name)
		sc, _ := sampling.Lookup(src)
		p := payload(t, c, sc)
		d, _ := decode.For(ch.Name)
		r, err := d.Fn(p)
		if err != nil {
			t.Errorf("%s from %s: % X: %v", ch.Name, src, p, err)
		} else if r.Value < -10 || r.Value > 120 {
			t.Errorf("%s = %.1f C is not a plausible temperature", ch.Name, r.Value)
		}
	}
}

func TestPhases(t *testing.T) {
	c, clk := newCar()
	if got, _ := c.Listen(time.Second); got != "" {
		t.Errorf("asleep: bus not silent: %q", got)
	}
	if v, _ := c.Send("ATRV", time.Second); v != "12.7V" {
		t.Errorf("asleep volts = %q", v)
	}
	clk.now = clk.now.Add(c.o.Asleep) // into the wake-up burst
	if got, _ := c.Listen(time.Second); !strings.Contains(got, "611 ") {
		t.Errorf("waking: no bus traffic: %q", got)
	}
	if v, _ := c.Send("ATRV", time.Second); v != "12.2V" {
		t.Errorf("waking volts = %q, want 12.2V (at or below the recorder's 12.25 threshold)", v)
	}
	if r, _ := c.Send("0105", time.Second); r != "NO DATA" {
		t.Errorf("waking: engine ECU answered %q", r)
	}
	clk.now = clk.now.Add(c.o.Wake)
	if r, _ := c.Send("0105", time.Second); !strings.HasPrefix(r, "7E8 03 41 05") {
		t.Errorf("awake: coolant reply %q", r)
	}
	clk.now = clk.now.Add(c.o.Awake) // the cycle starts over
	if got, _ := c.Listen(time.Second); got != "" {
		t.Errorf("next cycle: bus not silent: %q", got)
	}
}

func TestCoolantWarmsUp(t *testing.T) {
	c, clk := newCar()
	clk.now = clk.now.Add(c.o.Asleep + c.o.Wake)
	cool := func() float64 {
		p := payload(t, c, mustChannel("coolant"))
		r, _ := mustDecoder("coolant").Fn(p)
		return r.Value
	}
	first := cool()
	clk.now = clk.now.Add(3 * time.Minute)
	later := cool()
	if first > c.o.Ambient+2 || later < 60 || later > 88 {
		t.Errorf("coolant %.1f C at wake, %.1f C after 3 minutes", first, later)
	}
}

func TestOdometerOnlyFilteredFrame(t *testing.T) {
	c, clk := newCar()
	clk.now = clk.now.Add(c.o.Asleep + c.o.Wake)
	c.Send("ATCRA611", time.Second)
	text, _ := c.Listen(time.Second)
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) != 9 || f[0] != "611" {
			t.Fatalf("filtered listen returned %q", l)
		}
		b := make([]byte, 8)
		for i, h := range f[1:] {
			if len(h) != 2 { // the recorder rejects any byte that is not exactly two hex digits
				t.Fatalf("byte %d is %q, want two hex digits (frame %q)", i, h, l)
			}
			b[i] = byte(mustHex(h))
		}
		r, err := mustDecoder("odometer").Fn(b)
		if err != nil || int(r.Value) != 61234 {
			t.Errorf("odometer = %v, %v; want 61234", r.Value, err)
		}
	}
	c.Send("ATAR", time.Second)
	if text, _ = c.Listen(time.Second); !strings.Contains(text, "7E8") {
		t.Errorf("unfiltered listen should show other traffic: %q", text)
	}
}

func TestStoredCodeDecodes(t *testing.T) {
	c, clk := newCar("P0133")
	clk.now = clk.now.Add(c.o.Asleep + c.o.Wake)
	p := payload(t, c, mustChannel("dtc_stored"))
	r, err := mustDecoder("dtc_stored").Fn(p)
	if err != nil || r.Value != 1 || r.Text != "P0133" {
		t.Errorf("dtc_stored = %+v, %v; want one code P0133 (payload % X)", r, err, p)
	}
}

func mustChannel(name string) sampling.Channel {
	ch, ok := sampling.Lookup(name)
	if !ok {
		panic(name)
	}
	return ch
}

func mustDecoder(name string) decode.Decoder {
	d, ok := decode.For(name)
	if !ok {
		panic(name)
	}
	return d
}

func TestGasCarAnswersTheMiataPlanAndNothingHybrid(t *testing.T) {
	c, clk := newCar()
	c.o.Gas = true
	clk.now = clk.now.Add(c.o.Asleep + c.o.Wake + 120*time.Second) // a hybrid's engine would be off at times; this one never is
	p, _ := profile.Get("mazda-nc")
	plan := p.Plan()
	for _, g := range []sampling.Group{plan.Fast, plan.Slow, plan.Session} {
		for _, n := range g.Channels {
			ch, _ := sampling.Lookup(n)
			if ch.Kind != sampling.KindPID && ch.Kind != sampling.KindDTC {
				t.Errorf("%s: a %s channel in a gas plan", n, ch.Kind)
				continue
			}
			pl := payload(t, c, ch)
			d, _ := decode.For(n)
			if _, err := d.Fn(pl); err != nil {
				t.Errorf("%s: % X: %v", n, pl, err)
			}
		}
	}
	rpm, _ := sampling.Lookup("rpm")
	r, _ := decode.For("rpm")
	if res, _ := r.Fn(payload(t, c, rpm)); res.Value < 500 {
		t.Errorf("gas engine rpm = %v, want it running", res.Value)
	}
	c.Send("ATSH7E2", time.Second)
	if got, _ := c.Send("0105", time.Second); got != "NO DATA" {
		t.Errorf("7E2 answered on a gas car: %q", got)
	}
	c.Send("ATCRA611", time.Second)
	if got, _ := c.Listen(time.Second); strings.Contains(got, "611") {
		t.Errorf("gas car sent an odometer frame: %q", got)
	}
}
