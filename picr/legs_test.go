// Tests for the form's From home and To home fields: reading and showing a drive as miles and time together,
// the icon for what the drive was measured to, and what an edit keeps or looks up again.

package main

import (
	"strings"
	"testing"
	"time"
)

func TestALegIsReadAndShownAsMilesAndTime(t *testing.T) {
	for _, c := range []struct {
		in    string
		miles float64
		dur   time.Duration
		shown string
		bad   bool
	}{
		{"12.3 mi 25m", 12.3, 25 * time.Minute, "12.3 mi 25m", false},
		{"12.3 25m", 12.3, 25 * time.Minute, "12.3 mi 25m", false},
		{"12.3mi 1h:05m", 12.3, 65 * time.Minute, "12.3 mi 1h:05m", false},
		{"8.5 1 05", 8.5, 65 * time.Minute, "8.5 mi 1h:05m", false},
		{"~7 mi 10m", 7, 10 * time.Minute, "7 mi 10m", false},
		{"12", 12, 0, "12 mi", false},
		{"25m", 0, 25 * time.Minute, "25m", false},
		{"", 0, 0, "", false},
		{"-1", 0, 0, "", true},
		{"soon", 0, 0, "", true},
		{"0m", 0, 0, "", true},
		{"0 mi", 0, 0, "", true},
	} {
		miles, d, err := ParseLeg(c.in, "from home")
		if (err != nil) != c.bad {
			t.Errorf("%q: err = %v, want bad = %v", c.in, err, c.bad)
			continue
		}
		if c.bad {
			continue
		}
		if miles != c.miles || d != c.dur || FormatLeg(miles, d) != c.shown {
			t.Errorf("%q: %v %v shown %q, want %v %v %q", c.in, miles, d, FormatLeg(miles, d), c.miles, c.dur, c.shown)
		}
	}
}

func TestTheTravelFieldsAreFromHomeAndToHomeShowingBothNumbers(t *testing.T) {
	if fieldLabels[fFromHome] != "From home" || fieldLabels[fToHome] != "To home" {
		t.Fatalf("labels %q, %q", fieldLabels[fFromHome], fieldLabels[fToHome])
	}
	m := newModel(Store{})
	m.loadForm(Route{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2,
		TravelMiles: 6, TravelDuration: 20 * time.Minute, HomeMiles: 55, HomeDuration: 55 * time.Minute})
	if m.inputs[fFromHome].Value() != "6 mi 20m" || m.inputs[fToHome].Value() != "55 mi 55m" {
		t.Errorf("shown %q and %q", m.inputs[fFromHome].Value(), m.inputs[fToHome].Value())
	}
	r, err := m.parseForm()
	if err != nil || r.TravelMiles != 6 || r.HomeDuration != 55*time.Minute {
		t.Errorf("round trip: %+v, %v", r, err)
	}
}

func TestTheFromHomeIconSaysShopCityOrZip(t *testing.T) {
	for _, c := range []struct {
		r    Route
		want string
	}{
		{Route{TravelFrom: "Glen Burnie, MD", TravelTo: TravelToVendor, Origin: "Largo, MD"}, VendorMark},
		{Route{TravelFrom: "Glen Burnie, MD", TravelTo: TravelToCity, Origin: "Largo, MD"}, CityMark},
		{Route{TravelFrom: "Glen Burnie, MD", TravelTo: TravelToCity, Origin: "Largo, MD 20774"}, ZipMark},
		{Route{TravelMiles: 5}, ""}, // typed: no icon
	} {
		if got := c.r.TravelMark(); got != c.want {
			t.Errorf("%+v: icon %q, want %q", c.r, got, c.want)
		}
	}
	m, _ := homeModel()
	m.routes[0].Origin, m.routes[0].TravelMiles, m.routes[0].TravelDuration = "Largo, MD 20774", 12, 25*time.Minute
	m.routes[0].TravelFrom, m.routes[0].TravelTo = "Glen Burnie, MD 21061", TravelToCity
	m.mode, m.sel = modeCommand, 0
	lines := strings.Split(plainText(m.formView()), "\n")
	for i, l := range lines {
		if strings.Contains(l, "Origin") {
			// The icon for how exactly it was located is by the label; what it was measured to is under the value.
			if !strings.Contains(l, "Origin "+ZipMark+" ") || !strings.Contains(l, "Largo, MD 20774") || strings.Contains(l, "ZIP 20774") {
				t.Errorf("Origin line: %q", l)
			}
			if next := lines[i+1]; !strings.Contains(next, strings.Repeat(" ", 13)+"ZIP 20774") {
				t.Errorf("the line under Origin: %q", next)
			}
			return
		}
	}
	t.Error("no Origin line")
}

func TestATypedDriveHomeIsKeptAndNotLookedUp(t *testing.T) {
	m, ft := homeModel()
	m.routes[0].HomeMiles, m.routes[0].HomeDuration = 70, 80*time.Minute // typed: no HomeFrom
	if cmd := m.estimateHomeLegs(); cmd != nil || len(ft.calls) != 0 {
		t.Errorf("a typed drive home was looked up: %v", ft.calls)
	}
	// Editing a looked-up one without touching the numbers keeps it; typing over it keeps the typed numbers.
	m, _ = homeModel()
	m = homeRun(m, m.estimateHomeLegs())
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fToHome].SetValue("60 mi 70m")
	m.submit()
	if r := m.routes[0]; m.err != nil || r.HomeMiles != 60 || r.HomeDuration != 70*time.Minute || r.HomeFrom != "" {
		t.Errorf("typed over: %+v, err %v", r, m.err)
	}
	if cmd := m.estimateHomeLegs(); cmd != nil {
		t.Errorf("the typed numbers are not looked up again")
	}
}

func TestEditingKeepsALookedUpFromHomeToTheSecond(t *testing.T) {
	m, _ := homeModel()
	m.routes[0].TravelMiles, m.routes[0].TravelDuration = 12.34, 25*time.Minute+20*time.Second
	m.routes[0].TravelFrom = "Glen Burnie, MD 21061"
	m.editing = 0
	m.loadForm(m.routes[0])
	m.submit()
	if r := m.routes[0]; m.err != nil || r.TravelMiles != 12.34 || r.TravelDuration != 25*time.Minute+20*time.Second || r.TravelFrom == "" {
		t.Errorf("an edit that leaves the numbers keeps them exactly: %+v, err %v", r, m.err)
	}
}
