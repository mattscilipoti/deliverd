// Demo data for development: three saved sets and a second vehicle, made to show off the route management (the verdicts, the
// alerts, the same-vendor tint, bids, closing, the fit icons) and the analysis (enough offers per vendor, hour, weekday, length
// and weight to rank, with some patterns in them), and to put the edge cases in front of the eyes (a route that does not fit, a
// zero, a missing time, a duplicate). --seed-dev reports what it would write; with --write it writes it, and only in development
// data. The dates are counted back from today, so the 7 and 30 day filters always have something. It never overwrites a set unless --force says to replace the demo ones.

package main

import (
	"deliverd/common/vehicle"
	"errors"
	"fmt"
	"os"
	"time"
)

// DevSeedNames are the demo sets, in the order they are written.
var DevSeedNames = []string{"demo-week", "demo-older", "demo-edge-cases"}

// seeder builds routes for one set, numbering them as they were entered.
type seeder struct {
	now    time.Time
	routes []Route
}

// at is the time hh:mm on the day daysAgo days before today, in local time.
func (s *seeder) at(daysAgo, hh, mm int) time.Time {
	d := s.now.Local().AddDate(0, 0, -daysAgo)
	return time.Date(d.Year(), d.Month(), d.Day(), hh, mm, 0, 0, time.Local)
}

// add appends a route and numbers it; opts adjust the rest of its fields.
func (s *seeder) add(carrier, vendor, origin, dest string, pay, miles float64, mins, deliveries int, fit Fit, posted time.Time, opts ...func(*Route)) *Route {
	r := Route{Carrier: carrier, Vendor: vendor, Origin: origin, Destination: dest, Pay: pay, Miles: miles,
		Duration: time.Duration(mins) * time.Minute, Deliveries: deliveries, Fit: fit, PostedAt: posted, Entry: len(s.routes) + 1}
	for _, o := range opts {
		o(&r)
	}
	s.routes = append(s.routes, r)
	return &s.routes[len(s.routes)-1]
}

func weights(items int, heaviest, total, longest float64) func(*Route) {
	return func(r *Route) { r.Items, r.HeaviestLb, r.TotalLb, r.MaxDimIn = items, heaviest, total, longest }
}
func travel(miles float64, mins int) func(*Route) {
	return func(r *Route) { r.TravelMiles, r.TravelDuration = miles, time.Duration(mins)*time.Minute }
}
func withNote(n string) func(*Route) { return func(r *Route) { r.Notes = n } }
func pickup() func(*Route)           { return func(r *Route) { r.MultiPickup = true } }
func accepted(t time.Time) func(*Route) {
	return func(r *Route) { r.BidOfferedAt, r.BidAcceptedAt = t.Add(-10*time.Minute), t }
}
func denied(t time.Time) func(*Route) {
	return func(r *Route) { r.BidOfferedAt, r.BidDeniedAt = t.Add(-10*time.Minute), t }
}
func offeredOnly(t time.Time) func(*Route) { return func(r *Route) { r.BidOfferedAt = t } }
func closedBy(t time.Time) func(*Route)    { return func(r *Route) { r.ClosedAt = t } }
func confirmed(t time.Time) func(*Route)   { return func(r *Route) { r.FitConfirmedAt = t } }

// revisedAt makes the route one whose terms changed at t, from pay, miles and mins to the ones it was added with: its
// revisions are the old terms (from when it was posted) and the new.
func revisedAt(t time.Time, pay, miles float64, mins int) func(*Route) {
	return func(r *Route) {
		r.Revisions = []Revision{
			{From: r.PostedAt, Pay: pay, Miles: miles, Duration: time.Duration(mins) * time.Minute},
			{From: t, Pay: r.Pay, Miles: r.Miles, Duration: r.Duration},
		}
	}
}

// vendorProfile is how one vendor's offers usually look, so the analysis has something to find.
type vendorProfile struct {
	carrier, vendor, origin  string
	miles, pay               float64
	mins, deliveries         int
	items                    int
	heaviest, total, longest float64
	hours                    []int // the hours it tends to post at
}

var seedVendors = []vendorProfile{
	{"Roadie", "Walmart", "Glen Burnie, MD", 22, 38, 55, 3, 6, 18, 40, 30, []int{9, 10, 17}},
	{"Roadie", "CVS", "Annapolis, MD", 13, 22, 42, 2, 3, 7, 12, 19, []int{9, 12, 17}},
	{"Roadie", "Omaha Steaks", "Bowie, MD", 112, 152, 190, 2, 4, 55, 140, 28, []int{11, 15}},
	{"Roadie", "Whole Foods", "Annapolis, MD", 38, 64, 80, 5, 14, 22, 70, 24, []int{10, 16}},
	{"Roadie", "Home Depot", "Largo, MD", 26, 71, 70, 1, 1, 85, 85, 72, []int{8, 14}},
	{"DoorDash", "Petco", "Laurel, MD", 11, 19, 35, 2, 0, 0, 0, 0, []int{12, 18, 19}},
	{"DoorDash", "Chipotle", "Columbia, MD", 7, 11, 25, 1, 0, 0, 0, 0, []int{12, 18, 19}},
}

// seedWeek and seedOlder spread each vendor's offers over a span of days, with the pay and miles wobbling a little around the
// profile, so a group has several offers with a median that means something.
func seedProfiles(s *seeder, firstDay, lastDay int, perVendor int) {
	for vi, v := range seedVendors {
		for i := 0; i < perVendor; i++ {
			day := firstDay + (vi*3+i*2)%(lastDay-firstDay+1)
			hour := v.hours[(vi+i)%len(v.hours)]
			wobble := float64((i*5+vi*3)%7) - 3 // -3 .. +3
			opts := []func(*Route){}
			if v.items > 0 {
				opts = append(opts, weights(v.items, v.heaviest+wobble, v.total+wobble*2, v.longest))
			}
			dest := fmt.Sprintf("%s drop %d", v.origin[:len(v.origin)-4], i+1)
			fit := FitEasy
			if v.heaviest > 60 || v.longest > 60 {
				fit = FitTight
			}
			s.add(v.carrier, v.vendor, v.origin, dest, v.pay+wobble*2, v.miles+wobble, v.mins+int(wobble)*3, v.deliveries, fit, s.at(day, hour, (i*13+vi*7)%60), opts...)
		}
	}
}

// DevSeedSets builds the demo sets as of now.
func DevSeedSets(now time.Time) map[string][]Route {
	out := map[string][]Route{}

	wk := &seeder{now: now}
	seedProfiles(wk, 0, 6, 4)
	// Route management: a bid offered and accepted, one denied, one offered and waiting, one closed by hand, a fit confirmed.
	wk.routes[0].BidOfferedAt, wk.routes[0].BidAcceptedAt = wk.routes[0].PostedAt.Add(5*time.Minute), wk.routes[0].PostedAt.Add(20*time.Minute)
	accepted(wk.routes[3].PostedAt.Add(30 * time.Minute))(&wk.routes[3])
	denied(wk.routes[8].PostedAt.Add(15 * time.Minute))(&wk.routes[8])
	offeredOnly(wk.routes[12].PostedAt.Add(10 * time.Minute))(&wk.routes[12])
	closedBy(wk.routes[16].PostedAt.Add(25 * time.Minute))(&wk.routes[16])
	confirmed(wk.routes[19].PostedAt.Add(time.Hour))(&wk.routes[19])
	out["demo-week"] = wk.routes

	old := &seeder{now: now}
	seedProfiles(old, 8, 27, 3)
	out["demo-older"] = old.routes

	ed := &seeder{now: now}
	p := func(d, h, m int) time.Time { return ed.at(d, h, m) }
	// The vehicle: the 2013 Prius v takes 89 in and 740 lb, so these are on both sides of it.
	ed.add("Roadie", "Lumber Yard", "Bowie, MD", "Upper Marlboro, MD", 85, 24, 70, 1, FitTight, p(1, 9, 0), weights(1, 60, 60, 96), withNote("edge: 96 in is longer than the Prius v's 89 in box: does not fit"))
	ed.add("Roadie", "Appliance Mart", "Largo, MD", "Bowie, MD", 95, 18, 60, 1, FitEasy, p(1, 10, 0), weights(1, 110, 800, 40), withNote("edge: 800 lb is over the 740 lb cargo weight: does not fit"))
	ed.add("Roadie", "Gym Supply", "Laurel, MD", "Columbia, MD", 70, 16, 60, 1, FitEasy, p(1, 11, 0), weights(2, 130, 150, 50), withNote("edge: 130 lb heaviest item (very heavy, red)"))
	ed.add("Roadie", "Fit says no", "Bowie, MD", "Largo, MD", 60, 10, 45, 1, FitNo, p(1, 12, 0), withNote("edge: typed Fit = no"))
	ed.add("Roadie", "Fit unsure", "Bowie, MD", "Largo, MD", 60, 10, 45, 1, FitUnsure, p(1, 12, 30), withNote("edge: fit is unsure (u)"))
	ed.add("Roadie", "Fit unknown", "Bowie, MD", "Largo, MD", 60, 10, 45, 1, FitUnknown, p(1, 13, 0), withNote("edge: fit not entered"))
	ed.add("Roadie", "Easy but heavy", "Annapolis, MD", "Glen Burnie, MD", 65, 20, 55, 3, FitEasy, p(2, 9, 30), weights(3, 90, 520, 30), withNote("edge: marked easy yet 520 lb: the fit contradiction"))
	ed.add("Roadie", "Too many items", "Columbia, MD", "Laurel, MD", 75, 22, 80, 12, FitEasy, p(2, 10, 30), weights(80, 8, 60, 20), withNote("edge: 80 items in a Prius v"))
	ed.add("Roadie", "Two pickups", "Annapolis, MD", "Bowie, MD", 70, 30, 75, 2, FitEasy, p(2, 11, 30), pickup(), weights(2, 70, 100, 30), withNote("edge: multi-pickup with a heavy item"))
	ed.add("Roadie", "Pays nothing", "Bowie, MD", "Bowie, MD", 0, 12, 30, 1, FitEasy, p(3, 9, 0), withNote("edge: $0 pay"))
	ed.add("Roadie", "Loses money", "Salisbury, MD", "Baltimore, MD", 9, 140, 150, 1, FitEasy, p(3, 10, 0), withNote("edge: $9 for 140 miles: net is below zero"))
	ed.add("Roadie", "Almost no miles", "Bowie, MD", "Bowie, MD", 25, 0.1, 20, 1, FitEasy, p(3, 11, 0), withNote("edge: 0.1 miles (0 is refused when a set loads), so $/mi is in the hundreds"))
	ed.add("Roadie", "Long haul", "Annapolis, MD", "Richmond, VA", 310, 410, 480, 2, FitEasy, p(4, 8, 0), withNote("edge: 8 hours, 410 miles, out of state"))
	ed.add("Roadie", "Many stops", "Glen Burnie, MD", "Towson, MD", 58, 36, 150, 14, FitEasy, p(4, 9, 0), withNote("edge: 14 deliveries: many stops"))
	ed.add("Roadie", "Travel eats pay", "Frederick, MD", "Bowie, MD", 40, 15, 40, 1, FitEasy, p(4, 10, 0), travel(48, 70), withNote("edge: 48 miles of travel to get there for $40"))
	ed.add("DoorDash", "A very long vendor name that does not fit the column, Inc.", "Columbia, MD", "Ellicott City, MD", 22, 8, 30, 1, FitEasy, p(5, 12, 0), withNote("edge: a long vendor name, and a long note: "+"the note is meant to be longer than the notes column so that it is cut with an ellipsis when it is shown in the table"))
	ed.add("Roadie", "Café Müller & Söhne", "Annapolis, MD", "Eastport, MD", 31, 6, 25, 1, FitEasy, p(5, 13, 0), withNote("edge: accents and an ampersand in the vendor"))
	ed.add("Roadie", "", "", "", 28, 9, 35, 1, FitEasy, p(5, 14, 0), withNote("edge: no vendor, no origin, no destination"))
	// Dates and bids.
	ed.add("Roadie", "No posted time", "Bowie, MD", "Largo, MD", 44, 14, 45, 1, FitEasy, time.Time{}, withNote("edge: posted time missing (an alert)"))
	ed.add("Roadie", "Posted in the future", "Bowie, MD", "Largo, MD", 44, 14, 45, 1, FitEasy, now.Add(36*time.Hour), withNote("edge: posted two days from now (a clock or entry mistake)"))
	ed.add("Roadie", "Accepted and done", "Annapolis, MD", "Bowie, MD", 54, 20, 50, 2, FitEasy, p(6, 9, 0), accepted(p(6, 9, 40)), withNote("edge: accepted"))
	ed.add("Roadie", "Denied", "Annapolis, MD", "Bowie, MD", 54, 20, 50, 2, FitEasy, p(6, 10, 0), denied(p(6, 10, 20)), withNote("edge: bid denied"))
	ed.add("Roadie", "Offered", "Annapolis, MD", "Bowie, MD", 54, 20, 50, 2, FitEasy, p(0, 8, 0), offeredOnly(p(0, 8, 10)), withNote("edge: bid offered, no answer yet"))
	ed.add("Roadie", "Closed by hand", "Annapolis, MD", "Bowie, MD", 54, 20, 50, 2, FitEasy, p(0, 7, 0), closedBy(p(0, 7, 12)), withNote("edge: closed by hand 12 minutes after posting"))
	ed.add("Roadie", "Fit confirmed", "Annapolis, MD", "Bowie, MD", 54, 20, 50, 2, FitTight, p(0, 7, 30), weights(2, 30, 120, 80), confirmed(p(0, 7, 40)), withNote("edge: tight, checked and confirmed"))
	// The same offer entered twice (the analysis counts it once; the table can show the duplicates).
	a := ed.add("Roadie", "Walmart", "Glen Burnie, MD", "Pasadena, MD", 41.5, 19, 50, 3, FitEasy, p(2, 15, 0))
	ed.add("Roadie", a.Vendor, a.Origin, a.Destination, a.Pay, a.Miles, int(a.Duration/time.Minute), a.Deliveries, a.Fit, a.PostedAt.Add(20*time.Minute), withNote("edge: the same offer entered twice"))
	// Offers whose terms changed after they were posted (the arrows in the table, the Δ in the form and the log).
	ed.add("Roadie", "Best Buy", "Bowie, MD", "Largo, MD", 42.52, 12, 45, 1, FitEasy, p(0, 9, 0), revisedAt(p(0, 10, 5), 38.09, 12, 45), withNote("edge: pay rose from $38.09 to $42.52 an hour after it was posted (↑ in Pay)"))
	ed.add("Roadie", "Pay dropped", "Annapolis, MD", "Bowie, MD", 49, 18, 50, 2, FitEasy, p(0, 9, 30), revisedAt(p(0, 10, 15), 55, 18, 50), withNote("edge: pay fell from $55 to $49 (↓ in Pay)"))
	ed.add("Roadie", "Miles and time changed", "Laurel, MD", "Columbia, MD", 40, 16, 65, 2, FitEasy, p(0, 10, 0), revisedAt(p(0, 11, 0), 40, 20, 50), withNote("edge: miles fell from 20 to 16 (↓) and time rose from 50m to 1h:05m (↑); pay the same"))
	out["demo-edge-cases"] = ed.routes
	return out
}

// DevSeedVehicles are the demo vehicles: the usual Prius v and a bigger one, with numbers made up for the demo.
func DevSeedVehicles() []Vehicle {
	prius := DefaultVehicle()
	prius.Active = true
	van := Vehicle{Year: 2021, Make: "Ford", Model: "Transit Connect", Powertrain: vehicle.PowertrainGas, SeatsDown: vehicle.Cargo{L: 140, W: 56, H: 48}, PayloadLb: 1600, Note: "demo numbers, not real specs", MPG: 24, EPAMPG: 25, WearPerMile: 0.22}
	return []Vehicle{prius, van}
}

// A seedEntry is one thing --seed-dev writes: a demo set, or the vehicles. Each is its own entry, so each is
// reported on and (with --force) replaced on its own.
type seedEntry struct {
	name   string
	what   string // "3 routes", "the Prius v and a demo van"
	exists bool
	save   func() error
}

// DevSeedVehiclesName is the vehicles' entry in the report, apart from the demo sets.
const DevSeedVehiclesName = "vehicles"

// SeedDev writes (or, without write, only reports) the demo sets and vehicles into the store, which must be development
// data. Each set and the vehicles are separate entries. An entry that already exists is left alone, unless force replaces
// it; only the demo sets and the demo vehicles are ever replaced, never another set.
func SeedDev(store Store, dev bool, now time.Time, write, force bool) (report []string, err error) {
	if !dev {
		return nil, errors.New("--seed-dev only writes development data: this is real data (use --dev, or --dir with a folder of your own)")
	}
	existing, err := store.List()
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, n := range existing {
		have[n] = true
	}
	sets := DevSeedSets(now)
	var entries []seedEntry
	for _, name := range DevSeedNames {
		entries = append(entries, seedEntry{name, fmt.Sprintf("%d routes", len(sets[name])), have[name],
			func() error { return store.Save(name, sets[name]) }})
	}
	_, statErr := os.Stat(store.vehiclesPath())
	entries = append(entries, seedEntry{DevSeedVehiclesName, "the Prius v and a demo van", statErr == nil,
		func() error { return store.SaveVehicles(DevSeedVehicles()) }})
	for _, e := range entries {
		switch {
		case e.exists && !force:
			report = append(report, fmt.Sprintf("%s: already saved, left alone (--force replaces it)", e.name))
		case !write:
			verb := "would save"
			if e.exists {
				verb = "would replace with"
			}
			report = append(report, fmt.Sprintf("%s: %s %s", e.name, verb, e.what))
		default:
			if err := e.save(); err != nil {
				return report, err
			}
			verb := "saved"
			if e.exists {
				verb = "replaced with"
			}
			report = append(report, fmt.Sprintf("%s: %s %s", e.name, verb, e.what))
		}
	}
	return report, nil
}
