package main

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const sessionCols = `id::text, started_at, ended_at, start_odometer::float8, end_odometer::float8`

func scanSession(row pgx.Row) (Session, error) {
	var s Session
	err := row.Scan(&s.ID, &s.StartedAt, &s.EndedAt, &s.StartOdometer, &s.EndOdometer)
	return s, err
}

// sessionWithSummary is the shape returned by the session endpoints.
type sessionWithSummary struct {
	Session Session `json:"session"`
	Summary Summary `json:"summary"`
}

func (a *api) startSession(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID            string     `json:"id"`
		StartedAt     *time.Time `json:"started_at"`
		StartOdometer *float64   `json:"start_odometer"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !uuidRe.MatchString(in.ID) {
		writeError(w, http.StatusBadRequest, "id must be a uuid")
		return
	}
	started := time.Now().UTC()
	if in.StartedAt != nil {
		started = *in.StartedAt
	}
	// Idempotent on id so a retried (queued) start doesn't fail.
	row := a.db.QueryRow(r.Context(),
		`insert into sessions (id, started_at, start_odometer) values ($1, $2, $3)
		 on conflict (id) do nothing returning `+sessionCols,
		in.ID, started, in.StartOdometer)
	s, err := scanSession(row)
	if errors.Is(err, pgx.ErrNoRows) {
		s, err = scanSession(a.db.QueryRow(r.Context(), `select `+sessionCols+` from sessions where id = $1`, in.ID))
	}
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		writeError(w, http.StatusConflict, "a session is already open")
	case err != nil:
		serverError(w, err)
	default:
		writeJSON(w, http.StatusCreated, s)
	}
}

func (a *api) endSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		EndedAt     *time.Time `json:"ended_at"`
		EndOdometer *float64   `json:"end_odometer"`
	}
	if !decode(w, r, &in) {
		return
	}
	ended := time.Now().UTC()
	if in.EndedAt != nil {
		ended = *in.EndedAt
	}
	s, err := scanSession(a.db.QueryRow(r.Context(),
		`update sessions set ended_at = $2, end_odometer = $3
		 where id = $1 and ended_at is null returning `+sessionCols,
		id, ended, in.EndOdometer))
	if errors.Is(err, pgx.ErrNoRows) {
		// Already ended (retry) or missing.
		s, err = scanSession(a.db.QueryRow(r.Context(), `select `+sessionCols+` from sessions where id = $1`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "no such session")
			return
		}
	}
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "23514":
		writeError(w, http.StatusBadRequest, "ended_at is before started_at")
	case err != nil:
		serverError(w, err)
	default:
		writeJSON(w, http.StatusOK, s)
	}
}

func (a *api) currentSession(w http.ResponseWriter, r *http.Request) {
	s, err := scanSession(a.db.QueryRow(r.Context(), `select `+sessionCols+` from sessions where ended_at is null`))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "no open session")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	entries, err := a.sessionEntries(r.Context(), s.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sessionWithSummary{s, summarize(s, entries, time.Now())})
}

func (a *api) listSessions(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			writeError(w, http.StatusBadRequest, "limit must be 1-100")
			return
		}
		limit = n
	}
	rows, err := a.db.Query(r.Context(), `select `+sessionCols+` from sessions order by started_at desc limit $1`, limit)
	if err != nil {
		serverError(w, err)
		return
	}
	sessions, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Session, error) { return scanSession(row) })
	if err != nil {
		serverError(w, err)
		return
	}
	ids := make([]string, len(sessions))
	for i, s := range sessions {
		ids[i] = s.ID
	}
	bySession, err := a.entriesFor(r.Context(), ids)
	if err != nil {
		serverError(w, err)
		return
	}
	now := time.Now()
	out := make([]sessionWithSummary, len(sessions))
	for i, s := range sessions {
		out[i] = sessionWithSummary{s, summarize(s, bySession[s.ID], now)}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) sessionSummary(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidRe.MatchString(id) {
		writeError(w, http.StatusBadRequest, "id must be a uuid")
		return
	}
	s, err := scanSession(a.db.QueryRow(r.Context(), `select `+sessionCols+` from sessions where id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "no such session")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	entries, err := a.sessionEntries(r.Context(), id)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summarize(s, entries, time.Now()))
}

func (a *api) listSessionEntries(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidRe.MatchString(id) {
		writeError(w, http.StatusBadRequest, "id must be a uuid")
		return
	}
	entries, err := a.sessionEntries(r.Context(), id)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entries)
}
