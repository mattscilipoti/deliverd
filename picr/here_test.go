package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/charmbracelet/lipgloss"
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
	m = press(m, tea.KeyEsc)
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

func TestHereIsKeptBetweenRunsAndNeverSavedWithASet(t *testing.T) {
	dir := t.TempDir()
	store := Store{Dir: dir}
	m := newModel(store)
	m.now = func() time.Time { return time.Date(2026, 11, 18, 10, 0, 0, 0, time.Local) }
	m.setFocus(fHere)
	m.inputs[fHere].SetValue("  Odenton, MD ")
	m.setFocus(fNotes) // leaving the field keeps it
	if m.herePlace != "Odenton, MD" || m.hereSetAt.IsZero() {
		t.Fatalf("here %q set %v", m.herePlace, m.hereSetAt)
	}
	again := newModel(store)
	if again.herePlace != "Odenton, MD" || again.inputs[fHere].Value() != "Odenton, MD" || !again.hereSetAt.Equal(m.hereSetAt) {
		t.Errorf("not kept: %q %q %v", again.herePlace, again.inputs[fHere].Value(), again.hereSetAt)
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
	if cleared := newModel(store); cleared.herePlace != "" || !later.hereSetAt.IsZero() {
		t.Errorf("a blank Here is not cleared: %q", cleared.herePlace)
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

func TestPressingHMeasuresTheHighlightedRowAndSwitchesToRoutePlusFromHere(t *testing.T) {
	m, ft := hereModel(t)
	if m.settings.Scope() != MilesRoute {
		t.Fatalf("starts on %v", m.settings.Scope())
	}
	row0 := m.routeAtRow(0)
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = nm.(model)
	if m.settings.Scope() != MilesHere || m.hereIdx != row0 {
		t.Fatalf("scope %v, row %d", m.settings.Scope(), m.hereIdx)
	}
	m = finish(t, m, cmd)
	if m.routeAtRow(m.sel) != row0 {
		t.Errorf("the highlight left the measured route: row %d shows route %d, not %d", m.sel, m.routeAtRow(m.sel), row0)
	}
	r := m.routes[m.hereIdx]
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
	// Only the pressed row was measured: the others have nothing, and the lookups were the two legs and no more.
	for i, o := range m.routes {
		if i != m.hereIdx && o.Here.Calculated() {
			t.Errorf("row %d was measured too", i)
		}
	}
	if len(ft.calls) != 2 {
		t.Errorf("lookups %v, want just the two legs of one row", ft.calls)
	}
}

// routeAtRow is the index in routes of the route shown at row n of the table.
func (m model) routeAtRow(n int) int { return Ranked(m.routes, m.sort, m.filter, m.settings)[n] }

func TestTheScopeGoesBackToTheDefaultWhenYouLeaveTheRow(t *testing.T) {
	m, _ := hereModel(t)
	m = typeInto(m, "h")
	m = typeInto(m, "x") // another key on the same row: the scope stays
	if m.settings.Scope() != MilesHere {
		t.Fatalf("left the row without moving: %v", m.settings.Scope())
	}
	m = typeInto(m, "j")
	if m.settings.Scope() != DefaultMiles || !strings.Contains(m.status, "Left that row") {
		t.Errorf("after moving: %v, status %q", m.settings.Scope(), m.status)
	}
	// m reaches it too, as the fifth scope, and it goes the same way.
	for i := 0; i < 5 && m.settings.Scope() != MilesHere; i++ {
		m = typeInto(m, "m")
	}
	if m.settings.Scope() != MilesHere || !strings.Contains(m.status, "Miles(5/5): route + from here") {
		t.Fatalf("m did not reach it: %v %q", m.settings.Scope(), m.status)
	}
	m = typeInto(m, "k")
	if m.settings.Scope() != DefaultMiles {
		t.Errorf("after moving: %v", m.settings.Scope())
	}
	// It is never saved, whatever saves the settings.
	m.settings.Miles = MilesHere
	if err := m.store.SaveSettings(m.settings); err != nil {
		t.Fatal(err)
	}
	if again := newModel(Store{Dir: m.store.Dir}); again.settings.Scope() != DefaultMiles {
		t.Errorf("saved the temporary scope: %v", again.settings.Scope())
	}
}

func TestTheBasisLineAndTheFieldsSayWhatIsWrongWithTheLegs(t *testing.T) {
	m, _ := hereModel(t)
	m.settings.Miles, m.hereIdx = MilesHere, m.routeAtRow(0)
	line := func(m model) string {
		for _, l := range strings.Split(plainText(m.View()), "\n") {
			if strings.HasPrefix(l, "Basis(") {
				return l
			}
		}
		return ""
	}
	if l := line(m); !strings.Contains(l, "[route + from here · not calculated for this route (h)]") {
		t.Errorf("not calculated: %q", l)
	}
	m.herePlace = ""
	if l := line(m); !strings.Contains(l, "[route + from here · no Here set]") {
		t.Errorf("no Here: %q", l)
	}
	m.herePlace = "Odenton, MD"
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = finish(t, nm.(model), cmd)
	if l := line(m); !strings.Contains(l, "[route + from here]") {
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
	m.routes[m.hereIdx].Here.ToErr = "to here: no route"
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
	for prefix, want := range map[string]string{"Carrier": "Home", "Vendor": "From home", "Pay": "To home", "Miles": "Here", "Duration": "From here", "Deliveries": "To here"} {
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

func TestANewHereClearsTheLegsAndMeasuresTheActiveRowAgainOnlyWhenTheMilesUseIt(t *testing.T) {
	m, ft := hereModel(t)
	for _, r := range m.routes { // from Bowie: 15 mi to each origin, 20 mi back from each destination
		ft.miles["Bowie, MD > "+r.Origin] = 15
		ft.miles[r.Destination+" > Bowie, MD"] = 20
	}
	// Measure row 0 from Odenton, and give another row legs too.
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = finish(t, nm.(model), cmd)
	idx := m.hereIdx
	other := (idx + 1) % len(m.routes)
	m.routes[other].Here = HereLegs{Place: "Odenton, MD", At: m.now(), FromMiles: 3}
	if !m.routes[idx].Here.Calculated() {
		t.Fatal("not measured")
	}
	// The same place again changes nothing.
	m.mode = modeForm
	m.setFocus(fHere)
	m.inputs[fHere].SetValue("Odenton, MD")
	m.setFocus(fNotes)
	if !m.routes[idx].Here.Calculated() || m.recalcHere {
		t.Errorf("the same Here cleared or restarted the measurement")
	}
	// A new place clears every row, and with the miles on Here the row is measured again when the field is left.
	m.inputs[fHere].SetValue("Bowie, MD")
	m.setFocus(fHere)
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyTab}) // leaving the field, through Update as a key does
	m = nm.(model)
	if m.routes[other].Here.Calculated() || m.routes[idx].Here.Calculated() {
		t.Errorf("a new Here left old legs: %+v %+v", m.routes[idx].Here, m.routes[other].Here)
	}
	if cmd == nil || !strings.Contains(m.status, "measuring this row again") {
		t.Fatalf("no new measurement: cmd %v status %q", cmd, m.status)
	}
	m = finish(t, m, cmd)
	if h := m.routes[idx].Here; h.Place != "Bowie, MD" || h.FromMiles != 15 || h.ToMiles != 20 {
		t.Errorf("measured from the new place: %+v", h)
	}
	if m.routes[other].Here.Calculated() {
		t.Errorf("another row was measured too")
	}
	// With the miles not on Here, a new place only clears.
	m.settings.Miles = MilesRoute
	m.setFocus(fHere)
	m.inputs[fHere].SetValue("Odenton, MD")
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = nm.(model)
	if m.routes[idx].Here.Calculated() {
		t.Errorf("not cleared")
	}
	for _, msg := range drainMsgs(cmd) {
		if _, ok := msg.(hereMsg); ok {
			t.Errorf("a measurement started with the miles on route only")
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
	if m.settings.Scope() != MilesHere || !m.routes[i].Here.Calculated() || m.hereIdx != i {
		t.Errorf("scope %v, measured %v, row %d (want %d)", m.settings.Scope(), m.routes[i].Here.Calculated(), m.hereIdx, i)
	}
	// Typing a new Here and pressing Ctrl+G in the field uses it at once.
	m.settings.Miles = MilesRoute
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
