package main

import (
	"errors"
	"fmt"
	"regexp"
	"time"
)

// Session is one stretch of work, from Start to End.
type Session struct {
	ID            string     `json:"id"`
	StartedAt     time.Time  `json:"started_at"`
	EndedAt       *time.Time `json:"ended_at"`
	StartOdometer *float64   `json:"start_odometer"`
	EndOdometer   *float64   `json:"end_odometer"`
}

// Entry is one logged event within a session.
type Entry struct {
	ID           string    `json:"id"`
	SessionID    string    `json:"session_id"`
	OccurredAt   time.Time `json:"occurred_at"`
	Odometer     *float64  `json:"odometer"`
	Action       string    `json:"action"`
	Vendor       *string   `json:"vendor"`
	Latitude     *float64  `json:"latitude"`
	Longitude    *float64  `json:"longitude"`
	Address      *string   `json:"address"`
	PayCents     int       `json:"pay_cents"`
	ExpenseCents int       `json:"expense_cents"`
	Note         *string   `json:"note"`
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

var (
	validActions = map[string]bool{ActionPickup: true, ActionDelivery: true, ActionBreak: true, ActionGas: true, ActionHome: true}
	validVendors = map[string]bool{"roadie": true, "doordash": true, "other": true}
)

func validateEntry(e Entry) error {
	switch {
	case !uuidRe.MatchString(e.ID):
		return errors.New("id must be a uuid")
	case !uuidRe.MatchString(e.SessionID):
		return errors.New("session_id must be a uuid")
	case e.OccurredAt.IsZero():
		return errors.New("occurred_at is required")
	case !validActions[e.Action]:
		return fmt.Errorf("action must be one of pickup, deliver, break, gas, home")
	case e.Vendor != nil && !validVendors[*e.Vendor]:
		return errors.New("vendor must be one of roadie, doordash, other")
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
