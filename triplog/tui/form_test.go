// Tests for buildEntry and nextAction.

package main

import "testing"

func TestBuildEntry(t *testing.T) {
	sid := NewID()
	tests := []struct {
		name    string
		v       formValues
		ok      bool
		pay     int
		expense int
	}{
		{"deliver takes pay", formValues{Action: ActionDelivery, Pay: "12.50", Expense: "9"}, true, 1250, 0},
		{"gas takes expense", formValues{Action: ActionGas, Pay: "5", Expense: "20"}, true, 0, 2000},
		{"pickup keeps pay", formValues{Action: ActionPickup, Pay: "5", Expense: "5"}, true, 500, 0},
		{"break ignores money", formValues{Action: ActionBreak, Pay: "5", Expense: "5"}, true, 0, 0},
		{"bad pay", formValues{Action: ActionDelivery, Pay: "x"}, false, 0, 0},
		{"bad odometer", formValues{Action: ActionPickup, Odometer: "-4"}, false, 0, 0},
		{"bad action", formValues{Action: "nap"}, false, 0, 0},
		{"bad carrier", formValues{Action: ActionPickup, Carrier: "uber"}, false, 0, 0},
	}
	for _, tt := range tests {
		e, err := buildEntry(NewID(), sid, t0, tt.v)
		if (err == nil) != tt.ok {
			t.Errorf("%s: err = %v", tt.name, err)
			continue
		}
		if tt.ok && (e.PayCents != tt.pay || e.ExpenseCents != tt.expense || e.SessionID != sid) {
			t.Errorf("%s: %+v", tt.name, e)
		}
	}
}

func TestBuildEntryOptionalFields(t *testing.T) {
	e, err := buildEntry(NewID(), NewID(), t0, formValues{Action: ActionPickup, Carrier: "roadie", Vendor: " Chipotle ", Odometer: "1,000.5", Note: "  back door "})
	if err != nil {
		t.Fatal(err)
	}
	if *e.Carrier != "roadie" || *e.Vendor != "Chipotle" || *e.Odometer != 1000.5 || *e.Note != "back door" {
		t.Errorf("%+v", e)
	}
	e, _ = buildEntry(NewID(), NewID(), t0, formValues{Action: ActionPickup})
	if e.Carrier != nil || e.Vendor != nil || e.Odometer != nil || e.Note != nil {
		t.Errorf("empty fields should be nil: %+v", e)
	}
}

func TestNextAction(t *testing.T) {
	if got := nextAction(nil); got != ActionPickup {
		t.Errorf("empty = %s", got)
	}
	if got := nextAction([]Entry{{Action: ActionPickup}}); got != ActionDelivery {
		t.Errorf("after pickup = %s", got)
	}
	if got := nextAction([]Entry{{Action: ActionPickup}, {Action: ActionDelivery}}); got != ActionPickup {
		t.Errorf("after deliver = %s", got)
	}
}

func TestBuildEntryCancel(t *testing.T) {
	e, err := buildEntry(NewID(), NewID(), t0, formValues{Action: ActionCancel, Reason: "no-show", Pay: "3", Expense: "9", Note: "waited 10 min"})
	if err != nil {
		t.Fatal(err)
	}
	if *e.Reason != "no-show" || e.PayCents != 300 || e.ExpenseCents != 0 || *e.Note != "waited 10 min" {
		t.Errorf("%+v", e)
	}
	e, err = buildEntry(NewID(), NewID(), t0, formValues{Action: ActionCancel})
	if err != nil || e.Reason != nil {
		t.Errorf("a reason is optional: %+v, %v", e, err)
	}
	e, err = buildEntry(NewID(), NewID(), t0, formValues{Action: ActionDelivery, Reason: "customer"})
	if err != nil || e.Reason != nil {
		t.Errorf("reason should be dropped off a cancel: %+v, %v", e, err)
	}
	if _, err := buildEntry(NewID(), NewID(), t0, formValues{Action: ActionCancel, Reason: "bored"}); err == nil {
		t.Error("unknown reason accepted")
	}
}
