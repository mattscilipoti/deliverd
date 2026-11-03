package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// leave types text into field i and moves on, as Tab does.
func leave(m model, i int, text string) model {
	m.setFocus(i)
	m.inputs[i].SetValue(text)
	m.setFocus(fCarrier)
	return m
}

func TestLeavingAFieldReplacesWhatWasTypedWithWhatItMeans(t *testing.T) {
	m := newModel(Store{})
	m.now = func() time.Time { return posted }
	for _, c := range []struct {
		field int
		typed string
		want  string
	}{
		{fPay, "$45.50", "45.5"},
		{fMiles, " 12.30 ", "12.3"},
		{fDuration, "5 39", "5h:39m"},
		{fDuration, "90m", "1h:30m"},
		{fDeliveries, " 3 ", "3"},
		{fPosted, "3:45pm", "2026-11-02 3:45pm UTC"},
		{fFit, "t", "tight"},
		{fPickups, "yes", "y"},
		{fOrigin, "Bowie", "Bowie, MD"},
		{fDestination, "Reston, Virginia", "Reston, VA"},
		{fHeaviest, "60.0", "60"},
		{fTravelDuration, "45m", "45m"},
	} {
		m = leave(m, c.field, c.typed)
		if got := m.inputs[c.field].Value(); got != c.want {
			t.Errorf("%s: %q became %q, want %q", fieldLabels[c.field], c.typed, got, c.want)
		}
		if m.err != nil {
			t.Errorf("%s: %v", fieldLabels[c.field], m.err)
		}
	}
	// Closed with a time alone is on the day it was posted.
	m.inputs[fPosted].SetValue("11/1 9am")
	m = leave(m, fClosed, "4pm")
	if got := m.inputs[fClosed].Value(); got != "2026-11-01 4:00pm UTC" {
		t.Errorf("closed = %q", got)
	}
}

func TestAFieldThatDoesNotReadIsLeftAsTypedWithTheReasonShown(t *testing.T) {
	m := newModel(Store{})
	m = leave(m, fPay, "lots")
	if m.inputs[fPay].Value() != "lots" || m.err == nil || !strings.Contains(m.err.Error(), "pay must be") {
		t.Errorf("pay %q, err %v", m.inputs[fPay].Value(), m.err)
	}
	m = leave(m, fDuration, "soon")
	if m.err == nil || !strings.Contains(m.err.Error(), "duration must look like") {
		t.Errorf("err = %v", m.err)
	}
	m = leave(m, fMiles, "9")
	if m.err != nil {
		t.Errorf("a field that reads clears the message: %v", m.err)
	}
	m = leave(m, fDeliveries, "0")
	if m.err == nil || !strings.Contains(m.err.Error(), "deliveries") {
		t.Errorf("err = %v", m.err)
	}
	m = leave(m, fPay, "") // blank is left alone
	m = leave(m, fClosed, "")
	if m.inputs[fClosed].Value() != "" {
		t.Error("a blank field stays blank")
	}
}

func TestTheDurationFieldIsCalledDuration(t *testing.T) {
	if fieldLabels[fDuration] != "Duration" {
		t.Errorf("label = %q", fieldLabels[fDuration])
	}
	if v := plainText(newModel(Store{}).formView()); !strings.Contains(v, "Duration˚") {
		t.Errorf("form:\n%s", v)
	}
}

func TestTheFormSavesTheOpenSetOnceItHasBeenSavedByHand(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	add := func(m model, pay string) model {
		m.loadForm(Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2})
		m.inputs[fPay].SetValue(pay)
		m.focus = fDeliveries
		return press(m, tea.KeyEnter)
	}
	m = add(m, "40")
	if m.setName != "" || m.unsaved() == false {
		t.Fatalf("before the first save nothing is saved by itself: name %q", m.setName)
	}
	if names, _ := m.store.List(); len(names) != 0 {
		t.Fatalf("sets on disk: %v", names)
	}
	m.err = m.saveTo("today")
	m = add(m, "55")
	got, err := m.store.Load("today")
	if err != nil || len(got) != 2 || got[1].Pay != 55 {
		t.Fatalf("saved = %+v, %v", got, err)
	}
	if m.dirty() || m.status != `Saved "today": added Route 2, $55.00, 10 mi, 1h:00m` {
		t.Errorf("dirty %v, status %q", m.dirty(), m.status)
	}
	// An edit saves too; a form that did not add (bad input) does not.
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fPay].SetValue("41")
	m.focus = fDeliveries
	m = press(m, tea.KeyEnter)
	if got, _ := m.store.Load("today"); got[0].Pay != 41 {
		t.Errorf("the edit was saved: %+v", got)
	}
	if m.status != `Saved "today": updated Route 1, $41.00, 10 mi, 1h:00m` {
		t.Errorf("the message says which listing: %q", m.status)
	}
	m.loadForm(Route{Pay: 30, Miles: 4.5, Duration: 45 * time.Minute, Deliveries: 1, Vendor: "CVS", Origin: "Bowie, MD"})
	m.focus = fDeliveries
	m = press(m, tea.KeyEnter)
	if !strings.Contains(m.status, "added BM→CVS") && !strings.Contains(m.status, "added B→CVS") {
		t.Errorf("a listing with a vendor is named as the table names it: %q", m.status)
	}
	m.editing = -1
	m.inputs[fPay].SetValue("lots")
	m.focus = fDeliveries
	m = press(m, tea.KeyEnter)
	if got, _ := m.store.Load("today"); len(got) != 3 || m.err == nil {
		t.Errorf("a bad form saves nothing: %+v, err %v", got, m.err)
	}
}
