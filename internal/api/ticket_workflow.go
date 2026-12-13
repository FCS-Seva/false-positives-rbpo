package api

import (
	"database/sql"
	"errors"
	"net/http"
	"time"
)

const freeTicket = "status='new' AND assignee_id IS NULL"

const (
	claimSQL  = "UPDATE tickets SET assignee_id=$1,status='in_progress',version=version+1 WHERE id=$2 AND version=$3 AND " + freeTicket + " RETURNING " + fields
	closeSQL  = "UPDATE tickets SET status='closed',version=version+1 WHERE assignee_id=$1 AND id=$2 AND version=$3 AND status='in_progress' RETURNING " + fields
	reopenSQL = "UPDATE tickets SET status='in_progress',version=version+1 WHERE author_id=$1 AND id=$2 AND version=$3 AND status='closed' RETURNING " + fields
)

func (s *server) queue(w http.ResponseWriter, r *http.Request, user identity, _ [32]byte) {
	if user.Role != "specialist" {
		failure(w, 403, "specialist role required")
		return
	}
	rows, err := s.db.QueryContext(r.Context(), "SELECT id,created_at FROM tickets WHERE "+freeTicket+" ORDER BY id DESC")
	if err != nil {
		failure(w, 503, "database unavailable")
		return
	}
	defer rows.Close()
	type queueItem struct {
		ID        int64     `json:"id"`
		CreatedAt time.Time `json:"created_at"`
	}
	out := make([]queueItem, 0)
	for rows.Next() {
		var item queueItem
		if err := rows.Scan(&item.ID, &item.CreatedAt); err != nil {
			failure(w, 503, "database unavailable")
			return
		}
		out = append(out, item)
	}
	if rows.Err() != nil {
		failure(w, 503, "database unavailable")
		return
	}
	respond(w, 200, out)
}

func (s *server) claimTicket(w http.ResponseWriter, r *http.Request, user identity, _ [32]byte) {
	if user.Role != "specialist" {
		failure(w, 403, "specialist role required")
		return
	}
	var in struct {
		ExpectedVersion int64 `json:"expected_version"`
	}
	if decode(w, r, &in) {
		s.transition(w, r, user, in.ExpectedVersion, "", "claimed", claimSQL)
	}
}

func (s *server) closeTicket(w http.ResponseWriter, r *http.Request, user identity, _ [32]byte) {
	if user.Role != "specialist" {
		failure(w, 403, "specialist role required")
		return
	}
	var in struct {
		ExpectedVersion int64  `json:"expected_version"`
		Resolution      string `json:"resolution"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !validText(in.Resolution, 4000) {
		failure(w, 400, "invalid resolution")
		return
	}
	s.transition(w, r, user, in.ExpectedVersion, in.Resolution, "closed", closeSQL)
}

func (s *server) reopenTicket(w http.ResponseWriter, r *http.Request, user identity, _ [32]byte) {
	if user.Role != "requester" {
		failure(w, 403, "requester role required")
		return
	}
	var in struct {
		ExpectedVersion int64  `json:"expected_version"`
		Reason          string `json:"reason"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !validText(in.Reason, 4000) {
		failure(w, 400, "invalid reason")
		return
	}
	s.transition(w, r, user, in.ExpectedVersion, in.Reason, "reopened", reopenSQL)
}

func (s *server) transition(w http.ResponseWriter, r *http.Request, user identity, version int64, detail, action, update string) {
	id, ok := ticketID(w, r)
	if !ok {
		return
	}
	if version <= 0 {
		failure(w, 400, "invalid expected version")
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		failure(w, 503, "database unavailable")
		return
	}
	defer tx.Rollback()

	t, err := scanTicket(tx.QueryRowContext(ctx, update, user.ID, id, version))
	if errors.Is(err, sql.ErrNoRows) {
		if action == "claimed" {
			// A failed claim reveals no distinction between absent and assigned tickets.
			failure(w, 409, "ticket unavailable for claim")
			return
		}
		transitionConflict(w, r, tx, user, id)
		return
	}
	if err != nil {
		failure(w, 503, "database unavailable")
		return
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO ticket_history(ticket_id,actor_id,action,version,detail) VALUES($1,$2,$3,$4,$5)", id, user.ID, action, t.Version, detail); err != nil {
		failure(w, 503, "database unavailable")
		return
	}
	if err := tx.Commit(); err != nil {
		failure(w, 503, "database unavailable")
		return
	}
	respond(w, 200, t)
}

func transitionConflict(w http.ResponseWriter, r *http.Request, tx *sql.Tx, user identity, id int64) {
	var allowed bool
	err := tx.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM tickets WHERE "+visible+" AND id=$3)", user.ID, user.Role, id).Scan(&allowed)
	if err != nil {
		failure(w, 503, "database unavailable")
		return
	}
	if !allowed {
		failure(w, 404, "ticket not found")
		return
	}
	failure(w, 409, "ticket state or version conflict")
}

func (s *server) ticketHistory(w http.ResponseWriter, r *http.Request, user identity, _ [32]byte) {
	id, ok := s.readableTicketID(w, r, user)
	if !ok {
		return
	}
	rows, err := s.db.QueryContext(r.Context(), "SELECT id,actor_id,action,version,detail,created_at FROM ticket_history WHERE ticket_id=$1 ORDER BY version", id)
	if err != nil {
		failure(w, 503, "database unavailable")
		return
	}
	defer rows.Close()
	type event struct {
		ID        int64     `json:"id"`
		ActorID   int64     `json:"actor_id"`
		Action    string    `json:"action"`
		Version   int64     `json:"version"`
		Detail    string    `json:"detail"`
		CreatedAt time.Time `json:"created_at"`
	}
	out := make([]event, 0)
	for rows.Next() {
		var e event
		if err := rows.Scan(&e.ID, &e.ActorID, &e.Action, &e.Version, &e.Detail, &e.CreatedAt); err != nil {
			failure(w, 503, "database unavailable")
			return
		}
		out = append(out, e)
	}
	if rows.Err() != nil {
		failure(w, 503, "database unavailable")
		return
	}
	respond(w, 200, out)
}
