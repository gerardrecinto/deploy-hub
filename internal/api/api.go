// Package api is the HTTP front door: start a rollout, read its status, approve it.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gerardrecinto/deploy-hub/rollout"
)

var ErrNotFound = errors.New("rollout not found")
var ErrExists = errors.New("rollout already running")

// Engine is what the API needs from Temporal.
type Engine interface {
	Start(ctx context.Context, rel rollout.Release) (id string, err error)
	Status(ctx context.Context, id string) (rollout.Status, error)
	Approve(ctx context.Context, id string, a rollout.Approval) error
}

type Server struct {
	Engine Engine
	Token  string // required on POST; empty means POST is refused
	// AllowOrigin is the one web origin allowed to call the API from a browser
	// (for the live view). Empty means no CORS headers are sent.
	AllowOrigin string
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("POST /rollouts", s.auth(s.start))
	mux.HandleFunc("GET /rollouts/{id}", s.status)
	mux.HandleFunc("POST /rollouts/{id}/approve", s.auth(s.approve))
	return s.cors(mux)
}

func (s *Server) cors(next http.Handler) http.Handler {
	if s.AllowOrigin == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") == s.AllowOrigin {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", s.AllowOrigin)
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			h.Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if s.Token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) != 1 {
			writeErr(w, http.StatusUnauthorized, "missing or wrong bearer token")
			return
		}
		next(w, r)
	}
}

func (s *Server) start(w http.ResponseWriter, r *http.Request) {
	var rel rollout.Release
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&rel); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	if rel.Service == "" || rel.Image == "" || rel.Tag == "" {
		writeErr(w, http.StatusBadRequest, "service, image and tag are required")
		return
	}
	id, err := s.Engine.Start(r.Context(), rel)
	switch {
	case errors.Is(err, ErrExists):
		writeErr(w, http.StatusConflict, "a rollout of "+rel.Service+" "+rel.Tag+" is already running")
	case err != nil:
		writeErr(w, http.StatusBadGateway, err.Error())
	default:
		writeJSON(w, http.StatusAccepted, map[string]string{"id": id})
	}
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	st, err := s.Engine.Status(r.Context(), r.PathValue("id"))
	switch {
	case errors.Is(err, ErrNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case err != nil:
		writeErr(w, http.StatusBadGateway, err.Error())
	default:
		writeJSON(w, http.StatusOK, st)
	}
}

func (s *Server) approve(w http.ResponseWriter, r *http.Request) {
	var a rollout.Approval
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&a); err != nil || a.By == "" {
		writeErr(w, http.StatusBadRequest, `body must be {"approve": true|false, "by": "name"}`)
		return
	}
	switch err := s.Engine.Approve(r.Context(), r.PathValue("id"), a); {
	case errors.Is(err, ErrNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case err != nil:
		writeErr(w, http.StatusBadGateway, err.Error())
	default:
		writeJSON(w, http.StatusAccepted, map[string]string{"id": r.PathValue("id")})
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
