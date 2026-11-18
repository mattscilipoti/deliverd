package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// vendorOSM answers a place search for "Walmart" with two shops, nothing for any other vendor, and
// routes of 10 miles.
func vendorOSM(calls *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch {
		case strings.HasPrefix(r.URL.Path, "/search"):
			q := r.URL.Query()
			switch {
			case strings.HasPrefix(q.Get("q"), "Walmart,"):
				fmt.Fprint(w, `[{"lat":"39.18","lon":"-76.60","display_name":"Walmart, 7800, Ritchie Highway, Glen Burnie","address":{"house_number":"7800","road":"Ritchie Highway","city":"Glen Burnie"}},
				{"lat":"39.15","lon":"-76.65","display_name":"Walmart Neighborhood Market, Glen Burnie, Maryland","address":{"road":"","town":"Glen Burnie"}}]`)
			case strings.HasPrefix(q.Get("q"), "Glen Burnie"):
				fmt.Fprint(w, `[{"lat":"39.17","lon":"-76.61","boundingbox":["39.10","39.22","-76.70","-76.55"]}]`)
			case q.Get("postalcode") == "21061":
				fmt.Fprint(w, `[{"lat":"39.16","lon":"-76.62","boundingbox":["39.15","39.17","-76.63","-76.61"]}]`)
			default:
				fmt.Fprint(w, `[]`)
			}
		case strings.HasPrefix(r.URL.Path, "/route/v1/driving/"):
			fmt.Fprint(w, `{"code":"Ok","routes":[{"distance":16093.44,"duration":1500}]}`)
		}
	}))
}

func TestGeoFindsTheFirstShopShowsItsAddressAndCachesEveryAnswer(t *testing.T) {
	var calls atomic.Int32
	srv := vendorOSM(&calls)
	defer srv.Close()
	dir := t.TempDir()
	g := testGeo(srv, dir)
	home := Place{City: "Glen Burnie, MD", Zip: "21061"}
	leg, addr, err := g.DriveToVendor(context.Background(), home, "Walmart", "Glen Burnie, MD", 0)
	if err != nil || leg.Miles != 10 || addr != "7800 Ritchie Highway" {
		t.Fatalf("first shop: %+v, %q, %v", leg, addr, err)
	}
	if _, addr, err = g.DriveToVendor(context.Background(), home, "Walmart", "Glen Burnie, MD", 1); err != nil || addr != "Walmart Neighborhood Market" {
		t.Errorf("the next match: %q, %v", addr, err)
	}
	if _, _, err = g.DriveToVendor(context.Background(), home, "Walmart", "Glen Burnie, MD", 2); !errors.Is(err, ErrNoVenue) {
		t.Errorf("past the last match: %v", err)
	}
	if _, _, err = g.DriveToVendor(context.Background(), home, "Omaha Steaks", "Glen Burnie, MD", 0); !errors.Is(err, ErrNoVenue) {
		t.Errorf("an unknown vendor: %v", err)
	}
	n := calls.Load()
	again := testGeo(srv, dir) // reads the cache file: answers and misses alike cost no request
	for _, c := range []struct {
		v    string
		pick int
	}{{"Walmart", 0}, {"Walmart", 2}, {"Omaha Steaks", 0}} {
		again.DriveToVendor(context.Background(), home, c.v, "Glen Burnie, MD", c.pick)
	}
	if calls.Load() != n {
		t.Errorf("cached lookups made %d more requests", calls.Load()-n)
	}
}

// vendorTravel is a fake Travel that also finds shops: Walmart has two, anything else has none.
type vendorTravel struct {
	fakeTravel
	picks []int
}

func (v *vendorTravel) DriveToVendor(_ context.Context, from Place, vendor, city string, pick int) (Leg, string, error) {
	v.picks = append(v.picks, pick)
	if vendor != "Walmart" || pick > 1 {
		return Leg{}, "", fmt.Errorf("%w: %s", ErrNoVenue, vendor)
	}
	return Leg{Miles: float64(4 + pick), Time: time.Duration(8+pick) * time.Minute}, []string{"7800 Ritchie Highway", "1 Other Road"}[pick], nil
}

func vendorModel() (model, *vendorTravel) {
	vt := &vendorTravel{fakeTravel: fakeTravel{miles: map[string]float64{"Crownsville, MD > Glen Burnie, MD": 12}}}
	m := newModel(Store{})
	m.travel = vt
	m.settings.HomeCity = "Crownsville, MD"
	m.routes = []Route{{Fit: FitEasy, Pay: 40, Miles: 10, Duration: time.Hour, Deliveries: 2, Origin: "Glen Burnie, MD", Vendor: "Walmart"}}
	return m, vt
}

func TestARouteWithAVendorIsMeasuredToTheShopAndMarkedSo(t *testing.T) {
	m, _ := vendorModel()
	m = run(m, m.estimateTravel())
	r := m.routes[0]
	if r.TravelMiles != 4 || r.TravelTo != TravelToVendor || r.TravelAddress != "7800 Ritchie Highway" || r.TravelMark() != VendorMark {
		t.Fatalf("route = %+v", r)
	}
	text := ""
	for _, n := range notes(r) {
		text += n.text + ";"
	}
	if !strings.Contains(text, VendorMark+" travel ~4mi") {
		t.Errorf("notes = %q", text)
	}
	if !strings.Contains(plainText(strings.Join(breakdownLines(r, m.settings), "\n")), "Walmart, 7800 Ritchie Highway from Crownsville, MD") {
		t.Errorf("the breakdown names the shop:\n%s", strings.Join(breakdownLines(r, m.settings), "\n"))
	}
	if !strings.Contains(m.status, "Walmart, 7800 Ritchie Highway") || !strings.Contains(m.status, VendorMark) {
		t.Errorf("the summary names the shop found: %q", m.status)
	}
}

func TestAVendorNotOnTheMapFallsBackToTheCityAndIsMarkedSo(t *testing.T) {
	m, _ := vendorModel()
	m.routes[0].Vendor = "Omaha Steaks"
	m = run(m, m.estimateTravel())
	if r := m.routes[0]; r.TravelMiles != 12 || r.TravelTo != TravelToCity || r.TravelMark() != CityMark || r.TravelAddress != "" {
		t.Errorf("route = %+v", r)
	}
}

func TestOldCityTravelIsMeasuredAgainToTheVendor(t *testing.T) {
	m, _ := vendorModel()
	m.routes[0].TravelMiles, m.routes[0].TravelDuration, m.routes[0].TravelFrom = 12, 12*time.Minute, "Crownsville, MD"
	if CityMark != m.routes[0].TravelMark() {
		t.Fatalf("a lookup from before the marks is the city: %q", m.routes[0].TravelMark())
	}
	m = run(m, m.estimateTravel())
	if r := m.routes[0]; r.TravelTo != TravelToVendor || r.TravelMiles != 4 {
		t.Errorf("route = %+v", r)
	}
	m.routes[0].TravelMiles, m.routes[0].TravelFrom, m.routes[0].TravelTo = 3, "", "" // typed
	m.asked = map[string]bool{}
	m = run(m, m.estimateTravel())
	if m.routes[0].TravelMiles != 3 {
		t.Errorf("typed travel is left alone: %+v", m.routes[0])
	}
}

func TestVLooksForAnotherShopAndWrapsToTheFirst(t *testing.T) {
	m, vt := vendorModel()
	m = run(m, m.estimateTravel())
	m.mode = modeCommand
	press := func(m model) model {
		nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("V")})
		return run(nm.(model), cmd)
	}
	m = press(m)
	if r := m.routes[0]; r.VendorPick != 1 || r.TravelAddress != "1 Other Road" || r.TravelMiles != 5 {
		t.Fatalf("the next shop: %+v (picks asked %v)", r, vt.picks)
	}
	m = press(m)
	if r := m.routes[0]; r.VendorPick != 0 || r.TravelAddress != "7800 Ritchie Highway" || !strings.Contains(m.status, "no other Walmart found near Glen Burnie, MD") {
		t.Errorf("past the last shop it goes back to the first: %+v, status %q", r, m.status)
	}
}

func TestVNeedsAVendorAndAnOrigin(t *testing.T) {
	m, _ := vendorModel()
	m.routes[0].Vendor = ""
	m.mode = modeCommand
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("V")})
	m = nm.(model)
	if cmd != nil && m.routes[0].VendorPick != 0 || !strings.Contains(m.status, "V needs a vendor") {
		t.Errorf("status %q, pick %d", m.status, m.routes[0].VendorPick)
	}
}

func TestEditingTheVendorOrKeepingItDecidesWhetherTravelIsLookedUpAgain(t *testing.T) {
	m, _ := vendorModel()
	m = run(m, m.estimateTravel())
	m.editing = 0
	m.loadForm(m.routes[0])
	m.submit()
	if r := m.routes[0]; r.TravelTo != TravelToVendor || r.TravelAddress == "" || r.TravelMiles != 4 {
		t.Errorf("an edit that changes neither keeps what was looked up: %+v", r)
	}
	m.editing = 0
	m.loadForm(m.routes[0])
	m.inputs[fVendor].SetValue("CVS")
	m.submit()
	if r := m.routes[0]; r.TravelMiles != 0 || r.Vendor != "CVS" {
		t.Errorf("a new vendor clears the old shop's travel to be looked up again: %+v", r)
	}
}

func TestTheFormShowsTheTravelIconAndStreetAddressBesideTravelMiles(t *testing.T) {
	m, _ := vendorModel()
	m = run(m, m.estimateTravel())
	m.enterCommandMode()
	form := plainText(m.formView())
	if !strings.Contains(form, "7800 Ritchie Highway") || strings.Contains(form, VendorMark) || !strings.Contains(form, "Origin "+AddressMark) {
		t.Errorf("the vendor line:\n%s", form)
	}
	m.routes[0].TravelTo, m.routes[0].TravelAddress = TravelToCity, ""
	if form = plainText(m.formView()); !strings.Contains(form, "city centre") || !strings.Contains(form, "Origin "+CityMark) {
		t.Errorf("the city line:\n%s", form)
	}
	m.routes[0].TravelFrom, m.routes[0].TravelTo = "", ""
	if form = plainText(m.formView()); strings.Contains(form, "city centre") || strings.Contains(form, VendorMark) {
		t.Errorf("typed travel has no icon:\n%s", form)
	}
}

func TestTheTravelIconsAreATaxiForTheCityAndColourShoppingBagsForTheShop(t *testing.T) {
	if CityMark != "🚕" || VendorMark != "\U0001F6CD\uFE0F" {
		t.Errorf("icons = %q, %q", CityMark, VendorMark)
	}
	if (Route{TravelTo: TravelToVendor}).TravelMark() != VendorMark || (Route{TravelTo: TravelToCity}).TravelMark() != CityMark {
		t.Error("each looked-up travel has its icon")
	}
}

func TestTheOriginAddressIsOnTheLineUnderOriginIndentedUnderItsValue(t *testing.T) {
	m, _ := vendorModel()
	m = run(m, m.estimateTravel())
	m.enterCommandMode()
	lines := strings.Split(plainText(m.formView()), "\n")
	for i, l := range lines {
		if strings.Contains(l, "Origin") {
			if strings.Contains(l, "Ritchie") {
				t.Errorf("the address is still beside the value: %q", l)
			}
			next := lines[i+1]
			at := strings.Index(next, "7800 Ritchie Highway")
			if at < formCellWidth+13 || strings.TrimSpace(next[formCellWidth:formCellWidth+13]) != "" {
				t.Errorf("the address is not indented under the value (13 cells into its column): %q at %d", next, at)
			}
			return
		}
	}
	t.Error("no Origin line")
}
