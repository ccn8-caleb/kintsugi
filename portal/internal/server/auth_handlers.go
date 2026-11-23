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

	user, err := s.store.AuthenticatePassword(r.Context(), strings.TrimSpace(req.Email), req.Password)
	if err != nil {
		s.logger.Error("auth lookup failed", "error", err)
		writeError(w, http.StatusInternalServerError, "authentication error")
		return
	}
	if user == nil {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}

	if !s.verifyTOTP(user.TOTPSecret, req.TOTP) {
		writeError(w, http.StatusUnauthorized, "invalid 2FA authenticator code")
		return
	}

	token := auth.RandomToken()
	if err := s.store.CreateSession(r.Context(), user.ID, token, sessionTTL); err != nil {
		s.logger.Error("failed to persist session", "error", err)
		writeError(w, http.StatusInternalServerError, "session creation failed")
		return
	}
	s.recordAudit(r, user.Email, "auth.login", "portal", "all", map[string]any{"role": user.Role})

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL.Seconds()),
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "authenticated"})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = s.store.DeleteSession(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

// handleAuthConfig is public: the login page uses it to adjust its UI.
func (s *Server) handleAuthConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"twoFaEnforced": !s.cfg.Bypass2FA,
		"devMode":       s.cfg.DevMode,
	})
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
