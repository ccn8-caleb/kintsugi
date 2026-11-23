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
	key, ip := "step-up:"+user.ID, s.clientIP(r)
	if wait := s.logins.retryAfter(key, ip); wait > 0 {
		writeTooManyAttempts(w, wait)
		return false
	}

	if user.TOTPEnabled && user.TOTPSecret != "" {
		if result := s.checkTOTP(r, user, code); result != totpOK {
			s.logins.fail(key, ip)
			msg := "confirmation code is incorrect"
			if result == totpReused {
				msg = totpReusedMessage
			}
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": msg,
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
