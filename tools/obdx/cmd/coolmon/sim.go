// sim.go: a simulated car (-sim) so the dashboard, alerts and report can be
// exercised away from the vehicle. It answers with real ELM-style frame text, so
// the same parsing path runs as on the car. Scenarios: normal, climb (a
// sustained coolant rise that ends in a critical reading) and dropout.
package main

import (
	"fmt"
	"math"
	"strings"
	"time"
)

type simCar struct {
	scenario string
	start    time.Time
	clock    *Clock
	hdr      string
}

func NewSim(scenario string, clock *Clock) *simCar {
	return &simCar{scenario: scenario, start: clock.Now(), clock: clock}
}

func (s *simCar) el() float64 { return s.clock.Now().Sub(s.start).Seconds() }

// ect returns the simulated coolant (degC) at elapsed seconds.
func (s *simCar) ect(t float64) float64 {
	base := 20 + 62*(1-math.Exp(-t/150)) // cold warm-up toward ~82
	if s.scenario == "climb" && t > 300 {
		base = 20 + 62*(1-math.Exp(-300.0/150)) + (t-300)/60*3.0 // continues from the warm-up value at 3 C/min = 5.4 F/min
	}
	return base + math.Sin(t/9)*0.4
}

func (s *simCar) Query(header, cmd string, timeout time.Duration) (string, error) {
	s.clock.Sleep(90 * time.Millisecond) // adapter latency
	t := s.el()
	if s.scenario == "dropout" && t > 200 && t < 230 {
		return "NO DATA", nil
	}
	hex := func(id string, svc, pid int, data ...int) string {
		parts := []string{fmt.Sprintf("%02X", len(data)+2), fmt.Sprintf("%02X", svc+0x40), fmt.Sprintf("%02X", pid)}
		for _, d := range data {
			parts = append(parts, fmt.Sprintf("%02X", d&0xFF))
		}
		return id + " " + strings.Join(parts, " ")
	}
	engineOn := t > 8
	switch strings.ToUpper(cmd) {
	case "0105":
		return hex("7E8", 1, 5, int(math.Round(s.ect(t)))+40), nil
	case "010C":
		rpm := 0
		if engineOn {
			rpm = 1400 + int(300*math.Sin(t/7))
		}
		return hex("7E8", 1, 0x0C, rpm*4>>8, rpm*4&0xFF), nil
	case "010D":
		sp := 0
		if t > 20 {
			sp = int(min(100, (t-20)*2)) // km/h ramps to highway speed
		}
		return hex("7E8", 1, 0x0D, sp), nil
	case "010F":
		return hex("7E8", 1, 0x0F, 18+40), nil
	case "0104":
		return hex("7E8", 1, 4, int(40*255/100)), nil
	case "0146":
		return hex("7EA", 1, 0x46, 17+40), nil
	case "03", "07", "0A":
		return "7E8 02 " + fmt.Sprintf("%02X", map[string]int{"03": 0x43, "07": 0x47, "0A": 0x4A}[strings.ToUpper(cmd)]) + " 00", nil
	}
	return "7F " + cmd[:2] + " 11", nil
}

func (s *simCar) Listen(filterID string, d time.Duration) (string, error) {
	return "611 21 00 00 25 00 03 FC CC", nil // 261,324 mi, the value logged in OBD-NOTES.md
}
func (s *simCar) Connected() bool { return true }
func (s *simCar) Close()          {}
