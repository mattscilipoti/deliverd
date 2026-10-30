package main

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const entryCols = `id::text, session_id::text, occurred_at, odometer::float8, action, vendor,
	latitude, longitude, address, pay_cents, expense_cents, note`

func scanEntry(row pgx.CollectableRow) (Entry, error) {
	var e Entry
	err := row.Scan(&e.ID, &e.SessionID, &e.OccurredAt, &e.Odometer, &e.Action, &e.Vendor,
		&e.Latitude, &e.Longitude, &e.Address, &e.PayCents, &e.ExpenseCents, &e.Note)
	return e, err
}

func (a *api) sessionEntries(ctx context.Context, sessionID string) ([]Entry, error) {
	rows, err := a.db.Query(ctx, `select `+entryCols+` from entries where session_id = $1 order by occurred_at, created_at`, sessionID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanEntry)
}

// entriesFor loads entries for several sessions in one query.
func (a *api) entriesFor(ctx context.Context, sessionIDs []string) (map[string][]Entry, error) {
	out := map[string][]Entry{}
	if len(sessionIDs) == 0 {
		return out, nil
	}
	rows, err := a.db.Query(ctx, `select `+entryCols+` from entries where session_id = any($1::uuid[]) order by occurred_at, created_at`, sessionIDs)
	if err != nil {
		return nil, err
	}
	entries, err := pgx.CollectRows(rows, scanEntry)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		out[e.SessionID] = append(out[e.SessionID], e)
	}
	return out, nil
}

func (a *api) createEntry(w http.ResponseWriter, r *http.Request) {
	var e Entry
	if !decode(w, r, &e) {
		return
	}
	if err := validateEntry(e); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Idempotent on id so a retried (queued) entry doesn't duplicate.
	_, err := a.db.Exec(r.Context(),
		`insert into entries (id, session_id, occurred_at, odometer, action, vendor, latitude, longitude, address, pay_cents, expense_cents, note)
		 values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) on conflict (id) do nothing`,
		e.ID, e.SessionID, e.OccurredAt, e.Odometer, e.Action, e.Vendor, e.Latitude, e.Longitude, e.Address, e.PayCents, e.ExpenseCents, e.Note)
	if writeEntryError(w, err) {
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

func (a *api) updateEntry(w http.ResponseWriter, r *http.Request) {
	var e Entry
	if !decode(w, r, &e) {
		return
	}
	e.ID = r.PathValue("id")
	if err := validateEntry(e); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	tag, err := a.db.Exec(r.Context(),
		`update entries set session_id=$2, occurred_at=$3, odometer=$4, action=$5, vendor=$6, latitude=$7, longitude=$8,
		 address=$9, pay_cents=$10, expense_cents=$11, note=$12 where id=$1`,
		e.ID, e.SessionID, e.OccurredAt, e.Odometer, e.Action, e.Vendor, e.Latitude, e.Longitude, e.Address, e.PayCents, e.ExpenseCents, e.Note)
	if writeEntryError(w, err) {
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "no such entry")
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (a *api) deleteEntry(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidRe.MatchString(id) {
		writeError(w, http.StatusBadRequest, "id must be a uuid")
		return
	}
	// Deleting a missing entry is fine: a retried delete should succeed.
	if _, err := a.db.Exec(r.Context(), `delete from entries where id = $1`, id); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeEntryError reports whether it wrote an error response.
func writeEntryError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		writeError(w, http.StatusBadRequest, "no such session")
		return true
	}
	serverError(w, err)
	return true
}
