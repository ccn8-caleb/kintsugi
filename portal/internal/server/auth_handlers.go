package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
)

const sessionTTL = 8 * time.Hour

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		TOTP     string `json:"totp"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	ip := clientIP(r)
	if wait := s.logins.retryAfter(email, ip); wait > 0 {
		writeTooManyAttempts(w, wait)
		return
	}

	user, err := s.store.AuthenticatePassword(r.Context(), email, req.Password)
	if err != nil {
		s.logger.Error("auth lookup failed", "error", err)
		writeError(w, http.StatusInternalServerError, "authentication error")
		return
	}
	if user == nil {
		s.logins.fail(email, ip)
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if !s.verifyTOTP(user.TOTPSecret, req.TOTP) {
		s.logins.fail(email, ip)
		writeError(w, http.StatusUnauthorized, "invalid 2FA authenticator code")
		return
	}
	s.logins.succeed(email)

	if !s.startSession(w, r, user.ID) {
		return
	}
	s.recordAudit(r, user.Email, "auth.login", "portal", "all", map[string]any{"role": user.Role, "method": "local"})
	writeJSON(w, http.StatusOK, map[string]string{"status": "authenticated"})
}

// startSession creates a new session for userID and sets the cookie. On
// failure it writes the error response and returns false.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID string) bool {
	token := auth.RandomToken()
	if err := s.store.CreateSession(r.Context(), userID, token, sessionTTL); err != nil {
		s.serverError(w, "create session", err)
		return false
	}
	if err := s.store.MarkLogin(r.Context(), userID); err != nil {
		s.logger.Error("failed to record last login", "error", err)
	}
	s.setSessionCookie(w, token, int(sessionTTL.Seconds()))
	return true
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = s.store.DeleteSession(r.Context(), c.Value)
	}
	s.setSessionCookie(w, "", -1)
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

// setSessionCookie writes (maxAge > 0) or clears (maxAge < 0) the session cookie.
func (s *Server) setSessionCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

// handleAuthConfig is public: the login page uses it to adjust its UI.
func (s *Server) handleAuthConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"twoFaEnforced": !s.cfg.Bypass2FA,
		"devMode":       s.cfg.DevMode,
		"sso":           s.ssoInfo(),
	})
}

// ssoInfo tells the login and invite pages whether to offer single sign-on.
func (s *Server) ssoInfo() map[string]any {
	if s.sso == nil {
		return map[string]any{"enabled": false}
	}
	return map[string]any{"enabled": true, "name": s.sso.name}
}

// verifyTOTP checks a code, honouring the dev-mode bypass code.
func (s *Server) verifyTOTP(secret, code string) bool {
	if s.cfg.Bypass2FA && code == "000000" {
		return true
	}
	return auth.VerifyTOTP(secret, code, time.Now())
}

// recordAudit writes an audit entry; failures are logged but never block the request.
func (s *Server) recordAudit(r *http.Request, actor, action, target, env string, meta map[string]any) {
	if err := s.store.RecordAudit(r.Context(), actor, action, target, env, meta); err != nil {
		s.logger.Error("failed to record audit log", "action", action, "error", err)
	}
}
