// The phone's location, over USB. With the phone plugged in, USB debugging on and this computer authorised, picr
// asks `adb shell dumpsys location` for the last fix Android has (nothing is installed on the phone) and the
// phone's uptime, so the fix's age can be told. It runs only on the host that has the USB cable and adb: the dev
// container has neither. Here is set from it at startup, when Here is empty, and by H when you ask; a fix older than
// PhoneFixMaxAge is not used, since the phone may have moved. The fix is kept in memory only.
//
// The dumpsys text is not a stable interface. It was checked against a Pixel's real output (2026-12: "last
// location=Location[gps 39.…,-76.… hAcc=6.1 et=+9h26m29s315ms alt=… {Bundle[{satellites=15, …}]}]", one line a
// provider); parsePhoneFix reads what it can and says when it cannot.

package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// PhoneFixMaxAge is how old the phone's last fix may be and still set Here.
var PhoneFixMaxAge = 10 * time.Minute

// phoneTimeout bounds one reading: two quick adb calls.
var phoneTimeout = 8 * time.Second

// PhoneFix is a location the phone reported.
type PhoneFix struct {
	Lat, Lon  float64
	AccuracyM float64       // horizontal accuracy in metres, 0 when it did not say
	Provider  string        // gps, fused, network...
	Age       time.Duration // how long ago the fix was taken, when AgeKnown
	AgeKnown  bool
}

// PhoneFixGrid is how finely a fix is kept as Here: 3 decimal places of a degree, about 100 m. GPS fixes of one spot
// differ in the last digits, so the raw ones would never repeat; snapped to a grid they do, and for mileage 100 m
// does not matter.
const PhoneFixGrid = 1000.0

// Text is the fix as Here's text: the coordinates, snapped to PhoneFixGrid.
func (f PhoneFix) Text() string {
	return fmt.Sprintf("%.5f,%.5f", math.Round(f.Lat*PhoneFixGrid)/PhoneFixGrid, math.Round(f.Lon*PhoneFixGrid)/PhoneFixGrid)
}

// Describe is the fix for the status line: "39.0671, -76.5822, ±5 m, gps, 3 min ago".
func (f PhoneFix) Describe() string {
	s := fmt.Sprintf("%.4f, %.4f", f.Lat, f.Lon)
	if f.AccuracyM > 0 {
		s += fmt.Sprintf(", ±%.0f m", f.AccuracyM)
	}
	if f.Provider != "" {
		s += ", " + f.Provider
	}
	if f.AgeKnown {
		s += ", " + ageWords(f.Age)
	}
	return s
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// ageWords is a short age: "just now", "3 min ago", "2 h ago".
func ageWords(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	}
	return fmt.Sprintf("%d h ago", int(d.Hours()))
}

var (
	phoneLocRE  = regexp.MustCompile(`Location\[([A-Za-z]+) (-?\d+\.\d+),(-?\d+\.\d+)([^\]]*)\]`)
	phoneAccRE  = regexp.MustCompile(`hAcc=(\d+(?:\.\d+)?)`)
	phoneEtRE   = regexp.MustCompile(`\bet=\+?((?:\d+d)?(?:\d+h)?(?:\d+m)?(?:\d+s)?(?:\d+ms)?)`)
	phoneUnitRE = regexp.MustCompile(`(\d+)(ms|d|h|m|s)`)
)

// parseElapsed reads dumpsys's "+3d4h5m6s789ms" as a duration.
func parseElapsed(s string) (time.Duration, bool) {
	parts := phoneUnitRE.FindAllStringSubmatch(s, -1)
	if len(parts) == 0 {
		return 0, false
	}
	var d time.Duration
	for _, p := range parts {
		n, _ := strconv.Atoi(p[1])
		switch p[2] {
		case "d":
			d += time.Duration(n) * 24 * time.Hour
		case "h":
			d += time.Duration(n) * time.Hour
		case "m":
			d += time.Duration(n) * time.Minute
		case "s":
			d += time.Duration(n) * time.Second
		case "ms":
			d += time.Duration(n) * time.Millisecond
		}
	}
	return d, true
}

// parsePhoneFix reads the best fix out of `dumpsys location`: of the providers' last locations, the newest when
// their ages can be told (uptime is the phone's time since boot, when known), else the first of gps, fused,
// network, passive.
func parsePhoneFix(dump string, uptime time.Duration, haveUptime bool) (PhoneFix, error) {
	var best PhoneFix
	found := false
	rank := map[string]int{"gps": 0, "fused": 1, "network": 2, "passive": 3}
	better := func(a, b PhoneFix) bool { // is a better than b
		switch {
		case a.AgeKnown && b.AgeKnown && absDuration(a.Age-b.Age) > time.Minute:
			return a.Age < b.Age // clearly newer
		case a.AgeKnown && b.AgeKnown && a.AccuracyM != b.AccuracyM && a.AccuracyM > 0 && b.AccuracyM > 0:
			return a.AccuracyM < b.AccuracyM // about as new: the more exact
		case a.AgeKnown && b.AgeKnown && a.Age != b.Age:
			return a.Age < b.Age
		case a.AgeKnown != b.AgeKnown:
			return a.AgeKnown
		}
		ra, oka := rank[strings.ToLower(a.Provider)]
		rb, okb := rank[strings.ToLower(b.Provider)]
		if !oka {
			ra = 9
		}
		if !okb {
			rb = 9
		}
		return ra < rb
	}
	for _, m := range phoneLocRE.FindAllStringSubmatch(dump, -1) {
		lat, err1 := strconv.ParseFloat(m[2], 64)
		lon, err2 := strconv.ParseFloat(m[3], 64)
		if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 || (lat == 0 && lon == 0) {
			continue
		}
		f := PhoneFix{Lat: lat, Lon: lon, Provider: strings.ToLower(m[1])}
		if a := phoneAccRE.FindStringSubmatch(m[4]); a != nil {
			f.AccuracyM, _ = strconv.ParseFloat(a[1], 64)
		}
		if e := phoneEtRE.FindStringSubmatch(m[4]); e != nil && haveUptime {
			if et, ok := parseElapsed(e[1]); ok && uptime >= et {
				f.Age, f.AgeKnown = uptime-et, true
			}
		}
		if !found || better(f, best) {
			best, found = f, true
		}
	}
	if !found {
		return PhoneFix{}, errors.New("the phone has no location yet: turn Location on and open a map app on it")
	}
	return best, nil
}

// readPhoneFix asks the phone over USB through adb.
func readPhoneFix(ctx context.Context) (PhoneFix, error) {
	adb, err := exec.LookPath("adb")
	if err != nil {
		return PhoneFix{}, errors.New("adb is not installed here (picr needs it on the computer the phone is plugged into)")
	}
	ctx, cancel := context.WithTimeout(ctx, phoneTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, adb, "shell", "dumpsys", "location").CombinedOutput()
	if err != nil {
		text := strings.ToLower(string(out))
		switch {
		case strings.Contains(text, "no devices"):
			return PhoneFix{}, errors.New("no phone found over USB (plug it in, with USB debugging on)")
		case strings.Contains(text, "unauthorized"):
			return PhoneFix{}, errors.New("the phone has not authorised this computer: unlock it and accept the USB debugging prompt")
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			return PhoneFix{}, errors.New("the phone did not answer in time")
		}
		return PhoneFix{}, fmt.Errorf("adb could not read the phone: %v", strings.TrimSpace(string(out)))
	}
	var uptime time.Duration
	haveUptime := false
	if up, err := exec.CommandContext(ctx, adb, "shell", "cat", "/proc/uptime").Output(); err == nil {
		if f := strings.Fields(string(up)); len(f) > 0 {
			if secs, err := strconv.ParseFloat(f[0], 64); err == nil {
				uptime, haveUptime = time.Duration(secs*float64(time.Second)), true
			}
		}
	}
	return parsePhoneFix(string(out), uptime, haveUptime)
}

// phoneMsg is a finished reading of the phone.
type phoneMsg struct {
	fix     PhoneFix
	err     error
	auto    bool // asked at startup, not by H: an unavailable phone is not worth a message
	refresh bool // asked because a phone's Here has gone old: it keeps Here fresh, quietly
	// atHome says the fix is within HereAtHomeMiles of Home (homeMiles away), found by looking up the home's point
	// (the map cache has it); then Here is Home, and the drives from home are used.
	atHome    bool
	homeMiles float64
}

// HereMoveMiles is how far the phone must be from a phone's Here before an old Here moves to it: nearer, it is the same
// place (GPS wanders), so only its age is renewed and nothing is measured again.
var HereMoveMiles = 0.25

// hereNeedsRefresh is true for a Here that came from the phone and has gone old (HereOldAfter). A Here you typed is
// never refreshed from the phone: you said where you were.
func (m model) hereNeedsRefresh() bool {
	return m.phoneRead != nil && !m.hereRefreshing && m.hereSource == "phone" && strings.TrimSpace(m.herePlace) != "" && m.hereAge() > HereOldAfter
}

// refreshHereCmd reads the phone again when its Here has gone old, so an hour in the same place does not leave a
// warning, and a drive somewhere else does not leave the old place counting. nil when there is nothing to refresh.
func (m *model) refreshHereCmd() tea.Cmd {
	if !m.hereNeedsRefresh() {
		return nil
	}
	m.hereRefreshing = true
	return m.phoneCmdFor(true, true)
}

// phoneCmd reads the phone in the background (nil when this model has no phone reader).
func (m model) phoneCmd(auto bool) tea.Cmd { return m.phoneCmdFor(auto, false) }

// phoneCmdFor is phoneCmd, for a read that is also (refresh) the one that keeps a phone's Here fresh.
func (m model) phoneCmdFor(auto, refresh bool) tea.Cmd {
	read := m.phoneRead
	if read == nil {
		return nil
	}
	ex, _ := m.travel.(Explainer)
	home := m.settings.Home()
	return func() tea.Msg {
		fix, err := read(context.Background())
		msg := phoneMsg{fix: fix, err: err, auto: auto, refresh: refresh}
		if err == nil && ex != nil && !home.Empty() {
			if pt, perr := ex.Explain(context.Background(), home).point(); perr == nil {
				if d := milesBetween(fix.Lat, fix.Lon, pt.Lat, pt.Lon); d <= HereAtHomeMiles {
					msg.atHome, msg.homeMiles = true, d
				}
			}
		}
		return msg
	}
}

// applyPhone sets Here from a finished reading: at startup only when Here is empty (a typed Here is never
// overwritten), by H always; a fix older than PhoneFixMaxAge is reported, not used.
func (m *model) applyPhone(msg phoneMsg) {
	if msg.refresh {
		m.applyPhoneRefresh(msg)
		return
	}
	switch {
	case msg.err != nil:
		if !msg.auto {
			m.status = info("Phone: " + msg.err.Error())
		}
		return
	case msg.auto && strings.TrimSpace(m.herePlace) != "":
		return
	case msg.fix.AgeKnown && msg.fix.Age > PhoneFixMaxAge:
		if !msg.auto {
			m.status = info(fmt.Sprintf("Phone: its last location is %s (%s): open a map app on it for a fresh fix, then H again", ageWords(msg.fix.Age), msg.fix.Describe()))
		}
		return
	}
	if msg.atHome {
		m.setHerePlace(HereHome)
		m.hereSource = "phone"
		m.status = info(fmt.Sprintf("Here is Home: the phone is %.2f mi from it (%s), so the drives from home are used", msg.homeMiles, msg.fix.Describe()))
		return
	}
	m.setHerePlace(msg.fix.Text())
	m.hereSource = "phone"
	m.status = info("Here is now the phone's location (" + msg.fix.Describe() + ")")
}

// applyPhoneRefresh is applyPhone for the quiet read that keeps a phone's Here fresh: nothing is said unless Here
// moves. A phone that cannot be reached, or whose fix is too old, leaves Here as it is (the basis line still says how old
// it is); a fix near the Here that is set only renews its age; a fix farther than HereMoveMiles moves Here, which
// clears the measurements and measures them again.
func (m *model) applyPhoneRefresh(msg phoneMsg) {
	m.hereRefreshing = false
	if msg.err != nil || msg.fix.AgeKnown && msg.fix.Age > PhoneFixMaxAge || m.hereSource != "phone" || strings.TrimSpace(m.herePlace) == "" {
		return
	}
	newText := msg.fix.Text()
	if msg.atHome {
		newText = HereHome
	}
	same := newText == m.herePlace
	if !same && !msg.atHome {
		if lat, lon, ok := parseCoordinates(m.herePlace); ok && milesBetween(msg.fix.Lat, msg.fix.Lon, lat, lon) <= HereMoveMiles {
			same = true // the same place, as far as GPS can tell
		}
	}
	if same {
		m.hereSetAt = m.now() // still there: Here is as fresh as the phone says
		return
	}
	m.setHerePlace(newText)
	m.hereSource = "phone"
	if msg.atHome {
		m.status = info(fmt.Sprintf("Here moved: you are at Home (the phone is %.2f mi from it); measuring again", msg.homeMiles))
		return
	}
	m.status = info("Here moved with the phone (" + msg.fix.Describe() + "); measuring again")
}
