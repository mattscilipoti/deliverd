// Package tripphone is the Go side of the triplog phone app: one-tap logging of a shift's entries on top of
// triplog/core (same records, same SQLite file layout as the TUI). It is bound with gomobile (build-core.sh), so
// every exported signature uses only strings, numbers, bools and errors; a missing number is NaN, and structured
// results are JSON. Kotlin owns the screen, the GPS and the odometer source; this package owns the data.
package tripphone

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"triplog/core"
)

// App is an open triplog database.
type App struct {
	st  *core.SQLiteStore
	now func() time.Time
}

// Open opens (creating if needed) triplog.db in dir.
func Open(dir string) (*App, error) {
	st, err := core.OpenSQLiteAs(filepath.Join(dir, "triplog.db"), "phone")
	if err != nil {
		return nil, err
	}
	return &App{st: st, now: time.Now}, nil
}

// Close closes the database.
func (a *App) Close() error { return a.st.Close() }

// Actions lists the action values in the order the screen shows them: the five a driver taps all day first.
func Actions() string {
	b, _ := json.Marshal(core.Actions)
	return string(b)
}

// Reasons lists why a cancel can be canceled, as a JSON array, and ExpenseKinds the kinds of expense a delivery can carry
// (gas is its own action, not an expense of a delivery), for the screen's lists.
// Vehicles lists the cars as JSON [{"name","logger"}]: name is the short name written on the shift ("Prius v"), logger
// is the obdx logger's vehicle id for that car (what its status call reports). The first is the default. "Other" (no
// logger id) is any car without a chip: the screen writes the logger's name for the car on the shift in its place, or "Other".
func Vehicles() string {
	return `[{"name":"Prius v","logger":"prius-v"},{"name":"Miata","logger":"mazda-nc"},{"name":"Elantra","logger":"hyundai-elantra"},{"name":"Buick","logger":"buick-encore"},{"name":"Other","logger":""}]`
}

// SetVehicle changes the car of the open shift (a no-op with none open): the driver picked another car.
func (a *App) SetVehicle(name string) error {
	open, err := a.st.OpenSessions()
	if err != nil || len(open) == 0 {
		return err
	}
	s, err := core.CurrentSession(a.st, open)
	if err != nil {
		return err
	}
	s.Vehicle = str(name)
	return a.st.PutSession(s)
}

func Reasons() string      { b, _ := json.Marshal(core.Reasons); return string(b) }
func ExpenseKinds() string { return `["toll","parking","other"]` }

func num(f float64) *float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return &f
}

func str(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Log records one entry now (see LogAt). An odometer lower than the last reading is not stored (a misread, as in
// scanin): use LogAt for a value the driver typed.
func (a *App) Log(action, carrier, vendor string, odo, lat, lon float64) (string, error) {
	if o := num(odo); o != nil {
		if last, err := a.st.LastReading(); err != nil {
			return "", err
		} else if last != nil && *o < *last {
			odo = math.NaN()
		}
	}
	return a.LogAt(action, carrier, vendor, odo, lat, lon, a.now().UnixMilli())
}

// LogAt records one entry at atMs (Unix milliseconds): LogJSON with only the basics.
func (a *App) LogAt(action, carrier, vendor string, odo, lat, lon float64, atMs int64) (string, error) {
	r := logReq{Action: action, Carrier: carrier, Vendor: vendor, Odometer: num(odo), Lat: num(lat), Lon: num(lon), AtMs: atMs}
	return a.log(r)
}

// logReq is one entry as the review panel gives it (LogJSON). A missing number is null, and stays blank.
type logReq struct {
	Action       string   `json:"action"`
	Carrier      string   `json:"carrier"`
	Vendor       string   `json:"vendor"`
	Odometer     *float64 `json:"odometer"`
	Lat          *float64 `json:"lat"`
	Lon          *float64 `json:"lon"`
	AtMs         int64    `json:"at_ms"`
	Reason       string   `json:"reason"` // why a cancel was canceled (cancel only)
	Note         string   `json:"note"`
	PayCents     int      `json:"pay_cents"`     // quoted pay, on a pickup
	ExpenseCents int      `json:"expense_cents"` // a toll or parking on a delivery
	ExpenseKind  string   `json:"expense_kind"`
	Vehicle      string   `json:"vehicle"` // the car's short name; starts the shift with it (an open shift keeps its own)
}

// LogJSON records one entry from a JSON object (see logReq), in the open shift (which it starts if none is open; an
// entry before the shift's start moves the start back). What the driver typed is stored as typed. It returns the
// entry's id, for Undo and UpdateEntry.
func (a *App) LogJSON(j string) (string, error) {
	var r logReq
	if err := json.Unmarshal([]byte(j), &r); err != nil {
		return "", err
	}
	return a.log(r)
}

func (a *App) log(r logReq) (string, error) {
	if r.Action == "" {
		return "", errors.New("action is required")
	}
	t := time.UnixMilli(r.AtMs).UTC().Truncate(time.Second)
	o, la, lo := r.Odometer, r.Lat, r.Lon
	if la == nil || lo == nil {
		la, lo = nil, nil
	}
	open, err := a.st.OpenSessions()
	if err != nil {
		return "", err
	}
	var s core.Session
	if len(open) > 0 {
		if s, err = core.CurrentSession(a.st, open); err != nil {
			return "", err
		}
		if t.Before(s.StartedAt) {
			s.StartedAt = t
			if err := a.st.PutSession(s); err != nil {
				return "", err
			}
		}
	} else {
		s = core.Session{ID: core.NewID(), StartedAt: t, StartOdometer: o, Carrier: str(r.Carrier), Vehicle: str(r.Vehicle)}
		if err := a.st.PutSession(s); err != nil {
			return "", err
		}
	}
	e := core.Entry{ID: core.NewID(), SessionID: s.ID, OccurredAt: t, Odometer: o, Action: r.Action,
		Carrier: str(r.Carrier), Vendor: str(a.canonVendor(r.Vendor)), Latitude: la, Longitude: lo,
		Note: str(strings.TrimSpace(r.Note)), PayCents: r.PayCents, ExpenseCents: r.ExpenseCents}
	if r.Action == core.ActionCancel {
		e.Reason = str(r.Reason)
	}
	if r.ExpenseCents > 0 {
		e.ExpenseKind = str(r.ExpenseKind)
	}
	if err := a.st.PutEntry(e); err != nil {
		return "", err
	}
	return e.ID, nil
}

// SetTime changes when an entry happened (Unix milliseconds).
func (a *App) SetTime(id string, atMs int64) error {
	e, err := a.st.Entry(id)
	if err != nil || e == nil {
		return err
	}
	e.OccurredAt = time.UnixMilli(atMs).UTC().Truncate(time.Second)
	// An ended shift's entries stay inside it, as in the TUI. (An open shift moves its start back instead: see log.)
	ended, err := a.st.EndedSessions()
	if err != nil {
		return err
	}
	for _, s := range ended {
		if s.ID == e.SessionID && (e.OccurredAt.Before(s.StartedAt.Truncate(time.Minute)) || e.OccurredAt.After(*s.EndedAt)) {
			return errors.New("the time is outside this shift")
		}
	}
	return a.st.PutEntry(*e)
}

// Undo removes an entry just logged (a tombstone). A shift left with no entries is removed too, so the next
// entry starts a fresh one with the right start time.
func (a *App) Undo(id string) error {
	e, err := a.st.Entry(id)
	if err != nil || e == nil {
		return err
	}
	if err := a.st.DeleteEntry(id); err != nil {
		return err
	}
	rest, err := a.st.Entries(e.SessionID)
	if err != nil {
		return err
	}
	if len(rest) == 0 {
		return a.st.DeleteSession(e.SessionID)
	}
	return nil
}

// SetLocation adds a position to an entry that has none (a fix that arrived after the tap). It never replaces one.
func (a *App) SetLocation(id string, lat, lon float64) error {
	e, err := a.st.Entry(id)
	if err != nil || e == nil || e.Latitude != nil {
		return err
	}
	e.Latitude, e.Longitude = num(lat), num(lon)
	if e.Latitude == nil || e.Longitude == nil {
		return nil
	}
	return a.st.PutEntry(*e)
}

// SetOdometer sets an entry's odometer reading (typed by hand, or arrived late); NaN clears it.
func (a *App) SetOdometer(id string, odo float64) error {
	e, err := a.st.Entry(id)
	if err != nil || e == nil {
		return err
	}
	e.Odometer = num(odo)
	return a.st.PutEntry(*e)
}

// SetCarrier sets an entry's carrier, one of core.Carriers ("" clears it). The shift's own carrier is not changed.
func (a *App) SetCarrier(id, carrier string) error {
	if carrier != "" && !slices.Contains(core.Carriers, carrier) {
		return fmt.Errorf("unknown carrier %q", carrier)
	}
	e, err := a.st.Entry(id)
	if err != nil {
		return err
	}
	if e == nil {
		return fmt.Errorf("no entry %s", id)
	}
	e.Carrier = str(carrier)
	return a.st.PutEntry(*e)
}

// UpdateEntry sets the optional details of an entry: vendor and note ("" clears either), pay and expense in cents.
func (a *App) UpdateEntry(id, vendor string, payCents, expenseCents int64, note string) error {
	e, err := a.st.Entry(id)
	if err != nil {
		return err
	}
	if e == nil {
		return fmt.Errorf("no entry %s", id)
	}
	e.Vendor = str(a.canonVendor(vendor))
	e.PayCents, e.ExpenseCents, e.Note = int(payCents), int(expenseCents), str(note)
	return a.st.PutEntry(*e)
}

// EndShift ends the open shift now, with an end odometer when known (NaN: none) and what the whole shift paid in cents
// (0 or less: not entered). It is a no-op with none open.
func (a *App) EndShift(odo float64, payCents int64) error {
	open, err := a.st.OpenSessions()
	if err != nil || len(open) == 0 {
		return err
	}
	s, err := core.CurrentSession(a.st, open)
	if err != nil {
		return err
	}
	t := a.now().UTC().Truncate(time.Second)
	s.EndedAt = &t
	s.EndOdometer = num(odo)
	if payCents > 0 {
		s.PayCents = int(payCents)
	}
	return a.st.PutSession(s)
}

// EditSession corrects an ended shift: when it ended (ms since 1970), the end odometer (NaN: none) and what the whole shift
// paid in cents (0 or less: none). The end must be after the start. It fails for a shift that is still open.
func (a *App) EditSession(id string, endedMs int64, endOdo float64, payCents int64) error {
	ended, err := a.st.EndedSessions()
	if err != nil {
		return err
	}
	for _, s := range ended {
		if s.ID != id {
			continue
		}
		t := time.UnixMilli(endedMs).UTC().Truncate(time.Second)
		if !t.After(s.StartedAt) {
			return fmt.Errorf("the end must be after the start")
		}
		s.EndedAt, s.EndOdometer = &t, num(endOdo)
		s.PayCents = 0
		if payCents > 0 {
			s.PayCents = int(payCents)
		}
		return a.st.PutSession(s)
	}
	return fmt.Errorf("no ended shift %s", id)
}

type entryJSON struct {
	ID            string   `json:"id"`
	AtMs          int64    `json:"at_ms"`
	Action        string   `json:"action"`
	Abbrev        string   `json:"abbrev"` // the action as the lists show it (core.Entry.ActionAbbrev)
	Carrier       string   `json:"carrier,omitempty"`
	CarrierAbbrev string   `json:"carrier_abbrev,omitempty"` // core.Entry.CarrierAbbrev
	Odometer      *float64 `json:"odometer"`
	HasLocation   bool     `json:"has_location"`
	PayCents      int      `json:"pay_cents"`
	ExpenseCents  int      `json:"expense_cents"`
	Vendor        string   `json:"vendor,omitempty"`
	Reason        string   `json:"reason,omitempty"`
	ExpenseKind   string   `json:"expense_kind,omitempty"`
	Note          string   `json:"note,omitempty"`
	Writer        string   `json:"writer,omitempty"` // the kind of program that wrote its latest version ("phone", "tui"); absent when not known
}

// toJSON is one entry as the screen shows it.
func toJSON(e core.Entry) entryJSON {
	j := entryJSON{ID: e.ID, AtMs: e.OccurredAt.UnixMilli(), Action: e.Action, Abbrev: e.ActionAbbrev(), CarrierAbbrev: e.CarrierAbbrev(), Odometer: e.Odometer,
		HasLocation: e.Latitude != nil, PayCents: e.PayCents, ExpenseCents: e.ExpenseCents}
	if e.Carrier != nil {
		j.Carrier = *e.Carrier
	}
	if e.Reason != nil {
		j.Reason = *e.Reason
	}
	if e.ExpenseKind != nil {
		j.ExpenseKind = *e.ExpenseKind
	}
	if e.Vendor != nil {
		j.Vendor = *e.Vendor
	}
	if e.Note != nil {
		j.Note = *e.Note
	}
	return j
}

// State is what the screen shows, as JSON: the open shift (null when none), its entries newest first, the
// miles so far (nil until two readings exist), the last odometer reading and the carrier to preselect.
func (a *App) State() (string, error) {
	out := struct {
		Shift *struct {
			StartedMs int64 `json:"started_ms"`
		} `json:"shift"`
		Entries  []entryJSON `json:"entries"`
		Miles    *float64    `json:"miles"`
		LastOdo  *float64    `json:"last_odo"`
		Carrier  string      `json:"carrier"`
		Vehicle  string      `json:"vehicle"` // the open shift's car; "" when none open or none set
		Open     int         `json:"open_shifts"`
		Gross    int         `json:"pay_cents"`
		Expenses int         `json:"expense_cents"`
	}{Entries: []entryJSON{}}
	var err error
	if out.LastOdo, err = a.st.LastReading(); err != nil {
		return "", err
	}
	if c, err := a.st.LastCarrier(); err != nil {
		return "", err
	} else if c != nil {
		out.Carrier = *c
	}
	open, err := a.st.OpenSessions()
	if err != nil {
		return "", err
	}
	writers, err := a.st.WriterKinds()
	if err != nil {
		return "", err
	}
	out.Open = len(open)
	if len(open) > 0 {
		s, err := core.CurrentSession(a.st, open)
		if err != nil {
			return "", err
		}
		if s.Vehicle != nil {
			out.Vehicle = *s.Vehicle
		}
		out.Shift = &struct {
			StartedMs int64 `json:"started_ms"`
		}{s.StartedAt.UnixMilli()}
		es, err := a.st.Entries(s.ID)
		if err != nil {
			return "", err
		}
		lo, hi := math.Inf(1), math.Inf(-1)
		see := func(o *float64) {
			if o != nil {
				lo, hi = math.Min(lo, *o), math.Max(hi, *o)
			}
		}
		see(s.StartOdometer)
		for i := len(es) - 1; i >= 0; i-- {
			e := es[i]
			see(e.Odometer)
			out.Gross += e.PayCents
			out.Expenses += e.ExpenseCents
			j := toJSON(e)
			j.Writer = writers[e.ID]
			out.Entries = append(out.Entries, j)
		}
		if hi > lo {
			m := hi - lo
			out.Miles = &m
		}
	}
	b, err := json.Marshal(out)
	return string(b), err
}

// spellings counts how often each spelling of each vendor (case and spacing aside) was used.
func (a *App) spellings() map[string]map[string]int {
	names, _ := a.st.Vendors()
	gigs, _ := a.st.GigVendors()
	out := map[string]map[string]int{}
	for _, v := range append(names, gigs...) {
		v = strings.Join(strings.Fields(v), " ")
		if v == "" {
			continue
		}
		k := strings.ToLower(v)
		if out[k] == nil {
			out[k] = map[string]int{}
		}
		out[k][v]++
	}
	return out
}

// bestSpelling is the most used spelling; on a tie the one that is not all lower case, then the one that sorts
// first (the rule picr's CanonVendor uses).
func bestSpelling(sp map[string]int) string {
	best, bestN := "", 0
	for s, n := range sp {
		lower := func(x string) bool { return x == strings.ToLower(x) }
		switch {
		case best == "", n > bestN:
		case n < bestN:
			continue
		case lower(s) != lower(best):
			if lower(s) {
				continue
			}
		case s > best:
			continue
		}
		best, bestN = s, n
	}
	return best
}

// canonVendor is the spelling a typed vendor is kept under: the most used one in the history ("cvs" becomes "CVS"),
// else the typed one with its spaces tidied. Blank stays blank.
func (a *App) canonVendor(typed string) string {
	typed = strings.Join(strings.Fields(typed), " ")
	if sp, ok := a.spellings()[strings.ToLower(typed)]; ok && typed != "" {
		return bestSpelling(sp)
	}
	return typed
}

// Vendors is the vendor names to suggest, as a JSON array, most used first: those logged here, and the vendors of
// the gigs picr recorded in the same database (so a vendor picr knows is offered before it is ever logged).
func (a *App) Vendors() string {
	sp := a.spellings()
	type kv struct {
		name string
		n    int
	}
	var all []kv
	for _, m := range sp {
		n := 0
		for _, c := range m {
			n += c
		}
		all = append(all, kv{bestSpelling(m), n})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].n != all[j].n {
			return all[i].n > all[j].n
		}
		return all[i].name < all[j].name
	})
	names := []string{}
	for _, v := range all {
		names = append(names, v.name)
	}
	b, _ := json.Marshal(names)
	return string(b)
}

type sessionJSON struct {
	ID            string   `json:"id"`
	StartedMs     int64    `json:"started_ms"`
	EndedMs       *int64   `json:"ended_ms"` // nil: still open
	Vehicle       string   `json:"vehicle,omitempty"`
	Carrier       string   `json:"carrier,omitempty"`
	DurationSec   int64    `json:"duration_sec"`
	BreakSec      int64    `json:"break_sec"`
	Miles         float64  `json:"miles"`          // odometer range; 0 with fewer than two readings
	GrossCents    int64    `json:"gross_cents"`    // the entries' pay added up
	ReportedCents int64    `json:"reported_cents"` // what the whole shift paid, as typed when it ended (0: not entered)
	ExpenseCents  int64    `json:"expense_cents"`
	NetCents      int64    `json:"net_cents"`
	Entries       int      `json:"entries"`
	Deliveries    int      `json:"deliveries"`
	Cancels       int      `json:"cancels"`
	GrossPerHour  *float64 `json:"gross_per_hour"`
	NetPerHour    *float64 `json:"net_per_hour"`
	GrossPerMile  *float64 `json:"gross_per_mile"`
	StartOdo      *float64 `json:"start_odometer"`
	EndOdo        *float64 `json:"end_odometer"`
	Writer        string   `json:"writer,omitempty"` // as for an entry
}

func (a *App) sessionRow(s core.Session, now time.Time, writers map[string]string) (sessionJSON, []core.Entry, error) {
	es, err := a.st.Entries(s.ID)
	if err != nil {
		return sessionJSON{}, nil, err
	}
	sm := core.Summarize(s, es, now)
	j := sessionJSON{ID: s.ID, StartedMs: s.StartedAt.UnixMilli(), DurationSec: sm.DurationSec, BreakSec: sm.BreakSec, Miles: sm.Miles,
		GrossCents: sm.GrossCents, ReportedCents: int64(s.PayCents), ExpenseCents: sm.ExpenseCents, NetCents: sm.NetCents, Entries: len(es),
		GrossPerHour: sm.GrossPerHour, NetPerHour: sm.NetPerHour, GrossPerMile: sm.GrossPerMile, StartOdo: s.StartOdometer, EndOdo: s.EndOdometer,
		Writer: writers[s.ID]}
	if s.EndedAt != nil {
		ms := s.EndedAt.UnixMilli()
		j.EndedMs = &ms
	}
	if s.Vehicle != nil {
		j.Vehicle = *s.Vehicle
	}
	if s.Carrier != nil {
		j.Carrier = *s.Carrier
	}
	for _, e := range es {
		switch e.Action {
		case core.ActionDelivery:
			j.Deliveries++
		case core.ActionCancel:
			j.Cancels++
		}
	}
	return j, es, nil
}

// History lists every shift, open and ended, newest first, each with its summary, and the totals of all of them, as JSON:
// {"sessions":[...], "totals":{sessions, duration_sec, miles, gross_cents, expense_cents, net_cents, deliveries}}.
func (a *App) History() (string, error) {
	now := a.now()
	var all []core.Session
	open, err := a.st.OpenSessions()
	if err != nil {
		return "", err
	}
	ended, err := a.st.EndedSessions()
	if err != nil {
		return "", err
	}
	all = append(open, ended...)
	out := struct {
		Sessions []sessionJSON `json:"sessions"`
		Totals   struct {
			Sessions     int     `json:"sessions"`
			DurationSec  int64   `json:"duration_sec"`
			Miles        float64 `json:"miles"`
			GrossCents   int64   `json:"gross_cents"`
			ExpenseCents int64   `json:"expense_cents"`
			NetCents     int64   `json:"net_cents"`
			Deliveries   int     `json:"deliveries"`
		} `json:"totals"`
	}{Sessions: []sessionJSON{}}
	writers, err := a.st.WriterKinds()
	if err != nil {
		return "", err
	}
	for _, s := range all {
		j, _, err := a.sessionRow(s, now, writers)
		if err != nil {
			return "", err
		}
		out.Sessions = append(out.Sessions, j)
		t := &out.Totals
		t.Sessions++
		t.DurationSec += j.DurationSec
		t.Miles += j.Miles
		t.GrossCents += j.GrossCents
		t.ExpenseCents += j.ExpenseCents
		t.NetCents += j.NetCents
		t.Deliveries += j.Deliveries
	}
	sort.Slice(out.Sessions, func(i, k int) bool { return out.Sessions[i].StartedMs > out.Sessions[k].StartedMs })
	b, err := json.Marshal(out)
	return string(b), err
}

// SessionDetail is one shift's summary and all its entries (oldest first) as JSON: {"session":{...}, "entries":[...]}.
func (a *App) SessionDetail(id string) (string, error) {
	now := a.now()
	var found *core.Session
	for _, list := range []func() ([]core.Session, error){a.st.OpenSessions, a.st.EndedSessions} {
		ss, err := list()
		if err != nil {
			return "", err
		}
		for i := range ss {
			if ss[i].ID == id {
				found = &ss[i]
			}
		}
	}
	if found == nil {
		return "", errors.New("no such shift")
	}
	writers, err := a.st.WriterKinds()
	if err != nil {
		return "", err
	}
	j, es, err := a.sessionRow(*found, now, writers)
	if err != nil {
		return "", err
	}
	out := struct {
		Session sessionJSON `json:"session"`
		Entries []entryJSON `json:"entries"`
	}{Session: j, Entries: []entryJSON{}}
	for _, e := range es {
		x := toJSON(e)
		x.Writer = writers[e.ID]
		out.Entries = append(out.Entries, x)
	}
	b, err := json.Marshal(out)
	return string(b), err
}
