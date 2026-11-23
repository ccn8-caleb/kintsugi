package server

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
)

type ctxKey struct{}

// userFrom returns the authenticated user set by requireSession.
func userFrom(r *http.Request) *db.User {
	u, _ := r.Context().Value(ctxKey{}).(*db.User)
	return u
}

// sessionUser returns the user for the request's session cookie, or nil.
func (s *Server) sessionUser(r *http.Request) *db.User {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil
	}
	user, err := s.store.GetSessionUser(r.Context(), c.Value)
	if err != nil {
		s.logger.Error("session lookup failed", "error", err)
		return nil
	}
	return user
}

// requireSession rejects requests without a valid, 2FA-verified session.
func (s *Server) requireSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := s.sessionUser(r)
		if user == nil {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, user)))
	}
}

// requireCLIToken checks the Authorization: Bearer token used by kintsugi-audit.
func (s *Server) requireCLIToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.CLIToken)) != 1 {
			writeError(w, http.StatusUnauthorized, "invalid CLI bearer token")
			return
		}
		next(w, r)
	}
}
