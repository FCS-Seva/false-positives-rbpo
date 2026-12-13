package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

type server struct {
	db         *sql.DB
	hashSlots  chan struct{}
	signingKey []byte
}

func New(db *sql.DB, signingKey []byte) (http.Handler, error) {
	if len(signingKey) != 32 {
		return nil, errors.New("JWT signing key must contain 32 bytes")
	}
	s := &server{db: db, hashSlots: make(chan struct{}, 4), signingKey: bytes.Clone(signingKey)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /ready", s.ready)
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("POST /logout", s.auth(s.logout))
	mux.HandleFunc("GET /me", s.auth(s.me))
	mux.HandleFunc("POST /tickets", s.auth(s.createTicket))
	mux.HandleFunc("GET /tickets", s.auth(s.listTickets))
	mux.HandleFunc("GET /tickets/{id}", s.auth(s.readTicket))
	mux.HandleFunc("GET /queue", s.auth(s.queue))
	mux.HandleFunc("POST /tickets/{id}/claim", s.auth(s.claimTicket))
	mux.HandleFunc("POST /tickets/{id}/close", s.auth(s.closeTicket))
	mux.HandleFunc("POST /tickets/{id}/reopen", s.auth(s.reopenTicket))
	mux.HandleFunc("GET /tickets/{id}/history", s.auth(s.ticketHistory))
	mux.HandleFunc("GET /tickets/{id}/messages", s.auth(s.listEntries(messages)))
	mux.HandleFunc("POST /tickets/{id}/messages", s.auth(s.createEntry(messages)))
	mux.HandleFunc("GET /tickets/{id}/notes", s.auth(s.listEntries(notes)))
	mux.HandleFunc("POST /tickets/{id}/notes", s.auth(s.createEntry(notes)))
	return mux, nil
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func failure(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}

func (s *server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if s.db == nil || s.db.PingContext(ctx) != nil {
		failure(w, 503, "database unavailable")
		return
	}
	respond(w, 200, map[string]string{"status": "ready"})
}
