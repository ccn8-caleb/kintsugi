package server

// Personal access tokens (Settings → Access tokens): the VSCode extension and
// other tools call the API as their owner, with the owner's role.

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
)

const (
	defaultTokenDays = 90
	maxTokenDays     = 365
)

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := s.store.ListAPITokens(r.Context(), userFrom(r).ID)
	if err != nil {
		s.serverError(w, "list tokens", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens, "maxActive": db.MaxAPITokensPerUser})
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name          string `json:"name"`
		ExpiresInDays int    `json:"expiresInDays"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len([]rune(req.Name)) > 60 {
		writeError(w, http.StatusBadRequest, "give the token a name of 1–60 characters (e.g. 'VSCode on my laptop')")
		return
	}
	if req.ExpiresInDays == 0 {
		req.ExpiresInDays = defaultTokenDays
	}
	if req.ExpiresInDays < 1 || req.ExpiresInDays > maxTokenDays {
		writeError(w, http.StatusBadRequest, "tokens last 1–365 days")
		return
	}
	user := userFrom(r)
	t, raw, err := s.store.CreateAPIToken(r.Context(), user.ID, req.Name, time.Now().AddDate(0, 0, req.ExpiresInDays))
	if errors.Is(err, db.ErrTooManyTokens) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		s.serverError(w, "create token", err)
		return
	}
	s.recordAudit(r, user.Email, "token.create", t.Prefix, allEnvironments, map[string]any{"name": t.Name, "expiresAt": t.ExpiresAt})
	// The secret is returned once and never stored in the clear.
	writeJSON(w, http.StatusCreated, map[string]any{"token": t, "secret": raw})
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		writeError(w, http.StatusNotFound, "no such token")
		return
	}
	t, err := s.store.RevokeAPIToken(r.Context(), user.ID, id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such active token")
		return
	}
	if err != nil {
		s.serverError(w, "revoke token", err)
		return
	}
	s.recordAudit(r, user.Email, "token.revoke", t.Prefix, allEnvironments, map[string]any{"name": t.Name})
	writeJSON(w, http.StatusOK, t)
}
