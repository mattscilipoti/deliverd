package main

import (
	"strings"
	"testing"
	"time"
)

func runSim(t *testing.T, scenario string, virtualSecs float64) *Monitor {
	t.Helper()
	clock := NewClock(120)
	tr := NewSim(scenario, clock)
	meta := SessionMeta{ID: "t", Service: "engine coolant replaced", Profile: "cold sampling", Start: clock.Now()}
	m := NewMonitor(clock, DefaultThresholds, meta, "")
	chans := StandardChans(ColdPlan)
	for _, c := range chans {
		m.AddChannel(c)
	}
	m.SetDTCs(true, ReadDTCs(tr))
	p := NewPoller(m, tr, chans, nil)
	go p.Run()
	for clock.Now().Sub(meta.Start).Seconds() < virtualSecs {
		time.Sleep(20 * time.Millisecond)
	}
	p.Stop()
	m.SetDTCs(false, ReadDTCs(tr))
	return m
}

func TestSimNormalWarmupIsNotAlarming(t *testing.T) {
	m := runSim(t, "normal", 420)
	for _, e := range m.Events {
		if e.To >= 3 {
			t.Errorf("normal drive raised %+v", e)
		}
	}
	if m.Comm["ect"].Count < 100 {
		t.Errorf("only %d ect readings", m.Comm["ect"].Count)
	}
	if !strings.Contains(m.Report(), "No abnormal temperature behavior detected") {
		t.Error("report should say no abnormal behavior")
	}
}

func TestSimClimbEscalatesAndReports(t *testing.T) {
	m := runSim(t, "climb", 900)
	if m.Level < 3 {
		t.Fatalf("level %d after a sustained 5 F/min rise (events %+v)", m.Level, m.Events)
	}
	r := m.Report()
	if !strings.Contains(r, "Abnormal behavior detected") || !strings.Contains(r, "Mechanical verification is still required") {
		t.Error("report verdicts missing")
	}
}

func TestSimDropoutCounted(t *testing.T) {
	m := runSim(t, "dropout", 330)
	c := m.Comm["ect"]
	if c.Invalid == 0 || c.Missed == 0 {
		t.Errorf("dropout not counted: %+v", c)
	}
}
