package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func vendorMarkModel() model {
	m := newModel(Store{Dir: ""})
	m.routes = []Route{
		{Pay: 40, Miles: 30, Duration: 90, Vendor: "CVS AB", Origin: "Sterling, VA", Destination: "Fort Meade, MD", Deliveries: 1},
		{Pay: 30, Miles: 20, Duration: 60, Vendor: "Delta", Origin: "Glen Burnie, MD", Destination: "Baltimore, MD", Deliveries: 1},
		{Pay: 50, Miles: 40, Duration: 100, Vendor: "CVS GB", Origin: "Sterling, VA", Destination: "Annapolis, MD", Deliveries: 1},
	}
	m.mode = modeCommand
	return m
}

func TestRoutesOfTheHighlightedRowsVendorAreTintedWithTheNameInBlue(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI256)
	lipgloss.SetHasDarkBackground(true)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	m := vendorMarkModel()
	order := m.ranked()
	for i, o := range order { // put the cursor on a CVS row
		if strings.HasPrefix(m.routes[o].Vendor, "CVS") {
			m.sel = i
		}
	}
	tinted, blue, rowsSeen := 0, 0, map[string]bool{}
	for _, ln := range strings.Split(m.table(), "\n") {
		for _, name := range []string{"CVS", "Delta"} {
			if strings.Contains(plainText(ln), "·"+name) {
				rowsSeen[name] = true
				if strings.Contains(ln, "48;5;237") {
					tinted++
					if name == "Delta" {
						t.Errorf("a route of another vendor is tinted: %q", ln)
					}
				}
				if strings.Contains(ln, "38;5;75") {
					blue++
				}
			}
		}
	}
	if !rowsSeen["CVS"] || !rowsSeen["Delta"] || tinted != 2 || blue != 2 {
		t.Errorf("want both CVS rows tinted with a blue name and Delta plain: seen %v, tinted %d, blue %d", rowsSeen, tinted, blue)
	}
	if title := strings.SplitN(plainText(m.table()), "\n", 2)[0]; !strings.Contains(title, `· "CVS `) || !strings.Contains(title, ") ") && !strings.HasSuffix(title, ")") {
		t.Errorf("the title names the vendor and its count: %q", title)
	}
}

func TestTheVendorCountIncludesRoutesTheFilterHides(t *testing.T) {
	m := vendorMarkModel()
	if got := m.vendorTitle("CVS AB"); got != ` · "CVS AB" (2)` {
		t.Errorf("vendorTitle = %q", got) // m.routes is every route, shown or not
	}
	if got := m.vendorTitle("Delta"); got != ` · "Delta" (1)` {
		t.Errorf("vendorTitle = %q", got)
	}
}

func TestNoVendorNoMarking(t *testing.T) {
	m := vendorMarkModel()
	m.routes[1].Vendor = ""
	m.sel = 0
	for i, o := range m.ranked() {
		if m.routes[o].Vendor == "" {
			m.sel = i
		}
	}
	if title := strings.SplitN(plainText(m.table()), "\n", 2)[0]; strings.Contains(title, "(") && strings.Contains(title, `· "`) {
		t.Errorf("a route with no vendor marks nothing: %q", title)
	}
}
