package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTheAutosaveStateAndTheKeyThatTurnsItOff(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	if m.autoState() != autoWaiting {
		t.Errorf("no name yet: %v", m.autoState())
	}
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2}}
	m.err = m.saveTo("today")
	if m.autoState() != autoOn {
		t.Fatalf("after the first save: %v", m.autoState())
	}
	m.enterCommandMode()
	m = press(m, tea.KeyCtrlA)
	if m.autoState() != autoOff || !strings.Contains(m.status, "Autosave off") {
		t.Fatalf("A turns it off: %v, %q", m.autoState(), m.status)
	}
	m.loadForm(Route{Fit: FitEasy, Pay: 55, Miles: 10, Duration: time.Hour, Deliveries: 2})
	m.mode, m.focus = modeForm, fDeliveries
	m = press(m, tea.KeyEnter)
	if saved, _ := m.store.Load("today"); len(saved) != 1 {
		t.Errorf("with autosave off the form saves nothing: %d routes on disk", len(saved))
	}
	m.enterCommandMode()
	m = press(m, tea.KeyCtrlA)
	if m.autoState() != autoOn {
		t.Errorf("A again turns it on: %v", m.autoState())
	}
	m.viewAll = true
	if m.autoState() != autoNone {
		t.Error("several sets shown: nothing to say")
	}
}

func TestTheSetLineShowsAFloppyDiskForAutosaveAndAPencilForManualSave(t *testing.T) {
	m := newModel(Store{})
	if strings.Contains(m.setLine(), "💾") || strings.Contains(m.setLine(), "✏") {
		t.Errorf("before the first save there is nothing to show: %q", m.setLine())
	}
	m.setName = "today"
	on := m.setLine()
	m.autosaveOff = true
	off := m.setLine()
	if !strings.Contains(on, "💾") || !strings.Contains(off, "✏\uFE0F") || strings.ContainsAny(on+off, markStart+markEnd) {
		t.Errorf("on %q, off %q", on, off)
	}
}

func TestASaveBlinksTheIndicatorAndItSettlesBack(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2}}
	m.setName = "today"
	steady := m.setLineView()
	m.startFlash()
	if m.flash != flashFrames || !m.flashAsk {
		t.Fatalf("a flash starts: %d %v", m.flash, m.flashAsk)
	}
	var frames []string
	for m.flash > 0 {
		frames = append(frames, m.setLineView())
		m.stepFlash()
	}
	if len(frames) != flashFrames || m.setLineView() != steady {
		t.Errorf("%d frames, and it settles back to how it was", len(frames))
	}
	if plainText(frames[0]) == plainText(steady) || plainText(frames[1]) != plainText(steady) || strings.Contains(frames[0], "💾") {
		t.Errorf("it blanks and shows again: %q then %q (steady %q)", plainText(frames[0]), plainText(frames[1]), plainText(steady))
	}
	if plainText(frames[0]) != strings.Replace(plainText(steady), "💾", "  ", 1) {
		t.Errorf("a blink keeps the line the same width: %q / %q", plainText(frames[0]), plainText(steady))
	}
}

func TestSavingStartsTheFlashAndItsClockRunsUntilItEnds(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2}}
	m.enterCommandMode()
	m = typeInto(m, "w")
	m.nameInput.SetValue("today")
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(model)
	if m.flash != flashFrames || !m.flashTicking {
		t.Fatalf("a save flashes the indicator and the clock runs (started by the name prompt's blink): flash %d", m.flash)
	}
	for i := 0; i < flashFrames; i++ {
		next, cmd = m.Update(flashMsg{})
		m = next.(model)
		if (i < flashFrames-1) != (cmd != nil) {
			t.Fatalf("frame %d: the clock goes on until the last", i)
		}
	}
	if m.flash != 0 {
		t.Errorf("flash left: %d", m.flash)
	}
}

func TestTheSaveBlinkLastsAboutTwoSeconds(t *testing.T) {
	if d := time.Duration(flashFrames) * flashStep; d < 1900*time.Millisecond || d > 2200*time.Millisecond {
		t.Errorf("the blink lasts %v", d)
	}
}

func TestAutosaveIsToggledByCtrlAOrAltANotByThePlainLetter(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2}}
	m.setName = "today"
	m.enterCommandMode()
	m = typeInto(m, "A")
	m = typeInto(m, "a") // a goes back to the form; A does nothing now
	if m.autosaveOff {
		t.Fatal("a plain A must not toggle autosave")
	}
	m.enterCommandMode()
	m = press(m, tea.KeyCtrlA)
	if !m.autosaveOff {
		t.Error("Ctrl+A turns it off")
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}, Alt: true})
	m = next.(model)
	if m.autosaveOff {
		t.Error("Alt+A turns it on again")
	}
}

func TestASecondFlashRidesOnTheClockAlreadyRunning(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.startFlash()
	if m.flashCmd() == nil {
		t.Fatal("the first flash starts the clock")
	}
	m.tabFlash, m.flashAsk = flashFrames, true // a message arrives while it runs
	if m.flashCmd() != nil {
		t.Error("a second flash started a second clock: the frames would step twice as fast and redraw twice as often")
	}
	for i := 0; i < flashFrames; i++ {
		m.stepFlash()
	}
	if m.flashTicking || m.flash != 0 || m.tabFlash != 0 {
		t.Errorf("the one clock stops when every flash is over: ticking %v, flash %d, tab %d", m.flashTicking, m.flash, m.tabFlash)
	}
	m.startFlash()
	if m.flashCmd() == nil {
		t.Error("a flash after the clock stopped starts it again")
	}
}

func TestALostFlashClockIsStartedAgain(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.flashTicking, m.flashTickAt = true, time.Now().Add(-time.Minute) // its tick never came back
	m.startFlash()
	if m.flashCmd() == nil {
		t.Error("a clock silent for a minute is taken as lost and started again")
	}
}
