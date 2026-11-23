package server

import (
	"net/http"
	"time"
)

// stepUpMaxSessionAge is how recently an SSO-only user (no local TOTP) must
// have signed in to perform a sensitive action.
const stepUpMaxSessionAge = 10 * time.Minute

// confirmStepUp re-verifies the signed-in user before a sensitive action:
// users with TOTP must supply a fresh code; SSO-only users must have signed in
// within stepUpMaxSessionAge. On failure it writes the response and returns false.
func (s *Server) confirmStepUp(w http.ResponseWriter, r *http.Request, code string) bool {
	user := userFrom(r)
	key, ip := "step-up:"+user.ID, clientIP(r)
	if wait := s.logins.retryAfter(key, ip); wait > 0 {
		writeTooManyAttempts(w, wait)
		return false
	}

	if user.TOTPEnabled && user.TOTPSecret != "" {
		if !s.verifyTOTP(r, user.TOTPSecret, code) {
			s.logins.fail(key, ip)
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": "confirmation code is incorrect",
				"code":  "step_up_failed",
			})
			return false
		}
		s.logins.succeed(key)
		return true
	}

	if time.Since(user.AuthenticatedAt) > stepUpMaxSessionAge {
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error": "sign in again to confirm this action",
			"code":  "reauth_required",
		})
		return false
	}
	return true
}
