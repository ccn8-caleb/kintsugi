package server

import (
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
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
	ip := s.clientIP(r)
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
	switch s.checkTOTP(r, user, req.TOTP) {
	case totpWrong:
		s.logins.fail(email, ip)
		writeError(w, http.StatusUnauthorized, "invalid 2FA authenticator code")
		return
	case totpReused:
		s.logins.fail(email, ip)
		writeError(w, http.StatusUnauthorized, totpReusedMessage)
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
	cfg := s.signInConfig(r)
	cfg["branding"] = s.branding(r.Context())
	writeJSON(w, http.StatusOK, cfg)
}

// signInConfig is the part of the auth config that comes from configuration
// alone (no database), so it can be checked without one.
func (s *Server) signInConfig(r *http.Request) map[string]any {
	return map[string]any{
		"twoFaEnforced": !s.bypass2FA(r),
		"devMode":       s.cfg.DevMode,
		"sso":           s.ssoInfo(),
	}
}

// bypass2FA reports whether the dev-mode bypass code applies to this request:
// only for connections from this machine (loopback, which includes port
// forwarding to localhost), never from the network or a proxy container.
// The TCP peer is used, never X-Forwarded-For. A request carrying forwarding
// headers came through a proxy, which may itself run on this machine (and so
// connect from loopback) while serving someone else: it gets no bypass.
func (s *Server) bypass2FA(r *http.Request) bool {
	if !s.cfg.Bypass2FA {
		return false
	}
	for _, h := range []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	ip, err := netip.ParseAddr(peerIP(r))
	return err == nil && ip.Unmap().IsLoopback()
}

type totpResult int

const (
	totpOK     totpResult = iota
	totpWrong             // not a valid code for this user right now
	totpReused            // valid, but this code (time step) was already used
)

// checkTOTP verifies a user's authenticator code and marks it used, so each
// code works once even though it stays valid for up to 90 seconds. The
// dev-mode bypass code is honoured as described in bypass2FA (and not marked).
// If the use can't be recorded, the check fails closed.
func (s *Server) checkTOTP(r *http.Request, user *db.User, code string) totpResult {
	code = strings.TrimSpace(code)
	if code == "000000" && s.bypass2FA(r) {
		return totpOK
	}
	step, ok := auth.MatchTOTP(user.TOTPSecret, code, time.Now())
	if !ok {
		return totpWrong
	}
	claimed, err := s.store.ClaimTOTPStep(r.Context(), user.ID, step)
	if err != nil {
		s.logger.Error("failed to record authenticator code use", "user", user.Email, "error", err)
		return totpWrong
	}
	if !claimed {
		return totpReused
	}
	return totpOK
}

// totpReusedMessage is shown when a valid code is entered a second time.
const totpReusedMessage = "this authenticator code was already used; wait for the next code and try again"

// recordAudit writes an audit entry; failures are logged but never block the request.
func (s *Server) recordAudit(r *http.Request, actor, action, target, env string, meta map[string]any) {
	if err := s.store.RecordAudit(r.Context(), actor, action, target, env, meta); err != nil {
		s.logger.Error("failed to record audit log", "action", action, "error", err)
	}
}
