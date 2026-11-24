package server

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
)

// Roles, lowest to highest privilege. Each role can do everything the roles below it can.
const (
	roleViewer   = "viewer"   // read-only dashboards
	roleOperator = "operator" // + run audits, rotate secrets
	roleAdmin    = "admin"    // + manage users
)

var roleRank = map[string]int{roleViewer: 1, roleOperator: 2, roleAdmin: 3}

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
	user, err := s.store.GetSessionUser(r.Context(), c.Value, s.cfg.SessionIdleTimeout)
	if err != nil {
		s.logger.Error("session lookup failed", "error", err)
		return nil
	}
	return user
}

// requireSession rejects requests without a valid, 2FA-verified session, or a
// personal access token (Authorization: Bearer kpat_…) when there is no
// session cookie.
func (s *Server) requireSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := s.sessionUser(r)
		if user == nil {
			if raw := bearerToken(r); strings.HasPrefix(raw, db.APITokenPrefix) {
				ip := s.clientIP(r)
				if wait := s.genTokens.retryAfter(ip); wait > 0 {
					writeTooManyAttempts(w, wait)
					return
				}
				tokenUser, err := s.store.GetTokenUser(r.Context(), raw)
				if err != nil {
					s.serverError(w, "token lookup", err)
					return
				}
				if tokenUser == nil {
					s.genTokens.fail(ip)
					writeError(w, http.StatusUnauthorized, "this access token is invalid, expired or revoked")
					return
				}
				user = tokenUser
			}
		}
		if user == nil {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, user)))
	}
}

// sessionOnly refuses personal access tokens: managing users and tokens needs
// the portal in a browser (a signed-in, 2FA-verified session).
func sessionOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if userFrom(r).TokenID != "" {
			writeError(w, http.StatusForbidden, "access tokens can't do this; use the portal in your browser")
			return
		}
		next(w, r)
	}
}

// requireRole is requireSession plus a minimum role check.
func (s *Server) requireRole(minRole string, next http.HandlerFunc) http.HandlerFunc {
	return s.requireSession(func(w http.ResponseWriter, r *http.Request) {
		if roleRank[userFrom(r).Role] < roleRank[minRole] {
			writeError(w, http.StatusForbidden, "your role does not allow this action")
			return
		}
		next(w, r)
	})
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

// securityHeaders sets browser hardening headers on every response.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}
