// Form: turns the new-entry form's raw field values into a validated Entry, and picks the default
// action for the next entry.

package main

import (
	"strings"
	"time"
)

// formValues are the entry form's fields as typed.
type formValues struct {
	Action, Carrier, Vendor, Reason, Odometer, Pay, Expense, Note string
	Kind                                                          string // the expense's kind (gas, toll, parking, other); blank leaves it unset
	Reimbursable                                                  string // "no" marks the expense not reimbursable; anything else leaves it reimbursable
}

// buildEntry parses the form into an Entry at time at. Pay is kept on a pickup, a deliver (the
// driver often knows it at pickup) or a cancel (a fee), and the reason only on a cancel and expense only on gas. The summary adds up pay on every entry,
// so enter a delivery's pay once.
func buildEntry(id, sessionID string, at time.Time, v formValues) (Entry, error) {
	e := Entry{ID: id, SessionID: sessionID, OccurredAt: at, Action: v.Action}
	var err error
	if e.Odometer, err = parseOdometer(v.Odometer); err != nil {
		return Entry{}, err
	}
	if v.Carrier != "" {
		e.Carrier = &v.Carrier
	}
	if vendor := strings.TrimSpace(v.Vendor); vendor != "" {
		e.Vendor = &vendor
	}
	if v.Action == ActionCancel && v.Reason != "" {
		e.Reason = &v.Reason
	}
	// A cancel can carry pay too: a cancellation fee.
	if v.Action == ActionDeliver || v.Action == ActionPickup || v.Action == ActionCancel {
		if e.PayCents, err = parseMoney(v.Pay); err != nil {
			return Entry{}, err
		}
	}
	if v.Action == ActionGas {
		if e.ExpenseCents, err = parseMoney(v.Expense); err != nil {
			return Entry{}, err
		}
		if v.Kind != "" {
			e.ExpenseKind = &v.Kind
		}
		e.NotReimbursable = e.ExpenseCents > 0 && v.Reimbursable == "no"
	}
	if note := strings.TrimSpace(v.Note); note != "" {
		e.Note = &note
	}
	return e, validateEntry(e)
}

// nextAction suggests what the driver logs next: a deliver after a pickup, otherwise a pickup.
func nextAction(entries []Entry) string {
	if n := len(entries); n > 0 && entries[n-1].Action == ActionPickup {
		return ActionDeliver
	}
	return ActionPickup
}
