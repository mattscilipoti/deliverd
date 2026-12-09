// Expenses: paying back what the driver spent (gas, tolls, parking). Tolls and parking are usually reimbursed and gas usually is not, but any can be, so each one
// moves through to request -> requested -> received, or is marked not reimbursable. A received
// reimbursement stops counting against net pay (see Summarize); everything else still does.

package core

import (
	"errors"
	"sort"
	"time"
)

// Reimbursement states of an expense.
type ReimbursementStatus int

const (
	ToRequest       ReimbursementStatus = iota // not asked for yet
	Requested                                  // asked for, not received
	Received                                   // paid back (maybe less than the expense)
	NotReimbursable                            // will not be paid back
)

func (s ReimbursementStatus) String() string {
	return [...]string{"to request", "requested", "received", "not reimbursable"}[s]
}

// ReimbursementStatus is where an expense stands.
func (e Entry) ReimbursementStatus() ReimbursementStatus {
	switch {
	case e.ReimbursedAt != nil:
		return Received
	case e.NotReimbursable:
		return NotReimbursable
	case e.RequestedAt != nil:
		return Requested
	}
	return ToRequest
}

// Owed is the part of an expense the driver is still out: all of it until received, then the shortfall.
func (e Entry) Owed() int { return e.ExpenseCents - e.ReimbursedCents }

// MarkRequested records that reimbursement was asked for at the given time.
func MarkRequested(e Entry, at time.Time) (Entry, error) {
	if e.ExpenseCents == 0 {
		return e, errors.New("that entry has no expense")
	}
	if e.ReimbursedAt != nil {
		return e, errors.New("already received; clear it first to change it")
	}
	e.NotReimbursable = false
	e.RequestedAt = &at
	return e, ValidateEntry(e)
}

// MarkReceived records reimbursement of cents at the given time. An expense never marked requested is
// taken as requested then too (and one requested later than it was received is moved back to match).
func MarkReceived(e Entry, at time.Time, cents int) (Entry, error) {
	if e.ExpenseCents == 0 {
		return e, errors.New("that entry has no expense")
	}
	e.NotReimbursable = false
	e.ReimbursedAt, e.ReimbursedCents = &at, cents
	if e.RequestedAt == nil || e.RequestedAt.After(at) {
		e.RequestedAt = &at
	}
	return e, ValidateEntry(e)
}

// SetReimbursable marks an expense as one that will not be paid back (false) or as reimbursable again (true).
// An expense already received cannot be marked not reimbursable.
func SetReimbursable(e Entry, reimbursable bool) (Entry, error) {
	if e.ExpenseCents == 0 {
		return e, errors.New("that entry has no expense")
	}
	if !reimbursable && e.ReimbursedAt != nil {
		return e, errors.New("already received; clear it first")
	}
	e.NotReimbursable = !reimbursable
	if !reimbursable {
		e.RequestedAt = nil
	}
	return e, ValidateEntry(e)
}

// ClearReimbursement takes back requested and received, leaving the expense to request again.
func ClearReimbursement(e Entry) (Entry, error) {
	e.RequestedAt, e.ReimbursedAt, e.ReimbursedCents = nil, nil, 0
	return e, ValidateEntry(e)
}

// ExpenseReport is every expense with the totals by state.
type ExpenseReport struct {
	All                             []Entry          // every expense, newest first
	Entries                         map[string]Entry // the pickup, delivery or cancel each expense entry belongs to, by id
	ToProcess                       []Entry          // not reimbursable excluded, received excluded: oldest first, the order to work through
	Count                           map[ReimbursementStatus]int
	Cents                           map[ReimbursementStatus]int64 // the expense totals by state
	Total, Reimbursed, Unreimbursed int64
	ShortPaid                       int64 // received for less than the expense
}

// BuildExpenses reads every expense and sorts it into the report.
func BuildExpenses(st Store) (ExpenseReport, error) {
	all, err := st.ExpenseEntries()
	if err != nil {
		return ExpenseReport{}, err
	}
	r := ExpenseReport{All: all, Entries: map[string]Entry{}, Count: map[ReimbursementStatus]int{}, Cents: map[ReimbursementStatus]int64{}}
	for _, e := range all {
		if e.EntryID != nil {
			if t, err := st.Entry(*e.EntryID); err != nil {
				return ExpenseReport{}, err
			} else if t != nil {
				r.Entries[t.ID] = *t
			}
		}
		state := e.ReimbursementStatus()
		r.Count[state]++
		r.Cents[state] += int64(e.ExpenseCents)
		r.Total += int64(e.ExpenseCents)
		r.Reimbursed += int64(e.ReimbursedCents)
		if state == Received {
			r.ShortPaid += int64(e.Owed())
		}
		if state == ToRequest || state == Requested {
			r.ToProcess = append(r.ToProcess, e)
		}
	}
	r.Unreimbursed = r.Total - r.Reimbursed
	sort.SliceStable(r.ToProcess, func(i, j int) bool { return r.ToProcess[i].OccurredAt.Before(r.ToProcess[j].OccurredAt) })
	return r, nil
}
