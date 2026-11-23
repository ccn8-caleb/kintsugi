package server

import (
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
)

// inviteTTL is how long enrollment and reset links stay valid.
const inviteTTL = 24 * time.Hour

// handleListUsers returns all users and pending invitations.
func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		s.serverError(w, "list users", err)
		return
	}
	invites, err := s.store.ListPendingInvites(r.Context())
	if err != nil {
		s.serverError(w, "list invites", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"users":         users,
		"invites":       invites,
		"currentUser":   userFrom(r).ID,
		"providerNames": s.identityProviderNames(),
	})
}

// handleCreateInvite creates a one-time enrollment link for a new user.
func (s *Server) handleCreateInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email       string `json:"email"`
		Role        string `json:"role"`
		ConfirmCode string `json:"confirmCode"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	email, ok := normalizeEmail(req.Email)
	if !ok {
		writeError(w, http.StatusBadRequest, "enter a valid email address")
		return
	}
	if _, ok := roleRank[req.Role]; !ok {
		writeError(w, http.StatusBadRequest, "role must be viewer, operator or admin")
		return
	}
	if !s.confirmStepUp(w, r, req.ConfirmCode) {
		return
	}

	actor := userFrom(r)
	raw, inv, err := s.store.CreateInvite(r.Context(), db.Invite{
		Purpose: db.InviteEnroll, Email: email, Role: req.Role, CreatedBy: actor.Email,
	}, inviteTTL)
	if errors.Is(err, db.ErrEmailTaken) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		s.serverError(w, "create invite", err)
		return
	}
	s.recordAudit(r, actor.Email, "admin.invite.create", email, "all", map[string]any{"role": req.Role})
	writeJSON(w, http.StatusCreated, map[string]any{"invite": inv, "link": s.inviteLink(raw)})
}

func (s *Server) handleRevokeInvite(w http.ResponseWriter, r *http.Request) {
	inv, err := s.store.RevokeInvite(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "invitation not found or already used")
		return
	}
	if err != nil {
		s.serverError(w, "revoke invite", err)
		return
	}
	s.recordAudit(r, userFrom(r).Email, "admin.invite.revoke", inv.Email, "all", map[string]any{"purpose": inv.Purpose})
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

// handleUpdateUser changes a user's role and/or disabled state.
func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Role        *string `json:"role"`
		Disabled    *bool   `json:"disabled"`
		ConfirmCode string  `json:"confirmCode"`
	}
	if err := decodeJSON(w, r, &req); err != nil || (req.Role == nil && req.Disabled == nil) {
		writeError(w, http.StatusBadRequest, "provide role and/or disabled")
		return
	}
	if req.Role != nil {
		if _, ok := roleRank[*req.Role]; !ok {
			writeError(w, http.StatusBadRequest, "role must be viewer, operator or admin")
			return
		}
	}

	target, ok := s.loadTargetUser(w, r)
	if !ok {
		return
	}
	losesAdmin := target.Role == roleAdmin && !target.Disabled &&
		((req.Role != nil && *req.Role != roleAdmin) || (req.Disabled != nil && *req.Disabled))
	if losesAdmin && !s.otherAdminExists(w, r, target.ID) {
		return
	}
	if !s.confirmStepUp(w, r, req.ConfirmCode) {
		return
	}

	actor := userFrom(r).Email
	if req.Role != nil && *req.Role != target.Role {
		if err := s.store.UpdateUserRole(r.Context(), target.ID, *req.Role); err != nil {
			s.serverError(w, "update role", err)
			return
		}
		s.recordAudit(r, actor, "admin.user.role", target.Email, "all", map[string]any{"from": target.Role, "to": *req.Role})
	}
	if req.Disabled != nil && *req.Disabled != target.Disabled {
		if err := s.store.SetUserDisabled(r.Context(), target.ID, *req.Disabled); err != nil {
			s.serverError(w, "set disabled", err)
			return
		}
		action := "admin.user.enable"
		if *req.Disabled {
			action = "admin.user.disable"
		}
		s.recordAudit(r, actor, action, target.Email, "all", nil)
	}

	updated, err := s.store.GetUser(r.Context(), target.ID)
	if err != nil {
		s.serverError(w, "reload user", err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// handleResetUser removes a user's local password and TOTP, ends their
// sessions, and returns a one-time link for them to set new credentials.
func (s *Server) handleResetUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ConfirmCode string `json:"confirmCode"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	target, ok := s.loadTargetUser(w, r)
	if !ok {
		return
	}
	if !s.confirmStepUp(w, r, req.ConfirmCode) {
		return
	}

	actor := userFrom(r).Email
	raw, inv, err := s.store.CreateInvite(r.Context(), db.Invite{
		Purpose: db.InviteReset, Email: target.Email, Role: target.Role, UserID: &target.ID, CreatedBy: actor,
	}, inviteTTL)
	if err != nil {
		s.serverError(w, "create reset link", err)
		return
	}
	if err := s.store.ResetCredentials(r.Context(), target.ID); err != nil {
		s.serverError(w, "reset credentials", err)
		return
	}
	s.recordAudit(r, actor, "admin.user.reset", target.Email, "all", nil)
	writeJSON(w, http.StatusOK, map[string]any{"invite": inv, "link": s.inviteLink(raw)})
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ConfirmCode string `json:"confirmCode"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	target, ok := s.loadTargetUser(w, r)
	if !ok {
		return
	}
	if target.Role == roleAdmin && !target.Disabled && !s.otherAdminExists(w, r, target.ID) {
		return
	}
	if !s.confirmStepUp(w, r, req.ConfirmCode) {
		return
	}

	if err := s.store.DeleteUser(r.Context(), target.ID); err != nil {
		s.serverError(w, "delete user", err)
		return
	}
	s.recordAudit(r, userFrom(r).Email, "admin.user.delete", target.Email, "all", map[string]any{"role": target.Role})
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// loadTargetUser loads the {id} user and refuses actions on the caller's own
// account (an admin must not lock themselves out).
func (s *Server) loadTargetUser(w http.ResponseWriter, r *http.Request) (db.UserSummary, bool) {
	id := r.PathValue("id")
	if id == userFrom(r).ID {
		writeError(w, http.StatusConflict, "you cannot change, reset or delete your own account here")
		return db.UserSummary{}, false
	}
	target, err := s.store.GetUser(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "user not found")
		return db.UserSummary{}, false
	}
	if err != nil {
		s.serverError(w, "load user", err)
		return db.UserSummary{}, false
	}
	return target, true
}

// otherAdminExists blocks removing the last enabled admin. Because admins
// cannot change their own account (loadTargetUser), the acting admin always
// counts as another admin; this is a second line of defence if that changes.
func (s *Server) otherAdminExists(w http.ResponseWriter, r *http.Request, userID string) bool {
	n, err := s.store.CountOtherActiveAdmins(r.Context(), userID)
	if err != nil {
		s.serverError(w, "count admins", err)
		return false
	}
	if n == 0 {
		writeError(w, http.StatusConflict, "this is the last active admin; promote another admin first")
		return false
	}
	return true
}

func (s *Server) inviteLink(rawToken string) string {
	// The token goes in the URL fragment so it is never sent to servers in
	// requests, Referer headers or access logs.
	return s.cfg.PublicURL + "/invite#token=" + rawToken
}

func (s *Server) serverError(w http.ResponseWriter, what string, err error) {
	s.logger.Error(what+" failed", "error", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func normalizeEmail(raw string) (string, bool) {
	addr, err := mail.ParseAddress(strings.TrimSpace(raw))
	if err != nil || addr.Name != "" || !strings.Contains(addr.Address, "@") {
		return "", false
	}
	return strings.ToLower(addr.Address), true
}
