package main

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// clockAt makes a model's "now" the given local time on the shared test day.
func clockAt(m *model, h, min int) time.Time {
	at := time.Date(posted.Year(), posted.Month(), posted.Day(), h, min, 0, 0, posted.Location())
	m.now = func() time.Time { return at }
	return at
}

func bidModel() model {
	m := newModel(Store{Dir: ""})
	m.routes = []Route{{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "CVS", PostedAt: posted}}
	m.enterCommandMode()
	return m
}

func noteTexts(r Route) []string {
	var out []string
	for _, n := range notes(r) {
		out = append(out, n.text)
	}
	return out
}

func TestBAndBAskForTheTimeOfABidAndTheKeyAgainClearsIt(t *testing.T) {
	m := bidModel()
	offerAt := clockAt(&m, 15, 45)
	m = typeInto(m, "b")
	if m.mode != modeBid || m.closeInput.Prompt != "Offered at: " || m.closeInput.Value() != "3:45pm" {
		t.Fatalf("b asks, with now: mode %v, %q, %q", m.mode, m.closeInput.Prompt, m.closeInput.Value())
	}
	if h := plainText(m.footer()); !strings.Contains(h, "Enter set it") {
		t.Errorf("footer: %q", h)
	}
	m = press(m, tea.KeyEnter) // takes now
	if r := m.routes[0]; m.mode != modeCommand || !r.Offered() || r.Accepted() || !r.BidOfferedAt.Equal(offerAt) || !strings.Contains(m.status, "bid offered at 3:45pm") {
		t.Fatalf("Enter: %+v, mode %v, %q", m.routes[0], m.mode, m.status)
	}
	if got := strings.Join(noteTexts(m.routes[0]), ","); !strings.Contains(got, BidOfferedMark+" bid offered 3:45pm") {
		t.Errorf("notes = %q", got)
	}
	// B asks for the acceptance; a typed time is on the day the route was posted.
	clockAt(&m, 18, 0)
	m = typeInto(m, "B")
	if m.mode != modeBid || m.closeInput.Prompt != "Accepted at: " {
		t.Fatalf("B asks: mode %v, %q", m.mode, m.closeInput.Prompt)
	}
	m.closeInput.SetValue("4:10pm")
	m = press(m, tea.KeyEnter)
	r := m.routes[0]
	if !r.Accepted() || !r.BidOfferedAt.Equal(offerAt) || BidClock(r.BidAcceptedAt) != "4:10pm" {
		t.Fatalf("accepted at the typed time, offer kept: %+v", r)
	}
	if got := strings.Join(noteTexts(r), ","); !strings.Contains(got, BidAcceptedMark+" bid accepted 4:10pm") || strings.Contains(got, "bid offered") {
		t.Errorf("accepted replaces offered in the notes: %q", got)
	}
	// The key of a flag that is set asks before it clears anything; Esc keeps it, other keys are ignored.
	m = typeInto(m, "B")
	if m.mode != modeBid || !m.bidClear || !strings.Contains(plainText(m.askArea()), "Clear the acceptance (4:10pm)") || !strings.Contains(plainText(m.footer()), "Esc keeps it") {
		t.Fatalf("B on a set flag asks: mode %v, %q", m.mode, plainText(m.footer()))
	}
	m = typeInto(m, "x")
	if m.mode != modeBid || !m.routes[0].Accepted() {
		t.Errorf("another key changes nothing: mode %v", m.mode)
	}
	m = press(m, tea.KeyEsc)
	if m.mode != modeCommand || m.bidClear || !m.routes[0].Accepted() || !m.routes[0].Offered() || !strings.Contains(m.status, "Kept") {
		t.Fatalf("Esc keeps it: mode %v, %+v, %q", m.mode, m.routes[0], m.status)
	}
	m = typeInto(m, "B")
	m = press(m, tea.KeyEnter) // clears the acceptance only
	if r := m.routes[0]; !r.Offered() || r.Accepted() || m.mode != modeCommand {
		t.Errorf("Enter clears the acceptance: %+v", r)
	}
	m = typeInto(m, "b")
	if !strings.Contains(plainText(m.askArea()), "Clear the offer (3:45pm)?") {
		t.Errorf("b asks: %q", plainText(m.askArea()))
	}
	m = typeInto(m, "n") // n keeps it too
	if !m.routes[0].Offered() {
		t.Error("n keeps the offer")
	}
	m = typeInto(m, "b")
	m = typeInto(m, "y") // y clears it
	if r := m.routes[0]; r.Offered() || r.Accepted() {
		t.Errorf("y clears the offer: %+v", r)
	}
	m.routes[0].BidOfferedAt, m.routes[0].BidAcceptedAt = offerAt, offerAt.Add(25*time.Minute)
	m = typeInto(m, "b")
	if q := plainText(m.askArea()); !strings.Contains(q, "Clear the offer (3:45pm) and the acceptance (4:10pm)?") {
		t.Errorf("clearing the offer says it clears the acceptance too: %q", q)
	}
	m = press(m, tea.KeyEsc)
	if !m.routes[0].Offered() || !m.routes[0].Accepted() {
		t.Error("Esc keeps both")
	}
	m = typeInto(m, "b")
	m = press(m, tea.KeyEnter)
	if r := m.routes[0]; r.Offered() || r.Accepted() {
		t.Errorf("clearing the offer clears both: %+v", r)
	}
	// Accepting a route never marked offered offers too, at the same time, and says so.
	clockAt(&m, 17, 0)
	m = typeInto(m, "B")
	if m.closeInput.Prompt != "Accepted (and offered) at: " {
		t.Errorf("prompt = %q", m.closeInput.Prompt)
	}
	m = press(m, tea.KeyEnter)
	if r := m.routes[0]; !r.Offered() || !r.Accepted() || !r.BidOfferedAt.Equal(r.BidAcceptedAt) {
		t.Errorf("accepting also offers: %+v", r)
	}
	if !m.unsaved() {
		t.Error("a mark is an unsaved change")
	}
	// Esc leaves it alone.
	m.routes[0].BidOfferedAt, m.routes[0].BidAcceptedAt = time.Time{}, time.Time{}
	m = typeInto(m, "b")
	m = press(m, tea.KeyEsc)
	if m.mode != modeCommand || m.routes[0].Offered() || m.closeInput.Prompt != "Closed at: " {
		t.Errorf("Esc: mode %v, %+v, prompt %q", m.mode, m.routes[0], m.closeInput.Prompt)
	}
}

func TestABidTimeBeforePostedOrAnAcceptanceBeforeTheOfferOrOnAClosedRouteIsRefused(t *testing.T) {
	m := bidModel() // posted at 14:10
	clockAt(&m, 15, 45)
	m = typeInto(m, "b")
	m.closeInput.SetValue("1pm")
	m = press(m, tea.KeyEnter)
	if m.mode != modeBid || m.err == nil || !strings.Contains(m.err.Error(), "before the route was posted") || m.routes[0].Offered() {
		t.Fatalf("before posted: mode %v, err %v, %+v", m.mode, m.err, m.routes[0])
	}
	m.closeInput.SetValue("lunchtime")
	if m = press(m, tea.KeyEnter); m.mode != modeBid || m.err == nil {
		t.Errorf("not a time: mode %v, err %v", m.mode, m.err)
	}
	m.closeInput.SetValue("3pm")
	m = press(m, tea.KeyEnter)
	if m.mode != modeCommand || !m.routes[0].Offered() {
		t.Fatalf("a good time: mode %v, err %v", m.mode, m.err)
	}
	m = typeInto(m, "B")
	m.closeInput.SetValue("2:30pm") // before the offer at 3pm
	m = press(m, tea.KeyEnter)
	if m.mode != modeBid || m.err == nil || !strings.Contains(m.err.Error(), "before the offer") || m.routes[0].Accepted() {
		t.Fatalf("acceptance before the offer: mode %v, err %v", m.mode, m.err)
	}
	m.closeInput.SetValue("3pm") // the same time as the offer is fine
	m = press(m, tea.KeyEnter)
	if !m.routes[0].Accepted() {
		t.Errorf("acceptance at the offer time: %v", m.err)
	}
	// A closed route takes no bid.
	n := bidModel()
	n.routes[0].ClosedAt = posted.Add(time.Hour)
	n = typeInto(n, "b")
	n = typeInto(n, "B")
	if n.mode != modeCommand || n.routes[0].Offered() || !strings.Contains(n.status, "closed route takes no bid") {
		t.Errorf("closed: mode %v, %+v, %q", n.mode, n.routes[0], n.status)
	}
	// An offer changed to after the acceptance would break the order, so the form refuses it too.
	r := Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted, BidOfferedAt: posted.Add(3 * time.Hour), BidAcceptedAt: posted.Add(time.Hour)}
	if bidProblem(r) == nil || bidProblem(Route{PostedAt: posted, BidOfferedAt: posted.Add(-time.Hour)}) == nil || bidProblem(Route{PostedAt: posted, BidOfferedAt: posted}) != nil {
		t.Error("bidProblem")
	}
	if bidProblem(Route{PostedAt: posted, BidOfferedAt: BidUnknownTime, BidAcceptedAt: BidUnknownTime}) != nil {
		t.Error("times marked before they were kept are not compared")
	}
}

func TestTheBidTimesAreSavedInUTCReadBackLocalAndTheOldTrueFlagsStillLoad(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	offer := time.Date(2026, 11, 2, 15, 45, 0, 0, time.Local)
	if err := s.Save("x", []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, BidOfferedAt: offer, BidAcceptedAt: offer.Add(25 * time.Minute)}}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Load("x")
	if !got[0].BidOfferedAt.Equal(offer) || got[0].BidAcceptedAt.Sub(got[0].BidOfferedAt) != 25*time.Minute || BidClock(got[0].BidOfferedAt) != "3:45pm" {
		t.Errorf("round trip: %+v", got[0])
	}
	data := `{"name":"old","routes":[{"pay":40,"miles":10,"duration":3600000000000,"deliveries":2,"bidOffered":true,"bidAccepted":true},{"pay":40,"miles":10,"duration":3600000000000,"deliveries":2,"bidOffered":true}]}`
	if err := writeFile(s.Dir+"/old.json", data); err != nil {
		t.Fatal(err)
	}
	old, err := s.Load("old")
	if err != nil || !old[0].Offered() || !old[0].Accepted() || !old[1].Offered() || old[1].Accepted() {
		t.Fatalf("the booleans of earlier sets are flags that are set: %+v, %v", old, err)
	}
	if BidClock(old[0].BidOfferedAt) != "" || len(noteTexts(old[0])) == 0 || strings.Contains(strings.Join(noteTexts(old[0]), ","), "1970") {
		t.Errorf("no time to show for those: %q", noteTexts(old[0]))
	}
	if err := s.Save("old", old); err != nil {
		t.Fatal(err)
	}
	raw, _ := readFile(s.Dir + "/old.json")
	if strings.Contains(raw, `"bidOffered"`) || !strings.Contains(raw, `"bidOfferedAt"`) {
		t.Errorf("saved as times:\n%s", raw)
	}
}

func TestTheBidFlagsAreKeptByAnEditAndCopiedAndRefusedWhileSetsAreTogether(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	m := newModel(s)
	m.routes = []Route{{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted}, {Pay: 30, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted}}
	at := clockAt(&m, 15, 45)
	m.routes[0].BidOfferedAt, m.routes[0].BidAcceptedAt = at, at
	m.enterCommandMode()
	// An edit made in the form keeps the marks, with their times.
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fPay].SetValue("41")
	m.submit()
	if r := m.routes[0]; !r.Accepted() || r.Pay != 41 || r.BidAcceptedAt.Sub(at).Abs() > time.Minute {
		t.Errorf("edit: %+v", r)
	}
	// Copy and paste keep them.
	m.enterCommandMode()
	m = typeInto(m, "y")
	m = typeInto(m, "P")
	if last := m.routes[len(m.routes)-1]; !last.Accepted() {
		t.Errorf("paste: %+v", last)
	}
	// Read-only while several sets are shown.
	m.viewAll = true
	before := m.routes[1]
	m = typeInto(m, "b")
	m = typeInto(m, "B")
	if !reflect.DeepEqual(m.routes[1], before) || m.mode == modeBid || !strings.Contains(m.status, "Read-only") {
		t.Errorf("refused: %+v, mode %v, %q", m.routes[1], m.mode, m.status)
	}
}

func TestInTheFormSpaceSetsAFlagToNowTypingEditsItAndBlankClearsIt(t *testing.T) {
	m := newModel(Store{})
	clockAt(&m, 15, 45)
	m.inputs[fPosted].SetValue("2026-11-02 14:10")
	m.setFocus(fBidOffered)
	m = typeInto(m, " ")
	if got := m.inputs[fBidOffered].Value(); got != "3:45pm" || flagOn(m.inputs[fBidAccepted].Value()) {
		t.Fatalf("Space sets the time: %q / %q", got, m.inputs[fBidAccepted].Value())
	}
	m = press(m, tea.KeyTab)
	if m.focus != fBidAccepted {
		t.Fatalf("Tab goes on to the next flag: %d", m.focus)
	}
	clockAt(&m, 16, 10)
	m = typeInto(m, " ")
	if m.inputs[fBidAccepted].Value() != "4:10pm" || m.inputs[fBidOffered].Value() != "3:45pm" {
		t.Fatalf("accepting keeps the offer time: %q / %q", m.inputs[fBidOffered].Value(), m.inputs[fBidAccepted].Value())
	}
	// Typing edits: a typed time replaces the text, shown back the way it is held when the field is left.
	m.inputs[fBidAccepted].SetValue("")
	m = typeInto(m, "5pm")
	m = press(m, tea.KeyTab)
	if got := m.inputs[fBidAccepted].Value(); got != "5:00pm" {
		t.Errorf("a typed time is shown back: %q", got)
	}
	// Blank clears; clearing the offer clears the acceptance too.
	m.setFocus(fBidOffered)
	m.inputs[fBidOffered].SetValue("")
	m = press(m, tea.KeyTab)
	if flagOn(m.inputs[fBidOffered].Value()) || flagOn(m.inputs[fBidAccepted].Value()) {
		t.Errorf("clearing the offer clears both: %q / %q", m.inputs[fBidOffered].Value(), m.inputs[fBidAccepted].Value())
	}
	// Accepting alone offers at that time.
	m.setFocus(fBidAccepted)
	m.inputs[fBidAccepted].SetValue("4pm")
	m = press(m, tea.KeyTab)
	if m.inputs[fBidOffered].Value() != "4:00pm" || m.inputs[fBidAccepted].Value() != "4:00pm" {
		t.Errorf("an acceptance with no offer offers: %q / %q", m.inputs[fBidOffered].Value(), m.inputs[fBidAccepted].Value())
	}
	// A time that does not read is said so; a closed route refuses the flags.
	m.setFocus(fBidOffered)
	m.inputs[fBidOffered].SetValue("whenever")
	m = press(m, tea.KeyTab)
	if m.err == nil || !strings.Contains(m.err.Error(), "offer time") {
		t.Errorf("err = %v", m.err)
	}
	m.err = nil
	m.inputs[fClosed].SetValue("2026-11-02 16:00")
	m.setFocus(fBidAccepted)
	m.inputs[fBidAccepted].SetValue("")
	m = typeInto(m, " ")
	if m.inputs[fBidAccepted].Value() != "" || m.err == nil || !strings.Contains(m.err.Error(), "closed route takes no bid") {
		t.Errorf("a closed route takes no bid: %q, %v", m.inputs[fBidAccepted].Value(), m.err)
	}
}

func TestTheRouteAddedFromTheFormCarriesTheFlagTimesAndTheOrderIsChecked(t *testing.T) {
	m := newModel(Store{})
	m.now = func() time.Time { return posted.Add(2 * time.Hour) }
	fill := func(offer, accept string) model {
		m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2})
		m.inputs[fPosted].SetValue("2026-11-02 14:10")
		m.inputs[fBidOffered].SetValue(offer)
		m.inputs[fBidAccepted].SetValue(accept)
		m.mode, m.focus = modeForm, fFit
		return press(m, tea.KeyEnter)
	}
	m = fill("3pm", "3:30pm")
	if len(m.routes) != 1 || BidClock(m.routes[0].BidOfferedAt) != "3:00pm" || BidClock(m.routes[0].BidAcceptedAt) != "3:30pm" {
		t.Fatalf("the route: %+v (err %v)", m.routes, m.err)
	}
	if flagOn(m.inputs[fBidOffered].Value()) || flagOn(m.inputs[fBidAccepted].Value()) {
		t.Error("the next form starts with the flags clear")
	}
	m = fill("1pm", "") // before it was posted
	if len(m.routes) != 1 || m.err == nil || !strings.Contains(m.err.Error(), "before the route was posted") {
		t.Errorf("offer before posted: %d routes, %v", len(m.routes), m.err)
	}
	m = fill("4pm", "3pm") // accepted before the offer
	if len(m.routes) != 1 || m.err == nil || !strings.Contains(m.err.Error(), "before the offer") {
		t.Errorf("accept before the offer: %d routes, %v", len(m.routes), m.err)
	}
	m = fill("", "3pm") // an acceptance alone offers at that time
	if len(m.routes) != 2 || !m.routes[1].BidOfferedAt.Equal(m.routes[1].BidAcceptedAt) {
		t.Errorf("an acceptance alone: %d routes, %v", len(m.routes), m.err)
	}
}

func TestTheFlagsShowOneTimeAtATimeTheLatestAtRestAndTheFocusedOneToEdit(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	m := newModel(Store{})
	vendorLine := func() string { // the Carrier line: the flags are drawn after the Carrier value
		for _, l := range strings.Split(plainText(m.formView()), "\n") {
			if strings.Contains(l, "Carrier") {
				return l
			}
		}
		return ""
	}
	show := func(r Route) {
		r.Pay, r.Miles, r.Duration, r.Deliveries, r.PostedAt = 40, 10, time.Hour, 2, posted
		m.routes = []Route{r}
		m.enterCommandMode()
	}
	offer := time.Date(2026, 11, 2, 15, 45, 0, 0, posted.Location())
	accept := offer.Add(25 * time.Minute)
	// Nothing set: two dim flags, no words.
	show(Route{Carrier: "CVS"})
	form := m.formView()
	if line := vendorLine(); !strings.Contains(line, BidFlag+BidFlag) || strings.Contains(line, "offer") || strings.Contains(line, "pm") {
		t.Errorf("nothing set: %q", line)
	}
	if !strings.Contains(form, "2m"+BidFlag+"\x1b[0m") {
		t.Errorf("dim flags: %q", form)
	}
	// Offered only: a blue flag and "offer" with its time, no second flag.
	show(Route{Carrier: "A Rather Long Carrier Name Indeed", BidOfferedAt: offer})
	form = m.formView()
	line := vendorLine()
	if !strings.Contains(line, BidFlag+" offer 3:45pm") || strings.Contains(line, BidFlag+BidFlag) || strings.Contains(line, "accept") {
		t.Fatalf("offered only: %q", line)
	}
	if !strings.Contains(form, "38;5;33m"+BidFlag+"\x1b[0m") || !strings.Contains(form, "38;5;33moffer 3:45pm") {
		t.Errorf("blue flag and text: %q", form)
	}
	if i := strings.Index(line, BidFlag); lipgloss.Width(line[:i]) > vendorCellWidth+1+adviceColWidth || !strings.Contains(line, "Multi-pickup") {
		t.Errorf("a long vendor is cut so the flags fit before the next column: %q", line)
	}
	// Both set, resting: two flags and only the acceptance time; the offer time is hidden.
	show(Route{Carrier: "CVS", BidOfferedAt: offer, BidAcceptedAt: accept})
	form = m.formView()
	line = vendorLine()
	if !strings.Contains(line, BidFlag+BidFlag+" accept 4:10pm") || strings.Contains(line, "3:45pm") || strings.Contains(line, "offer") {
		t.Fatalf("accepted, resting: %q", line)
	}
	if !strings.Contains(form, "38;5;33m"+BidFlag) || !strings.Contains(form, "38;5;46m"+BidFlag) || !strings.Contains(form, "38;5;46maccept 4:10pm") {
		t.Errorf("blue flag, green flag, green text: %q", form)
	}
	// In the form: Tab to the offer flag and its time shows (editable); on to the acceptance and that shows instead.
	m.mode = modeForm
	m.loadForm(m.routes[0])
	m.setFocus(fBidOffered)
	line = vendorLine()
	if !strings.Contains(line, "offer 3:45pm") || strings.Contains(line, "4:10pm") {
		t.Errorf("focus on the offer shows the offer time: %q", line)
	}
	m = press(m, tea.KeyTab)
	line = vendorLine()
	if !strings.Contains(line, "accept 4:10pm") || strings.Contains(line, "3:45pm") {
		t.Errorf("focus on the acceptance shows its time and hides the offer's: %q", line)
	}
	if w := lipgloss.Width(line[strings.Index(line, BidFlag):strings.Index(line, "Multi-pickup")]); w > flagsCellWidth+2 {
		t.Errorf("the flags fit their room: %d cells", w)
	}
	// Typing in the shown time edits it.
	m.inputs[fBidAccepted].SetValue("")
	m = typeInto(m, "5pm")
	if line = vendorLine(); !strings.Contains(line, "accept 5pm") {
		t.Errorf("the typed text shows as it is typed: %q", line)
	}
	// An empty focused flag says how to set it.
	m.inputs[fBidAccepted].SetValue("")
	if line = vendorLine(); !strings.Contains(line, "Space: now") {
		t.Errorf("empty and focused: %q", line)
	}
	// Marked before the times were kept: the word, no time.
	show(Route{Carrier: "CVS", BidOfferedAt: BidUnknownTime, BidAcceptedAt: BidUnknownTime})
	if line = vendorLine(); !strings.Contains(line, BidFlag+BidFlag+" accepted") {
		t.Errorf("no time known: %q", line)
	}
}

func TestEditingARouteShowsItsFlagsAndAChangeInTheFormIsSaved(t *testing.T) {
	m := newModel(Store{})
	offer := time.Date(2026, 11, 2, 15, 45, 0, 0, posted.Location())
	m.routes = []Route{{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted, BidOfferedAt: offer}}
	m.enterCommandMode()
	m = typeInto(m, "e")
	if m.inputs[fBidOffered].Value() != "3:45pm" || flagOn(m.inputs[fBidAccepted].Value()) {
		t.Fatalf("e loads the flags as clock times on the posted day: %q %q", m.inputs[fBidOffered].Value(), m.inputs[fBidAccepted].Value())
	}
	clockAt(&m, 16, 10)
	m.setFocus(fBidAccepted)
	m = typeInto(m, " ")
	m.focus = fFit
	m = press(m, tea.KeyEnter)
	r := m.routes[0]
	if !r.Accepted() || !r.BidOfferedAt.Equal(offer) || BidClock(r.BidAcceptedAt) != "4:10pm" {
		t.Errorf("the edit sets accepted and keeps the offer time: %+v (err %v)", r, m.err)
	}
	// Another day shows its date.
	r.BidOfferedAt = offer.Add(24 * time.Hour)
	m.loadForm(r)
	if got := m.inputs[fBidOffered].Value(); got != "Nov 3 3:45pm" {
		t.Errorf("another day: %q", got)
	}
	back, err := bidTime(got0(m), posted)
	if err != nil || !back.Equal(r.BidOfferedAt) {
		t.Errorf("and it reads back: %v, %v", back, err)
	}
}

func got0(m model) string { return m.inputs[fBidOffered].Value() }

func writeFile(path, data string) error { return os.WriteFile(path, []byte(data), 0o644) }

func readFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	return string(b), err
}

// A bid is answered once: accepted or denied, never both. z is the denial, and it works like B.
func TestZDeniesAnOfferedBidInPlaceOfAcceptingItAndOnlyOneAnswerShows(t *testing.T) {
	m := bidModel()
	offerAt := clockAt(&m, 15, 45)
	m = typeInto(m, "b")
	m = press(m, tea.KeyEnter)

	clockAt(&m, 16, 10)
	m = typeInto(m, "z")
	if m.mode != modeBid || m.closeInput.Prompt != "Denied at: " {
		t.Fatalf("z asks: mode %v, %q", m.mode, m.closeInput.Prompt)
	}
	m = press(m, tea.KeyEnter)
	r := m.routes[0]
	if !r.Denied() || r.Accepted() || !r.BidOfferedAt.Equal(offerAt) || BidClock(r.BidDeniedAt) != "4:10pm" || !strings.Contains(m.status, "bid denied at 4:10pm") {
		t.Fatalf("denied, offer kept: %+v / %q", r, m.status)
	}
	if got := strings.Join(noteTexts(r), ","); !strings.Contains(got, BidDeniedMark+" bid denied 4:10pm") || strings.Contains(got, "offered") {
		t.Errorf("denied replaces offered in the notes: %q", got)
	}

	// Accepting it after all takes the denial away; the answer is one or the other.
	clockAt(&m, 16, 30)
	m = typeInto(m, "B")
	m = press(m, tea.KeyEnter)
	if r := m.routes[0]; !r.Accepted() || r.Denied() {
		t.Fatalf("accepting clears the denial: %+v", r)
	}
	m = typeInto(m, "z")
	m = press(m, tea.KeyEnter)
	if r := m.routes[0]; r.Accepted() || !r.Denied() {
		t.Fatalf("denying clears the acceptance: %+v", r)
	}

	// z on a denied bid asks before clearing, and the offer stays.
	m = typeInto(m, "z")
	if m.mode != modeBid || !m.bidClear || !strings.Contains(plainText(m.askArea()), "Clear the denial (4:30pm)") {
		t.Fatalf("z on a denial asks: %v %v %q", m.mode, m.bidClear, plainText(m.footer()))
	}
	m = press(m, tea.KeyEnter)
	if r := m.routes[0]; r.Denied() || !r.Offered() {
		t.Errorf("clearing the denial keeps the offer: %+v", r)
	}

	// Denying with no offer offers at the same time; the offer's own clearing takes the denial too.
	m.routes[0] = Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted}
	m = typeInto(m, "z")
	if m.closeInput.Prompt != "Denied (and offered) at: " {
		t.Errorf("prompt = %q", m.closeInput.Prompt)
	}
	m = press(m, tea.KeyEnter)
	if r := m.routes[0]; !r.Offered() || !r.Denied() || !r.BidOfferedAt.Equal(r.BidDeniedAt) {
		t.Fatalf("denial offers at that time: %+v", r)
	}
	m = typeInto(m, "b")
	m = press(m, tea.KeyEnter)
	if r := m.routes[0]; r.Offered() || r.Denied() {
		t.Errorf("clearing the offer clears the denial: %+v", r)
	}
}

func TestADenialBeforeTheOfferOrBesideAnAcceptanceIsRefusedAndItSavesAndShowsAsAnAlert(t *testing.T) {
	r := Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted,
		BidOfferedAt: posted.Add(time.Hour), BidDeniedAt: posted.Add(30 * time.Minute)}
	if err := bidProblem(r); err == nil || !strings.Contains(err.Error(), "denial") {
		t.Errorf("a denial before the offer: %v", err)
	}
	r.BidDeniedAt = posted.Add(2 * time.Hour)
	if err := bidProblem(r); err != nil {
		t.Errorf("a denial after the offer is fine: %v", err)
	}
	r.BidAcceptedAt = posted.Add(2 * time.Hour)
	if err := bidProblem(r); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Errorf("accepted and denied: %v", err)
	}

	// Saved in UTC and read back.
	r.BidAcceptedAt = time.Time{}
	st := Store{Dir: t.TempDir()}
	if err := st.Save("bids", []Route{r}); err != nil {
		t.Fatal(err)
	}
	back, err := st.Load("bids")
	if err != nil || len(back) != 1 || !back[0].Denied() || !back[0].BidDeniedAt.Equal(r.BidDeniedAt) {
		t.Fatalf("denial round trip: %+v %v", back, err)
	}

	// The alert.
	ws := Warnings([]Route{r}, []int{0}, DefaultSettings())
	found := false
	for _, w := range ws {
		found = found || w.Kind == AlertBidDenied
	}
	if !found {
		t.Errorf("no bid denied alert in %+v", ws)
	}
}

func TestInTheFormTheDenialTakesTheAcceptanceAwayAndTheTwoShareTheSecondFlag(t *testing.T) {
	m := newModel(Store{})
	clockAt(&m, 15, 45)
	m.inputs[fPosted].SetValue("2026-11-02 14:10")
	m.setFocus(fBidAccepted)
	m = typeInto(m, " ")
	if m.inputs[fBidAccepted].Value() != "3:45pm" || m.inputs[fBidOffered].Value() != "3:45pm" {
		t.Fatalf("accepting offers too: %q / %q", m.inputs[fBidOffered].Value(), m.inputs[fBidAccepted].Value())
	}
	m = press(m, tea.KeyTab)
	if m.focus != fBidDenied {
		t.Fatalf("Tab goes on from the acceptance to the denial: %d", m.focus)
	}
	clockAt(&m, 16, 10)
	m = typeInto(m, " ")
	if m.inputs[fBidDenied].Value() != "4:10pm" || flagOn(m.inputs[fBidAccepted].Value()) {
		t.Fatalf("Space denies and clears the acceptance: denied %q, accepted %q", m.inputs[fBidDenied].Value(), m.inputs[fBidAccepted].Value())
	}
	// Resting, the flags show the denial and not the acceptance.
	m = press(m, tea.KeyTab)
	view := plainText(m.flagsView(m.inputs[:]))
	if !strings.Contains(view, "deny 4:10pm") || strings.Contains(view, "accept") || strings.Count(view, BidFlag) != 2 {
		t.Errorf("flags = %q", view)
	}
	// Typing an acceptance over a denial takes the denial away.
	m.setFocus(fBidAccepted)
	m.inputs[fBidAccepted].SetValue("5pm")
	m = press(m, tea.KeyTab)
	if flagOn(m.inputs[fBidDenied].Value()) || m.inputs[fBidAccepted].Value() != "5:00pm" {
		t.Errorf("a typed acceptance replaces the denial: %q / %q", m.inputs[fBidAccepted].Value(), m.inputs[fBidDenied].Value())
	}
	// Clearing the offer clears the answer.
	m.setFocus(fBidDenied)
	m.inputs[fBidDenied].SetValue("6pm")
	m = press(m, tea.KeyTab)
	m.setFocus(fBidOffered)
	m.inputs[fBidOffered].SetValue("")
	m = press(m, tea.KeyTab)
	if flagOn(m.inputs[fBidAccepted].Value()) || flagOn(m.inputs[fBidDenied].Value()) {
		t.Errorf("clearing the offer clears both answers: %q / %q", m.inputs[fBidAccepted].Value(), m.inputs[fBidDenied].Value())
	}
}

// Entering a field that holds something, the first character typed clears it, and the suggestion starts over
// from that character. An arrow or Backspace first keeps the text to edit.
func TestTheFirstCharacterTypedInAFilledFieldClearsItAndSuggestsAnArrowEditsInstead(t *testing.T) {
	m := newModel(Store{})
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "Walmart", Origin: "Largo, MD", PostedAt: posted})
	m.inputs[fVendor].SetSuggestions([]string{"CVS", "Walmart"})

	m.setFocus(fVendor)
	m = typeInto(m, "C")
	if got := m.inputs[fVendor].Value(); got != "C" || m.inputs[fVendor].CurrentSuggestion() != "CVS" {
		t.Fatalf("typing at the start clears and suggests: %q / %q", got, m.inputs[fVendor].CurrentSuggestion())
	}
	m = typeInto(m, "x") // only the first character clears
	if got := m.inputs[fVendor].Value(); got != "Cx" {
		t.Errorf("the second character adds: %q", got)
	}

	m.setFocus(fPay)
	m = typeInto(m, "5")
	if got := m.inputs[fPay].Value(); got != "5" {
		t.Errorf("a number field clears too: %q", got)
	}

	m.setFocus(fMiles)
	m = press(m, tea.KeyRight)
	m = typeInto(m, "9")
	if got := m.inputs[fMiles].Value(); got != "190" { // the arrow moved past the 1
		t.Errorf("an arrow first edits what is there: %q", got)
	}
}

func TestShiftFConfirmsATightFitAndItTurnsTheAlertGreenAndTheFormFlagSetsAndClearsIt(t *testing.T) {
	m := bidModel()
	m.routes[0].Fit = FitTight
	at := clockAt(&m, 15, 45)
	level := func() AlertLevel { return LevelFor(AlertTight, m.routes[0], m.settings) }
	if level() != LevelReview {
		t.Fatalf("a tight fit is yellow until confirmed: %v", level())
	}
	m = typeInto(m, "F")
	if r := m.routes[0]; !r.FitConfirmed() || !r.FitConfirmedAt.Equal(at) || level() != LevelAccepted || !strings.Contains(m.status, "confirmed at 3:45pm") {
		t.Fatalf("c confirms: %+v / %q", m.routes[0], m.status)
	}
	if got := strings.Join(noteTexts(m.routes[0]), ","); !strings.Contains(got, "fit confirmed 3:45pm") {
		t.Errorf("notes = %q", got)
	}
	m = typeInto(m, "F")
	if m.routes[0].FitConfirmed() {
		t.Errorf("F again clears it")
	}
	// Any fit can be confirmed, but an easy fit has no alert to lose.
	m.routes[0].Fit = FitEasy
	m = typeInto(m, "F")
	if !m.routes[0].FitConfirmed() || hasKind(RowAlerts(Warnings(m.routes, []int{0}, m.settings))[1], AlertTight) {
		t.Errorf("an easy fit is confirmed with no alert: %+v", m.routes[0])
	}
	m = typeInto(m, "F") // clear it again
	// A fit that is no stays its red alert, confirmed or not.
	m.routes[0].Fit = FitNo
	m = typeInto(m, "F")
	if !m.routes[0].FitConfirmed() || !hasKind(RowAlerts(Warnings(m.routes, []int{0}, m.settings))[1], AlertNoFit) {
		t.Errorf("a no fit keeps its alert: %+v", m.routes[0])
	}

	// Saved in UTC and read back.
	r := Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted, Fit: FitTight, FitConfirmedAt: at}
	st := Store{Dir: t.TempDir()}
	if err := st.Save("fit", []Route{r}); err != nil {
		t.Fatal(err)
	}
	back, err := st.Load("fit")
	if err != nil || len(back) != 1 || !back[0].FitConfirmed() || !back[0].FitConfirmedAt.Equal(at) {
		t.Fatalf("round trip: %+v %v", back, err)
	}

	// In the form: Tab from Fit goes to the flag, for any fit; Space sets now.
	f := newModel(Store{})
	clockAt(&f, 16, 10)
	f.inputs[fPosted].SetValue("2026-11-02 14:10")
	f.inputs[fFit].SetValue("easy")
	f.setFocus(fFit)
	f = press(f, tea.KeyTab)
	if f.focus != fFitConfirmed {
		t.Fatalf("the fit's confirmation is next, even for an easy fit: %d", f.focus)
	}
	f = typeInto(f, " ")
	if got := f.inputs[fFitConfirmed].Value(); got != "4:10pm" {
		t.Fatalf("Space sets now: %q", got)
	}
	if v := plainText(f.fitFlagView(f.inputs[:])); !strings.Contains(v, "confirmed") {
		t.Errorf("flag = %q", v)
	}
	f = press(f, tea.KeyTab)
	if f.focus != fPosted {
		t.Errorf("Posted follows the confirmation: %d", f.focus)
	}
}

func TestAnUnknownOrQuestionFitIsAMagentaAlertUntilConfirmedThenAGreenOne(t *testing.T) {
	s := DefaultSettings()
	for _, f := range []Fit{FitUnsure} { // ? is the unknown fit; a blank one is missing required info
		r := Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted, Fit: f, HeaviestLb: 10}
		kinds := func() []AlertKind { return RowAlerts(Warnings([]Route{r}, []int{0}, s))[1] }
		if got := kinds(); !hasKind(got, AlertFitUnsure) || hasKind(got, AlertTight) || LevelFor(AlertFitUnsure, r, s) != LevelUnsure || AlertFitUnsure.Symbol() != AlertTight.Symbol() {
			t.Fatalf("fit %q: unconfirmed alert %v", f, got)
		}
		r.FitConfirmedAt = posted
		if got := kinds(); hasKind(got, AlertFitUnsure) || !hasKind(got, AlertTight) || LevelFor(AlertTight, r, s) != LevelAccepted {
			t.Errorf("fit %q: confirmed alert %v", f, got)
		}
	}
	// A blank fit is missing required info, and the form refuses it.
	r := Route{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: posted}
	if got := RowAlerts(Warnings([]Route{r}, []int{0}, s))[1]; !hasKind(got, AlertRequired) || hasKind(got, AlertFitUnsure) {
		t.Errorf("a blank fit is missing required info: %v", got)
	}
}
