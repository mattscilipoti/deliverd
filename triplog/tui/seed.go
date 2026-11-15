// Seed data for development: a few weeks of finished sessions and one open session, so the History tab and
// the session screen have something to show. Only for development data and an empty database.

package main

import (
	"errors"
	"fmt"
	"io"
	"time"

	"triplog/core"
)

// seedDev fills an empty database. Times are relative to now, so the data always looks recent: finished
// sessions on days 1..n back (more than one on some days), and an open session started a couple of hours ago.
func seedDev(st Store, now time.Time, out io.Writer) error {
	open, err := st.OpenSessions()
	if err != nil {
		return err
	}
	ended, err := st.EndedSessions()
	if err != nil {
		return err
	}
	if len(open)+len(ended) > 0 {
		return errors.New("the database already has sessions; seed only fills an empty one (delete triplog/devdata to start over)")
	}
	local := now.In(time.Local)
	day := func(back, hour, min int) time.Time { // local clock time, back days ago
		d := local.AddDate(0, 0, -back)
		return time.Date(d.Year(), d.Month(), d.Day(), hour, min, 0, 0, time.Local).UTC()
	}
	type job struct {
		offMin int // minutes after the session start
		action string
		vendor string
		pay    int
		addr   string
		reason string
	}
	type sess struct {
		start       time.Time
		hours       float64
		carrier     string
		odo, miles  float64
		jobs        []job
		gas         int
		openSession bool
	}
	roads := []sess{
		{day(14, 9, 30), 4, "roadie", 41200, 62, []job{{20, "pickup", "CVS", 0, "", ""}, {50, "deliver", "CVS", 4550, "Bowie, MD", ""}, {120, "pickup", "Staples", 0, "", ""}, {170, "deliver", "Staples", 3800, "Laurel, MD", ""}}, 2150, false},
		{day(12, 17, 0), 3.5, "doordash", 41262, 38, []job{{15, "pickup", "Chipotle", 0, "", ""}, {40, "deliver", "Chipotle", 1450, "Upper Marlboro, MD", ""}, {90, "pickup", "Wendy's", 0, "", ""}, {120, "deliver", "Wendy's", 1175, "Largo, MD", ""}}, 0, false},
		{day(10, 8, 15), 6, "roadie", 41300, 118, []job{{30, "pickup", "Walmart", 0, "", ""}, {75, "deliver", "Walmart", 5200, "Fort Washington, MD", ""}, {150, "pickup", "Home Depot", 0, "", ""}, {210, "deliver", "Home Depot", 6900, "Waldorf, MD", ""}, {300, "pickup", "CVS", 0, "", ""}, {335, "cancel", "CVS", 1200, "", "customer"}}, 3400, false},
		{day(7, 10, 0), 2.5, "roadie", 41418, 30, []job{{25, "pickup", "Staples", 0, "", ""}, {60, "deliver", "Staples", 3200, "Landover, MD", ""}}, 0, false},
		{day(5, 11, 30), 5, "roadie", 41448, 84, []job{{20, "pickup", "Walmart", 0, "", ""}, {55, "deliver", "Walmart", 4800, "Bowie, MD", ""}, {130, "pickup", "CVS", 0, "", ""}, {180, "deliver", "CVS", 4100, "Annapolis, MD", ""}}, 2600, false},
		{day(3, 18, 0), 3, "doordash", 41532, 27, []job{{10, "pickup", "Panera", 0, "", ""}, {35, "deliver", "Panera", 1900, "Largo, MD", ""}, {80, "pickup", "Popeyes", 0, "", ""}, {100, "cancel", "Popeyes", 0, "", "closed"}}, 0, false},
		{day(1, 9, 0), 4.5, "roadie", 41559, 71, []job{{20, "pickup", "CVS", 0, "", ""}, {50, "deliver", "CVS", 4200, "Bowie, MD", ""}, {130, "pickup", "Home Depot", 0, "", ""}, {200, "deliver", "Home Depot", 5600, "Crofton, MD", ""}}, 1900, false},
	}
	// The current session: started two hours ago, one delivery done, one pickup in progress.
	cur := sess{now.Add(-2 * time.Hour), 0, "roadie", 41630, 0, []job{{15, "pickup", "Walmart", 0, "", ""}, {50, "deliver", "Walmart", 4950, "Largo, MD", ""}, {90, "pickup", "CVS", 0, "", ""}}, 0, true}
	roads = append(roads, cur)

	for _, r := range roads {
		carrier := r.carrier
		s := Session{ID: core.NewID(), StartedAt: r.start, StartOdometer: fptr(r.odo), Carrier: &carrier}
		if !r.openSession {
			end := r.start.Add(time.Duration(r.hours * float64(time.Hour)))
			s.EndedAt, s.EndOdometer = &end, fptr(r.odo+r.miles)
		}
		if err := st.PutSession(s); err != nil {
			return err
		}
		put := func(e Entry) error {
			e.ID, e.SessionID = core.NewID(), s.ID
			if err := validateEntry(e); err != nil {
				return fmt.Errorf("seed entry: %w", err)
			}
			return st.PutEntry(e)
		}
		// Odometer grows with the jobs, ending at the session's last reading.
		span := r.miles
		if r.openSession {
			span = 14
		}
		for i, j := range r.jobs {
			e := Entry{OccurredAt: r.start.Add(time.Duration(j.offMin) * time.Minute), Action: j.action,
				Carrier: &carrier, Odometer: fptr(r.odo + span*float64(i+1)/float64(len(r.jobs)+1)), PayCents: j.pay}
			if j.vendor != "" {
				v := j.vendor
				e.Vendor = &v
			}
			if j.addr != "" {
				a := j.addr
				e.Address = &a
			}
			if j.reason != "" {
				e.Reason = sptr(j.reason)
			}
			if err := put(e); err != nil {
				return err
			}
		}
		if r.gas > 0 {
			if err := put(Entry{OccurredAt: r.start.Add(time.Duration(r.hours*60-15) * time.Minute), Action: ActionGas,
				ExpenseCents: r.gas, Odometer: fptr(r.odo + r.miles - 1)}); err != nil {
				return err
			}
		}
	}
	fmt.Fprintf(out, "Seeded %d finished sessions and 1 open session.\n", len(roads)-1)
	return nil
}

func fptr(v float64) *float64 { return &v }
func sptr(v string) *string   { return &v }
