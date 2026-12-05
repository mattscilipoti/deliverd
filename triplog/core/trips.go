// Trips: travel from one entry's odometer reading to the next, and the category of a session. An entry has
// no category; a trip does, and a session's is derived from its trips. See triplog/GLOSSARY.md.
// Analysis only: the trips are worked out from the entries, never stored.

package core

// Trip is the travel from one entry to the next: pickup to delivery, delivery to delivery, home to staging,
// delivery to home, delivery to return, and so on. It ends at To. It is incomplete when either end has no
// odometer reading (the driver skipped writing one down): it is kept, with Miles unknown.
type Trip struct {
	From  *Entry // nil for the first trip: it starts at the session's start
	To    Entry
	Miles *float64 // nil when incomplete
	// Estimated says a reading at either end was derived from the time, not written in the log.
	Estimated bool
	// Expenses are the tolls and parking of the entry the trip ends at (a delivery or return). They belong to
	// that entry, not to the trip: a report that wants them by trip reaches them through it.
	Expenses []Entry
}

// ExpenseCents is what the trip's expenses added up to.
func (t Trip) ExpenseCents() int {
	n := 0
	for _, e := range t.Expenses {
		n += e.ExpenseCents
	}
	return n
}

// Complete says both ends have an odometer reading.
func (t Trip) Complete() bool { return t.Miles != nil }

// TripsOf lists a session's trips, in order. An expense entry has no reading of its own, so it does not
// start or end a trip: it belongs to the entry it points to. The first trip starts at the session's start
// odometer. A missing reading is estimated from the time (see Estimates) and the trip says so; a trip is
// incomplete only when no estimate is possible, or a reading goes backwards (a misread), since its miles
// would be wrong.
func TripsOf(s Session, entries []Entry) []Trip {
	est := map[int]float64{}
	for _, x := range Estimates(s, entries) {
		est[x.Index] = x.Odometer
	}
	var out []Trip
	var prev *Entry
	prevOdo, prevEst := s.StartOdometer, false
	for i := range entries {
		e := entries[i]
		if e.Action == ActionExpense {
			continue
		}
		odo, guessed := e.Odometer, false
		if v, ok := est[i]; ok && odo == nil {
			odo, guessed = &v, true
		}
		t := Trip{From: prev, To: e}
		for _, x := range entries {
			if x.Action == ActionExpense && x.EntryID != nil && *x.EntryID == e.ID {
				t.Expenses = append(t.Expenses, x)
			}
		}
		if prevOdo != nil && odo != nil && *odo >= *prevOdo {
			m := round1(*odo - *prevOdo)
			t.Miles, t.Estimated = &m, guessed || prevEst
		}
		out = append(out, t)
		prev, prevOdo, prevEst = &entries[i], odo, guessed
	}
	return out
}

// CategoryGuess is a suggested category for a session. It changes nothing until analysis confirms it.
type CategoryGuess struct {
	Category string
	Why      string
}

// businessAction says an entry is clearly business: it is the delivery work itself.
func businessAction(a string) bool {
	return a == ActionAccepted || a == ActionPickup || a == ActionDelivery || a == ActionCancel || a == ActionReturn || a == ActionBusiness
}

// GuessSessionCategory guesses a session's category. It is business when its first and last entries are
// clearly business (a pickup, delivery, cancel, return or business), almost all the others are (at least 90% of
// those that are neither a break nor gas), and none is clearly not business (home). A home entry as the
// very last one is only where the day ended. Anything else is unknown, left for analysis.
func GuessSessionCategory(entries []Entry) CategoryGuess {
	var es []Entry
	for _, e := range entries {
		if e.Action != ActionExpense {
			es = append(es, e)
		}
	}
	if n := len(es); n > 0 && es[n-1].Action == ActionHome {
		es = es[:n-1]
	}
	if len(es) == 0 {
		return CategoryGuess{CategoryUnknown, "no entries"}
	}
	if !businessAction(es[0].Action) || !businessAction(es[len(es)-1].Action) {
		return CategoryGuess{CategoryUnknown, "the first or last entry is not clearly business"}
	}
	work, other := 0, 0
	for _, e := range es {
		switch {
		case businessAction(e.Action):
			work++
		case e.Action == ActionBreak || e.Action == ActionGas:
		default: // home in the middle: clearly not business
			other++
		}
	}
	if other > 0 {
		return CategoryGuess{CategoryUnknown, "an entry in the middle is clearly not business"}
	}
	return CategoryGuess{CategoryBusiness, "the first and last entries are business, and nothing is clearly not"}
}
