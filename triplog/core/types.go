// Types: the Session and Entry records (the contract shared with triplog/api and mobile, where the
// carrier is still called vendor), their action and carrier values, id generation and entry validation.

package core

import (
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"time"
)

// Entry actions.
const (
	ActionPickup  = "pickup"
	ActionDeliver = "deliver"
	ActionBreak   = "break"
	ActionGas     = "gas"
	ActionHome    = "home"
	ActionCancel  = "cancel" // a delivery that was canceled; Reason says why
	ActionOffer   = "offer"  // an accepted offer: business starts here. Usually only a time, no odometer reading: analysis estimates it
	ActionReturn  = "return" // driving an item back to the store, usually the pickup location; the note says what
	// ActionExpense is a toll, parking or other expense caused by an entry (a pickup, delivery or cancel): EntryID names
	// that entry, so the expense can be reimbursed with it. It is not an action the driver picks, so it is not in
	// Actions. Gas is separate: its own action, and not reimbursed.
	ActionExpense = "expense"
)

var (
	Actions  = []string{ActionPickup, ActionDeliver, ActionBreak, ActionGas, ActionHome, ActionCancel, ActionReturn, ActionOffer}
	Carriers = []string{"roadie", "doordash", "other"} // the delivery company
	// reasons a delivery is canceled. "other" means say why in the note.
	Reasons = []string{"customer", "no-show", "unavailable", "closed", "address", "other"}
	// gapKinds say what the stretch before an entry was. Only gapOff is left out of the rates.
	GapKinds = []string{"worked", "waiting", "relocating", "delay", GapOff, GapUnknown}
	// expenseKinds say what an entry's expense was for.
	ExpenseKinds = []string{"gas", "toll", "parking", "other"} // most likely first
	// sources say where an entry came from; an entry logged live has none.
	Sources = []string{"scan"}
)

// GapOff is the gap kind for time that was not worked. GapUnknown says the use of the stretch is unknown and
// needs attention in analysis; it counts as worked time until decided, like no kind at all.
const (
	GapOff     = "off"
	GapUnknown = "unknown"
)

// Session is one stretch of work, from StartedAt to EndedAt (nil while open).
type Session struct {
	ID            string
	StartedAt     time.Time
	EndedAt       *time.Time
	StartOdometer *float64
	EndOdometer   *float64
	// Carrier is the session's default delivery company (nearly every session has one). An entry's own
	// carrier overrides it, for the rare stretch of work for two at once. nil: not chosen.
	Carrier *string
	// Tax is what was verified for tax from a scanned log (nil: nothing). It is one record, stored whole.
	Tax *SessionTax
}

// Categories are what an entry or session can be for tax. This is a record of what was decided, not tax advice.
var Categories = []string{"commute", "business", "personal", CategoryUnknown}

// CategoryUnknown is the category of an entry whose use is unknown: analysis must look at it.
const CategoryUnknown = "unknown"

// CategoryBusiness is the category of travel for the work itself.
const CategoryBusiness = "business"

// Places a work day can start or end at.
var TaxPlaces = []string{"home", "work area"}

// Reading is a time and an odometer reading taken off the log; either may be missing.
type Reading struct {
	Time     *time.Time `json:"time,omitempty"`
	Odometer *float64   `json:"odometer,omitempty"`
}

// SessionTax is the tax record of one day's log: where the dash started and ended, the drives outside the
// log, how each drive was categorised and when a person verified it. Categories is keyed by the drive:
// "to_work" (home to the first job), "to_home" (the last job to home) and "gap:<entry id>" (a relocation
// or stretch not worked, ending at that entry). Drives that were not categorised are left out: they wait
// for later analysis.
type SessionTax struct {
	StartPlace       string            `json:"start_place,omitempty"` // home or work area
	EndPlace         string            `json:"end_place,omitempty"`
	LeftHome         *Reading          `json:"left_home,omitempty"`  // when the dash started at the work area: leaving home
	HomeAgain        *Reading          `json:"home_again,omitempty"` // when it ended at the work area: getting home
	LeftHomeUnknown  bool              `json:"left_home_unknown,omitempty"`
	HomeAgainUnknown bool              `json:"home_again_unknown,omitempty"`
	Categories       map[string]string `json:"categories,omitempty"`
	VerifiedAt       *time.Time        `json:"verified_at,omitempty"`
}

// Validate checks the places and categories.
func (t SessionTax) Validate() error {
	if t.StartPlace != "" && !contains(TaxPlaces, t.StartPlace) || t.EndPlace != "" && !contains(TaxPlaces, t.EndPlace) {
		return errors.New("tax place must be home or work area")
	}
	for k, c := range t.Categories {
		if !contains(Categories, c) {
			return fmt.Errorf("tax category of %s must be commute, business, personal or unknown", k)
		}
	}
	return nil
}

// Entry is one logged event within a session. Money is integer cents, never negative.
type Entry struct {
	ID           string
	SessionID    string
	OccurredAt   time.Time
	Odometer     *float64
	Action       string
	Carrier      *string // the delivery company: roadie, doordash or other
	Vendor       *string // the store or place, free text (api and mobile have no such field yet)
	Latitude     *float64
	Longitude    *float64
	Address      *string
	PayCents     int
	ExpenseCents int
	Reason       *string // why a cancel was canceled (optional); only on a cancel
	Note         *string

	// Optional, additive fields (none changes the meaning of the rest; all are nil on an entry logged live
	// unless noted).
	EndedAt        *time.Time // when the entry stopped, for one that lasted (a long pickup, a break); nil: it ends at the next entry
	GapKind        *string    // what the stretch since the previous entry was: worked, waiting, relocating or delay (all worked time), or off (not worked: left out of the rates); nil: undecided
	ExpenseKind    *string    // what ExpenseCents was for: gas or toll
	FollowUp       *string    // why the entry needs a later look (such as a toll to assign to a delivery), free text
	Source         *string    // where the entry came from: "scan" for one imported from a handwritten log
	SourceRef      *string    // which scan row, such as 20261102_log#r7
	ReadConfidence *int       // 0-100: how sure the reading of a scanned row was
	EntryID        *string    // on an expense entry: the pickup, delivery or cancel that caused it

	// Paying back ExpenseCents (almost every expense is reimbursed). Once ReimbursedAt is set, the
	// ReimbursedCents no longer count against net pay.
	NotReimbursable bool       // this expense will not be paid back: it stays against net pay and leaves the to-process list
	RequestedAt     *time.Time // when reimbursement was asked for
	ReimbursedAt    *time.Time // when it was received
	ReimbursedCents int        // how much was received (0 until ReimbursedAt is set; at most ExpenseCents)
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// NewID returns a random (version 4) UUID. Clients generate ids so creates are idempotent.
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // the OS random source failing is not recoverable
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// ValidateEntry mirrors validateEntry in triplog/api/types.go.
func ValidateEntry(e Entry) error {
	switch {
	case !uuidRe.MatchString(e.ID):
		return errors.New("id must be a uuid")
	case !uuidRe.MatchString(e.SessionID):
		return errors.New("session_id must be a uuid")
	case e.OccurredAt.IsZero():
		return errors.New("occurred_at is required")
	case !contains(Actions, e.Action) && e.Action != ActionExpense:
		return errors.New("action must be one of pickup, deliver, break, gas, home, cancel")
	case e.Carrier != nil && !contains(Carriers, *e.Carrier):
		return errors.New("carrier must be one of roadie, doordash, other")
	case e.Reason != nil && e.Action != ActionCancel:
		return errors.New("reason is only for a cancel")
	case e.Reason != nil && !contains(Reasons, *e.Reason):
		return errors.New("reason must be one of customer, no-show, unavailable, closed, address, other")
	case e.GapKind != nil && !contains(GapKinds, *e.GapKind):
		return errors.New("gap_kind must be one of worked, waiting, relocating, delay, off, unknown")
	case e.ExpenseKind != nil && !contains(ExpenseKinds, *e.ExpenseKind):
		return errors.New("expense_kind must be one of gas, toll, parking, other")
	case e.Source != nil && !contains(Sources, *e.Source):
		return errors.New("source must be scan")
	case e.ReadConfidence != nil && (*e.ReadConfidence < 0 || *e.ReadConfidence > 100):
		return errors.New("read_confidence must be 0 to 100")
	case e.EndedAt != nil && e.EndedAt.Before(e.OccurredAt):
		return errors.New("ended_at must not be before occurred_at")
	case e.ReimbursedCents < 0 || e.ReimbursedCents > e.ExpenseCents:
		return errors.New("reimbursed_cents must be between 0 and the expense")
	case e.ReimbursedAt == nil && e.ReimbursedCents != 0:
		return errors.New("reimbursed_cents needs reimbursed_at")
	case e.ReimbursedAt != nil && e.NotReimbursable:
		return errors.New("an expense that was reimbursed is reimbursable")
	case e.RequestedAt != nil && e.ReimbursedAt != nil && e.RequestedAt.After(*e.ReimbursedAt):
		return errors.New("reimbursement requested after it was received")
	case e.ExpenseCents == 0 && (e.NotReimbursable || e.RequestedAt != nil || e.ReimbursedAt != nil):
		return errors.New("only an expense can be reimbursed")
	case e.Action == ActionExpense && e.ExpenseCents <= 0:
		return errors.New("an expense entry needs an amount")
	case e.EntryID != nil && e.Action != ActionExpense:
		return errors.New("only an expense entry belongs to an entry")
	case e.EntryID != nil && !uuidRe.MatchString(*e.EntryID):
		return errors.New("entry_id must be a uuid")
	case e.PayCents < 0 || e.ExpenseCents < 0:
		return errors.New("pay_cents and expense_cents must not be negative")
	case e.Odometer != nil && *e.Odometer < 0:
		return errors.New("odometer must not be negative")
	case e.Latitude != nil && (*e.Latitude < -90 || *e.Latitude > 90):
		return errors.New("latitude out of range")
	case e.Longitude != nil && (*e.Longitude < -180 || *e.Longitude > 180):
		return errors.New("longitude out of range")
	case (e.Latitude == nil) != (e.Longitude == nil):
		return errors.New("latitude and longitude must be given together")
	}
	return nil
}
