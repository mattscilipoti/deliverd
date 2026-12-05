// Tests for the phone's location: reading the dumpsys text (written from its usual shape, not checked on a device),
// ageing a fix, and what Here does with it: set at startup only when empty, by H always, never when too old.

package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const sampleDumpsys = `Location Manager State:
  Providers:
    gps provider:
      last location=Location[gps 39.067100,-76.582200 hAcc=5.0 et=+3d4h5m6s789ms alt=12.5 vel=0.0]
    network provider:
      last location=Location[network 39.070000,-76.590000 hAcc=40.0 et=+3d4h2m6s789ms]
    fused provider:
      last location=Location[fused 39.067150,-76.582250 hAcc=8.0 et=+3d4h7m6s789ms]
    passive provider:
      last location=null
`

func TestTheNewestFixIsReadWithItsAgeFromTheDumpAndTheUptime(t *testing.T) {
	uptime := 3*24*time.Hour + 4*time.Hour + 8*time.Minute + 6*time.Second + 789*time.Millisecond
	fix, err := parsePhoneFix(sampleDumpsys, uptime, true)
	if err != nil {
		t.Fatal(err)
	}
	// fused is the newest (et 4h7m): 1 minute old; gps is 3 min old; network 6 min old.
	if fix.Provider != "fused" || fix.Lat != 39.06715 || fix.Lon != -76.58225 || fix.AccuracyM != 8 || !fix.AgeKnown || fix.Age != time.Minute {
		t.Errorf("fix = %+v", fix)
	}
	if got := fix.Describe(); got != "39.0671, -76.5823, ±8 m, fused, 1 min ago" {
		t.Errorf("described as %q", got)
	}
	if fix.Text() != "39.06700,-76.58200" { // snapped to the grid (about 100 m), so fixes of one spot repeat
		t.Errorf("text %q", fix.Text())
	}
	other := fix
	other.Lat, other.Lon = fix.Lat+0.0001, fix.Lon-0.0002 // GPS jitter of a few metres
	if other.Text() != fix.Text() {
		t.Errorf("jitter makes another place: %q and %q", other.Text(), fix.Text())
	}
}

func TestWithoutAnUptimeTheFixIsTheBestProviderAndItsAgeIsUnknown(t *testing.T) {
	fix, err := parsePhoneFix(sampleDumpsys, 0, false)
	if err != nil || fix.Provider != "gps" || fix.AgeKnown {
		t.Errorf("fix = %+v, err %v: want gps, age unknown", fix, err)
	}
	if strings.Contains(fix.Describe(), "ago") {
		t.Errorf("an unknown age is not described: %q", fix.Describe())
	}
}

func TestAPhoneWithNoLocationOrGarbageSaysSo(t *testing.T) {
	for _, dump := range []string{"", "last location=null", "last location=Location[gps 0.000000,0.000000 hAcc=5.0]", "Location[gps 99.0,200.0]"} {
		if _, err := parsePhoneFix(dump, time.Hour, true); err == nil || !strings.Contains(err.Error(), "no location") {
			t.Errorf("%q: err %v", dump, err)
		}
	}
}

func TestCoordinatesAreAPlaceTheMapDoesNotLookUp(t *testing.T) {
	p := hereToPlace(" 39.06715,-76.58225 ")
	if !p.Coord || p.Lat != 39.06715 || p.Lon != -76.58225 || p.String() != "39.06715,-76.58225" || p.Empty() {
		t.Fatalf("place = %+v", p)
	}
	for _, in := range []string{"Odenton, MD", "21061", "975 Waterview Dr, Crownsville", "91.0,10.0", "10.0,181.0", "a,b"} {
		if hereToPlace(in).Coord {
			t.Errorf("%q read as coordinates", in)
		}
	}
	res := (&Geo{}).resolve(context.Background(), p)
	if res.Used != 0 || res.Candidates[0].Kind != "GPS" || res.Candidates[0].Point.Lat != 39.06715 || resolutionMark(res) != AddressMark {
		t.Errorf("resolution = %+v", res)
	}
	if hereKindMark(p) != AddressMark {
		t.Errorf("the icon for a fix is the exact-place one")
	}
}

// phoneModel is a model whose phone reader gives fix (or err), with a fake map.
func phoneModel(t *testing.T, fix PhoneFix, err error) (model, *int) {
	t.Helper()
	m, _ := hereModel(t)
	m.herePlace, m.hereSetAt, m.hereAsked, m.settings.Miles = "", time.Time{}, nil, DefaultMiles
	reads := 0
	m.phoneRead = func(context.Context) (PhoneFix, error) { reads++; return fix, err }
	return m, &reads
}

func runPhone(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	for _, msg := range drainMsgs(cmd) {
		if pm, ok := msg.(phoneMsg); ok {
			nm, _ := m.Update(pm)
			m = nm.(model)
		}
	}
	return m
}

func TestHAsksThePhoneAndSetsHereWhateverWasThere(t *testing.T) {
	fresh := PhoneFix{Lat: 39.0671, Lon: -76.5822, AccuracyM: 5, Provider: "gps", Age: 2 * time.Minute, AgeKnown: true}
	m, reads := phoneModel(t, fresh, nil)
	m.setHerePlace("Bowie, MD") // typed: H is a request, so it replaces it
	for _, r := range m.routes {
		m.hereAsked[hereKey(m.herePlace, r)] = true // (already measured)
	}
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'H'}})
	m = runPhone(t, nm.(model), cmd)
	if *reads != 1 || m.herePlace != "39.06700,-76.58200" || m.hereSource != "phone" || m.settings.Miles != MilesHere {
		t.Fatalf("reads %d here %q source %q miles %v", *reads, m.herePlace, m.hereSource, m.settings.Miles)
	}
	if !strings.Contains(m.status, "phone's location") || !strings.Contains(m.status, "2 min ago") {
		t.Errorf("status = %q", m.status)
	}
	if m.hereBusy != len(m.routes) { // started as Here was set, from the coordinates
		t.Errorf("the routes are measured from the phone's location: busy %d of %d", m.hereBusy, len(m.routes))
	}
}

func TestAtStartupThePhoneSetsHereOnlyWhenItIsEmptyAndFailuresAreQuiet(t *testing.T) {
	fresh := PhoneFix{Lat: 39.0671, Lon: -76.5822, Provider: "gps", Age: time.Minute, AgeKnown: true}
	m, _ := phoneModel(t, fresh, nil)
	m = runPhone(t, m, m.phoneCmd(true))
	if m.herePlace == "" {
		t.Fatalf("an empty Here is set from the phone at startup")
	}
	typed, _ := phoneModel(t, fresh, nil)
	typed.herePlace = "Odenton, MD"
	typed = runPhone(t, typed, typed.phoneCmd(true))
	if typed.herePlace != "Odenton, MD" {
		t.Errorf("a typed Here was overwritten at startup: %q", typed.herePlace)
	}
	absent, _ := phoneModel(t, PhoneFix{}, errors.New("no phone found over USB"))
	absent = runPhone(t, absent, absent.phoneCmd(true))
	if absent.herePlace != "" || strings.Contains(absent.status, "Phone") {
		t.Errorf("no phone at startup says nothing: here %q status %q", absent.herePlace, absent.status)
	}
	// By H it says why.
	nm, cmd := absent.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'H'}})
	absent = runPhone(t, nm.(model), cmd)
	if !strings.Contains(absent.status, "no phone found over USB") {
		t.Errorf("status = %q", absent.status)
	}
}

func TestAFixThatIsTooOldIsReportedNotUsed(t *testing.T) {
	old := PhoneFix{Lat: 39.0671, Lon: -76.5822, Provider: "network", Age: 47 * time.Minute, AgeKnown: true}
	m, _ := phoneModel(t, old, nil)
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'H'}})
	m = runPhone(t, nm.(model), cmd)
	if m.herePlace != "" || !strings.Contains(m.status, "47 min ago") || !strings.Contains(m.status, "fresh fix") {
		t.Errorf("here %q status %q", m.herePlace, m.status)
	}
	auto, _ := phoneModel(t, old, nil)
	auto = runPhone(t, auto, auto.phoneCmd(true))
	if auto.herePlace != "" || strings.Contains(auto.status, "Phone") {
		t.Errorf("a stale fix at startup is skipped quietly: %q %q", auto.herePlace, auto.status)
	}
}

func TestNoPhoneReaderMeansHSaysItIsNotAvailable(t *testing.T) {
	m, _ := hereModel(t)
	m.phoneRead = nil
	if m.phoneCmd(true) != nil || m.phoneCmd(false) != nil {
		t.Errorf("a model with no reader starts nothing")
	}
	m = typeInto(m, "H")
	if !strings.Contains(m.status, "not available") {
		t.Errorf("status = %q", m.status)
	}
}

func TestWithNoHereNothingIsMeasuredAndThereIsNoTravelAlert(t *testing.T) {
	m, ft := hereModel(t)
	m.herePlace, m.hereAsked, m.settings.Miles = "", nil, DefaultMiles
	for i := range m.routes {
		m.routes[i].TravelMiles, m.routes[i].TravelDuration = 100, 5*time.Hour // looked up from home: not used without Here
	}
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = nm.(model)
	for _, msg := range drainMsgs(cmd) {
		if _, ok := msg.(hereMsg); ok {
			t.Errorf("a measurement started with no Here")
		}
	}
	for _, c := range ft.calls {
		if strings.Contains(c, "Odenton") {
			t.Errorf("a lookup from Here with none set: %v", ft.calls)
		}
	}
	order := m.ranked()
	for _, w := range Warnings(m.routes, order, m.settings) {
		if w.Kind == AlertTravel {
			t.Errorf("a travel alert with no Here: %+v", w)
		}
	}
	for _, r := range m.routes {
		if m.settings.DrivenMiles(r) != r.Miles {
			t.Errorf("travel counted with no Here: %v", m.settings.DrivenMiles(r))
		}
	}
}

// realShapeDumpsys is what `adb shell dumpsys location | grep "last location"` printed on a Pixel (Android 16, 2026-12):
// the same shape and the same numbers, with the coordinates moved, and a nested Bundle inside the brackets.
const realShapeDumpsys = `      last location=Location[fused 39.123456,-76.654321 hAcc=100.0 et=+9h32m25s54ms alt=-1.0 vAcc=100.0 mslAlt=32.784826413797546 mslAltAcc=100.00037]
      last location=Location[network 39.123650,-76.654262 hAcc=100.0 et=+8h42m26s553ms alt=-16.700000762939453 vAcc=100.0 mslAlt=17.08471683142818 mslAltAcc=100.00037]
      last location=Location[fused 39.123456,-76.654321 hAcc=100.0 et=+9h32m25s54ms alt=-1.0 vAcc=100.0 mslAlt=32.784826413797546 mslAltAcc=100.00037]
      last location=Location[gps 39.123456,-76.654321 hAcc=6.122449 et=+9h26m29s315ms alt=-1.0 vAcc=3.0 vel=0.0 sAcc=0.02 {Bundle[{satellites=15, maxCn0=38, meanCn0=26}]}]
      last location=Location[gps 39.123456,-76.654321 hAcc=6.122449 et=+9h26m29s315ms alt=-1.0 vAcc=3.0 mslAlt=32.78482611501408 mslAltAcc=3.0121255 vel=0.0 sAcc=0.02 {Bundle[{satellites=15, maxCn0=38, meanCn0=26}]}]
    12-04 10:58:06.771: gps provider delivered location[1] to 10588/com.roadie.drive.android.app/2F72D89A
`

func TestARealPhonesDumpsysLinesAreRead(t *testing.T) {
	// The phone had been up 9h40m: the newest fix (fused, 9h32m25s) is about 7 minutes old; the GPS one about 14.
	uptime := 9*time.Hour + 40*time.Minute
	fix, err := parsePhoneFix(realShapeDumpsys, uptime, true)
	if err != nil {
		t.Fatal(err)
	}
	if fix.Provider != "fused" || fix.Lat != 39.123456 || fix.Lon != -76.654321 || !fix.AgeKnown ||
		fix.Age != 7*time.Minute+34*time.Second+946*time.Millisecond || fix.AccuracyM != 100 {
		t.Errorf("fix = %+v", fix)
	}
	// With the GPS fix as new as the fused one the more exact is taken, and the nested Bundle does not stop it reading.
	uptime = 9*time.Hour + 27*time.Minute
	fix, err = parsePhoneFix(strings.Replace(realShapeDumpsys, "et=+9h32m25s54ms", "et=+9h26m50s0ms", 2), uptime, true)
	if err != nil || fix.Provider != "gps" || fix.AccuracyM != 6.122449 {
		t.Errorf("fix = %+v, err %v: want the more exact of two about as new", fix, err)
	}
	// A phone whose fix is that old would not set Here.
	old, _ := parsePhoneFix(realShapeDumpsys, 20*time.Hour, true)
	if !old.AgeKnown || old.Age < PhoneFixMaxAge {
		t.Errorf("age %v should be over the limit", old.Age)
	}
}

// homeAt is a fake map that knows where Home is.
type homeAt struct {
	*fakeTravel
	lat, lon float64
}

func (h *homeAt) Explain(_ context.Context, pl Place) Resolution {
	return Resolution{Used: 0, Candidates: []Candidate{{Kind: "Address", Text: pl.String(), Point: Point{Lat: h.lat, Lon: h.lon, Area: 1e-9}}}}
}

func TestMilesBetweenIsTheDistanceOverTheGround(t *testing.T) {
	if d := milesBetween(39.0, -76.5, 39.0, -76.5); d != 0 {
		t.Errorf("same point: %v", d)
	}
	if d := milesBetween(39.0, -76.5, 40.0, -76.5); d < 68.9 || d > 69.2 { // a degree of latitude
		t.Errorf("a degree of latitude: %v", d)
	}
}

func TestAPhoneEssentiallyAtHomeMakesHereHomeAndMeasuresWithTheHomePlace(t *testing.T) {
	m, ft := tierModel(t, []float64{300, 250}, nil)
	m.settings.HomeCity, m.settings.HomeZip, m.settings.HomeAddress = "Crownsville, MD", "21032", "975 Waterview Dr"
	home := m.settings.Home()
	ft.miles[home.String()+" > OA"] = 7
	ft.miles["DA > "+home.String()] = 8
	m.travel = &homeAt{fakeTravel: ft, lat: 39.067, lon: -76.582}
	m.herePlace, m.hereAsked, m.settings.Miles = "", nil, DefaultMiles
	m.phoneRead = func(context.Context) (PhoneFix, error) {
		return PhoneFix{Lat: 39.0675, Lon: -76.5825, AccuracyM: 6, Provider: "gps", Age: time.Minute, AgeKnown: true}, nil // about 0.04 mi away
	}
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'H'}})
	m = nm.(model)
	var measure tea.Cmd
	for _, msg := range drainMsgs(cmd) {
		if pm, ok := msg.(phoneMsg); ok {
			nm, measure = m.Update(pm) // the measurements start as Here is set
			m = nm.(model)
		}
	}
	if m.herePlace != HereHome || !strings.Contains(m.status, "Here is Home") || !strings.Contains(m.status, "drives from home are used") {
		t.Fatalf("here %q status %q: want Here to be Home", m.herePlace, m.status)
	}
	if m.herePlaceOf(m.herePlace) != home {
		t.Errorf("Here as a place is not the home: %+v", m.herePlaceOf(m.herePlace))
	}
	m = finishAll(t, m, measure)
	h := m.routes[0].Here
	if h.FromMiles != 7 || h.ToMiles != 8 {
		t.Errorf("measured with the home's place: %+v (calls %v)", h, ft.calls)
	}
	for _, c := range ft.calls {
		if strings.Contains(c, "39.06") {
			t.Errorf("a lookup from coordinates while at Home: %v", ft.calls)
		}
	}
}

func TestAPhoneAwayFromHomeIsItsCoordinatesAndTypingHomeIsHome(t *testing.T) {
	m, ft := tierModel(t, []float64{300}, nil)
	m.settings.HomeCity = "Crownsville, MD"
	m.travel = &homeAt{fakeTravel: ft, lat: 39.067, lon: -76.582}
	m.herePlace, m.hereAsked, m.settings.Miles = "", nil, DefaultMiles
	m.phoneRead = func(context.Context) (PhoneFix, error) {
		return PhoneFix{Lat: 39.12, Lon: -76.60, Provider: "gps", Age: time.Minute, AgeKnown: true}, nil // about 3.7 mi away
	}
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'H'}})
	m = runPhone(t, nm.(model), cmd)
	if m.herePlace == HereHome || !strings.Contains(m.herePlace, "39.12") {
		t.Errorf("away from home it is the coordinates: %q", m.herePlace)
	}
	// Typing "home" (any case) is Home too.
	if p := m.herePlaceOf(" home "); p != m.settings.Home() {
		t.Errorf("typed home: %+v", p)
	}
	if p := m.herePlaceOf("Odenton, MD"); p.City != "Odenton, MD" {
		t.Errorf("another place: %+v", p)
	}
}

// phoneHereModel is a table with a Here that came from the phone, set 20 minutes ago (so it has gone old), a phone that
// answers with fix, and the measurements from that Here done.
func phoneHereModel(t *testing.T, fix PhoneFix) (model, *int) {
	t.Helper()
	m, _ := hereModel(t)
	m.herePlace, m.hereSource, m.hereSetAt = "39.06700,-76.58200", "phone", m.now().Add(-20*time.Minute)
	reads := 0
	m.phoneRead = func(context.Context) (PhoneFix, error) { reads++; return fix, nil }
	return m, &reads
}

// tick delivers the minute tick (the handler asks for the read of the phone) and runs that read, not the next tick.
func tick(t *testing.T, m model) model {
	t.Helper()
	nm, _ := m.Update(dayTickMsg{})
	m = nm.(model)
	if !m.hereRefreshing {
		return m
	}
	nm, c := m.Update(m.phoneCmdFor(true, true)())
	return finishAll(t, nm.(model), c)
}

func TestAnOldPhoneHereIsReadAgainAndRenewedWhenThePhoneHasNotMoved(t *testing.T) {
	m, reads := phoneHereModel(t, PhoneFix{Lat: 39.0672, Lon: -76.5822, Provider: "gps", Age: time.Minute, AgeKnown: true}) // 0.02 mi away
	m.routes[0].Here = HereLegs{Place: m.herePlace, At: m.now(), FromMiles: 5}                                              // a measurement that must survive
	m = tick(t, m)
	if *reads != 1 || m.herePlace != "39.06700,-76.58200" || m.hereAge() != 0 || !m.routes[0].Here.Calculated() {
		t.Errorf("reads %d here %q age %v measured %v: want it read, still there, renewed, nothing measured again", *reads, m.herePlace, m.hereAge(), m.routes[0].Here.Calculated())
	}
	if strings.Contains(plainText(basisLineText(m)), "old") {
		t.Errorf("the warning stays after the refresh: %q", basisLineText(m))
	}
	// Young again: another minute reads nothing.
	m = tick(t, m)
	if *reads != 1 {
		t.Errorf("a Here under %v old was read again: %d reads", HereOldAfter, *reads)
	}
}

func TestAnOldPhoneHereMovesWhenThePhoneHasMovedAndIsMeasuredAgain(t *testing.T) {
	m, reads := phoneHereModel(t, PhoneFix{Lat: 39.12, Lon: -76.62, Provider: "gps", Age: time.Minute, AgeKnown: true}) // miles away
	m = tick(t, m)
	if *reads != 1 || m.herePlace == "39.06700,-76.58200" || !strings.Contains(m.herePlace, "39.12") || m.hereSource != "phone" {
		t.Fatalf("reads %d here %q: want Here moved to the phone's place", *reads, m.herePlace)
	}
	if !strings.Contains(m.status, "Here moved with the phone") && !strings.Contains(m.status, "Measured") {
		t.Errorf("status = %q", m.status)
	}
	for _, r := range m.routes {
		if r.Here.Calculated() && r.Here.Place != m.herePlace {
			t.Errorf("a measurement from the old place is kept: %+v", r.Here)
		}
	}
}

func TestATypedHereOrAnUnreachablePhoneOrAStaleFixIsLeftAlone(t *testing.T) {
	fresh := PhoneFix{Lat: 39.12, Lon: -76.62, Provider: "gps", Age: time.Minute, AgeKnown: true}
	typed, reads := phoneHereModel(t, fresh)
	typed.hereSource = "" // typed: you said where you were
	typed = tick(t, typed)
	if *reads != 0 || typed.herePlace != "39.06700,-76.58200" {
		t.Errorf("a typed Here was refreshed from the phone: reads %d here %q", *reads, typed.herePlace)
	}
	gone, _ := phoneHereModel(t, fresh)
	gone.phoneRead = func(context.Context) (PhoneFix, error) { return PhoneFix{}, errors.New("no phone found over USB") }
	gone = tick(t, gone)
	if gone.herePlace != "39.06700,-76.58200" || gone.hereRefreshing {
		t.Errorf("an unreachable phone changed Here or left the read pending: %q %v", gone.herePlace, gone.hereRefreshing)
	}
	if !strings.Contains(plainText(basisLineText(gone)), "Here is 20m old") {
		t.Errorf("the warning should stay when it cannot be refreshed: %q", basisLineText(gone))
	}
	stale, _ := phoneHereModel(t, PhoneFix{Lat: 39.12, Lon: -76.62, Age: time.Hour, AgeKnown: true})
	stale = tick(t, stale)
	if stale.herePlace != "39.06700,-76.58200" {
		t.Errorf("a stale fix moved Here: %q", stale.herePlace)
	}
}

func TestATypedHomeWithNoHomeSetSaysSoOnTheStatusLineAndTheBasisLine(t *testing.T) {
	m := newModel(Store{Dir: t.TempDir()})
	m.setHerePlace("home")
	if !strings.Contains(m.status, "no Home is set") || !strings.Contains(m.status, "(g)") {
		t.Errorf("status = %q", m.status)
	}
	if line := plainText(basisLineText(m)); !strings.Contains(line, "Here is Home but no Home is set (g)") {
		t.Errorf("basis line = %q", line)
	}
	m.settings.HomeCity = "Crownsville, MD" // with a home it is fine
	if line := plainText(basisLineText(m)); strings.Contains(line, "no Home") {
		t.Errorf("basis line = %q", line)
	}
}

func basisLineText(m model) string { return basisLineRender(m) }
