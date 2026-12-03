// Package sim is a simulated Prius v behind an ELM327 adapter, for running the recorder without a car:
// on the phone (the "Simulate car" switch of the logger app, so a debug run never touches the real
// adapter), and in tests. It speaks the same text the real adapter does (ATZ, ATSH, ATRV, ATMA, mode 01,
// 03/07/0A and 21xx replies with headers on), in the formats the decoders accept (../decode).
//
// The car repeats a cycle: asleep (the bus is silent, the adapter reads 12.7 V), a short wake-up burst
// (the bus is busy, the adapter reads 12.2 V, the engine ECU does not answer yet), then a drive with the
// ECU awake: coolant warms from ambient toward 88 C, speed and rpm vary, the engine switches on and off like
// a hybrid's, the inverter temperatures rise. Everything is a function of the time since the cycle began, so a
// test with a fake clock gets the same car as a person watching a phone. The values are invented: nothing here
// is a measurement of the real car (see ../OBD-NOTES.md for those).
package sim

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

// Options sets the cycle. Zero values take the defaults.
type Options struct {
	Asleep  time.Duration    // bus silent (default 20 s)
	Wake    time.Duration    // bus busy, engine ECU not answering (default 4 s)
	Awake   time.Duration    // engine ECU answering (default 4 min)
	Latency time.Duration    // time one request takes (default 60 ms, as measured on the real adapter); negative: none
	Ambient float64          // degrees C (default 10)
	Odo     int              // odometer, miles (default 61234)
	Codes   []string         // stored trouble codes, such as "P0133" (default none)
	Gas     bool             // a gas car (Miata, Encore): the engine runs the whole drive, there is no hybrid ECU (7E2 and the 21xx blocks get no reply) and no odometer frame on the bus
	Now     func() time.Time // default time.Now
	Sleep   func(time.Duration)
}

// Car is the simulated adapter plus car. It is safe for one caller at a time, like the real adapter.
type Car struct {
	o      Options
	mu     sync.Mutex
	t0     time.Time
	header string
	filter string // receive filter set by ATCRA, "" for none
}

// New starts a car whose cycle begins now.
func New(o Options) *Car {
	if o.Asleep == 0 {
		o.Asleep = 20 * time.Second
	}
	if o.Wake == 0 {
		o.Wake = 4 * time.Second
	}
	if o.Awake == 0 {
		o.Awake = 4 * time.Minute
	}
	if o.Latency == 0 {
		o.Latency = 60 * time.Millisecond
	}
	if o.Ambient == 0 {
		o.Ambient = 10
	}
	if o.Odo == 0 {
		o.Odo = 61234
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Sleep == nil {
		o.Sleep = time.Sleep
	}
	return &Car{o: o, t0: o.Now()}
}

type phase int

const (
	asleep phase = iota
	waking
	awake
)

// at returns the phase and the time since the ECU woke (zero before).
func (c *Car) at() (phase, float64) {
	cycle := c.o.Asleep + c.o.Wake + c.o.Awake
	e := c.o.Now().Sub(c.t0) % cycle
	switch {
	case e < c.o.Asleep:
		return asleep, 0
	case e < c.o.Asleep+c.o.Wake:
		return waking, 0
	}
	return awake, (e - c.o.Asleep - c.o.Wake).Seconds()
}

func (c *Car) wait(d time.Duration) {
	if d > 0 {
		c.o.Sleep(d)
	}
}

// state is what the car does t seconds after waking.
type state struct {
	coolant, speed, rpm, load, throttle float64 // C, km/h, rpm, %, %
	engineOn                            bool
	mg1, mg1max, mg2, mg2max, invCool   float64 // C
	volts                               float64 // control module volts
	runTime                             float64 // seconds
}

func (c *Car) state(t float64) state {
	var s state
	s.coolant = c.o.Ambient + (88-c.o.Ambient)*(1-math.Exp(-t/80)) // a demo drive reaches operating temperature in a few minutes
	s.speed = math.Max(0, 45+35*math.Sin(t/25))
	s.engineOn = c.o.Gas || t < 60 || math.Sin(t/13) > 0 // warm-up run, then on and off like a hybrid (a gas car's engine stays on)
	if s.engineOn {
		s.rpm = 1100 + s.speed*22 + 150*math.Sin(t/3)
		if c.o.Gas {
			s.rpm = 800 + s.speed*30 + 60*math.Sin(t/3) // idles lower and revs higher than the hybrid's engine
		}
		s.load = 25 + s.speed/3
		s.throttle = 12 + s.speed/5
		s.volts = 14.1
	} else {
		s.volts = 12.9
	}
	warm := 1 - math.Exp(-t/200)
	s.mg1 = c.o.Ambient + 25*warm + 3*math.Sin(t/9)
	s.mg1max = math.Max(s.mg1, c.o.Ambient+27*warm)
	s.mg2 = c.o.Ambient + 22*warm + 3*math.Cos(t/11)
	s.mg2max = math.Max(s.mg2, c.o.Ambient+24*warm)
	s.invCool = c.o.Ambient + 15*warm
	s.runTime = t
	return s
}

func clamp(v, lo, hi float64) int { return int(math.Round(math.Max(lo, math.Min(hi, v)))) }

func hexBytes(b ...int) string {
	var p []string
	for _, x := range b {
		p = append(p, fmt.Sprintf("%02X", x&0xFF))
	}
	return strings.Join(p, " ")
}

// frame is one single-frame reply: ID, length, data.
func frame(id string, data ...int) string {
	return fmt.Sprintf("%s %02X %s", id, len(data), hexBytes(data...))
}

// Send answers one adapter command. It never fails: a simulated adapter does not lose its link.
func (c *Car) Send(cmd string, _ time.Duration) (string, error) {
	c.wait(c.o.Latency)
	c.mu.Lock()
	defer c.mu.Unlock()
	cmd = strings.ToUpper(strings.TrimSpace(cmd))
	ph, t := c.at()
	switch {
	case cmd == "ATRV":
		switch ph {
		case asleep:
			return "12.7V", nil
		case waking:
			return "12.2V", nil
		}
		return fmt.Sprintf("%.1fV", c.state(t).volts), nil
	case strings.HasPrefix(cmd, "ATSH"):
		c.header = cmd[4:]
		return "OK", nil
	case cmd == "ATCRA":
		c.filter = ""
		return "OK", nil
	case strings.HasPrefix(cmd, "ATCRA"):
		c.filter = cmd[5:]
		return "OK", nil
	case cmd == "ATAR":
		c.filter = ""
		return "OK", nil
	case strings.HasPrefix(cmd, "AT"):
		return "OK", nil
	}
	if ph != awake {
		return "NO DATA", nil
	}
	return c.reply(cmd, c.state(t)), nil
}

// reply answers a service request from the engine ECU (7E8, for 7E0 and the broadcast 7DF) or the
// hybrid ECU (7EA, for 7E2).
func (c *Car) reply(cmd string, s state) string {
	from := "7E8"
	if c.header == "7E2" {
		if c.o.Gas {
			return "NO DATA" // no hybrid ECU
		}
		from = "7EA"
	}
	switch cmd {
	case "03":
		return c.dtc(from, 0x43)
	case "07", "0A":
		return frame(from, 0x40+int(mustHex(cmd)), 0)
	case "0105":
		if from == "7EA" {
			return frame(from, 0x41, 0x05, clamp(s.coolant+40+0.5, 0, 255)) // the hybrid ECU reads half a degree higher
		}
		return frame(from, 0x41, 0x05, clamp(s.coolant+40, 0, 255))
	case "010C":
		r := int(s.rpm * 4)
		return frame(from, 0x41, 0x0C, r>>8, r)
	case "010D":
		return frame(from, 0x41, 0x0D, clamp(s.speed, 0, 255))
	case "0104":
		return frame(from, 0x41, 0x04, clamp(s.load*255/100, 0, 255))
	case "0111":
		return frame(from, 0x41, 0x11, clamp(s.throttle*255/100, 0, 255))
	case "0142":
		v := int(s.volts * 1000)
		return frame(from, 0x41, 0x42, v>>8, v)
	case "010F":
		return frame(from, 0x41, 0x0F, clamp(c.o.Ambient+40+8, 0, 255))
	case "011F":
		r := int(s.runTime)
		return frame(from, 0x41, 0x1F, r>>8, r)
	case "0146":
		return frame(from, 0x41, 0x46, clamp(c.o.Ambient+40, 0, 255))
	case "010B":
		return frame(from, 0x41, 0x0B, clamp(30+s.load, 0, 255)) // kPa: about atmospheric when the throttle is wide open
	case "0106", "0107":
		return frame(from, 0x41, int(mustHex(cmd[2:])), clamp(128+3*math.Sin(s.runTime/7), 0, 255))
	case "010E":
		return frame(from, 0x41, 0x0E, clamp((10+s.load/5+64)*2, 0, 255))
	case "0110":
		m := int(s.load * 10) // g/s * 100
		return frame(from, 0x41, 0x10, m>>8, m)
	case "0131":
		d := 1000 + int(s.runTime)/30 // km since the codes were cleared: any rising figure will do
		return frame(from, 0x41, 0x31, d>>8, d)
	// Hybrid-ECU blocks. Only the bytes the decoders read are meaningful: 2170 and 2171 bytes 0 and 2 of the
	// data, 2175 the last byte. The rest is filler.
	case "2170", "2171", "2175", "2101", "2161", "2162", "2174":
		if c.o.Gas {
			return "NO DATA"
		}
	}
	switch cmd {
	case "2170":
		return frame(from, 0x61, 0x70, clamp(s.mg1+40, 0, 255), 0x11, clamp(s.mg1max+40, 0, 255))
	case "2171":
		return frame(from, 0x61, 0x71, clamp(s.mg2+40, 0, 255), 0x11, clamp(s.mg2max+40, 0, 255))
	case "2175":
		return frame(from, 0x61, 0x75, 0x22, 0x33, 0x44, clamp(s.invCool+40, 0, 255))
	case "2101", "2161", "2162", "2174":
		return frame(from, 0x61, int(mustHex(cmd[2:])), 0x01, 0x02, 0x03, 0x04)
	}
	return "?"
}

// dtc replies to service 03 with the stored codes (SAE J1979 pairs).
func (c *Car) dtc(from string, resp int) string {
	data := []int{resp, len(c.o.Codes)}
	for _, code := range c.o.Codes {
		var kind int
		var rest int
		if len(code) == 5 {
			kind = strings.IndexByte("PCBU", code[0])
			fmt.Sscanf(code[1:], "%x", &rest)
		}
		if kind < 0 {
			kind = 0
		}
		data = append(data, kind<<6|rest>>8&0x3F, rest&0xFF)
	}
	if len(data) > 7 {
		data = data[:7] // a single frame holds up to 7 bytes; the simulator does not send multi-frame
	}
	return frame(from, data...)
}

func mustHex(s string) int64 {
	var n int64
	fmt.Sscanf(s, "%x", &n)
	return n
}

// Listen runs monitor-all for d and returns the frames. A silent bus costs the full time, like the real
// adapter. With a receive filter set (ATCRA611) only that ID is returned.
func (c *Car) Listen(d time.Duration) (string, error) {
	c.wait(d)
	c.mu.Lock()
	defer c.mu.Unlock()
	ph, _ := c.at()
	if ph == asleep {
		return "", nil
	}
	if c.o.Gas { // no known odometer source: only the engine ECU's traffic
		return "7E8 03 41 0D 00\n7E8 03 41 0D 00", nil
	}
	odo := c.o.Odo
	f611 := fmt.Sprintf("611 00 00 00 00 00 %02X %02X %02X", odo>>16&0xFF, odo>>8&0xFF, odo&0xFF)
	if c.filter == "611" {
		return f611 + "\n" + f611, nil
	}
	return f611 + "\n7E8 03 41 0D 00\n" + f611, nil
}
