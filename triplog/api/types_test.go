package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const (
	id1 = "11111111-1111-1111-1111-111111111111"
	id2 = "22222222-2222-2222-2222-222222222222"
)

func validEntry() Entry {
	return Entry{ID: id1, SessionID: id2, OccurredAt: t0, Action: ActionPickup}
}

func TestValidateEntry(t *testing.T) {
	str := func(s string) *string { return &s }
	tests := []struct {
		name   string
		mutate func(*Entry)
		ok     bool
	}{
		{"valid", func(e *Entry) {}, true},
		{"valid with vendor and location", func(e *Entry) {
			e.Vendor = str("doordash")
			e.Latitude, e.Longitude = f(40.7), f(-74)
		}, true},
		{"bad id", func(e *Entry) { e.ID = "nope" }, false},
		{"bad session id", func(e *Entry) { e.SessionID = "" }, false},
		{"missing time", func(e *Entry) { e.OccurredAt = time.Time{} }, false},
		{"bad action", func(e *Entry) { e.Action = "nap" }, false},
		{"bad vendor", func(e *Entry) { e.Vendor = str("uber") }, false},
		{"negative pay", func(e *Entry) { e.PayCents = -1 }, false},
		{"negative expense", func(e *Entry) { e.ExpenseCents = -1 }, false},
		{"negative odometer", func(e *Entry) { e.Odometer = f(-5) }, false},
		{"latitude range", func(e *Entry) { e.Latitude, e.Longitude = f(91), f(0) }, false},
		{"longitude range", func(e *Entry) { e.Latitude, e.Longitude = f(0), f(181) }, false},
		{"lat without lon", func(e *Entry) { e.Latitude = f(10) }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := validEntry()
			tt.mutate(&e)
			if err := validateEntry(e); (err == nil) != tt.ok {
				t.Errorf("validateEntry err = %v, want ok=%v", err, tt.ok)
			}
		})
	}
}

func TestRequireToken(t *testing.T) {
	h := requireToken("secret", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	tests := []struct {
		name, path, auth string
		want             int
	}{
		{"no header", "/sessions", "", http.StatusUnauthorized},
		{"wrong token", "/sessions", "Bearer nope", http.StatusUnauthorized},
		{"right token", "/sessions", "Bearer secret", http.StatusOK},
		{"healthz needs no token", "/healthz", "", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", tt.path, nil)
			if tt.auth != "" {
				req.Header.Set("Authorization", tt.auth)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
		})
	}
}
