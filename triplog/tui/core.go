// The TUI's view of triplog/core: the records, the store, the rate math and validation live there and are
// shared with the other triplog programs. These aliases keep the TUI's own code reading as before.

package main

import (
	"time"

	"triplog/core"
)

type (
	Session     = core.Session
	Entry       = core.Entry
	Store       = core.Store
	SQLiteStore = core.SQLiteStore
	Summary     = core.Summary
	Gig         = core.Gig
	GigResult   = core.GigResult
)

// Entry actions.
const (
	ActionPickup   = core.ActionPickup
	ActionDelivery = core.ActionDelivery
	ActionBreak    = core.ActionBreak
	ActionGas      = core.ActionGas
	ActionHome     = core.ActionHome
	ActionCancel   = core.ActionCancel
	ActionReturn   = core.ActionReturn
	ActionAccepted = core.ActionAccepted
	ActionExpense  = core.ActionExpense
)

var (
	actions  = core.Actions
	carriers = core.Carriers
	reasons  = core.Reasons
	kinds    = core.ExpenseKinds
	// entryExpenseKinds are the expenses an entry can cause (gas is its own action and is never reimbursed).
	entryExpenseKinds = []string{"toll", "parking", "other"}
)

func NewID() string                                { return core.NewID() }
func validateEntry(e Entry) error                  { return core.ValidateEntry(e) }
func OpenSQLite(path string) (*SQLiteStore, error) { return core.OpenSQLite(path) }
func summarize(s Session, entries []Entry, now time.Time) Summary {
	return core.Summarize(s, entries, now)
}
