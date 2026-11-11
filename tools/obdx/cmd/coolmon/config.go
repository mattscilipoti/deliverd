// config.go: the inverter parameter table, the sampling plans, and speech.
// Inverter parameters are NOT built in. Toyota's hybrid ECU (7E2) answers mode
// 21 on this car, but no inverter temperature address has been verified on it
// (see README.md). A parameter only drives alerts when it is in the user's
// inverter-pids.json with "verified": true and a source.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type InvSpec struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Class       string   `json:"class"`   // inverter_coolant | mg1 | mg2 | converter | pump (picks the sampling interval)
	Header      string   `json:"header"`  // request ID, e.g. 7E2
	Request     string   `json:"request"` // hex, e.g. 21C3
	Offset      int      `json:"offset"`  // byte offset in the data after "<service+40> <pid>"
	Len         int      `json:"len"`
	Scale       *float64 `json:"scale"`
	Add         float64  `json:"add"`
	Verified    bool     `json:"verified"` // true only after checking on this car
	Source      string   `json:"source"`   // where the address and limits come from
	WarnC       *float64 `json:"warn_c"`   // level 3 at or above
	HighC       *float64 `json:"high_c"`   // level 4
	StopC       *float64 `json:"stop_c"`   // level 5 (Toyota stop limit)
	RiseFPerMin *float64 `json:"rise_f_per_min"`
}

func LoadInverterSpecs(path string) ([]InvSpec, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var specs []InvSpec
	if err := json.Unmarshal(b, &specs); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for i := range specs {
		s := &specs[i]
		if len(s.Request) < 4 || s.Header == "" || s.Name == "" {
			return nil, fmt.Errorf("%s: entry %d needs name, header and a request like 21C3", path, i)
		}
		if s.Label == "" {
			s.Label = s.Name
		}
		if s.Len == 0 {
			s.Len = 1
		}
		if s.Scale == nil {
			one := 1.0
			s.Scale = &one
		}
		if (s.WarnC != nil || s.HighC != nil || s.StopC != nil) && s.Source == "" {
			return nil, fmt.Errorf("%s: %s sets limits but no \"source\"; limits must cite Toyota or a measurement", path, s.Name)
		}
	}
	return specs, nil
}

func (s InvSpec) Chan(p Plan) Chan {
	svc, _ := strconv.ParseUint(s.Request[:2], 16, 8)
	pid, _ := strconv.ParseUint(s.Request[2:4], 16, 8)
	iv := p.MG
	switch s.Class {
	case "inverter_coolant":
		iv = p.InvCoolant
	case "converter":
		iv = p.Conv
	}
	sp := s
	return Chan{Name: s.Name, Label: s.Label, Header: s.Header, Cmd: strings.ToUpper(s.Request), Svc: int(svc), PID: int(pid),
		Off: s.Offset, N: s.Len, Scale: *s.Scale, Add: s.Add, Target: iv, Inverter: true, Spec: &sp}
}

// Plan holds the target sampling intervals. They are targets: the adapter
// decides what is achievable, and the dashboard shows what was achieved.
type Plan struct {
	ECT, RPM, Speed, IAT, InvCoolant, MG, Conv, Load, Ambient time.Duration
}

var (
	ColdPlan   = Plan{ECT: 1 * time.Second, RPM: 1 * time.Second, Speed: 1 * time.Second, IAT: 5 * time.Second, InvCoolant: 2 * time.Second, MG: 5 * time.Second, Conv: 5 * time.Second, Load: 5 * time.Second, Ambient: 30 * time.Second}
	NormalPlan = Plan{ECT: 2 * time.Second, RPM: 1 * time.Second, Speed: 1 * time.Second, IAT: 10 * time.Second, InvCoolant: 3 * time.Second, MG: 5 * time.Second, Conv: 5 * time.Second, Load: 5 * time.Second, Ambient: 30 * time.Second}
)

func StandardChans(p Plan) []Chan {
	return []Chan{
		{Name: "ect", Label: "Engine coolant", Header: "7E0", Cmd: "0105", Svc: 1, PID: 5, N: 1, Scale: 1, Add: -40, Target: p.ECT},
		{Name: "rpm", Label: "Engine rpm", Header: "7E0", Cmd: "010C", Svc: 1, PID: 0x0C, N: 2, Scale: 0.25, Target: p.RPM},
		{Name: "speed", Label: "Vehicle speed km/h", Header: "7E0", Cmd: "010D", Svc: 1, PID: 0x0D, N: 1, Scale: 1, Target: p.Speed},
		{Name: "iat", Label: "Intake air", Header: "7E0", Cmd: "010F", Svc: 1, PID: 0x0F, N: 1, Scale: 1, Add: -40, Target: p.IAT},
		{Name: "load", Label: "Engine load %", Header: "7E0", Cmd: "0104", Svc: 1, PID: 4, N: 1, Scale: 100.0 / 255, Target: p.Load},
		{Name: "ambient", Label: "Ambient (hybrid ECU)", Header: "7E2", Cmd: "0146", Svc: 1, PID: 0x46, N: 1, Scale: 1, Add: -40, Target: p.Ambient},
	}
}

// Speaker says the driver messages aloud with whatever speech tool exists.
type Speaker struct {
	cmd   []string
	muted bool
	ch    chan string
}

func NewSpeaker() *Speaker {
	s := &Speaker{ch: make(chan string, 1)}
	for _, c := range [][]string{{"spd-say", "-w"}, {"espeak-ng"}, {"espeak"}, {"say"}} {
		if p, err := exec.LookPath(c[0]); err == nil {
			s.cmd = append([]string{p}, c[1:]...)
			break
		}
	}
	go func() {
		for t := range s.ch {
			if len(s.cmd) > 0 && !s.muted {
				exec.Command(s.cmd[0], append(s.cmd[1:], t)...).Run()
			}
		}
	}()
	return s
}

func (s *Speaker) Available() bool { return len(s.cmd) > 0 }
func (s *Speaker) Say(text string) {
	select { // newest message wins; never queue stale advice
	case <-s.ch:
	default:
	}
	select {
	case s.ch <- text:
	default:
	}
}

var inverterAdvice = [6]string{
	"",
	"Inverter cooling temperatures normal. Continue driving.",
	"Inverter temperature is increasing. Monitoring trend.",
	"Inverter cooling needs attention. Ease acceleration and prepare to stop safely.",
	"Inverter temperature high. Find a safe place to pull over.",
	"HYBRID SYSTEM OVERHEATING. Stop safely and shut down the hybrid system. Do not continue driving.",
}
var inverterSpeech = [6]string{"", "Inverter temperature normal.", "Inverter temperature increasing.",
	"Inverter cooling needs attention. Reduce load.", "Inverter temperature high. Prepare to stop.", "Hybrid system overheating. Stop safely and shut down."}
