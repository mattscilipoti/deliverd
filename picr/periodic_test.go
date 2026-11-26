// Tests for the periodic actions: due dates and their rules, time in words, the block shown for the
// focused field of the costs screen, Ctrl+T and Ctrl+G, and the saved checked dates.

package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func d(y int, mo time.Month, day int) time.Time { return time.Date(y, mo, day, 9, 30, 0, 0, time.UTC) }

func TestTimeInWords(t *testing.T) {
	now := d(2026, 11, 2)
	for _, c := range []struct {
		t    time.Time
		want string
	}{
		{d(2026, 11, 2), "today"}, {d(2026, 11, 3), "tomorrow"}, {d(2026, 11, 1), "yesterday"},
		{d(2026, 11, 7), "in 5 days"}, {d(2026, 11, 20), "in 2 weeks"}, {d(2026, 12, 20), "in 6 weeks"},
		{d(2027, 1, 20), "in 2 months"}, {d(2027, 8, 6), "in 9 months"}, {d(2027, 10, 31), "in 1 year"}, {d(2027, 11, 3), "in 1 year"},
		{d(2026, 10, 30), "3 days ago"}, {d(2026, 10, 12), "3 weeks ago"}, {d(2026, 8, 1), "3 months ago"},
		{d(2025, 11, 1), "1 year ago"},
	} {
		if got := timeInWords(now, c.t); got != c.want {
			t.Errorf("timeInWords(%s) = %q, want %q", c.t.Format(dateFmt), got, c.want)
		}
	}
	// The time of day does not matter.
	if got := timeInWords(d(2026, 11, 2), time.Date(2026, 11, 3, 0, 0, 1, 0, time.UTC)); got != "tomorrow" {
		t.Errorf("got %q", got)
	}
}

func TestNextDueRules(t *testing.T) {
	byID := map[string]Periodic{}
	for _, p := range PeriodicItems {
		byID[p.ID] = p
	}
	for _, c := range []struct {
		id       string
		last     time.Time
		wantNext time.Time
		describe string
	}{
		{"gas", d(2026, 11, 1), d(2026, 11, 8), "weekly"},
		{"costs", d(2026, 10, 31), d(2027, 1, 31), "every 3 months"},
		{"irs", d(2026, 10, 31), d(2027, 1, 1), "after October, the next January 1"},
		{"irs", d(2027, 1, 1), d(2027, 7, 1), "checked on January 1, the next July 1"},
		{"irs", d(2027, 3, 15), d(2027, 7, 1), "in spring, July 1"},
		{"mpg", d(2026, 10, 31), d(2027, 10, 31), "yearly"},
		{"maint", time.Time{}, byID["maint"].FirstDue, "never checked: the first due date"},
		{"maint", d(2027, 2, 1), byID["maint"].FirstDue, "checked early: does not count, still the first due date"},
		{"maint", d(2027, 9, 1), d(2028, 9, 1), "checked after it: a year later"},
	} {
		got := byID[c.id].NextDue(c.last)
		if got.Format(dateFmt) != c.wantNext.Format(dateFmt) {
			t.Errorf("%s (%s): next = %s, want %s", c.id, c.describe, got.Format(dateFmt), c.wantNext.Format(dateFmt))
		}
	}
	if got := byID["gas"].NextDue(time.Time{}); !got.IsZero() {
		t.Errorf("never done should be due at once (the zero time), got %v", got)
	}
}

func TestStateOf(t *testing.T) {
	now := d(2026, 11, 2)
	for next, want := range map[time.Time]dueState{
		d(2026, 11, 1): dueOverdue, d(2026, 11, 2): dueNow, d(2026, 11, 9): dueSoon, d(2026, 11, 10): dueOK,
	} {
		if got := stateOf(now, next); got != want {
			t.Errorf("stateOf(%s) = %v, want %v", next.Format(dateFmt), got, want)
		}
	}
}

func costsAt(t *testing.T, field int) model {
	t.Setenv(eiaKeyEnv, "")
	m := gasModel(t, &fakeGas{})
	m.mode = modeCommand
	m = typeInto(m, "g")
	for m.costFocus != field {
		m = press(m, tea.KeyTab)
	}
	return m
}

// squash collapses runs of spaces, so a test reads the table's words and not its column widths.
func squash(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", " \n ")), " ")
}

func TestThePeriodicTableIsFormattedLikeTheRoutesTable(t *testing.T) {
	m := costsAt(t, 2) // IRS
	v := squash(plainText(m.View()))
	for _, want := range []string{
		"Periodic: soonest due first (2 due)",
		"# Periodic how every last done next due",
		"1 Gas price auto weekly never now",
		"2 Vendor names manual 3 months never now", // never run: due until Ctrl+T or the first -vendors check
		"3 IRS rate manual Jan/Jul 26-10-31 (2 days ago) 27-01-01 (in 2 months)",
		"4 Fed tax auto yearly 26-11-16 (in 2 weeks) 27-01-01 (in 2 months)",
		"6 Costs check manual 3 months 26-10-31 (2 days ago) 27-01-31 (in 3 months)",
		"8 Maintenance manual yearly never 27-08-06 (in 9 months)",
		"10 Your mpg manual yearly 26-10-31 (2 days ago) 27-10-31 (in 1 year)",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("periodic table is missing %q:\n%s", want, v)
		}
	}
	// A blank line separates the dim line from the heading band, as in the routes table.
	if !strings.Contains(plainText(m.periodicTable()), "due or late.\n\n#") {
		t.Errorf("no blank line before the headings:\n%s", plainText(m.periodicTable()))
	}
}

var sgrParams = regexp.MustCompile("\x1b\\[([0-9;]*)m")

// underlined is the rows of the table drawn underlined: the ones for the cost you are on.
func underlined(t *testing.T, m model) []string {
	t.Helper()
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	var out []string
	for _, l := range strings.Split(m.periodicTable(), "\n") {
		for _, sgr := range sgrParams.FindAllStringSubmatch(l, -1) {
			if slices.Contains(strings.Split(sgr[1], ";"), "4") { // 4 is underline
				out = append(out, plainText(l))
				break
			}
		}
	}
	return out
}

func TestTheRowsForTheFocusedCostAreUnderlinedAndTheBandIsReversed(t *testing.T) {
	m := costsAt(t, 2) // IRS
	if got := underlined(t, m); len(got) != 1 || !strings.Contains(got[0], "IRS rate") {
		t.Errorf("underlined rows = %q, want only the IRS rate", got)
	}
	m = press(m, tea.KeyShiftTab) // gas: two items
	if got := underlined(t, m); len(got) != 2 || !strings.Contains(strings.Join(got, "|"), "Gas price") || !strings.Contains(strings.Join(got, "|"), "AAA default") {
		t.Errorf("underlined rows = %q, want gas price and AAA default", got)
	}
	m = costsAt(t, 4) // home state: no item
	if got := underlined(t, m); len(got) != 0 {
		t.Errorf("underlined rows = %q for a cost with no periodic item", got)
	}
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	if band := strings.Split(m.periodicTable(), "\n")[3]; !strings.Contains(band, "\x1b[1;7m") && !strings.Contains(band, "\x1b[7;1m") && !strings.Contains(band, "\x1b[7m") {
		t.Errorf("the headings are not a reversed band: %q", band)
	}
}

func TestOnlyTheFocusedCostShowsItsDetailAndWhereToCheck(t *testing.T) {
	m := costsAt(t, 2) // IRS
	v := squash(plainText(m.View()))
	for _, want := range []string{"irs.gov/tax-professionals/standard-mileage-rates", "never gas on top of it",
		"IRS rate: check irs.gov/tax-professionals/standard-mileage-rates", "Ctrl+T checked today", costsMD} {
		if !strings.Contains(v, want) {
			t.Errorf("IRS detail is missing %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "Ctrl+G update now") {
		t.Error("IRS can't be updated by code, so Ctrl+G is not offered")
	}
	for _, other := range []string{"fueleconomy.gov, 2013 Toyota", "gasprices.aaa.com", "NOT measured"} {
		if strings.Contains(v, other) {
			t.Errorf("another cost's detail %q is showing:\n%s", other, v)
		}
	}
	m = press(m, tea.KeyShiftTab) // gas
	v = squash(plainText(m.View()))
	for _, want := range []string{"gasprices.aaa.com/?state=DC", "Ctrl+G update now", "runs itself once there is an EIA key", "AAA default: check gasprices.aaa.com"} {
		if !strings.Contains(v, want) {
			t.Errorf("gas detail is missing %q:\n%s", want, v)
		}
	}
	m = costsAt(t, 3) // wear
	if v := squash(plainText(m.View())); !strings.Contains(v, "NOT measured") || !strings.Contains(v, "Maintenance: check your service records") {
		t.Errorf("wear detail:\n%s", v)
	}
	m = costsAt(t, 0)
	if v := squash(plainText(m.View())); !strings.Contains(v, "first published as 42") {
		t.Errorf("mpg detail:\n%s", v)
	}
}

func TestTheTableCountsWhatIsDueAndTheMainScreenWarnsOfManualItems(t *testing.T) {
	m := costsAt(t, 0)
	m.now = func() time.Time { return d(2027, 1, 5) }
	v := squash(plainText(m.View()))
	if !strings.Contains(v, "(5 due)") || !strings.Contains(v, "27-01-01 (4 days late)") {
		t.Errorf("after January 1:\n%s", v)
	}
	w := m.periodicWarning()
	if !strings.Contains(w, "IRS rate") || !strings.Contains(w, "Fed tax") || !strings.Contains(w, "MD tax") || strings.Contains(w, "Gas price") || strings.Contains(w, "Costs check") {
		t.Errorf("main-screen warning = %q; want the IRS check, and not the auto gas price or the costs review", w)
	}
	// Soonest first: the never-done gas price, then the overdue one.
	if i, j := strings.Index(v, "Gas price"), strings.Index(v, "IRS rate manual"); i < 0 || j < 0 || i > j {
		t.Errorf("rows are not soonest first:\n%s", v)
	}
}

func TestCtrlTMarksCheckedAndSavesIt(t *testing.T) {
	m := costsAt(t, 2)
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlT})
	m = nm.(model)
	if !strings.Contains(m.status, "IRS rate checked 26-11-02, next due 27-01-01 (in 2 months)") {
		t.Errorf("status = %q", m.status)
	}
	if got := m.checked["irs"]; !got.Equal(m.now()) {
		t.Errorf("checked = %v", m.checked)
	}
	// Checked today moves the next date out: from the last Jan 1 / Jul 1 rule, after today.
	if v := squash(plainText(m.View())); !strings.Contains(v, "26-11-02 (today) 27-01-01 (in 2 months)") {
		t.Errorf("table after checking:\n%s", v)
	}
	if again := newModel(m.store); !again.checked["irs"].Equal(m.now()) {
		t.Errorf("not saved: %v", again.checked)
	}
	// A field with nothing periodic does nothing.
	m2 := costsAt(t, 4)
	nm, _ = m2.Update(tea.KeyMsg{Type: tea.KeyCtrlT})
	if m3 := nm.(model); m3.status != "" || len(m3.checked) != 0 {
		t.Errorf("status=%q checked=%v for a field with no periodic item", m3.status, m3.checked)
	}
}

func TestCtrlGRunsTheGasFetchOrSaysWhereToCheck(t *testing.T) {
	g := &fakeGas{key: true, price: GasPrice{Dollars: 3.15, Area: "PADD 1B", Period: "2026-10-26"}}
	t.Setenv(eiaKeyEnv, "")
	m := gasModel(t, g)
	m.mode = modeCommand
	m = typeInto(m, "g")
	m = press(m, tea.KeyTab) // gas
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlG})
	m = nm.(model)
	if cmd == nil || !strings.Contains(m.status, "Looking up") {
		t.Fatalf("cmd=%v status=%q; want the gas lookup to start", cmd != nil, m.status)
	}
	m.applyGas(gasMsgFrom(cmd).(gasMsg))
	if g.calls != 1 || m.settings.GasPerGal != 3.15 || m.settings.GasFetched.IsZero() {
		t.Errorf("calls=%d settings=%+v", g.calls, m.settings)
	}
	m = press(m, tea.KeyTab) // IRS
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlG})
	m = nm.(model)
	if gasMsgFrom(cmd) != nil || !strings.Contains(m.status, "irs.gov/tax-professionals/standard-mileage-rates") || !strings.Contains(m.status, "Ctrl+T") {
		t.Errorf("fetched=%v status=%q; want where to check", gasMsgFrom(cmd) != nil, m.status)
	}
}

func TestPeriodicLinesFitEightyColumns(t *testing.T) {
	m := costsAt(t, 0)
	m.now = func() time.Time { return d(2028, 3, 1) } // everything overdue: the longest wording
	for field := 0; field <= firstTaxField+3; field++ {
		for m.costFocus != field {
			m = press(m, tea.KeyTab)
		}
		for _, l := range strings.Split(m.periodicTable()+m.periodicCheck(field)+m.costDetail(field), "\n") {
			if w := lipgloss.Width(plainText(l)); w > 80 {
				t.Errorf("field %d: %d cells wide: %q", field, w, plainText(l))
			}
		}
	}
}

func TestOldCheckedDatesFileIsIgnoredNotFatal(t *testing.T) {
	st := Store{Dir: t.TempDir()}
	if got, err := st.LoadPeriodic(); err != nil || len(got) != 0 {
		t.Errorf("no file: %v, %v", got, err)
	}
	if err := st.SavePeriodic(map[string]time.Time{"irs": d(2026, 11, 2)}); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.LoadPeriodic(); !got["irs"].Equal(d(2026, 11, 2)) {
		t.Errorf("round trip: %v", got)
	}
	if names, _ := st.List(); len(names) != 0 {
		t.Errorf("the periodic file shows as a saved set: %v", names)
	}
}
