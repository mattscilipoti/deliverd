// Form: turns the new-entry form's raw field values into a validated Entry, and picks the default
// action for the next entry.

package main

import (
	"strings"
	"time"
)

// formValues are the entry form's fields as typed.
type formValues struct {
	Action, Vendor, Odometer, Pay, Expense, Note string
}

// buildEntry parses the form into an Entry. Pay counts only on a deliver and expense only on gas,
// as on the phone.
func buildEntry(id, sessionID string, now time.Time, v formValues) (Entry, error) {
	e := Entry{ID: id, SessionID: sessionID, OccurredAt: now, Action: v.Action}
	var err error
	if e.Odometer, err = parseOdometer(v.Odometer); err != nil {
		return Entry{}, err
	}
	if v.Vendor != "" {
		e.Vendor = &v.Vendor
	}
	if v.Action == ActionDeliver {
		if e.PayCents, err = parseMoney(v.Pay); err != nil {
			return Entry{}, err
		}
	}
	if v.Action == ActionGas {
		if e.ExpenseCents, err = parseMoney(v.Expense); err != nil {
			return Entry{}, err
		}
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
