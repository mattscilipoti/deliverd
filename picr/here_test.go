package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// hereModel is a model on the table with three routes, a fake map, and Here set to "Odenton, MD".
func hereModel(t *testing.T) (model, *fakeTravel) {
	t.Helper()
	ft := &fakeTravel{miles: map[string]float64{
		"Odenton, MD > Severn, MD":   12, // Here to the origin
		"Waldorf, MD > Odenton, MD":  30, // the destination to Here
		"Odenton, MD > Bowie, MD":    5,
		"Largo, MD > Odenton, MD":    7,
		"Odenton, MD > Laurel, MD":   9,
		"Columbia, MD > Odenton, MD": 4,
	}}
	m := newModel(Store{Dir: t.TempDir()})
	m.travel = ft
	m.now = func() time.Time { return time.Date(2026, 11, 18, 10, 0, 0, 0, time.Local) }
	base := Route{Pay: 60, Duration: time.Hour, Deliveries: 2, Miles: 20, PostedAt: m.now().Add(-time.Hour)}
	for _, c := range [][2]string{{"Severn, MD", "Waldorf, MD"}, {"Bowie, MD", "Largo, MD"}, {"Laurel, MD", "Columbia, MD"}} {
		r := base
		r.Origin, r.Destination = c[0], c[1]
		r.Pay += float64(len(m.routes)) * 10
		m.routes = append(m.routes, r)
	}
	m.herePlace, m.hereSetAt = "Odenton, MD", m.now().Add(-20*time.Minute)
	m.settings.Miles = MilesHere // Here is set, so the miles are route + from here
	m.hereAsked = map[string]bool{}
	for _, r := range m.routes { // a baseline that has not been measured; autoHereModel is the one that measures at once
		m.hereAsked[hereKey(m.herePlace, r)] = true
	}
	m = press(m, tea.KeyEsc)
	return m, ft
}

// autoHereModel is the same table with Here set the way the form sets it, so every route is measured in the background.
func autoHereModel(t *testing.T) (model, *fakeTravel) {
	t.Helper()
	m, ft := hereModel(t)
	m.herePlace, m.hereAsked, m.settings.Miles = "", nil, DefaultMiles
	m.setHerePlace("Odenton, MD")
	return m, ft
}

// finish runs a command, and the commands of a batch, and feeds the measurements it makes back into the model. It
// ignores everything else (the cursor's blink would never end).
func finish(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	if cmd == nil {
		return m
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			m = finish(t, m, c)
		}
	case hereMsg:
		nm, _ := m.Update(msg)
		m = nm.(model)
	}
	return m
}

func TestHereIsKeptInMemoryOnlyAndNeverSavedAnywhere(t *testing.T) {
	dir := t.TempDir()
	store := Store{Dir: dir}
	m := newModel(store)
	m.now = func() time.Time { return time.Date(2026, 11, 18, 10, 0, 0, 0, time.Local) }
	m.setFocus(fHere)
	m.inputs[fHere].SetValue("  Odenton, MD ")
	m.setFocus(fNotes) // leaving the field keeps it
	if m.herePlace != "Odenton, MD" || m.hereSetAt.IsZero() || m.settings.Miles != MilesHere {
		t.Fatalf("here %q set %v miles %v: want it kept and the miles on Here", m.herePlace, m.hereSetAt, m.settings.Miles)
	}
	if again := newModel(store); again.herePlace != "" || again.inputs[fHere].Value() != "" {
		t.Errorf("Here was kept on disk: %q", again.herePlace)
	}
	if _, err := os.Stat(filepath.Join(dir, ".here.json")); err == nil {
		t.Errorf("a Here file was written")
	}
	// Retyping the same place keeps the time it was set; a new place resets it; a blank clears it.
	later := m
	later.now = func() time.Time { return m.hereSetAt.Add(3 * time.Hour) }
	later.setFocus(fHere)
	later.setFocus(fNotes)
	if !later.hereSetAt.Equal(m.hereSetAt) {
		t.Errorf("the same place moved the time: %v", later.hereSetAt)
	}
	later.inputs[fHere].SetValue("Bowie, MD")
	later.setFocus(fHere)
	later.setFocus(fNotes)
	if later.herePlace != "Bowie, MD" || !later.hereSetAt.Equal(m.hereSetAt.Add(3*time.Hour)) {
		t.Errorf("a new place: %q %v", later.herePlace, later.hereSetAt)
	}
	later.inputs[fHere].SetValue("")
	later.setFocus(fHere)
	later.setFocus(fNotes)
	if later.herePlace != "" || !later.hereSetAt.IsZero() || later.settings.Miles != DefaultMiles {
		t.Errorf("a blank Here is not cleared: %q, miles %v", later.herePlace, later.settings.Miles)
	}
	// Nothing about Here, or the legs from it, goes in a set.
	r := Route{Pay: 40, Miles: 10, Duration: time.Hour, Origin: "A", Destination: "B"}
	r.Here = HereLegs{Place: "Odenton, MD", At: time.Now(), FromMiles: 12, ToMiles: 30}
	data, err := json.Marshal(r)
	if err != nil || strings.Contains(strings.ToLower(string(data)), "here") || strings.Contains(string(data), "odenton") {
		t.Errorf("a route saves Here: %s %v", data, err)
	}
}

func TestHereStaysInTheFormWhenARouteIsAddedAndEnterInItDoesNotAdd(t *testing.T) {
	m, _ := hereModel(t)
	m.clearForm()
	if m.inputs[fHere].Value() != "Odenton, MD" {
		t.Errorf("a new form lost Here: %q", m.inputs[fHere].Value())
	}
	m.mode = modeForm
	m.setFocus(fHere)
	before := len(m.routes)
	m = press(m, tea.KeyEnter)
	if len(m.routes) != before || m.focus != fNotes {
		t.Errorf("Enter in Here: %d routes (was %d), focus %d", len(m.routes), before, m.focus)
	}
}

func TestPressingHMeasuresTheHighlightedRowAgain(t *testing.T) {
	m, ft := hereModel(t)
	row0 := m.routeAtRow(0)
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = finish(t, nm.(model), cmd)
	if m.settings.Scope() != MilesHere {
		t.Fatalf("scope %v", m.settings.Scope())
	}
	if m.routeAtRow(m.sel) != row0 {
		t.Errorf("the highlight left the measured route: row %d shows route %d, not %d", m.sel, m.routeAtRow(m.sel), row0)
	}
	r := m.routes[row0]
	if !r.Here.Calculated() || r.Here.FromMiles == 0 || r.Here.ToMiles == 0 || r.Here.Place != "Odenton, MD" {
		t.Fatalf("not measured: %+v (calls %v)", r.Here, ft.calls)
	}
	if got, want := hereLegText(r, true), FormatLeg(r.Here.FromMiles, r.Here.FromDuration); got != want || got == "" {
		t.Errorf("From here %q, want %q", got, want)
	}
	// The scope adds the leg from Here, so the net is lower than on the route alone.
	with, route := m.settings, m.settings
	route.Miles = MilesRoute
	if with.Net(r) >= route.Net(r) || with.DrivenMiles(r) != r.Miles+r.Here.FromMiles {
		t.Errorf("net %v vs %v, driven %v", with.Net(r), route.Net(r), with.DrivenMiles(r))
	}
	// Only the pressed row was measured, with the two legs and no more.
	for i, o := range m.routes {
		if i != row0 && o.Here.Calculated() {
			t.Errorf("row %d was measured too", i)
		}
	}
	if len(ft.calls) != 2 {
		t.Errorf("lookups %v, want just the two legs of one row", ft.calls)
	}
}

func TestEveryAvailableRouteIsMeasuredFromHereAtOnceAndOthersAreNot(t *testing.T) {
	m, ft := autoHereModel(t)
	m.routes[1].ClosedAt = m.now().Add(-time.Minute)    // closed: not available
	m.routes[2].BidDeniedAt = m.now().Add(-time.Minute) // denied: gone
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})  // any message starts them
	m = finishAll(t, nm.(model), cmd)
	if !m.routes[0].Here.Calculated() {
		t.Errorf("the available route was not measured")
	}
	if m.routes[1].Here.Calculated() || m.routes[2].Here.Calculated() {
		t.Errorf("a closed or denied route was measured: %+v %+v", m.routes[1].Here, m.routes[2].Here)
	}
	if m.hereBusy != 0 {
		t.Errorf("%d measurements still out", m.hereBusy)
	}
	if !strings.Contains(m.status, "Measured") {
		t.Errorf("status = %q: one line says what was measured", m.status)
	}
	// Measured once: another message starts nothing.
	n := len(ft.calls)
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = finishAll(t, nm.(model), cmd)
	if len(ft.calls) != n {
		t.Errorf("measured again: %v", ft.calls[n:])
	}
}

func TestTheHomeLookupsWaitForTheMeasurementsFromHere(t *testing.T) {
	m, ft := autoHereModel(t)
	m.settings.HomeCity = "Glen Burnie, MD"
	m.routes[0].Destination = "York, PA" // wants the drive home
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = nm.(model)
	if m.hereBusy == 0 || cmd == nil {
		t.Fatalf("the measurements from Here did not start: busy %d", m.hereBusy)
	}
	if c := m.estimateTravel(); c != nil {
		t.Errorf("the lookups from home started while Here is being measured")
	}
	if c := m.estimateHomeLegs(); c != nil {
		t.Errorf("the drive home started while Here is being measured")
	}
	m = finishAll(t, m, cmd)
	if m.hereBusy != 0 {
		t.Fatalf("busy %d", m.hereBusy)
	}
	released := false
	for _, call := range ft.calls {
		if call == "York, PA > Glen Burnie, MD" {
			released = true
		}
	}
	if !released {
		t.Errorf("once Here is measured the drive home is looked up: %v", ft.calls)
	}
}

// finishAll runs a command and everything it leads to (measurements and the lookups they release), for tests that
// want the table settled.
func finishAll(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	for _, msg := range drainMsgs(cmd) {
		switch msg.(type) {
		case hereMsg, homeLegMsg, travelMsg:
			nm, next := m.Update(msg)
			m = finishAll(t, nm.(model), next)
		}
	}
	return m
}

// routeAtRow is the index in routes of the route shown at row n of the table.
func (m model) routeAtRow(n int) int { return m.ranked()[n] }

func TestTheMilesFollowHereAndAreNeverSaved(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	if m.settings.Scope() != DefaultMiles {
		t.Fatalf("starts on %v", m.settings.Scope())
	}
	m.setHerePlace("Odenton, MD")
	if m.settings.Scope() != MilesHere {
		t.Errorf("Here is set: %v", m.settings.Scope())
	}
	m.setHerePlace("")
	if m.settings.Scope() != DefaultMiles {
		t.Errorf("Here is cleared: %v", m.settings.Scope())
	}
	// m reaches it as the fifth scope, with Here or not (with none it adds nothing).
	m.enterCommandMode()
	for i := 0; i < 5 && m.settings.Scope() != MilesHere; i++ {
		m = typeInto(m, "m")
	}
	if m.settings.Scope() != MilesHere || !strings.Contains(m.status, "Miles(5/5): route + from here") {
		t.Fatalf("m did not reach it: %v %q", m.settings.Scope(), m.status)
	}
	// It is never saved, whatever saves the settings.
	if err := m.store.SaveSettings(m.settings); err != nil {
		t.Fatal(err)
	}
	if again := newModel(Store{Dir: m.store.Dir}); again.settings.Scope() != DefaultMiles {
		t.Errorf("saved the Here scope: %v", again.settings.Scope())
	}
}

func TestTheBasisLineAndTheFieldsSayWhatIsWrongWithTheLegs(t *testing.T) {
	m, _ := hereModel(t)
	m.settings.Miles = MilesHere
	line := func(m model) string {
		for _, l := range strings.Split(plainText(m.View()), "\n") {
			if strings.HasPrefix(l, "Basis(") {
				return l
			}
		}
		return ""
	}
	if l := line(m); !strings.Contains(l, "[route + from here · Here is 20m old (H refreshes it) · not calculated for this route (h)") {
		t.Errorf("not calculated: %q", l)
	}
	m.herePlace = ""
	if l := line(m); !strings.Contains(l, "[route + from here · no Here: travel is not counted (H, l, or type one)]") {
		t.Errorf("no Here: %q", l)
	}
	m.herePlace = "Odenton, MD"
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = finish(t, nm.(model), cmd)
	if l := line(m); !strings.Contains(l, "[route + from here") || strings.Contains(l, "stale") || strings.Contains(l, "not calculated") {
		t.Errorf("fresh: %q", l)
	}
	if v := plainText(m.View()); !strings.Contains(v, "From here") || strings.Contains(v, "stale") {
		t.Errorf("fresh form:\n%s", v)
	}
	// Stale by age.
	m.now = func() time.Time { return time.Date(2026, 11, 18, 11, 30, 0, 0, time.Local) }
	if l := line(m); !strings.Contains(l, "stale: measured 10:00") {
		t.Errorf("stale by age: %q", l)
	}
	if v := plainText(m.View()); !strings.Contains(v, "stale") {
		t.Errorf("the legs do not say stale:\n%s", v)
	}
	// Stale because Here changed.
	m.now = func() time.Time { return time.Date(2026, 11, 18, 10, 5, 0, 0, time.Local) }
	m.herePlace = "Bowie, MD"
	if l := line(m); !strings.Contains(l, "stale: measured from Odenton, MD") {
		t.Errorf("stale by place: %q", l)
	}
	// A leg the map could not give.
	m.herePlace = "Odenton, MD"
	m.routes[m.ranked()[m.sel]].Here.ToErr = "to here: no route"
	if l := line(m); !strings.Contains(l, "could not be measured: to here: no route") {
		t.Errorf("failed: %q", l)
	}
}

func TestHerePlacesAreReadAsZipsStreetsOrCities(t *testing.T) {
	for in, want := range map[string]Place{
		"21061":                         {Zip: "21061"},
		"975 Waterview Dr, Crownsville": {Street: "975 Waterview Dr", City: "Crownsville"},
		"Odenton, MD":                   {City: "Odenton, MD"},
		"7th Street":                    {City: "7th Street"},
	} {
		if got := hereToPlace(in); got != want {
			t.Errorf("%q read as %+v, want %+v", in, got, want)
		}
	}
}

func TestTheAnalysisScreenLeavesOutRoutePlusFromHere(t *testing.T) {
	m := typeInto(analysisModel(t), "A")
	seen := map[MilesScope]bool{}
	for i := 0; i < 6; i++ {
		m = typeInto(m, "m")
		seen[m.analysis.settings.Scope()] = true
	}
	if seen[MilesHere] || len(seen) != 4 {
		t.Errorf("scopes seen on the analysis screen: %v", seen)
	}
}

func TestTheHomeAndHereFieldsAreAThirdColumnWhenThereIsRoomAndLinesOtherwise(t *testing.T) {
	m, _ := hereModel(t)
	m.settings.HomeCity, m.settings.HomeState = "Crownsville, MD", "MD"
	rowOf := func(m model, prefix string) string {
		for _, l := range strings.Split(plainText(m.View()), "\n") {
			if strings.HasPrefix(l, prefix) {
				return l
			}
		}
		return ""
	}
	m.width = 100
	if l := rowOf(m, "Home"); !strings.HasPrefix(l, "Home ") || strings.Contains(l, "From") {
		t.Errorf("narrow: Home is not on a line of its own: %q", l)
	}
	if l := rowOf(m, "Here"); !strings.HasPrefix(l, "Here ") || strings.Contains(l, "From") {
		t.Errorf("narrow: Here is not on a line of its own: %q", l)
	}
	if l := rowOf(m, "From here"); !strings.Contains(l, "To here") {
		t.Errorf("narrow: From here and To here are not on a line: %q", l)
	}
	if strings.Contains(rowOf(m, "Carrier"), "Home") || !strings.Contains(rowOf(m, "Posted")+rowOf(m, "Closed"), "From home") {
		t.Errorf("narrow: From home and To home stay in the second column")
	}
	m.width = 2*formCellWidth + hereColWidth
	for prefix, want := range map[string]string{"Carrier": "Posted", "Vendor": "Closed", "Pay": "Home", "Miles": "From home", "Duration": "To home", "Deliveries": "Here", "Fit": "From here"} {
		if l := rowOf(m, prefix); !strings.Contains(l, want) {
			t.Errorf("wide: row %s lacks %s:\n%s", prefix, want, l)
		}
	}
	for _, l := range strings.Split(plainText(m.View()), "\n") {
		if strings.HasPrefix(l, "Here") || strings.HasPrefix(l, "Home") {
			t.Errorf("wide: a field is also on a line of its own: %q", l)
		}
	}
}

// markTravel is a fake map that also says how a place resolved.
type markTravel struct {
	fakeTravel
	used map[string]string // a place's text to the kind used: "Address", "ZIP" or "City"
}

func (mt *markTravel) Explain(_ context.Context, pl Place) Resolution {
	for text, kind := range mt.used {
		if strings.Contains(pl.String(), text) {
			return Resolution{Candidates: []Candidate{{Kind: kind, Text: text}}, Used: 0}
		}
	}
	return Resolution{Candidates: []Candidate{{Kind: "City", Text: pl.String(), Err: errors.New("not found")}}, Used: -1}
}

func TestHomeAndHereShowHowExactlyTheyWereLocated(t *testing.T) {
	m, _ := hereModel(t)
	m.width = 2*formCellWidth + hereColWidth
	m.settings.HomeCity, m.settings.HomeState, m.settings.HomeAddress = "Crownsville, MD", "MD", "975 Waterview Dr"
	m.loadForm(m.routes[m.routeAtRow(0)])
	row := func(prefix string) string { // the cell that starts with prefix, up to the gap before the next
		for _, l := range strings.Split(plainText(m.View()), "\n") {
			if i := strings.Index(l, prefix); i >= 0 {
				rest := l[i:]
				if j := strings.Index(rest, "     "); j >= 0 {
					rest = rest[:j]
				}
				return strings.Join(strings.Fields(rest), " ") // the cursor's space and the icon's: one
			}
		}
		return ""
	}
	// Until the lookups land, what was configured and typed says it: an address, and a city.
	if !strings.HasPrefix(row("Home "), "Home "+AddressMark+" ") || !strings.Contains(row("Home "), "975 Waterview Dr") {
		t.Errorf("home before the lookup: %q", row("Home "))
	}
	if !strings.HasPrefix(row("Here "), "Here "+CityMark+" ") || !strings.Contains(row("Here "), "Odenton, MD") || !strings.Contains(row("Here "), "set ") {
		t.Errorf("here before the lookup: %q", row("Here "))
	}
	// The lookups say otherwise: the address was not found and the ZIP was used for Home; Here is an address.
	mt := &markTravel{fakeTravel: *m.travel.(*fakeTravel), used: map[string]string{"Waterview": "ZIP", "Odenton": "Address"}}
	m.travel = mt
	for _, c := range drainMsgs(m.markCmds()) {
		mm, ok := c.(markMsg)
		if !ok {
			t.Fatalf("a lookup said %T", c)
		}
		m.applyMark(mm)
	}
	if !strings.HasPrefix(row("Home "), "Home "+ZipMark+" ") {
		t.Errorf("home after the lookup: %q", row("Home "))
	}
	if !strings.HasPrefix(row("Here "), "Here "+AddressMark+" ") {
		t.Errorf("here after the lookup: %q", row("Here "))
	}
	// Nothing found at all is a warning; a new Here forgets the old icon until its lookup lands.
	mt.used = map[string]string{}
	m.hereMark, m.hereMarkFor = "", ""
	for _, c := range drainMsgs(m.markCmds()) {
		m.applyMark(c.(markMsg))
	}
	if m.hereAccuracy() != "⚠" {
		t.Errorf("a place that was not found: %q", m.hereAccuracy())
	}
	m.setHerePlace("Bowie, MD")
	if m.hereMark != "" || !m.markHere || m.hereAccuracy() != CityMark {
		t.Errorf("a new Here: mark %q, lookup wanted %v, shows %q", m.hereMark, m.markHere, m.hereAccuracy())
	}
	// A lookup that comes back for an old Here is ignored.
	m.applyMark(markMsg{key: "Odenton, MD", res: Resolution{Candidates: []Candidate{{Kind: "Address"}}, Used: 0}})
	if m.hereMark != "" {
		t.Errorf("an old Here's lookup was filed: %q", m.hereMark)
	}
}

func TestTheLegThatTheMilesScopeUsesIsMarked(t *testing.T) {
	m, _ := hereModel(t)
	m.width = 2*formCellWidth + hereColWidth
	i := m.routeAtRow(0)
	m.routes[i].TravelMiles, m.routes[i].TravelDuration = 8, 20*time.Minute // From home
	m.routes[i].HomeMiles, m.routes[i].HomeDuration = 12, 25*time.Minute    // To home
	m.routes[i].Here = HereLegs{Place: "Odenton, MD", At: m.now(), FromMiles: 5, FromDuration: 10 * time.Minute, ToMiles: 6, ToDuration: 12 * time.Minute}
	marked := func(m model) []string {
		var got []string
		for _, l := range strings.Split(plainText(m.View()), "\n") {
			for _, f := range []string{"From home", "To home", "From here", "To here"} {
				if i := strings.Index(l, f); i >= 0 {
					rest := l[i+len(f):]
					if j := strings.IndexAny(rest, "ABCDEFGHIJKLMNOPQRSTUVWXYZ"); j >= 0 {
						rest = rest[:j]
					}
					if strings.Contains(rest, CountedMark) {
						got = append(got, f)
					}
				}
			}
		}
		return got
	}
	for scope, want := range map[MilesScope]string{
		MilesRoute: "", MilesFrom: "From home", MilesTo: "To home", MilesLonger: "To home", MilesHere: "From here",
	} {
		m.settings.Miles = scope
		m.follow(i) // the scope changes the ranking: stay on the route that has the legs
		for _, l := range strings.Split(plainText(m.View()), "\n") {
			for _, f := range []string{"From here", "To here"} {
				if i := strings.Index(l, f); i >= 0 && strings.Contains(l[i:], "…") {
					t.Errorf("%v: %s is cut off: %q", scope, f, l)
				}
			}
		}
		if got := strings.Join(marked(m), ","); got != want {
			t.Errorf("%v: marked %q, want %q", scope, got, want)
		}
	}
}

func TestANewHereClearsTheLegsAndMeasuresEveryAvailableRouteAgain(t *testing.T) {
	m, ft := autoHereModel(t)
	for _, r := range m.routes { // from Bowie: 15 mi to each origin, 20 mi back from each destination
		ft.miles["Bowie, MD > "+r.Origin] = 15
		ft.miles[r.Destination+" > Bowie, MD"] = 20
	}
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = finishAll(t, nm.(model), cmd)
	for i, r := range m.routes {
		if !r.Here.Calculated() || r.Here.Place != "Odenton, MD" {
			t.Fatalf("route %d not measured from Odenton: %+v", i, r.Here)
		}
	}
	// The same place again changes nothing.
	m.mode = modeForm
	m.setFocus(fHere)
	m.inputs[fHere].SetValue("Odenton, MD")
	m.setFocus(fNotes)
	if !m.routes[0].Here.Calculated() {
		t.Errorf("the same Here cleared the measurement")
	}
	// A new place clears every row, and measures them all again.
	m.inputs[fHere].SetValue("Bowie, MD")
	m.setFocus(fHere)
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyTab}) // leaving the field, through Update as a key does
	m = nm.(model)
	for i, r := range m.routes {
		if r.Here.Calculated() {
			t.Errorf("route %d kept old legs: %+v", i, r.Here)
		}
	}
	if cmd == nil {
		t.Fatalf("no new measurement")
	}
	m = finishAll(t, m, cmd)
	for i, r := range m.routes {
		if h := r.Here; h.Place != "Bowie, MD" || h.FromMiles != 15 || h.ToMiles != 20 {
			t.Errorf("route %d measured from the new place: %+v", i, h)
		}
	}
}

// drainMsgs runs a command (and the commands of a batch) and returns what they said, without feeding it back.
func drainMsgs(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, drainMsgs(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

func TestCtrlGInTheFormMeasuresTheRouteBeingEdited(t *testing.T) {
	m, _ := hereModel(t)
	// A new route is not measured: there is nothing to measure yet.
	m.clearForm()
	m.mode = modeForm
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlG})
	for _, msg := range drainMsgs(cmd) {
		if _, ok := msg.(hereMsg); ok {
			t.Errorf("a new route was measured")
		}
	}
	if !strings.Contains(nm.(model).status, "Add the route first") {
		t.Errorf("new route: status %q", nm.(model).status)
	}
	// Editing one is.
	m, _ = hereModel(t)
	i := m.routeAtRow(1)
	m.editing = i
	m.loadForm(m.routes[i])
	m.mode = modeForm
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlG})
	m = finish(t, nm.(model), cmd)
	if !m.routes[i].Here.Calculated() {
		t.Errorf("not measured")
	}
	// Typing a new Here and pressing Ctrl+G in the field uses it at once.
	m.setFocus(fHere)
	m.inputs[fHere].SetValue("Odenton, MD") // unchanged from the model's: nothing to clear
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlG})
	m = finish(t, nm.(model), cmd)
	if !m.routes[i].Here.Calculated() {
		t.Errorf("not measured after Ctrl+G in the Here field")
	}
}

func TestFromHomeAndToHomeAreReadOnlyAndTheCursorSkipsThem(t *testing.T) {
	for _, f := range []int{fFromHome, fToHome, fHome, fFromHere, fToHere} {
		if !isReadOnly(f) {
			t.Errorf("%s is not read-only", fieldLabels[f])
		}
	}
	m, _ := hereModel(t)
	m.mode = modeForm
	m.setFocus(fMaxDim)
	var visited []string
	for i := 0; i < 4; i++ {
		m = press(m, tea.KeyTab)
		visited = append(visited, fieldLabels[m.focus])
	}
	if got := strings.Join(visited, ","); got != "Here,Notes,Carrier,Offered" {
		t.Errorf("Tab from Max dim visits %s", got)
	}
	m.setFocus(fHere)
	m = press(m, tea.KeyShiftTab)
	if m.focus != fMaxDim {
		t.Errorf("Shift+Tab from Here reaches %s, not Max dim", fieldLabels[m.focus])
	}
}

func TestTheColumnAfterTheOriginAddressStaysWhereItIs(t *testing.T) {
	m, _ := vendorModel()
	m.width = 2*formCellWidth + hereColWidth
	m.settings.HomeCity, m.settings.HomeState = "Crownsville, MD", "MD"
	where := func(m model) map[string]int { // where each third-column label starts on its line
		got := map[string]int{}
		for _, l := range strings.Split(plainText(m.formView()), "\n") {
			for _, label := range []string{"Home", "From home", "To home", "Here", "From here", "To here"} {
				if i := strings.Index(l, label+" "); i >= 0 && i > 2*formCellWidth-8 {
					got[label] = lipgloss.Width(l[:i])
				}
			}
		}
		return got
	}
	m.enterCommandMode()
	without := where(m)
	m = run(m, m.estimateTravel()) // the shop is found: there is an address line under Origin
	m.enterCommandMode()
	with := where(m)
	for label, col := range without {
		if with[label] != col {
			t.Errorf("%s starts at cell %d with the address line, %d without", label, with[label], col)
		}
	}
	if len(with) != 6 {
		t.Errorf("third column labels found: %v", with)
	}
	for _, l := range strings.Split(m.formView(), "\n") {
		if strings.Contains(l, "\uFE0F") {
			t.Errorf("an emoji with a variation selector is in the form, which terminals draw at another width than it is counted: %q", plainText(l))
		}
	}
}

func TestNoIconsFollowFromHereAndToHere(t *testing.T) {
	m, _ := hereModel(t)
	m.width = 2*formCellWidth + hereColWidth
	i := m.routeAtRow(0)
	m.routes[i].Here = HereLegs{Place: "Odenton, MD", At: m.now(), FromMiles: 5, FromDuration: 10 * time.Minute, ToMiles: 6, ToDuration: 12 * time.Minute}
	m.settings.Miles = MilesHere
	m.follow(i)
	for _, l := range strings.Split(plainText(m.View()), "\n") {
		for _, f := range []string{"From here", "To here"} {
			if at := strings.Index(l, f); at >= 0 {
				rest := l[at+len(f):]
				for _, icon := range []string{AddressMark, ZipMark, CityMark, VendorMark} {
					if strings.Contains(rest, icon) {
						t.Errorf("%s is followed by %s: %q", f, icon, l)
					}
				}
			}
		}
	}
}

// limitedTravel refuses its first n drives as a rate limit, then answers like fakeTravel.
type limitedTravel struct {
	*fakeTravel
	refuse int
	until  time.Time
}

func (l *limitedTravel) Drive(ctx context.Context, from, to Place) (Leg, error) {
	if l.refuse > 0 {
		l.refuse--
		return Leg{}, &RateLimitedError{Host: "nominatim.openstreetmap.org", Until: l.until}
	}
	return l.fakeTravel.Drive(ctx, from, to)
}

func TestARateLimitIsNotAFailureItIsSaidAndCountedAndTriedAgain(t *testing.T) {
	m, ft := autoHereModel(t)
	start := m.now()
	lt := &limitedTravel{fakeTravel: ft, refuse: 1, until: start.Add(30 * time.Second)}
	m.travel = lt
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = nm.(model)
	var retry tea.Cmd
	for _, msg := range drainMsgs(cmd) {
		if hm, ok := msg.(hereMsg); ok {
			nm, c := m.Update(hm)
			m = nm.(model)
			if c != nil {
				retry = c
			}
		}
	}
	if m.hereLimited != 1 || !strings.Contains(m.status, "wait for the map service") {
		t.Errorf("limited %d status %q: want it counted, and the waiting said", m.hereLimited, m.status)
	}
	logged := false
	for _, a := range m.activity {
		if strings.Contains(a.Text, "slow down") && strings.Contains(a.Text, "1 so far") {
			logged = true
		}
	}
	if !logged {
		t.Errorf("it is in the activity log, so its frequency can be seen: %+v", m.activity)
	}
	limited := 0
	for _, r := range m.routes {
		if r.Here.Calculated() && r.Here.FromErr != "" {
			t.Errorf("a rate limit was filed as a failure: %+v", r.Here)
		}
		if !r.Here.Calculated() {
			limited++
		}
	}
	if limited == 0 || retry == nil {
		t.Fatalf("the refused route should be waiting to be measured again: %d unmeasured, retry %v", limited, retry != nil)
	}
	// Until the wait is over nothing is started, whatever else lands.
	nm, cmd = m.Update(hereRetryMsg{})
	held := nm.(model)
	if c := held.startHereMeasurements(); c != nil {
		t.Errorf("a measurement was started during the wait")
	}
	// When the wait is over it is measured, with the others, and nothing failed.
	m.now = func() time.Time { return start.Add(31 * time.Second) }
	nm, cmd = m.Update(hereRetryMsg{})
	m = finishAll(t, nm.(model), cmd)
	for i, r := range m.routes {
		if !r.Here.Calculated() || r.Here.FromErr != "" {
			t.Errorf("route %d after the retry: %+v", i, r.Here)
		}
	}
}

// tierModel is a table of routes at the given pays (one hour, 20 miles each), with Here set the way the form sets
// it and a fake map that answers every leg with legMiles[i] miles (the default 5), so what is measured can be seen.
func tierModel(t *testing.T, pays []float64, legMiles map[int]float64) (model, *fakeTravel) {
	t.Helper()
	m, ft := hereModel(t)
	m.routes = nil
	ft.miles = map[string]float64{}
	for k, pay := range pays {
		o, d := "O"+string(rune('A'+k)), "D"+string(rune('A'+k))
		m.routes = append(m.routes, Route{Pay: pay, Miles: 20, Duration: time.Hour, Deliveries: 2, Fit: FitEasy,
			Origin: o, Destination: d, PostedAt: m.now().Add(-time.Hour)})
		miles := 5.0
		if l, ok := legMiles[k]; ok {
			miles = l
		}
		ft.miles["Odenton, MD > "+o] = miles
		ft.miles[d+" > Odenton, MD"] = miles
	}
	m.herePlace, m.hereAsked, m.settings.Miles = "", nil, DefaultMiles
	m.setHerePlace("Odenton, MD")
	return m, ft
}

func measured(m model) map[int]bool {
	out := map[int]bool{}
	for i, r := range m.routes {
		if r.Here.Calculated() {
			out[i] = true
		}
	}
	return out
}

func TestOnlyTakesAndTheTopRowsThatAreTakeOrFairAreMeasuredAndASkipOnlyByH(t *testing.T) {
	// Seven Takes, a Fair and a Skip.
	m, _ := tierModel(t, []float64{300, 250, 200, 150, 100, 60, 30, 10, 200}, nil)
	m.routes[8].Fit = FitNo // does not fit: a stop, so a Skip
	m.hereAsked, m.herePlace = nil, ""
	m.setHerePlace("Odenton, MD")
	verdicts := m.verdictState().verdicts
	if verdicts[6].v != verdictTake || verdicts[7].v != verdictFair || verdicts[8].v != verdictSkip {
		t.Fatalf("setup: the tiers are %v %v %v", verdicts[6].v, verdicts[7].v, verdicts[8].v)
	}
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = finishAll(t, nm.(model), cmd)
	got := measured(m)
	for i := 0; i <= 6; i++ {
		if !got[i] {
			t.Errorf("Take route %d was not measured", i)
		}
	}
	if got[7] || got[8] {
		t.Errorf("the Fair below the top rows or the Skip was measured: %v", got)
	}
	// h on the Skip measures it, as asked.
	m = typeInto(m, "G") // the bottom row
	for m.ranked()[m.sel] != 8 {
		m = typeInto(m, "j")
	}
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = finishAll(t, nm.(model), cmd)
	if !m.routes[8].Here.Calculated() {
		t.Errorf("h did not measure the Skip row")
	}
}

func TestTheTopRowsThatAreFairAreMeasuredToo(t *testing.T) {
	// One Take, then Fairs: the top three rows are measured, the Fairs below are not.
	m, _ := tierModel(t, []float64{300, 10, 9, 8, 7}, map[int]float64{0: 0.1, 1: 0.1, 2: 0.1, 3: 0.1, 4: 0.1}) // short drives: the order holds
	verdicts := m.verdictState().verdicts
	if verdicts[0].v != verdictTake || verdicts[1].v != verdictFair || verdicts[4].v == verdictTake {
		t.Fatalf("setup: tiers %v %v %v", verdicts[0].v, verdicts[1].v, verdicts[4].v)
	}
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = finishAll(t, nm.(model), cmd)
	got := measured(m)
	if !got[0] || !got[1] || !got[2] {
		t.Errorf("the top three rows were not all measured: %v", got)
	}
	if got[3] || got[4] {
		t.Errorf("a Fair below the top three was measured: %v", got)
	}
}

func TestMeasuringCanLowerARouteAndSoLiftAnotherIntoTheTopRowsWhichIsThenMeasured(t *testing.T) {
	// The Take has a long drive and falls; the Fairs rise and the one that reaches the top three is measured next.
	m, _ := tierModel(t, []float64{300, 10, 9, 8, 7}, map[int]float64{0: 400})
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = finishAll(t, nm.(model), cmd)
	got := measured(m)
	if !got[0] || !got[1] || !got[2] || !got[3] {
		t.Errorf("after the Take fell, the Fair that rose into the top three was not measured: %v", got)
	}
	if got[4] {
		t.Errorf("one too many was measured: %v", got)
	}
	// And the top three rows now are all measured: whatever you might pick has its drive counted.
	for pos, i := range m.ranked() {
		if pos < HereTopRows && !m.routes[i].Here.Calculated() && m.verdictState().verdicts[i].v != verdictSkip {
			t.Errorf("row %d (route %d) is in the top rows and not measured", pos+1, i)
		}
	}
}

func TestTheRoutesAreMeasuredBestFirst(t *testing.T) {
	m, _ := tierModel(t, []float64{100, 300, 200}, nil)
	var order []string
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = nm.(model)
	for _, msg := range drainMsgs(cmd) {
		if hm, ok := msg.(hereMsg); ok {
			order = append(order, hm.origin)
		}
	}
	if strings.Join(order, ",") != "OB,OC,OA" {
		t.Errorf("measured in the order %v, want the best row first (pays 300, 200, 100)", order)
	}
}

func TestTheFromHereColumnShowsDriveTimeThenDistanceAndABarWhileARowAwaitsItsLookup(t *testing.T) {
	m, _ := tierModel(t, []float64{300, 250, 200, 10, 2}, map[int]float64{1: 40})
	m.routes[4].Fit = FitNo // a Skip: never measured on its own
	m.width, m.height = 140, 40
	rowText := func(m model, route string) string {
		for _, l := range strings.Split(plainText(m.tableIn(0)), "\n") {
			if strings.Contains(l, route) {
				return l
			}
		}
		return ""
	}
	// Before anything lands: the Takes wait (a bar left of the column), the Fair and the Skip do not.
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = nm.(model)
	head := ""
	for _, l := range strings.Split(plainText(m.tableIn(0)), "\n") {
		if strings.Contains(l, HereColumnHead) {
			head = l
		}
	}
	if head == "" || !strings.HasSuffix(strings.TrimRight(head, " "), "Notes") {
		t.Fatalf("no From Here heading before Notes:\n%s", plainText(m.tableIn(0)))
	}
	col := strings.Index(head, HereColumnHead) // where its text starts; the bar stands one cell left
	for route, wantBar := range map[string]bool{"O→DA": true, "O→DB": true, "O→DC": true, "O→DD": false, "O→DE": false} {
		l := rowText(m, route)
		if l == "" {
			t.Fatalf("no row for %s", route)
		}
		if has := strings.Contains(l, HereWaitMark); has != wantBar {
			t.Errorf("%s: bar %v, want %v: %q", route, has, wantBar, l)
		}
	}
	if !strings.Contains(plainText(m.tableIn(0)), "measuring 0 of 3…") {
		t.Errorf("the line under the title says how far it has got")
	}
	// Once they land: time then distance, no bars, and the Fair and the Skip stay blank.
	m = finishAll(t, m, cmd)
	out := plainText(m.tableIn(0))
	if strings.Contains(out, HereWaitMark) || strings.Contains(out, "measuring") {
		t.Errorf("nothing is waiting any more:\n%s", out)
	}
	for route, want := range map[string]string{"O→DA": "5m 5mi", "O→DB": "40m 40mi", "O→DC": "5m 5mi"} {
		if l := rowText(m, route); !strings.Contains(l, want) {
			t.Errorf("%s: want %q in %q", route, want, l)
		}
	}
	for _, route := range []string{"O→DD", "O→DE"} {
		l := rowText(m, route)
		if i := strings.Index(l, "mi"); i >= 0 && i > col-3 {
			t.Errorf("%s should have no drive: %q", route, l)
		}
	}
	_ = col
}

func TestThereIsNoFromHereColumnWithoutHereAndTheHeadingAndRowsLineUp(t *testing.T) {
	m, _ := tierModel(t, []float64{300, 250}, nil)
	m.width, m.height = 140, 40
	m.setHerePlace("")
	if strings.Contains(plainText(m.tableIn(0)), HereColumnHead) {
		t.Errorf("a From Here column with no Here")
	}
	m.setHerePlace("Odenton, MD")
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = finishAll(t, nm.(model), cmd)
	// The values end under the end of the heading.
	endOf := func(l, text string) int { return runewidth.StringWidth(l[:strings.Index(l, text)+len(text)]) }
	var head, row string
	for _, l := range strings.Split(plainText(m.tableIn(0)), "\n") {
		switch {
		case strings.Contains(l, HereColumnHead):
			head = l
		case strings.Contains(l, "5m 5mi") && row == "":
			row = l
		}
	}
	if head == "" || row == "" || endOf(head, HereColumnHead) != endOf(row, "5m 5mi") {
		t.Errorf("the drive does not end under the heading:\n%s\n%s", head, row)
	}
	if !strings.Contains(plainText(m.tableIn(0)), HereColumnHead) {
		t.Errorf("no From Here column with Here set")
	}
}

func TestHereCompactIsTimeThenDistance(t *testing.T) {
	for _, c := range []struct {
		h    HereLegs
		want string
	}{
		{HereLegs{FromMiles: 5.34, FromDuration: 12 * time.Minute}, "12m 5.3mi"},
		{HereLegs{FromMiles: 40, FromDuration: 65 * time.Minute}, "1h:05m 40mi"},
		{HereLegs{FromErr: "from here: no route"}, "n/a"},
	} {
		if got := hereCompact(c.h); got != c.want {
			t.Errorf("%+v: %q, want %q", c.h, got, c.want)
		}
	}
}

func TestAVerdictThatADriveChangesIsSaidInTheActivityLogAndCountedInTheSummary(t *testing.T) {
	// The first route is a Take on its own; its 400 mile drive from Here sinks it.
	m, _ := tierModel(t, []float64{300, 250, 200}, map[int]float64{0: 400})
	before := m.verdictState().verdicts
	if before[0].v != verdictTake {
		t.Fatalf("setup: %v", before[0].v)
	}
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = finishAll(t, nm.(model), cmd)
	after := m.verdictState().verdicts
	if after[0].v >= verdictTake {
		t.Fatalf("setup: the long drive did not lower the verdict: %v", after[0].v)
	}
	var said []string
	for _, a := range m.activity {
		if strings.Contains(a.Text, ": verdict lowered") {
			said = append(said, a.Text)
		}
	}
	if len(said) != 1 {
		t.Fatalf("%d verdict messages, want one (the others did not change): %q", len(said), said)
	}
	for _, want := range []string{"O→DA", "from Take to " + after[0].v.String(), "due to the drive from Here (", "400mi", "net $", "was $"} {
		if !strings.Contains(said[0], want) {
			t.Errorf("the message lacks %q: %q", want, said[0])
		}
	}
	if !strings.Contains(m.status, "1 verdict lowered") || !strings.Contains(m.status, "Activity says which") {
		t.Errorf("the summary does not count it: %q", m.status)
	}
	// Measuring again with nothing changed says nothing more.
	n := len(m.activity)
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = finishAll(t, nm.(model), cmd)
	for _, a := range m.activity[n:] {
		if strings.Contains(a.Text, "verdict") {
			t.Errorf("a verdict message with no change: %q", a.Text)
		}
	}
}

func TestWhenHereChangesEveryAvailableRouteThatHadAMeasurementIsMeasuredAgainEvenASkip(t *testing.T) {
	m, ft := tierModel(t, []float64{300, 250, 200, 200, 200}, nil)
	m.routes[3].Fit = FitNo // a Skip that h will measure
	m.routes[4].Fit = FitNo // a Skip nobody measures
	m.routes[2].ClosedAt = m.now().Add(-time.Minute)
	m.hereAsked, m.herePlace = nil, ""
	m.setHerePlace("Odenton, MD")
	for i, r := range m.routes {
		ft.miles["Bowie, MD > "+r.Origin] = 9
		ft.miles[r.Destination+" > Bowie, MD"] = 9
		_ = i
	}
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = finishAll(t, nm.(model), cmd)
	// h on the first Skip.
	for m.ranked()[m.sel] != 3 {
		m = typeInto(m, "j")
	}
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = finishAll(t, nm.(model), cmd)
	if !m.routes[3].Here.Calculated() || m.routes[4].Here.Calculated() {
		t.Fatalf("setup: the Skip pressed on is measured, the other not: %v %v", m.routes[3].Here.Calculated(), m.routes[4].Here.Calculated())
	}
	// A new Here: the measured Skip is measured again, from there; the unmeasured Skip and the closed route are not.
	m.mode = modeForm
	m.inputs[fHere].SetValue("Bowie, MD")
	m.setFocus(fHere)
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = finishAll(t, nm.(model), cmd)
	if h := m.routes[3].Here; h.Place != "Bowie, MD" || h.FromMiles != 9 {
		t.Errorf("the Skip that had a measurement was not measured from the new Here: %+v", h)
	}
	if m.routes[4].Here.Calculated() {
		t.Errorf("a Skip that never had one was measured")
	}
	if m.routes[2].Here.Calculated() {
		t.Errorf("a closed route was measured")
	}
	for _, i := range []int{0, 1} {
		if m.routes[i].Here.Place != "Bowie, MD" {
			t.Errorf("Take %d not measured from the new Here: %+v", i, m.routes[i].Here)
		}
	}
}

func TestTheAnalysisTabSaysWhenTheDriveFromHereChangedTheVerdict(t *testing.T) {
	m, _ := tierModel(t, []float64{300, 250, 200}, map[int]float64{0: 400})
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = finishAll(t, nm.(model), cmd)
	m.mode = modeCommand
	lines := func(i int) []string { // the Analysis tab for route i, with the alerts it has on screen
		for m.ranked()[m.sel] != i {
			m = typeInto(m, "j")
			if m.sel == len(m.ranked())-1 && m.ranked()[m.sel] != i {
				m = typeInto(m, "k")
				for m.ranked()[m.sel] != i {
					m = typeInto(m, "k")
				}
			}
		}
		return RouteInsight(m.routes[i], m.routes, m.allOffers, m.settings, Bands{}, m.panelKinds())
	}
	l := lines(0)
	if len(l) < 2 || !strings.HasPrefix(l[1], "Lowered from Take to ") || !strings.Contains(l[1], "by the drive from Here (6h:40m 400mi)") ||
		!strings.Contains(l[1], "net $") || !strings.Contains(l[1], ", was $209.04/hr") {
		t.Fatalf("the line under the verdict: %q", l)
	}
	if !strings.HasPrefix(l[0], "Fair") && !strings.HasPrefix(l[0], "Skip") {
		t.Errorf("the verdict it explains is the first line: %q", l[0])
	}
	// A drive that changed nothing says nothing, and neither does a route that was not measured or the other miles.
	for _, i := range []int{1, 2} {
		for _, line := range lines(i) {
			if strings.Contains(line, "by the drive from Here") {
				t.Errorf("route %d: the drive did not change its verdict but the tab says so: %q", i, line)
			}
		}
	}
	unmeasured := m.routes[0]
	unmeasured.Here = HereLegs{}
	for _, line := range RouteInsight(unmeasured, m.routes, m.allOffers, m.settings, Bands{}, nil) {
		if strings.Contains(line, "by the drive from Here") {
			t.Errorf("an unmeasured route: %q", line)
		}
	}
	route := m.settings
	route.Miles = MilesRoute
	for _, line := range RouteInsight(m.routes[0], m.routes, m.allOffers, route, Bands{}, nil) {
		if strings.Contains(line, "by the drive from Here") {
			t.Errorf("route-only miles: %q", line)
		}
	}
	// And it is on the tab itself, for the highlighted row.
	m.mode = modeCommand
	for m.ranked()[m.sel] != 0 {
		m = typeInto(m, "j")
	}
	m.panelTab = tabAnalysis
	if view := strings.Join(strings.Fields(plainText(m.View())), " "); !strings.Contains(view, "Lowered from Take to") {
		t.Errorf("the Analysis tab does not show it:\n%s", plainText(m.View()))
	}
}

func TestTheWorkingShowsTheDrivesFromHereNotFromHomeWhileTheMilesAreOnHere(t *testing.T) {
	r := Route{Pay: 60, Miles: 20, Duration: time.Hour, Deliveries: 2, Origin: "Baltimore, MD", Vendor: "CVS", Destination: "Towson, MD",
		TravelMiles: 23, TravelDuration: 34 * time.Minute, TravelFrom: "975 Waterview Dr, Crownsville, MD 21032", TravelTo: TravelToVendor, TravelAddress: "5407 Harford Road",
		HomeMiles: 23, HomeDuration: 34 * time.Minute,
		Here: HereLegs{Place: "39.06710,-76.58220", At: time.Now(), FromMiles: 12.4, FromDuration: 25 * time.Minute, ToMiles: 15, ToDuration: 30 * time.Minute,
			Kind: TravelToVendor, Address: "5407 Harford Road"}}
	join := func(s Settings) string { return strings.Join(breakdownLines(r, s), "\n") }
	here := DefaultSettings()
	here.Miles = MilesHere
	got := join(here)
	for _, want := range []string{"Travel to", VendorMark + " CVS, 5407 Harford Road from Here (39.0671, -76.5822): 25m 12.4mi", "To Here", "Towson, MD: 30m 15mi (not counted)", "+ 12.4 mi from here"} {
		if !strings.Contains(got, want) {
			t.Errorf("the working lacks %q:\n%s", want, got)
		}
	}
	for _, home := range []string{"Home from", "Waterview", "~23.0mi"} {
		if strings.Contains(got, home) {
			t.Errorf("the working still shows home (%q) while the miles are on Here:\n%s", home, got)
		}
	}
	// A route not measured from Here has neither row; the other scopes show the home ones as before.
	unmeasured := r
	unmeasured.Here = HereLegs{}
	if g := strings.Join(breakdownLines(unmeasured, here), "\n"); strings.Contains(g, "Travel to") || strings.Contains(g, "Home from") {
		t.Errorf("an unmeasured route shows travel rows:\n%s", g)
	}
	from := DefaultSettings()
	from.Miles = MilesFrom
	if g := join(from); !strings.Contains(g, "Waterview") || !strings.Contains(g, "Home from") || strings.Contains(g, "To Here") {
		t.Errorf("the home scopes keep their rows:\n%s", g)
	}
}

func TestTheBasisLineSaysNoHereAndAnOldHereOnlyForTheMilesThatUseHere(t *testing.T) {
	m, _ := hereModel(t) // Here was set 20 minutes ago
	line := func(m model) string {
		for _, l := range strings.Split(plainText(m.View()), "\n") {
			if strings.HasPrefix(l, "Basis(") {
				return l
			}
		}
		return ""
	}
	if l := line(m); !strings.Contains(l, "Here is 20m old (H refreshes it)") {
		t.Errorf("an old Here on the Here miles: %q", l)
	}
	m.now = func() time.Time { return m.hereSetAt.Add(10 * time.Minute) }
	if l := line(m); strings.Contains(l, "old") {
		t.Errorf("a Here under 15 minutes old is not warned about: %q", l)
	}
	m.now = func() time.Time { return m.hereSetAt.Add(HereOldAfter + time.Minute) }
	if l := line(m); !strings.Contains(l, "Here is 16m old") {
		t.Errorf("over 15 minutes: %q", l)
	}
	// With no Here: said on the Here miles, and on no other.
	m.herePlace, m.hereSetAt = "", time.Time{}
	for scope, want := range map[MilesScope]bool{MilesHere: true, MilesRoute: false, MilesFrom: false, MilesTo: false, MilesLonger: false} {
		m.settings.Miles = scope
		if got := strings.Contains(line(m), "no Here"); got != want {
			t.Errorf("%v: no-Here note %v, want %v: %q", scope, got, want, line(m))
		}
		if scope != MilesHere && strings.Contains(line(m), "old") {
			t.Errorf("%v: an Here age on miles that do not use it: %q", scope, line(m))
		}
	}
	// A Here that is old is not warned about on the other miles either.
	m.herePlace, m.hereSetAt = "Odenton, MD", m.now().Add(-time.Hour)
	m.settings.Miles = MilesRoute
	if l := line(m); strings.Contains(l, "old") {
		t.Errorf("route only: %q", l)
	}
}

func TestAMeasurementFromHereOrADriveHomeLandingIsNotAnUnsavedChange(t *testing.T) {
	m, _ := autoHereModel(t)
	m.setName = "today"
	m.savedKey = routesKey(m.routes) // the set was just saved
	if m.unsaved() {
		t.Fatal("setup: saved routes are unsaved")
	}
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown}) // the measurements start...
	m = finishAll(t, nm.(model), cmd)                  // ...and land
	measured := 0
	for _, r := range m.routes {
		if r.Here.Calculated() {
			measured++
		}
	}
	if measured == 0 {
		t.Fatal("setup: nothing was measured")
	}
	if m.unsaved() {
		t.Errorf("a measurement from Here made the saved set 'unsaved': quitting would ask")
	}
	// A drive home landing on a clean set does not either; on a set with a real change it stays unsaved.
	m.settings.HomeCity = "Glen Burnie, MD"
	m.routes[0].Destination = "York, PA"
	m.savedKey = routesKey(m.routes)
	msg := homeLegMsg{dest: "York, PA", home: m.settings.Home().String(), leg: Leg{Miles: 55, Time: time.Hour}}
	m.applyHomeLeg(msg)
	if m.routes[0].HomeMiles != 55 || m.unsaved() {
		t.Errorf("a drive home landing on a saved set: miles %v, unsaved %v", m.routes[0].HomeMiles, m.unsaved())
	}
	m.routes[1].Pay++ // a real change
	m.routes[0].HomeMiles, m.routes[0].HomeFrom = 0, ""
	m.applyHomeLeg(msg)
	if !m.unsaved() {
		t.Errorf("a real unsaved change was forgotten when a lookup landed")
	}
}
