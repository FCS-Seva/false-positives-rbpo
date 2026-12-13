package api

import (
	"database/sql"
	"errors"
	"net/http"
	"time"
)

const entryFields = "id,author_id,body,created_at"

type entryQueries struct {
	listSQL        string
	insertSQL      string
	specialistOnly bool
}

var messages = entryQueries{
	listSQL:   "SELECT " + entryFields + " FROM ticket_messages WHERE ticket_id=$1 ORDER BY id",
	insertSQL: "INSERT INTO ticket_messages(ticket_id,author_id,body) VALUES($1,$2,$3) RETURNING " + entryFields,
}

var notes = entryQueries{
	listSQL:        "SELECT " + entryFields + " FROM ticket_notes WHERE ticket_id=$1 ORDER BY id",
	insertSQL:      "INSERT INTO ticket_notes(ticket_id,author_id,body) VALUES($1,$2,$3) RETURNING " + entryFields,
	specialistOnly: true,
}

type ticketEntry struct {
	ID        int64     `json:"id"`
	AuthorID  int64     `json:"author_id"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

func scanEntry(row scanner) (ticketEntry, error) {
	var entry ticketEntry
	err := row.Scan(&entry.ID, &entry.AuthorID, &entry.Body, &entry.CreatedAt)
	return entry, err
}

func (s *server) readableTicketID(w http.ResponseWriter, r *http.Request, user identity) (int64, bool) {
	id, ok := ticketID(w, r)
	if !ok {
		return 0, false
	}
	var allowed bool
	err := s.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM tickets WHERE "+visible+" AND id=$3)", user.ID, user.Role, id).Scan(&allowed)
	if err != nil {
		failure(w, 503, "database unavailable")
		return 0, false
	}
	if !allowed {
		failure(w, 404, "ticket not found")
		return 0, false
	}
	return id, true
}

func (s *server) listEntries(queries entryQueries) authenticated {
	return func(w http.ResponseWriter, r *http.Request, user identity, _ [32]byte) {
		if queries.specialistOnly && user.Role != "specialist" {
			failure(w, 403, "specialist role required")
			return
		}
		id, ok := s.readableTicketID(w, r, user)
		if !ok {
			return
		}
		rows, err := s.db.QueryContext(r.Context(), queries.listSQL, id)
		if err != nil {
			failure(w, 503, "database unavailable")
			return
		}
		defer rows.Close()
		out := make([]ticketEntry, 0)
		for rows.Next() {
			entry, err := scanEntry(rows)
			if err != nil {
				failure(w, 503, "database unavailable")
				return
			}
			out = append(out, entry)
		}
		if rows.Err() != nil {
			failure(w, 503, "database unavailable")
			return
		}
		respond(w, 200, out)
	}
}

func (s *server) createEntry(queries entryQueries) authenticated {
	return func(w http.ResponseWriter, r *http.Request, user identity, _ [32]byte) {
		if queries.specialistOnly && user.Role != "specialist" {
			failure(w, 403, "specialist role required")
			return
		}
		id, ok := ticketID(w, r)
		if !ok {
			return
		}
		var in struct {
			Body string `json:"body"`
		}
		if !decode(w, r, &in) {
			return
		}
		if !validText(in.Body, 4000) {
			failure(w, 400, "invalid body")
			return
		}
		ctx := r.Context()
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			failure(w, 503, "database unavailable")
			return
		}
		defer tx.Rollback()

		// Hold the same row lock required for a state change until the entry commits.
		var status string
		err = tx.QueryRowContext(ctx, "SELECT status FROM tickets WHERE "+visible+" AND id=$3 FOR UPDATE", user.ID, user.Role, id).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			failure(w, 404, "ticket not found")
			return
		}
		if err != nil {
			failure(w, 503, "database unavailable")
			return
		}
		if status != "in_progress" && !(status == "new" && user.Role == "requester") {
			failure(w, 409, "ticket does not accept entries in this state")
			return
		}
		entry, err := scanEntry(tx.QueryRowContext(ctx, queries.insertSQL, id, user.ID, in.Body))
		if err != nil {
			failure(w, 503, "database unavailable")
			return
		}
		if err := tx.Commit(); err != nil {
			failure(w, 503, "database unavailable")
			return
		}
		respond(w, 201, entry)
	}
}
