package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func bidModel() model {
	m := newModel(Store{Dir: ""})
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "CVS"}}
	m.enterCommandMode()
	return m
}

func TestBMarksABidOfferedAndGMarksItAccepted(t *testing.T) {
	m := bidModel()
	m = typeInto(m, "B")
	if r := m.routes[0]; !r.BidOffered || r.BidAccepted || !strings.Contains(m.status, "bid offered") {
		t.Fatalf("B: %+v, %q", r, m.status)
	}
	if got := strings.Join(noteTexts(m.routes[0]), ","); !strings.Contains(got, BidOfferedMark+" bid offered") {
		t.Errorf("notes = %q", got)
	}
	m = typeInto(m, "G")
	if r := m.routes[0]; !r.BidOffered || !r.BidAccepted {
		t.Fatalf("G: %+v", r)
	}
	if got := strings.Join(noteTexts(m.routes[0]), ","); !strings.Contains(got, BidAcceptedMark+" bid accepted") || strings.Contains(got, "bid offered") {
		t.Errorf("accepted replaces offered in the notes: %q", got)
	}
	m = typeInto(m, "G") // clears the acceptance only
	if r := m.routes[0]; !r.BidOffered || r.BidAccepted {
		t.Errorf("G again: %+v", r)
	}
	m = typeInto(m, "G")
	m = typeInto(m, "B") // clearing the offer clears an acceptance too
	if r := m.routes[0]; r.BidOffered || r.BidAccepted || strings.Contains(strings.Join(noteTexts(r), ","), "bid") {
		t.Errorf("B again: %+v", r)
	}
	// Accepting a route never marked offered marks both.
	m = typeInto(m, "G")
	if r := m.routes[0]; !r.BidOffered || !r.BidAccepted {
		t.Errorf("accepting also offers: %+v", r)
	}
	if !m.unsaved() {
		t.Error("a mark is an unsaved change")
	}
}

func noteTexts(r Route) []string {
	var out []string
	for _, n := range notes(r) {
		out = append(out, n.text)
	}
	return out
}

func TestTheBidFlagsAreSavedKeptByAnEditAndCopiedAndRefusedWhileSetsAreTogether(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	m := newModel(s)
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2}, {Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2}}
	m.enterCommandMode()
	m = typeInto(m, "G") // the highlighted (best) route
	if err := s.Save("x", m.routes); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Load("x")
	if !got[0].BidOffered || !got[0].BidAccepted || got[1].BidOffered {
		t.Errorf("saved: %+v", got)
	}
	// An edit made in the form keeps the marks.
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fPay].SetValue("41")
	m.submit()
	if !m.routes[0].BidAccepted || m.routes[0].Pay != 41 {
		t.Errorf("edit: %+v", m.routes[0])
	}
	// Copy and paste keep them.
	m.enterCommandMode()
	m = typeInto(m, "y")
	m = typeInto(m, "P")
	if last := m.routes[len(m.routes)-1]; !last.BidAccepted {
		t.Errorf("paste: %+v", last)
	}
	// Read-only while several sets are shown.
	m.viewAll = true
	before := m.routes[1]
	m = typeInto(m, "B")
	m = typeInto(m, "G")
	if m.routes[1] != before || !strings.Contains(m.status, "Read-only") {
		t.Errorf("refused: %+v, %q", m.routes[1], m.status)
	}
	_ = tea.KeyMsg{}
}

func TestTheFormShowsTheBidFlagsAfterTheVendorAndSpaceTogglesThem(t *testing.T) {
	m := newModel(Store{})
	m.now = func() time.Time { return posted }
	m.setFocus(fBidOffered)
	m = typeInto(m, "xyz") // a flag is not typed into
	if m.inputs[fBidOffered].Value() != "" {
		t.Fatalf("typing into a flag: %q", m.inputs[fBidOffered].Value())
	}
	m = typeInto(m, " ")
	if !flagOn(m.inputs[fBidOffered].Value()) || flagOn(m.inputs[fBidAccepted].Value()) {
		t.Fatalf("Space offers: %q %q", m.inputs[fBidOffered].Value(), m.inputs[fBidAccepted].Value())
	}
	m = press(m, tea.KeyTab)
	if m.focus != fBidAccepted {
		t.Fatalf("Tab goes on to the next flag: %d", m.focus)
	}
	m = typeInto(m, " ")
	if !flagOn(m.inputs[fBidAccepted].Value()) {
		t.Fatal("Space accepts")
	}
	m = press(m, tea.KeyShiftTab)
	m = typeInto(m, " ") // clearing the offer clears the acceptance
	if flagOn(m.inputs[fBidOffered].Value()) || flagOn(m.inputs[fBidAccepted].Value()) {
		t.Errorf("clearing the offer: %q %q", m.inputs[fBidOffered].Value(), m.inputs[fBidAccepted].Value())
	}
	m.setFocus(fBidAccepted)
	m = typeInto(m, " ") // accepting from nothing offers too
	if !flagOn(m.inputs[fBidOffered].Value()) || !flagOn(m.inputs[fBidAccepted].Value()) {
		t.Errorf("accepting offers: %q %q", m.inputs[fBidOffered].Value(), m.inputs[fBidAccepted].Value())
	}
	// Enter on a flag goes on (it is above Pay), and the route added carries the flags.
	m = press(m, tea.KeyEnter)
	if m.focus != fPay {
		t.Errorf("Enter on the last flag goes to Pay: %d", m.focus)
	}
	m.inputs[fPay].SetValue("40")
	m.inputs[fMiles].SetValue("10")
	m.inputs[fDuration].SetValue("1h")
	m.inputs[fDeliveries].SetValue("2")
	m.focus = fDeliveries
	m = press(m, tea.KeyEnter)
	if len(m.routes) != 1 || !m.routes[0].BidOffered || !m.routes[0].BidAccepted {
		t.Fatalf("the route: %+v (err %v)", m.routes, m.err)
	}
	if flagOn(m.inputs[fBidOffered].Value()) || flagOn(m.inputs[fBidAccepted].Value()) {
		t.Error("the next form starts with the flags clear")
	}
}

func TestTheFlagsAreDrawnAfterTheVendorAsOneFlagOfferedOrTwoAccepted(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	m := newModel(Store{})
	vendorLine := func() string {
		for _, l := range strings.Split(plainText(m.formView()), "\n") {
			if strings.Contains(l, "Vendor") {
				return l
			}
		}
		return ""
	}
	show := func(r Route) {
		r.Pay, r.Miles, r.Duration, r.Deliveries = 40, 10, time.Hour, 2
		m.routes = []Route{r}
		m.enterCommandMode()
	}
	// Nothing set: two dim flags, no words.
	show(Route{Vendor: "CVS"})
	form := m.formView()
	if line := vendorLine(); !strings.Contains(line, BidFlag+BidFlag) || strings.Contains(line, "offered") || strings.Contains(line, "accepted") {
		t.Errorf("nothing set: %q", line)
	}
	if !strings.Contains(form, "2m"+BidFlag+"\x1b[0m") {
		t.Errorf("dim flags: %q", form)
	}
	// Offered only: a blue flag and the word, no second flag.
	show(Route{Vendor: "A Rather Long Vendor Name Indeed", BidOffered: true})
	form = m.formView()
	line := vendorLine()
	if !strings.Contains(line, BidFlag+" offered") || strings.Contains(line, BidFlag+BidFlag) || strings.Contains(line, "accepted") {
		t.Fatalf("offered only: %q", line)
	}
	if !strings.Contains(form, "38;5;33m"+BidFlag+"\x1b[0m") || !strings.Contains(form, "38;5;33m offered") {
		t.Errorf("blue flag and word: %q", form)
	}
	if i := strings.Index(line, BidFlag); lipgloss.Width(line[:i]) > vendorCellWidth+1 || !strings.Contains(line, "Origin") {
		t.Errorf("a long vendor is cut so the flags fit before the next column: %q", line)
	}
	// Accepted: a blue flag, a green flag, and "accepted" instead of "offered".
	show(Route{Vendor: "CVS", BidOffered: true, BidAccepted: true})
	form = m.formView()
	line = vendorLine()
	if !strings.Contains(line, BidFlag+BidFlag+" accepted") || strings.Contains(line, "offered") {
		t.Fatalf("accepted: %q", line)
	}
	if !strings.Contains(form, "38;5;33m"+BidFlag) || !strings.Contains(form, "38;5;46m"+BidFlag) || !strings.Contains(form, "38;5;46m accepted") {
		t.Errorf("blue flag, green flag, green word: %q", form)
	}
	// In the form, the flag with the keys is reversed, and the second flag shows while it has them.
	m.mode = modeForm
	m.inputs[fBidOffered].SetValue("y")
	m.inputs[fBidAccepted].SetValue("")
	m.setFocus(fBidAccepted)
	form = m.formView()
	if !strings.Contains(form, "7;2m"+BidFlag) || !strings.Contains(vendorLine(), BidFlag+BidFlag+" offered") {
		t.Errorf("the focused second flag is shown and reversed: %q / %q", form, vendorLine())
	}
	m.setFocus(fBidOffered)
	if v := vendorLine(); strings.Contains(v, BidFlag+BidFlag) {
		t.Errorf("offered only, with the first flag focused: no second flag %q", v)
	}
}

func TestEditingARouteShowsItsFlagsAndAChangeInTheFormIsSaved(t *testing.T) {
	m := newModel(Store{})
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, BidOffered: true}}
	m.enterCommandMode()
	m = typeInto(m, "e")
	if !flagOn(m.inputs[fBidOffered].Value()) || flagOn(m.inputs[fBidAccepted].Value()) {
		t.Fatalf("e loads the flags: %q %q", m.inputs[fBidOffered].Value(), m.inputs[fBidAccepted].Value())
	}
	m.setFocus(fBidAccepted)
	m = typeInto(m, " ")
	m.focus = fDeliveries
	m = press(m, tea.KeyEnter)
	if !m.routes[0].BidAccepted || !m.routes[0].BidOffered {
		t.Errorf("the edit sets accepted: %+v (err %v)", m.routes[0], m.err)
	}
}
