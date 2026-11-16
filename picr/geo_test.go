// Tests for the OSM lookups (against a fake server), rate-limit back-off, travel filling, and the
// home lookup on the costs screen.

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// fakeOSM serves Nominatim and OSRM answers: the ZIP is a small box, the city a big one.
func fakeOSM(t *testing.T, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("User-Agent") == "" {
			t.Error("request without a User-Agent")
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/search"):
			q := r.URL.Query()
			switch {
			case q.Get("postalcode") == "21061":
				fmt.Fprint(w, `[{"lat":"39.16","lon":"-76.62","boundingbox":["39.15","39.17","-76.63","-76.61"]}]`)
			case strings.HasPrefix(q.Get("q"), "Glen Burnie"):
				fmt.Fprint(w, `[{"lat":"39.17","lon":"-76.61","boundingbox":["39.10","39.22","-76.70","-76.55"]}]`)
			case strings.HasPrefix(q.Get("q"), "Baltimore"):
				fmt.Fprint(w, `[{"lat":"39.29","lon":"-76.61","boundingbox":["39.20","39.37","-76.71","-76.52"]}]`)
			default:
				fmt.Fprint(w, `[]`)
			}
		case strings.HasPrefix(r.URL.Path, "/route/v1/driving/"):
			fmt.Fprint(w, `{"code":"Ok","routes":[{"distance":16093.44,"duration":1500}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
}

func testGeo(srv *httptest.Server, dir string) *Geo {
	g := NewGeo(dir)
	g.NominatimURL, g.OSRMURL, g.Gap = srv.URL, srv.URL, 0
	return g
}

func TestGeoDrivesAndCaches(t *testing.T) {
	var calls atomic.Int32
	srv := fakeOSM(t, &calls)
	defer srv.Close()
	dir := t.TempDir()
	g := testGeo(srv, dir)
	leg, err := g.Drive(context.Background(), Place{City: "Glen Burnie, MD", Zip: "21061"}, Place{City: "Baltimore, MD"})
	if err != nil || leg.Miles != 10 || leg.Time != 25*time.Minute {
		t.Fatalf("leg = %+v, %v; want 10 mi, 25m", leg, err)
	}
	// The ZIP (the smaller area, from the Census table) is the home point.
	if best, _ := g.resolve(context.Background(), Place{City: "Glen Burnie, MD", Zip: "21061"}).point(); best.Lat != 39.1609 || best.Source != srcCensus {
		t.Errorf("resolved = %+v, want the Census ZIP at 39.1609", best)
	}
	n := calls.Load()
	// A new Geo reads the cache file: no more requests.
	again := testGeo(srv, dir)
	if leg2, err := again.Drive(context.Background(), Place{City: "Glen Burnie, MD", Zip: "21061"}, Place{City: "Baltimore, MD"}); err != nil || leg2 != leg {
		t.Fatalf("cached leg = %+v, %v", leg2, err)
	}
	if calls.Load() != n {
		t.Errorf("cached drive made %d more requests", calls.Load()-n)
	}
	if _, err := filepath.Glob(filepath.Join(dir, geoFile)); err != nil {
		t.Fatal(err)
	}
}

func TestGeoUnknownPlace(t *testing.T) {
	var calls atomic.Int32
	srv := fakeOSM(t, &calls)
	defer srv.Close()
	g := testGeo(srv, "")
	if _, err := g.Drive(context.Background(), Place{City: "Glen Burnie, MD"}, Place{City: "Nowhereville, ZZ"}); err == nil || !strings.Contains(err.Error(), "Nowhereville") {
		t.Errorf("err = %v, want one naming the place", err)
	}
}

type fakeTravel struct {
	miles map[string]float64 // "from > to"
	calls []string
}

func (f *fakeTravel) Drive(_ context.Context, from, to Place) (Leg, error) {
	key := from.String() + " > " + to.String()
	f.calls = append(f.calls, key)
	mi, ok := f.miles[key]
	if !ok {
		return Leg{}, fmt.Errorf("no route %s", key)
	}
	return Leg{Miles: mi, Time: time.Duration(mi) * time.Minute}, nil
}

// run feeds the command's messages back into the model, the way the runtime does.
func run(m model, cmd tea.Cmd) model {
	var drain func(tea.Cmd)
	drain = func(c tea.Cmd) {
		if c == nil {
			return
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			for _, sub := range msg {
				drain(sub)
			}
		case verifyMsg:
			nm, next := m.Update(msg)
			m = nm.(model)
			drain(next)
		case homeMsg:
			nm, _ := m.Update(msg)
			m = nm.(model)
		case travelMsg:
			var next tea.Cmd
			nm, next := m.Update(msg)
			m = nm.(model)
			drain(next)
		}
	}
	drain(cmd)
	return m
}

func TestTravelFilledFromHomeThenFromHere(t *testing.T) {
	ft := &fakeTravel{miles: map[string]float64{
		"Glen Burnie, MD 21061 > Baltimore, MD": 10,
		"York, PA > Baltimore, MD":              55,
	}}
	m := newModel(Store{})
	m.travel = ft
	m.settings.HomeCity, m.settings.HomeZip = "Glen Burnie, MD", "21061"
	m.routes = []Route{
		{Pay: 40, Miles: 20, Duration: time.Hour, Deliveries: 2, Origin: "Baltimore, MD", Destination: "York, PA"},
		{Pay: 40, Miles: 20, Duration: time.Hour, Deliveries: 2, Origin: "Baltimore, MD", TravelMiles: 3}, // typed: left alone
	}
	m = run(m, m.estimateTravel())
	if r := m.routes[0]; r.TravelMiles != 10 || r.TravelDuration != 10*time.Minute || r.TravelFrom != "Glen Burnie, MD 21061" {
		t.Errorf("route 0 = %+v, want 10 mi looked up from home", r)
	}
	if m.routes[1].TravelMiles != 3 || m.routes[1].TravelFrom != "" {
		t.Errorf("route 1 = %+v, typed travel should stay", m.routes[1])
	}
	// Being at York makes the first route's number out of date: redo it from there.
	m.mode = modeCommand
	m.sel = 0
	order := Ranked(m.routes, m.sort, m.filter, m.settings)
	for i, idx := range order {
		if idx == 0 {
			m.sel = i
		}
	}
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("l")})
	m = run(nm.(model), cmd)
	if m.here != "York, PA" {
		t.Fatalf("here = %q", m.here)
	}
	// Both routes start in Baltimore; only the looked-up one is redone, and York has no Baltimore trip fixture for typed.
	if r := m.routes[0]; r.TravelMiles != 55 || r.TravelFrom != "York, PA" {
		t.Errorf("route 0 = %+v, want 55 mi from York", r)
	}
	if m.routes[1].TravelMiles != 3 {
		t.Errorf("typed travel changed: %+v", m.routes[1])
	}
	// L goes home; the number comes back from the cache of asks (a fresh lookup is fine).
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("L")})
	m = run(nm.(model), cmd)
	if m.here != "" || m.routes[0].TravelMiles != 10 {
		t.Errorf("after L: here=%q route 0 = %+v", m.here, m.routes[0])
	}
}

func TestTravelFailureIsReportedOnceAndLeavesRouteAlone(t *testing.T) {
	ft := &fakeTravel{miles: map[string]float64{}}
	m := newModel(Store{})
	m.travel = ft
	m.settings.HomeCity = "Glen Burnie, MD"
	m.routes = []Route{{Pay: 40, Miles: 20, Duration: time.Hour, Deliveries: 2, Origin: "Baltimore, MD"}}
	m = run(m, m.estimateTravel())
	if m.routes[0].TravelMiles != 0 || !strings.Contains(m.status, "couldn't find 1: Baltimore") {
		t.Errorf("route = %+v, status = %q", m.routes[0], m.status)
	}
	if cmd := m.estimateTravel(); cmd != nil || len(ft.calls) != 1 {
		t.Errorf("a failed lookup was retried: %v", ft.calls)
	}
}

func TestHomeZipMustBeFiveDigits(t *testing.T) {
	s := DefaultSettings()
	s.HomeZip = "2106"
	if s.Validate() == nil {
		t.Error("a four-digit ZIP was accepted")
	}
	s.HomeZip = "21061"
	if err := s.Validate(); err != nil {
		t.Error(err)
	}
}

func TestCostsScreenShowsHomeLookupAndWhichIsUsed(t *testing.T) {
	var calls atomic.Int32
	srv := fakeOSM(t, &calls)
	defer srv.Close()
	m := newModel(Store{})
	m.travel = testGeo(srv, "")
	m.settings.HomeCity, m.settings.HomeZip = "Glen Burnie, MD", "21061"
	m.mode = modeCommand
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")})
	m = nm.(model)
	if !strings.Contains(m.View(), "Looking up home") {
		t.Errorf("no lookup notice:\n%s", m.View())
	}
	m = run(m, cmd)
	v := m.View()
	for _, want := range []string{"ZIP", "21061", "City", "Glen Burnie, MD", "39.161, -76.632", "(offline: Census)", "(network: OSM)", "sq mi", "◀ used"} {
		if !strings.Contains(v, want) {
			t.Errorf("costs screen is missing %q:\n%s", want, v)
		}
	}
	if strings.Count(v, "◀ used") != 1 || m.homeRes.Candidates[m.homeRes.Used].Kind != "ZIP" {
		t.Errorf("used = %d of %+v, want exactly the ZIP (the smaller box)", m.homeRes.Used, m.homeRes.Candidates)
	}
}

func TestGeoBacksOffAfterTooManyRequests(t *testing.T) {
	var calls atomic.Int32
	var status atomic.Int32
	status.Store(http.StatusTooManyRequests)
	retryAfter := "120"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if code := int(status.Load()); code != http.StatusOK {
			if retryAfter != "" {
				w.Header().Set("Retry-After", retryAfter)
			}
			w.WriteHeader(code)
			return
		}
		fmt.Fprint(w, `[{"lat":"39.16","lon":"-76.62","boundingbox":["39.15","39.17","-76.63","-76.61"]}]`)
	}))
	defer srv.Close()
	now := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	g := testGeo(srv, "")
	g.Now = func() time.Time { return now }
	ctx := context.Background()

	_, err := g.Drive(ctx, Place{Zip: "21061"}, Place{Zip: "21201"})
	var rl *RateLimitedError
	if !errors.As(err, &rl) || !rl.Until.Equal(now.Add(2*time.Minute)) {
		t.Fatalf("err = %v, want rate limited until Retry-After (2m)", err)
	}
	// While backed off, nothing is sent.
	now = now.Add(time.Minute)
	if _, err := g.Drive(ctx, Place{Zip: "21061"}, Place{Zip: "21201"}); !errors.As(err, &rl) || calls.Load() != 1 {
		t.Errorf("err = %v after %d calls; want a fast refusal with no new request", err, calls.Load())
	}
	// Once the wait is over, it asks again; a second refusal with no header doubles the wait.
	now = now.Add(90 * time.Second)
	retryAfter = ""
	if _, err := g.Drive(ctx, Place{Zip: "21061"}, Place{Zip: "21201"}); !errors.As(err, &rl) || calls.Load() != 2 {
		t.Fatalf("err = %v after %d calls; want a second request, refused", err, calls.Load())
	}
	if want := now.Add(2 * backoffFirst); !rl.Until.Equal(want) {
		t.Errorf("second backoff until %v, want %v (doubled)", rl.Until, want)
	}
	// A 200 clears the strikes.
	now = now.Add(3 * time.Minute)
	status.Store(http.StatusOK)
	g.Gap = 0
	if p, err := g.locate(ctx, "zip", "00000"); err != nil || p.Lat != 39.16 {
		t.Fatalf("locate = %+v, %v", p, err)
	}
	if g.strikes[strings.TrimPrefix(srv.URL, "http://")] != 0 {
		t.Errorf("strikes = %v, want cleared", g.strikes)
	}
}

func TestTravelRateLimitedRetriesLater(t *testing.T) {
	m := newModel(Store{})
	m.settings.HomeCity = "Glen Burnie, MD"
	m.travel = rateLimitedTravel{until: time.Now().Add(time.Minute)}
	m.routes = []Route{{Pay: 40, Miles: 20, Duration: time.Hour, Deliveries: 2, Origin: "Baltimore, MD"}}
	cmd := m.estimateTravel()
	msg := cmd().(travelMsg)
	retry := m.applyTravel(msg)
	if retry == nil || !strings.Contains(m.status, "slow down") {
		t.Errorf("retry=%v status=%q; want a scheduled retry and a message", retry != nil, m.status)
	}
	if len(m.asked) != 0 {
		t.Errorf("asked = %v; the lookup should be allowed again", m.asked)
	}
}

type rateLimitedTravel struct{ until time.Time }

func (r rateLimitedTravel) Drive(context.Context, Place, Place) (Leg, error) {
	return Leg{}, &RateLimitedError{Host: "osrm", Until: r.until}
}

func TestZctaKnowsZipsOfflineWithTheirTrueArea(t *testing.T) {
	p, ok := zctaPoint("21061")
	if !ok || p.Source != srcCensus || p.Lat < 39.1 || p.Lat > 39.2 || p.SqMiles() < 10 || p.SqMiles() > 15 {
		t.Errorf("21061 = %+v, %v; want Glen Burnie, about 12 sq mi", p, ok)
	}
	if _, ok := zctaPoint("00000"); ok {
		t.Error("00000 should not be a ZIP")
	}
	if _, ok := zctaPoint(""); ok {
		t.Error("a blank ZIP should not be found")
	}
}

func TestAZipNotInTheTableFallsBackToNominatim(t *testing.T) {
	var calls atomic.Int32
	srv := fakeOSM(t, &calls)
	defer srv.Close()
	g := testGeo(srv, "")
	g.load()
	// 21061 is in the table (no request); a made-up ZIP the fake server doesn't know is looked up and fails.
	if _, err := g.locate(context.Background(), "zip", "21061"); err != nil || calls.Load() != 0 {
		t.Errorf("err=%v calls=%d; a table ZIP needs no request", err, calls.Load())
	}
	if _, err := g.locate(context.Background(), "zip", "00000"); err == nil || calls.Load() != 1 {
		t.Errorf("err=%v calls=%d; an unknown ZIP should ask Nominatim once", err, calls.Load())
	}
}

func TestSavingCostsReportsTheHomeLookupOnTheMainScreen(t *testing.T) {
	var calls atomic.Int32
	srv := fakeOSM(t, &calls)
	defer srv.Close()
	geo := testGeo(srv, "")
	m := newModel(Store{Dir: t.TempDir()})
	m.travel = geo
	m.settings.HomeCity = "Baltimore, MD"
	m.mode = modeCommand
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")})
	m = run(nm.(model), cmd)
	// Change the home to Glen Burnie and its ZIP, and save.
	m.costInputs[5].SetValue("Glen Burnie, MD")
	m.costInputs[6].SetValue("21061")
	var save tea.Cmd
	var cmds []tea.Cmd
	for i := 0; i < len(m.costInputs); i++ {
		nm, save = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = nm.(model)
		cmds = append(cmds, save)
	}
	m = run(m, tea.Batch(cmds...))
	if m.mode != modeCommand {
		t.Fatalf("mode = %v, want the main screen", m.mode)
	}
	if !strings.Contains(m.status, InfoMark) {
		t.Errorf("status %q has no info mark", m.status)
	}
	for _, want := range []string{"Costs persisted", "Home: ", "ZIP 21061 used", "offline: Census", "City Glen Burnie, MD not used", "network: OSM"} {
		if !strings.Contains(m.status, want) {
			t.Errorf("status %q is missing %q", m.status, want)
		}
	}
	// A second lookup of the same city comes from the cache, and says so.
	again := geo.Explain(context.Background(), Place{City: "Glen Burnie, MD", Zip: "21061"})
	if got := again.Candidates[1].Point.SourceLabel(); got != "offline: cache" {
		t.Errorf("repeat city lookup = %q, want offline: cache", got)
	}
}

func TestInformationalMessagesCarryTheInfoMark(t *testing.T) {
	m := newModel(Store{})
	m.mode = modeCommand
	if v := m.View(); !strings.Contains(v, InfoMark) || !strings.Contains(v, "No routes yet") {
		t.Errorf("the empty-table hint has no info mark:\n%s", v)
	}
}

func TestSavingCostsOnlyLooksUpAndReportsTheHomeWhenItChanged(t *testing.T) {
	var calls atomic.Int32
	srv := fakeOSM(t, &calls)
	defer srv.Close()
	m := newModel(Store{Dir: t.TempDir()})
	m.travel = testGeo(srv, "")
	m.settings.HomeCity, m.settings.HomeZip = "Glen Burnie, MD", "21061"
	m.mode = modeCommand
	// save presses Enter through the costs screen, keeping every command it starts.
	save := func(m model) model {
		var cmds []tea.Cmd
		for i := 0; i < len(m.costInputs); i++ {
			nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			m = nm.(model)
			cmds = append(cmds, cmd)
		}
		return run(m, tea.Batch(cmds...))
	}
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")})
	m = run(nm.(model), cmd) // the saved home is looked up once, on first showing it
	seen := calls.Load()

	// Change only the gas price: no lookups, and no home message.
	m.costInputs[1].SetValue("3.99")
	m = save(m)
	if calls.Load() != seen || m.status != "Costs persisted" {
		t.Errorf("calls %d -> %d, status %q; changing the gas price should not touch the home", seen, calls.Load(), m.status)
	}

	// Change the city: it is looked up and reported.
	m = typeInto(m, "g")
	m.costInputs[5].SetValue("Baltimore, MD")
	m = save(m)
	if !strings.Contains(m.status, "Home: ") || !strings.Contains(m.status, "Baltimore, MD") || calls.Load() == seen {
		t.Errorf("calls %d -> %d, status %q; a new city should be looked up and reported", seen, calls.Load(), m.status)
	}
}

func TestAHomeAddressIsLookedUpAndUsedBecauseItIsTheSmallestArea(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		switch {
		case strings.HasPrefix(q.Get("q"), "123 Main St"):
			fmt.Fprint(w, `[{"lat":"39.1612","lon":"-76.6201","boundingbox":["39.1611","39.1613","-76.6202","-76.6200"]}]`)
		case strings.HasPrefix(q.Get("q"), "Glen Burnie"):
			fmt.Fprint(w, `[{"lat":"39.17","lon":"-76.61","boundingbox":["39.10","39.22","-76.70","-76.55"]}]`)
		default:
			fmt.Fprint(w, `[]`)
		}
	}))
	defer srv.Close()
	g := testGeo(srv, t.TempDir())
	home := Place{Street: "123 Main St", City: "Glen Burnie, MD", Zip: "21061"}
	res := g.Explain(context.Background(), home)
	if res.Used < 0 || res.Candidates[res.Used].Kind != "Address" || res.Candidates[res.Used].Text != "123 Main St, Glen Burnie, MD 21061" {
		t.Fatalf("resolution = %+v, want the address used", res)
	}
	if home.String() != "123 Main St, Glen Burnie, MD 21061" || (Place{City: "Glen Burnie, MD", Zip: "21061"}).String() != "Glen Burnie, MD 21061" {
		t.Errorf("the street is part of the place's text: %q", home.String())
	}
	// An address that cannot be found falls back to the city; a place with only an address is not empty.
	res = g.Explain(context.Background(), Place{Street: "1 Nowhere Rd", City: "Glen Burnie, MD"})
	if res.Used < 0 || res.Candidates[res.Used].Kind != "City" {
		t.Errorf("fallback = %+v", res)
	}
	if (Place{Street: "123 Main St"}).Empty() {
		t.Error("an address alone is a place")
	}
}

func TestTheHomeAddressIsSavedOnTheCostsScreenAndUsedAsHome(t *testing.T) {
	dir := t.TempDir()
	m := newModel(Store{Dir: dir})
	m.mode = modeCommand
	m = typeInto(m, "g")
	m.costInputs[5].SetValue("Glen Burnie, MD")
	m.costInputs[7].SetValue("  123 Main St ")
	for i := 0; i < len(m.costInputs); i++ {
		m = press(m, tea.KeyEnter)
	}
	if m.err != nil || m.settings.HomeAddress != "123 Main St" {
		t.Fatalf("err=%v settings=%+v", m.err, m.settings)
	}
	if got := m.settings.Home(); got.Street != "123 Main St" || got.City != "Glen Burnie, MD" {
		t.Errorf("home = %+v", got)
	}
	if again := newModel(Store{Dir: dir}); again.settings.HomeAddress != "123 Main St" {
		t.Errorf("not saved: %+v", again.settings)
	}
	bad := m.settings
	bad.HomeAddress = strings.Repeat("x", MaxHomeAddress+1)
	if err := bad.Validate(); err == nil {
		t.Error("a very long address is rejected")
	}
	if !strings.Contains(plainText(m.costsView()), "Home address") {
		t.Errorf("the costs screen has the field")
	}
}

func TestAnAddressTheMapFilesUnderAnotherLocalityIsFoundByStateAndZip(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		queries = append(queries, q)
		switch {
		case q == "123 Main St, MD 21061": // the map's locality is not the mailing city
			fmt.Fprint(w, `[{"lat":"39.1612","lon":"-76.6201","boundingbox":["39.1611","39.1613","-76.6202","-76.6200"]}]`)
		case strings.HasPrefix(q, "Glen Burnie"):
			fmt.Fprint(w, `[{"lat":"39.17","lon":"-76.61","boundingbox":["39.10","39.22","-76.70","-76.55"]}]`)
		default:
			fmt.Fprint(w, `[]`)
		}
	}))
	defer srv.Close()
	g := testGeo(srv, t.TempDir())
	res := g.Explain(context.Background(), Place{Street: "123 Main St", City: "Glen Burnie, MD", Zip: "21061"})
	if res.Used < 0 || res.Candidates[res.Used].Kind != "Address" || res.Candidates[res.Used].Text != "123 Main St, MD 21061" {
		t.Fatalf("resolution = %+v, want the address found by state and ZIP", res)
	}
	if len(queries) < 2 || queries[0] != "123 Main St, Glen Burnie, MD 21061" || queries[1] != "123 Main St, MD 21061" {
		t.Errorf("queries = %q: most exact first, then without the city", queries)
	}
	// With no ZIP there is no second text: the city is the fallback.
	queries = nil
	res = g.Explain(context.Background(), Place{Street: "123 Main St", City: "Glen Burnie, MD"})
	if res.Used < 0 || res.Candidates[res.Used].Kind != "City" {
		t.Errorf("without a ZIP: %+v", res)
	}
}
