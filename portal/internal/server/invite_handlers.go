package server

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/skip2/go-qrcode"
	"golang.org/x/crypto/bcrypt"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
)

const totpIssuer = "Kintsugi"

// handleOpenInvite (public) validates an invitation token and returns what the
// enrollment page needs, including the TOTP secret to scan.
func (s *Server) handleOpenInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	inv, ok := s.openInvite(w, r, req.Token)
	if !ok {
		return
	}

	uri := auth.TOTPURI(totpIssuer, inv.Email, inv.PendingTOTPSecret)
	png, err := qrcode.Encode(uri, qrcode.Medium, 256)
	if err != nil {
		s.serverError(w, "render QR code", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"email":     inv.Email,
		"role":      inv.Role,
		"purpose":   inv.Purpose,
		"expiresAt": inv.ExpiresAt,
		"totp": map[string]string{
			"secret": inv.PendingTOTPSecret,
			"uri":    uri,
			"qr":     "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
		},
		"sso": s.ssoInfo(),
	})
}

// handleAcceptInvite (public) sets a password + TOTP for the invited account
// and signs the user in.
func (s *Server) handleAcceptInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
		TOTP     string `json:"totp"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	inv, ok := s.openInvite(w, r, req.Token)
	if !ok {
		return
	}
	if msg := passwordProblem(req.Password, inv.Email); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// No dev bypass here: enrollment must prove the authenticator app works.
	step, ok := auth.MatchTOTP(inv.PendingTOTPSecret, strings.TrimSpace(req.TOTP), time.Now())
	if !ok {
		writeError(w, http.StatusBadRequest, "authenticator code is incorrect; check the app and try again")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		s.serverError(w, "hash password", err)
		return
	}
	user, _, err := s.store.AcceptInvite(r.Context(), req.Token, db.Credentials{
		PasswordHash: string(hash), TOTPSecret: inv.PendingTOTPSecret,
	})
	if !s.handleAcceptError(w, err) {
		return
	}
	// The enrollment code signs the user in, so it is used up like a sign-in code.
	if _, err := s.store.ClaimTOTPStep(r.Context(), user.ID, step); err != nil {
		s.logger.Error("failed to record authenticator code use", "user", user.Email, "error", err)
	}
	s.recordAudit(r, user.Email, "invite.accept", user.Email, "all", map[string]any{"purpose": inv.Purpose, "method": "local"})
	if !s.startSession(w, r, user.ID) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "authenticated"})
}

// openInvite validates a token with per-IP failure limiting.
func (s *Server) openInvite(w http.ResponseWriter, r *http.Request, token string) (db.Invite, bool) {
	ip := s.clientIP(r)
	if wait := s.invites.retryAfter(ip); wait > 0 {
		writeTooManyAttempts(w, wait)
		return db.Invite{}, false
	}
	inv, err := s.store.OpenInvite(r.Context(), strings.TrimSpace(token), auth.NewTOTPSecret())
	if errors.Is(err, db.ErrInviteInvalid) {
		s.invites.fail(ip)
		writeError(w, http.StatusNotFound, err.Error())
		return db.Invite{}, false
	}
	if err != nil {
		s.serverError(w, "open invite", err)
		return db.Invite{}, false
	}
	return inv, true
}

// handleAcceptError maps AcceptInvite errors to responses; returns true if err is nil.
func (s *Server) handleAcceptError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, db.ErrInviteInvalid):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, db.ErrEmailTaken), errors.Is(err, db.ErrIdentityTaken):
		writeError(w, http.StatusConflict, err.Error())
	default:
		s.serverError(w, "accept invite", err)
	}
	return false
}

// passwordProblem returns a user-facing reason the password is unacceptable, or "".
func passwordProblem(password, email string) string {
	switch {
	case utf8.RuneCountInString(password) < 12:
		return "password must be at least 12 characters"
	case len(password) > 72: // bcrypt only uses the first 72 bytes
		return "password must be at most 72 bytes"
	case strings.EqualFold(password, email):
		return "password must not be your email address"
	}
	return ""
}
