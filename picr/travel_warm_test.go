// Tests for starting a travel lookup on the route being typed, before it is added.

package main

import (
	"sync/atomic"
	"testing"
)

// warmModel is a model in the add-route form with a home, a fake map and an origin already filled in
// (the form prefills it from the last route).
func warmModel() (model, *vendorTravel) {
	vt := &vendorTravel{fakeTravel: fakeTravel{miles: map[string]float64{"Crownsville, MD > Glen Burnie, MD": 12}}}
	m := newModel(Store{})
	m.travel = vt
	m.settings.HomeCity = "Crownsville, MD"
	m.mode = modeForm
	m.focus = fCarrier
	m.inputs[fOrigin].SetValue("Glen Burnie, MD")
	return m, vt
}

func TestTheLookupStartsAsTheFormOpensWithAPrefilledOrigin(t *testing.T) {
	m, vt := warmModel()
	cmd := m.warmTravel()
	if cmd == nil {
		t.Fatal("no lookup started")
	}
	cmd()
	if len(vt.calls) != 1 || vt.calls[0] != "Crownsville, MD > Glen Burnie, MD" {
		t.Errorf("calls = %v, want the drive from home to the origin", vt.calls)
	}
	if m.warmTravel() != nil {
		t.Error("the same lookup was started twice")
	}
}

func TestTheLookupWaitsWhileTheOriginOrVendorIsBeingTyped(t *testing.T) {
	for name, focus := range map[string]int{"origin": fOrigin, "vendor": fVendor} {
		m, vt := warmModel()
		m.focus = focus
		if cmd := m.warmTravel(); cmd != nil {
			t.Errorf("%s: a lookup started on half-typed text (calls %v)", name, vt.calls)
		}
		m.focus = fPay // moved on: now it is settled
		if m.warmTravel() == nil {
			t.Errorf("%s: no lookup once the cursor moved on", name)
		}
	}
}

func TestTheLookupAsksForTheVendorsShopWhenOneIsTyped(t *testing.T) {
	m, vt := warmModel()
	m.inputs[fVendor].SetValue("Walmart")
	m.warmTravel()()
	if len(vt.picks) != 1 || vt.picks[0] != 0 {
		t.Errorf("shop lookups = %v, want one for the first match", vt.picks)
	}
	if len(vt.calls) != 0 {
		t.Errorf("the city was measured too: %v", vt.calls)
	}
}

func TestTheLookupDoesNotStartWhenItCannotOrNeedNot(t *testing.T) {
	m, _ := warmModel()
	m.mode = modeCommand
	if m.warmTravel() != nil {
		t.Error("started outside the form")
	}
	m, _ = warmModel()
	m.inputs[fOrigin].SetValue("")
	if m.warmTravel() != nil {
		t.Error("started with no origin")
	}
	m, _ = warmModel()
	m.settings.HomeCity = ""
	if m.warmTravel() != nil {
		t.Error("started with nowhere to travel from")
	}
	m, _ = warmModel()
	m.travel = nil
	if m.warmTravel() != nil {
		t.Error("started with no travel service")
	}
	m, _ = warmModel()
	m.asked[travelKey("Crownsville, MD", "Glen Burnie, MD")] = true // a saved route already asked
	if m.warmTravel() != nil {
		t.Error("started a lookup already sent for a route")
	}
}

// Adding the route after the early lookup still measures it: the early one applies to no route, so the
// real lookup does the filling (instant in practice, as the geo cache has the answer).
func TestAddingTheRouteAfterTheEarlyLookupStillFillsItsTravel(t *testing.T) {
	m, _ := warmModel()
	m.warmTravel()()
	m.routes = []Route{{Fit: FitEasy, Pay: 40, Miles: 10, Duration: 3600e9, Deliveries: 2, Origin: "Glen Burnie, MD"}}
	m = run(m, m.estimateTravel())
	if r := m.routes[0]; r.TravelMiles != 12 || r.TravelFrom != "Crownsville, MD" {
		t.Errorf("route = %+v", r)
	}
}

// The point of starting early: with the real geo service, the lookup made after the route is added finds
// everything in the cache and sends no request of its own.
func TestTheRealLookupAfterTheEarlyOneSendsNoRequests(t *testing.T) {
	var calls atomic.Int32
	srv := fakeOSM(t, &calls)
	defer srv.Close()
	m := newModel(Store{})
	m.travel = testGeo(srv, "")
	m.settings.HomeCity = "Glen Burnie, MD"
	m.mode = modeForm
	m.focus = fCarrier
	m.inputs[fOrigin].SetValue("Baltimore, MD")
	m.warmTravel()()
	early := calls.Load()
	if early == 0 {
		t.Fatal("the early lookup sent no requests")
	}
	m.routes = []Route{{Fit: FitEasy, Pay: 40, Miles: 10, Duration: 3600e9, Deliveries: 2, Origin: "Baltimore, MD"}}
	m = run(m, m.estimateTravel())
	if r := m.routes[0]; r.TravelMiles != 10 {
		t.Fatalf("route = %+v, want 10 travel miles", r)
	}
	if calls.Load() != early {
		t.Errorf("the real lookup sent %d more requests; the cache should have answered", calls.Load()-early)
	}
}
