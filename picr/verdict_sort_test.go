package main

import (
	tea "github.com/charmbracelet/bubbletea"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestTheVerdictIsTheFirstAndDefaultSort(t *testing.T) {
	if ProductionSort != SortVerdict || SortVerdict != 0 || SortVerdict.String() != "verdict" {
		t.Fatalf("production sort %v, verdict key %d %q", ProductionSort, SortVerdict, SortVerdict.String())
	}
	was := DefaultSort
	DefaultSort = ProductionSort // the other tests pin net $/hr; this one starts as the program does
	defer func() { DefaultSort = was }()
	m := newModel(Store{})
	if m.sort != SortVerdict {
		t.Errorf("starts ranked by %v", m.sort)
	}
	m = press(m, tea.KeyEsc)
	m.routes = []Route{{Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 1}}
	if v := plainText(m.table()); !strings.Contains(v, "ranked by verdict") {
		t.Errorf("the title does not say the ranking:\n%s", v)
	}
	m = typeInto(m, "s") // the verdict is the first of the cycle: s goes on to net $/hr
	if m.sort != SortNetPerHour {
		t.Errorf("s from the verdict gave %v", m.sort)
	}
}

// verdictRoutes: six routes of one vendor with net $/hr 50, 45, 25, 22, 5 and 3 on the simple basis, posted days apart so
// none is taken for another's repeat; the best one by net $/hr has a fit that is not known, which lowers its verdict.
func verdictRoutes() []Route {
	var rs []Route
	for i, pay := range []float64{52, 47, 27, 24, 7, 5} {
		r := offer("V", 10, 1, pay)
		r.Fit = FitEasy
		r.PostedAt = time.Date(2026, 11, 1+3*i, 12, 0, 0, 0, time.Local)
		rs = append(rs, r)
	}
	rs[0].Fit = FitUnchecked // "?": the fit is not available, which is an alert until confirmed
	return rs
}

func TestTheVerdictSortPutsTakeBeforeFairBeforeSkipAndNetPerHourDecidesWithinOne(t *testing.T) {
	m := newModel(Store{})
	m.settings = simpleSettings()
	m.settings.NetHrTarget = 40
	m.routes = verdictRoutes()
	m = press(m, tea.KeyEsc)
	pays := func(m model) []float64 {
		var got []float64
		for _, i := range m.ranked() {
			got = append(got, m.routes[i].Pay)
		}
		return got
	}
	m.sort = SortNetPerHour
	if got := pays(m); got[0] != 52 || got[1] != 47 {
		t.Fatalf("by net $/hr: %v", got)
	}
	m.sort = SortVerdict
	// 47 is the only Take (52 is lowered to Fair by its unknown fit); then the Fairs by net $/hr (52, 27, 24); then the Skips.
	want := []float64{47, 52, 27, 24, 7, 5}
	got := pays(m)
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("by verdict: %v, want %v", got, want)
		}
	}
	// A route that is closed, or that does not fit, still sinks below the rest, whatever its verdict.
	m.routes[1].Fit = FitNo
	m.routes[2].ClosedAt = time.Now()
	got = pays(m)
	if got[len(got)-1] != 47 && got[len(got)-2] != 47 || got[0] == 47 || got[0] == 27 {
		t.Errorf("a route that does not fit or is closed is not at the bottom: %v", got)
	}
	// The advice column shows the same verdicts the order is made from.
	m.routes = verdictRoutes()
	v, ok := RouteVerdict(m.routes[1], m.routes, nil, m.settings, nil)
	if !ok || v != verdictTake {
		t.Errorf("the verdict of the 47 route: %v %v", v, ok)
	}
}

func TestTheTopRowIsNoLongerDrawnGreen(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(profile)
	m := newModel(Store{})
	m.settings = simpleSettings()
	m.settings.NetHrTarget = 1000 // nothing is over the line: the verdict is Fair (yellow), so no green anywhere in the row
	m.routes = []Route{offer("V", 10, 1, 40)}
	m = press(m, tea.KeyEsc)
	for _, l := range strings.Split(m.table(), "\n") {
		if strings.Contains(plainText(l), "→V") || strings.Contains(plainText(l), "V ") && strings.HasPrefix(plainText(l), "1") {
			if strings.Contains(l, "\x1b[1;32m") || strings.Contains(l, "\x1b[32m") {
				t.Errorf("the first row is green: %q", l)
			}
		}
	}
	if strings.Contains(m.table(), "\x1b[1;32m") {
		t.Errorf("something in the table is bold green")
	}
}

func TestTheAdviceAndSortColoursAdaptToTheTerminalBackground(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(profile)
	dark := lipgloss.HasDarkBackground()
	defer lipgloss.SetHasDarkBackground(dark)
	for _, c := range []struct {
		darkBG                    bool
		take, fair, skip, arrowBG string
	}{
		{true, "38;5;46", "38;5;220", "38;5;203", "48;5;130"},  // black: bright colours, and the reversed band is light, so a dark amber arrow
		{false, "38;5;28", "38;5;172", "38;5;160", "48;5;220"}, // white: darker colours, and the reversed band is dark, so a bright gold arrow
	} {
		lipgloss.SetHasDarkBackground(c.darkBG)
		for word, want := range map[string]string{"Take": c.take, "Fair": c.fair, "Skip": c.skip} {
			if got := adviceStyle(word).Bold(true).Render(word); !strings.Contains(got, want) {
				t.Errorf("dark %v, %s: %q does not contain %q", c.darkBG, word, got, want)
			}
		}
		m := newModel(Store{})
		m.routes = []Route{offer("V", 10, 1, 40)}
		m = press(m, tea.KeyEsc)
		m.sort = SortPay
		if table := m.table(); !strings.Contains(table, c.arrowBG) {
			t.Errorf("dark %v: the sort arrow is not %s", c.darkBG, c.arrowBG)
		}
	}
}

func TestTheCarrierLineHasTheVerdictIconBeforeTheBidFlagsAndNoEllipsisForAShortCarrier(t *testing.T) {
	m := newModel(Store{})
	m.settings = simpleSettings()
	m.settings.NetHrTarget = 10 // a Take
	r := offer("V", 10, 1, 40)
	r.Carrier = "Roadie"
	m.routes = []Route{r}
	m = press(m, tea.KeyEsc)
	line := func(m model) string {
		for _, l := range strings.Split(plainText(m.formView()), "\n") {
			if strings.HasPrefix(l, "Carrier") {
				return l
			}
		}
		return ""
	}
	l := line(m)
	icon, flag := strings.Index(l, "▲"), strings.Index(l, BidFlag)
	if icon < 0 || flag < 0 || icon > flag || strings.Contains(l[:flag], "…") {
		t.Errorf("a Take, a short carrier: %q", l)
	}
	if !strings.Contains(l, "Roadie ▲ ") && !strings.Contains(l, "Roadie") {
		t.Errorf("the carrier is missing: %q", l)
	}
	// Fair and Skip show their own icons; a long carrier is still cut.
	m.settings.NetHrTarget = 1000
	if l = line(m); !strings.Contains(l, "►") {
		t.Errorf("a Fair: %q", l)
	}
	m.routes[0].Carrier = "A Rather Long Carrier Name Indeed"
	if l = line(m); !strings.Contains(l, "…") {
		t.Errorf("a long carrier is cut: %q", l)
	}
	// While a route is typed, its icon is for the route as typed, and there is none until it reads.
	m = press(m, tea.KeyEsc)
	m.clearForm()
	m.mode = modeForm
	if l = line(m); strings.ContainsAny(l, "▲►▼") {
		t.Errorf("an empty form has no verdict: %q", l)
	}
}

func TestAClosedRouteHasAHollowVerdictIconAndItsNameStruckThrough(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(profile)
	m := newModel(Store{})
	m.settings = simpleSettings()
	m.routes = verdictRoutes()
	m.routes[1].ClosedAt = time.Now() // the 47 route: a Take, closed
	m = press(m, tea.KeyEsc)
	var closed, open string
	for _, l := range strings.Split(m.table(), "\n") {
		switch p := plainText(l); {
		case strings.Contains(p, "→V #2"):
			closed = l
		case strings.Contains(p, "→V #1"):
			open = l
		}
	}
	if p := plainText(closed); !strings.Contains(p, "△") || strings.Contains(p, "▲") {
		t.Errorf("the closed Take is not hollow: %q", p)
	}
	if !strings.Contains(closed, "\x1b[9m") && !strings.Contains(closed, ";9m") {
		t.Errorf("the closed route's name is not struck through: %q", closed)
	}
	if p := plainText(open); strings.Contains(p, "△") || strings.Contains(open, "\x1b[9m") || strings.Contains(open, ";9m") {
		t.Errorf("an open route is marked closed: %q", open)
	}
}
