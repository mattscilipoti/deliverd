// Tests for NewID and ValidateEntry, which follows the cases of the removed triplog/api (tag expo-app-last).

package core

import (
	"testing"
	"time"
)

func TestNewID(t *testing.T) {
	a, b := NewID(), NewID()
	if !uuidRe.MatchString(a) || a == b {
		t.Errorf("ids %q, %q", a, b)
	}
	if a[14] != '4' {
		t.Errorf("not version 4: %q", a)
	}
}

func TestValidateEntry(t *testing.T) {
	good := func() Entry {
		return Entry{ID: NewID(), SessionID: NewID(), OccurredAt: time.Now(), Action: ActionDelivery}
	}
	s := func(v string) *string { return &v }
	tests := []struct {
		name   string
		mutate func(*Entry)
		ok     bool
	}{
		{"valid", func(e *Entry) {}, true},
		{"bad id", func(e *Entry) { e.ID = "x" }, false},
		{"bad session id", func(e *Entry) { e.SessionID = "x" }, false},
		{"no time", func(e *Entry) { e.OccurredAt = time.Time{} }, false},
		{"bad action", func(e *Entry) { e.Action = "nap" }, false},
		{"bad carrier", func(e *Entry) { e.Carrier = s("uber") }, false},
		{"good carrier", func(e *Entry) { e.Carrier = s("roadie") }, true},
		{"cancel", func(e *Entry) { e.Action = ActionCancel }, true},
		{"cancel with reason", func(e *Entry) { e.Action, e.Reason = ActionCancel, s("no-show") }, true},
		{"cancel with other", func(e *Entry) { e.Action, e.Reason = ActionCancel, s("other") }, true},
		{"bad reason", func(e *Entry) { e.Action, e.Reason = ActionCancel, s("bored") }, false},
		{"reason on a deliver", func(e *Entry) { e.Reason = s("customer") }, false},
		{"any vendor", func(e *Entry) { e.Vendor = s("Chipotle") }, true},
		{"negative pay", func(e *Entry) { e.PayCents = -1 }, false},
		{"negative expense", func(e *Entry) { e.ExpenseCents = -1 }, false},
		{"negative odometer", func(e *Entry) { e.Odometer = f(-1) }, false},
		{"lat without lon", func(e *Entry) { e.Latitude = f(10) }, false},
		{"lat and lon", func(e *Entry) { e.Latitude, e.Longitude = f(10), f(20) }, true},
		{"lat out of range", func(e *Entry) { e.Latitude, e.Longitude = f(91), f(0) }, false},
		{"lon out of range", func(e *Entry) { e.Latitude, e.Longitude = f(0), f(181) }, false},
	}
	for _, tt := range tests {
		e := good()
		tt.mutate(&e)
		if err := ValidateEntry(e); (err == nil) != tt.ok {
			t.Errorf("%s: err = %v", tt.name, err)
		}
	}
}

func TestActionAbbrevIsShortAndUnique(t *testing.T) {
	for action, want := range map[string]string{
		ActionStagingZone: "S", ActionOffice: "O", ActionAccepted: "A", ActionPickup: "P", ActionDelivery: "D",
		ActionCancel: "X", ActionBreak: "B", ActionGas: "G", ActionHome: "H",
		ActionBusiness: "bus", ActionReturn: "ret", ActionExpense: "exp", "": "?",
	} {
		if got := (Entry{Action: action}).ActionAbbrev(); got != want {
			t.Errorf("%q = %q, want %q", action, got, want)
		}
	}
	seen := map[string]string{}
	for action, short := range actionAbbrevs {
		if other, ok := seen[short]; ok {
			t.Errorf("%q and %q are both %q", action, other, short)
		}
		seen[short] = action
	}
}
