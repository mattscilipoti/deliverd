package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// with24 runs a test with clock times shown as 15:45, and puts the format back.
func with24(t *testing.T) {
	t.Helper()
	old := Clock24
	Clock24 = true
	t.Cleanup(func() { Clock24 = old })
}

func TestTheClockSettingDefaultsTo24HourAndIsValidated(t *testing.T) {
	if DefaultSettings().TimeFormat != Clock24Hour {
		t.Errorf("default = %q", DefaultSettings().TimeFormat)
	}
	dir := t.TempDir()
	os := Store{Dir: dir}
	if err := writeFile(dir+"/"+settingsFile, `{"mpg":40,"gasPerGal":3,"irsPerMile":0.7,"wearPerMile":0.1,"basis":2,"updatedAt":"2026-10-31T00:00:00Z"}`); err != nil {
		t.Fatal(err)
	}
	if got, err := os.LoadSettings(); err != nil || got.TimeFormat != Clock24Hour {
		t.Errorf("a file from before the setting: %q, %v", got.TimeFormat, err)
	}
	if (Settings{MPG: 40, TimeFormat: "military"}).Validate() == nil || (Settings{MPG: 40, TimeFormat: Clock12Hour}).Validate() != nil {
		t.Error(`timeFormat must be "24-hour" or "12-hour"`)
	}
	old := Clock24
	defer func() { Clock24 = old }()
	SetClock(Clock12Hour)
	if Clock24 {
		t.Error("12-hour turns it off")
	}
	SetClock("")
	SetClock("nonsense")
	if Clock24 {
		t.Error("blank and unknown leave it alone")
	}
	SetClock(Clock24Hour)
	if !Clock24 {
		t.Error("24-hour turns it on")
	}
}

func TestClockTimesAreShownAs24HourWhenSetAndStillReadEitherWay(t *testing.T) {
	at := time.Date(2026, 11, 2, 15, 45, 0, 0, time.Local)
	ref := time.Date(2026, 11, 2, 9, 0, 0, 0, time.Local)
	twelve := []string{FormatWhen(at, ref), whenInput(at), BidClock(at), postedText(postedNum(Route{PostedAt: at}))}
	if twelve[0] != "3:45pm" || !strings.HasPrefix(twelve[1], "2026-11-02 3:45pm") || twelve[2] != "3:45pm" || twelve[3] != "11/2 3:45p" {
		t.Fatalf("12-hour: %q", twelve)
	}
	with24(t)
	got := []string{FormatWhen(at, ref), FormatWhen(at, ref.AddDate(0, 0, -1)), whenInput(at), BidClock(at), postedText(postedNum(Route{PostedAt: at}))}
	if got[0] != "15:45" || got[1] != "Nov 2 15:45" || !strings.HasPrefix(got[2], "2026-11-02 15:45 ") || got[3] != "15:45" || got[4] != "11/2 15:45" {
		t.Errorf("24-hour: %q", got)
	}
	// What is shown is read back, and so are the 12-hour forms.
	for _, in := range []string{whenInput(at), "15:45", "3:45pm", "2026-11-02 3:45pm"} {
		back, err := ParseWhen(in, ref)
		if err != nil || !back.Equal(at) {
			t.Errorf("%q reads as %v, %v", in, back, err)
		}
	}
	if postedHint() != "15:45 or 11/2 15:00" {
		t.Errorf("hint = %q", postedHint())
	}
}

func TestTheFormAndNotesShow24HourTimes(t *testing.T) {
	with24(t)
	m := newModel(Store{})
	offer := time.Date(2026, 11, 2, 15, 45, 0, 0, time.Local)
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Vendor: "CVS", PostedAt: offer.Add(-time.Hour), BidOfferedAt: offer, BidAcceptedAt: offer.Add(25 * time.Minute)}}
	m.enterCommandMode()
	if form := plainText(m.formView()); !strings.Contains(form, BidFlag+BidFlag+" accept 16:10") || strings.Contains(form, "15:45") || !strings.Contains(form, "2026-11-02 14:45") {
		t.Errorf("form:\n%s", form)
	}
	if got := strings.Join(noteTexts(m.routes[0]), ","); !strings.Contains(got, "bid accepted 16:10") {
		t.Errorf("notes = %q", got)
	}
	// A time typed in 12-hour form is shown back in 24-hour when the field is left.
	n := newModel(Store{})
	n.now = func() time.Time { return offer }
	n.setFocus(fPosted)
	n.inputs[fPosted].SetValue("3pm")
	n.setFocus(fPay)
	if got := n.inputs[fPosted].Value(); !strings.HasPrefix(got, "2026-11-02 15:00 ") {
		t.Errorf("Posted = %q", got)
	}
	if h := plainText(newModel(Store{}).formView()); !strings.Contains(h, "15:45 or 11/2 15:00") {
		t.Errorf("the Posted hint:\n%s", h)
	}
	// The close prompt starts with the time in the format shown.
	c := newModel(Store{})
	c.now = func() time.Time { return offer }
	c.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, PostedAt: offer.Add(-time.Hour)}}
	c.enterCommandMode()
	c = typeInto(c, "u")
	if c.closeInput.Value() != "15:45" {
		t.Errorf("close prompt = %q", c.closeInput.Value())
	}
	_ = tea.KeyMsg{}
}

func TestAMonthAndDayWithAClockTimeIsReadSoATimeOnAnotherDayShowsBackAsTyped(t *testing.T) {
	base := time.Date(2026, 11, 2, 14, 10, 0, 0, time.Local)
	for in, want := range map[string]time.Time{
		"Nov 3 15:45":   time.Date(2026, 11, 3, 15, 45, 0, 0, time.Local),
		"nov 3 3:45pm":  time.Date(2026, 11, 3, 15, 45, 0, 0, time.Local),
		"Dec 24 8:00am": time.Date(2026, 12, 24, 8, 0, 0, 0, time.Local),
	} {
		if got, err := ParseWhen(in, base); err != nil || !got.Equal(want) {
			t.Errorf("%q reads as %v, %v", in, got, err)
		}
	}
	if _, err := ParseWhen("Foo 3 15:45", base); err == nil {
		t.Error("not a month")
	}
}
