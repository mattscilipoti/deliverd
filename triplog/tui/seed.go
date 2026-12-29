// Seed data for development: three weeks of finished sessions (0 to 3 a day, random carriers, some days
// with none, a break now and then) and one open session, so the History tab and the session screen have something to show. Only
// for development data and an empty database.

package main

import (
	"errors"
	"fmt"
	"io"
	"math/rand"
	"time"

	"triplog/core"
)

const seedDays = 21

var seedStores = []string{"CVS", "Walmart", "Staples", "Home Depot", "Chipotle", "Panera", "Wendy's", "Popeyes"}

// seedTowns are mostly in Maryland (the default home state), with a few away from home.
var seedTowns = []string{"Bowie, MD", "Laurel, MD", "Largo, MD", "Upper Marlboro, MD", "Landover, MD", "Crofton, MD", "Waldorf, MD", "Alexandria, VA", "Washington, DC"}

// seedSlots are the times of day a session can start in, so a day's sessions never overlap.
var seedSlots = [3][2]int{{8, 11}, {12, 16}, {17, 21}} // first and last start hour of morning, afternoon, evening

// seedDev fills an empty database. Times are relative to now, so the data always looks recent: finished
// sessions on days 1..seedDays back, and an open session started two hours ago. rng picks everything else.
// A database that already has sessions is only touched when replace(n) says yes (n is how many it has):
// then those sessions are tombstoned, like any delete, before the sample data is added.
func seedDev(st Store, now time.Time, rng *rand.Rand, out io.Writer, replace func(n int) bool) error {
	open, err := st.OpenSessions()
	if err != nil {
		return err
	}
	ended, err := st.EndedSessions()
	if err != nil {
		return err
	}
	if n := len(open) + len(ended); n > 0 {
		if replace == nil || !replace(n) {
			return errors.New("the database already has sessions and was left unchanged")
		}
		for _, x := range append(open, ended...) {
			if err := st.DeleteSession(x.ID); err != nil {
				return err
			}
		}
	}
	local := now.In(time.Local)
	odo := 41000.0
	finished := 0

	// One session: jobs from start, gas near the end; the odometer moves on from where the last one ended.
	session := func(start time.Time, hours float64, carrier string, isOpen bool) error {
		s := Session{ID: core.NewID(), StartedAt: start, StartOdometer: fptr(odo), Carrier: &carrier}
		miles := float64(int(hours * float64(8+rng.Intn(13)))) // 8 to 20 miles an hour, so a short session is not a long drive
		if isOpen {
			miles = 14
		} else {
			end := start.Add(time.Duration(hours * float64(time.Hour)))
			s.EndedAt, s.EndOdometer = &end, fptr(odo+miles)
		}
		if err := st.PutSession(s); err != nil {
			return err
		}
		put := func(e Entry) error {
			if e.ID == "" {
				e.ID = core.NewID()
			}
			e.SessionID = s.ID
			if err := validateEntry(e); err != nil {
				return fmt.Errorf("seed entry: %w", err)
			}
			return st.PutEntry(e)
		}
		jobs := 1 + rng.Intn(3)
		if isOpen {
			jobs = 2
		}
		spanMin := hours * 60
		var parents []Entry // the deliveries and cancels: tolls and parking belong to these
		// Most sessions have no break (about 4 in 5); the rest have one of 5 to 30 minutes.
		breakMin := 0
		if !isOpen && rng.Intn(5) == 0 {
			breakMin = 5 + rng.Intn(26)
		}
		at := 10.0
		for j := 0; j < jobs; j++ {
			store := seedStores[rng.Intn(len(seedStores))]
			vendor := store
			from := seedTowns[rng.Intn(len(seedTowns))] // where the store is
			put1 := Entry{OccurredAt: start.Add(time.Duration(at) * time.Minute), Action: ActionPickup, Carrier: &carrier,
				Vendor: &vendor, Address: &from, Odometer: fptr(odo + miles*float64(2*j+1)/float64(2*jobs+1))}
			if err := put(put1); err != nil {
				return err
			}
			at += 15 + rng.Float64()*25
			if isOpen && j == jobs-1 {
				break // the current pickup is still in progress
			}
			done := Entry{ID: core.NewID(), OccurredAt: start.Add(time.Duration(at) * time.Minute), Action: ActionDelivery, Carrier: &carrier,
				Vendor: &vendor, Odometer: fptr(odo + miles*float64(2*j+2)/float64(2*jobs+1))}
			switch {
			case rng.Intn(6) == 0 && (j > 0 || rng.Intn(2) == 0): // a cancel; less often on a session's first job, so a few sessions have no parent
				done.Action, done.Reason = ActionCancel, sptr(core.Reasons[rng.Intn(len(core.Reasons))])
				if rng.Intn(2) == 0 {
					done.PayCents = 500 + rng.Intn(800)
				}
			default:
				done.PayCents = 1000 + rng.Intn(6000)
				addr := seedTowns[rng.Intn(len(seedTowns))]
				done.Address = &addr
			}
			if err := put(done); err != nil {
				return err
			}
			parents = append(parents, done)
			at += 20 + rng.Float64()*40
			if breakMin > 0 && at+float64(breakMin) < spanMin-10 {
				from := start.Add(time.Duration(at) * time.Minute)
				until := from.Add(time.Duration(breakMin) * time.Minute)
				if err := put(Entry{OccurredAt: from, EndedAt: &until, Action: ActionBreak, Carrier: &carrier,
					Odometer: done.Odometer}); err != nil {
					return err
				}
				at += float64(breakMin) + 5
				breakMin = 0 // one break a session
			}
			if at > spanMin-20 {
				break
			}
		}
		// Tolls ($2 to $10), parking ($3 to $30) and other expenses ($2 to $20) belong to the parent that caused
		// them, and are usually reimbursed. Most have none; a few have two.
		tolls := []string{"Bay Bridge", "895 Tunnel", "95Tunnel", "95 Express", "Delaware Mem. Bridge"}
		for _, parent := range parents {
			for _, k := range []struct {
				kind     string
				percent  int
				min, max int
			}{{"toll", 12, 200, 1000}, {"parking", 10, 300, 3000}, {"other", 4, 200, 2000}} {
				if rng.Intn(100) >= k.percent {
					continue
				}
				e := Entry{OccurredAt: parent.OccurredAt, Action: ActionExpense, EntryID: &parent.ID, ExpenseKind: sptr(k.kind),
					ExpenseCents: k.min + rng.Intn(k.max-k.min+1)}
				if k.kind == "toll" {
					e.Vendor = sptr(tolls[rng.Intn(len(tolls))])
				}
				if err := put(seedReimbursement(e, now, rng, 5)); err != nil {
					return err
				}
			}
		}
		// Gas is its own action and is not reimbursed.
		if !isOpen && rng.Intn(2) == 0 {
			if err := put(Entry{OccurredAt: start.Add(time.Duration(spanMin-5) * time.Minute), Action: ActionGas,
				ExpenseCents: 1800 + rng.Intn(2500), ExpenseKind: sptr("gas"), NotReimbursable: true, Odometer: fptr(odo + miles)}); err != nil {
				return err
			}
		}
		odo += miles
		return nil
	}

	for back := seedDays; back >= 1; back-- { // oldest first, so the odometer only grows
		n := rng.Intn(4) // 0 to 3 sessions; many days have none
		slots := rng.Perm(3)[:n]
		sortInts(slots)
		d := local.AddDate(0, 0, -back)
		for _, sl := range slots {
			lo, hi := seedSlots[sl][0], seedSlots[sl][1]
			start := time.Date(d.Year(), d.Month(), d.Day(), lo+rng.Intn(hi-lo+1), rng.Intn(4)*15, 0, 0, time.Local).UTC()
			hours := 1.5 + float64(rng.Intn(6))/2                                            // 1.5 to 4 hours, so it ends before the next slot
			if err := session(start, hours, core.Carriers[rng.Intn(3)], false); err != nil { // roadie, doordash or spark
				return err
			}
			finished++
		}
	}
	if err := session(now.Add(-2*time.Hour), 2, "roadie", true); err != nil {
		return err
	}
	fmt.Fprintf(out, "Seeded %d finished sessions over %d days and 1 open session.\n", finished, seedDays)
	return nil
}

func sortInts(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

func fptr(v float64) *float64 { return &v }
func sptr(v string) *string   { return &v }

// seedReimbursement gives an expense a reimbursement state as an old one would have. pctNot percent are not
// reimbursable; of the rest, most are received (a few paid short), some requested and waiting, and the newest
// still to request. Dates stay in the past.
func seedReimbursement(e Entry, now time.Time, rng *rand.Rand, pctNot int) Entry {
	days := func(lo, hi int) time.Time {
		return e.OccurredAt.Add(time.Duration(lo+rng.Intn(hi-lo+1)) * 24 * time.Hour)
	}
	if rng.Intn(100) < pctNot {
		e.NotReimbursable = true
		return e
	}
	switch r := rng.Intn(100); {
	case r < 65:
		if got := days(2, 6); got.Before(now) {
			asked := e.OccurredAt.Add(time.Duration(6+rng.Intn(30)) * time.Hour) // within the first two days: before it was received
			e.RequestedAt, e.ReimbursedAt, e.ReimbursedCents = &asked, &got, e.ExpenseCents
			if rng.Intn(10) == 0 { // paid a little short
				e.ReimbursedCents = max(e.ExpenseCents-100-rng.Intn(200), 0)
			}
		}
	case r < 80:
		if asked := days(1, 3); asked.Before(now) {
			e.RequestedAt = &asked
		}
	}
	return e
}
