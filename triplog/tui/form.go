// Form: turns the new-entry form's raw field values into a validated Entry, and picks the default
// action for the next entry.

package main

import (
	"errors"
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
	if v.Action == ActionDelivery || v.Action == ActionPickup || v.Action == ActionCancel {
		if e.PayCents, err = parseMoney(v.Pay); err != nil {
			return Entry{}, err
		}
	}
	if v.Action == ActionGas {
		if e.ExpenseCents, err = parseMoney(v.Expense); err != nil {
			return Entry{}, err
		}
		// Gas is its own action and is never reimbursed (tolls, parking and the like are expense entries on an entry).
		if e.ExpenseCents > 0 {
			gas := "gas"
			e.ExpenseKind, e.NotReimbursable = &gas, true
		}
	}
	if note := strings.TrimSpace(v.Note); note != "" {
		e.Note = &note
	}
	return e, validateEntry(e)
}

// buildExpense builds an expense entry on an entry from the form's kind, amount and note. It starts from
// existing when there is one, so what the Expenses screen recorded (requested, received) is kept.
func buildExpense(existing *Entry, sessionID, entryID string, at time.Time, kind, amount, note string) (Entry, error) {
	var e Entry
	if existing != nil {
		e = *existing
	} else {
		e = Entry{ID: NewID(), SessionID: sessionID, Action: ActionExpense}
	}
	e.OccurredAt = at
	if entryID != "" {
		e.EntryID = &entryID
	}
	var err error
	if e.ExpenseCents, err = parseMoney(amount); err != nil {
		return Entry{}, err
	}
	if kind == "" {
		kind = "toll"
	}
	e.ExpenseKind = &kind
	e.Note = nil
	if note = strings.TrimSpace(note); note != "" {
		e.Note = &note
	}
	return e, validateEntry(e)
}

// buildEntryExpense is the expense typed into an entry's Expense rows, or nil when they are blank. A kind with no
// amount is a mistake (the amount is what matters); an amount with no kind is a toll, the usual one.
func buildEntryExpense(entry Entry, existing *Entry, kind, amount string) (*Entry, error) {
	cents, err := parseMoney(amount)
	if err != nil {
		return nil, err
	}
	if cents == 0 {
		if kind != "" {
			return nil, errors.New("the expense needs an amount (or set its kind to none)")
		}
		return nil, nil
	}
	var note string
	if existing != nil {
		note = deref(existing.Note)
	}
	e, err := buildExpense(existing, entry.SessionID, entry.ID, entry.OccurredAt, kind, amount, note)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// nextAction suggests what the driver logs next: a deliver after a pickup, otherwise a pickup.
func nextAction(entries []Entry) string {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Action == ActionExpense { // an entry's expense says nothing about what comes next
			continue
		}
		if entries[i].Action == ActionPickup {
			return ActionDelivery
		}
		break
	}
	return ActionPickup
}
