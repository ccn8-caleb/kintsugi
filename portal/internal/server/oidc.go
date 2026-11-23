package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
	"github.com/ccn8-caleb/kintsugi/portal/internal/config"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
)

const (
	oidcCallbackPath = "/api/v1/auth/oidc/callback"
	oidcStateCookie  = "kintsugi_oidc_state"
	oidcStateTTL     = 10 * time.Minute
)

// ssoProvider is a configured OpenID Connect identity provider.
type ssoProvider struct {
	// key identifies this provider in auth_identities.provider ("oidc:<issuer>").
	key         string
	name        string
	oauth       *oauth2.Config
	verifier    *oidc.IDTokenVerifier
	requiredAMR string
}

// newSSOProvider runs OIDC discovery against the issuer. ctx must live as long
// as the server: go-oidc uses it to refresh the provider's signing keys.
func newSSOProvider(ctx context.Context, cfg config.Config) (*ssoProvider, error) {
	provider, err := oidc.NewProvider(ctx, cfg.OIDC.IssuerURL)
	if err != nil {
		return nil, fmt.Errorf("OIDC discovery for %s: %w", cfg.OIDC.IssuerURL, err)
	}
	return &ssoProvider{
		key:  "oidc:" + cfg.OIDC.IssuerURL,
		name: cfg.OIDC.DisplayName,
		oauth: &oauth2.Config{
			ClientID:     cfg.OIDC.ClientID,
			ClientSecret: cfg.OIDC.ClientSecret,
			Endpoint:     provider.Endpoint(),
			RedirectURL:  cfg.PublicURL + oidcCallbackPath,
			Scopes:       cfg.OIDC.Scopes,
		},
		verifier:    provider.Verifier(&oidc.Config{ClientID: cfg.OIDC.ClientID}),
		requiredAMR: cfg.OIDC.RequiredAMR,
	}, nil
}

// handleOIDCStart begins a sign-in: it stores the PKCE verifier and nonce
// server-side, binds the state to this browser with a cookie, and redirects to
// the provider. An optional "invite" form field links the sign-in to an invitation.
func (s *Server) handleOIDCStart(w http.ResponseWriter, r *http.Request) {
	if s.sso == nil {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}

	st := db.OIDCLoginState{Nonce: auth.RandomToken(), CodeVerifier: oauth2.GenerateVerifier()}
	if invite := strings.TrimSpace(r.PostFormValue("invite")); invite != "" {
		ip := clientIP(r)
		if wait := s.invites.retryAfter(ip); wait > 0 {
			s.ssoFail(w, r, "rate_limited", "invite attempts rate limited", nil)
			return
		}
		st.InviteTokenHash = auth.HashToken(invite)
		if _, err := s.store.GetOpenInviteByHash(r.Context(), st.InviteTokenHash); err != nil {
			s.invites.fail(ip)
			s.ssoFail(w, r, "invite_invalid", "invite invalid at SSO start", err)
			return
		}
	}

	state := auth.RandomToken()
	if err := s.store.SaveOIDCLoginState(r.Context(), state, st, oidcStateTTL); err != nil {
		s.ssoFail(w, r, "unavailable", "save OIDC state", err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     oidcStateCookie,
		Value:    state,
		Path:     "/api/v1/auth/oidc/",
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode, // sent on the provider's top-level redirect back
		MaxAge:   int(oidcStateTTL.Seconds()),
	})
	target := s.sso.oauth.AuthCodeURL(state, oidc.Nonce(st.Nonce), oauth2.S256ChallengeOption(st.CodeVerifier))
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// handleOIDCCallback completes a sign-in: it checks state, exchanges the code
// (with PKCE), verifies the ID token and nonce, then signs in the linked user
// or accepts the pending invitation.
func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	if s.sso == nil {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	http.SetCookie(w, &http.Cookie{Name: oidcStateCookie, Value: "", Path: "/api/v1/auth/oidc/", MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode})

	if e := q.Get("error"); e != "" {
		s.ssoFail(w, r, "provider_error", "provider returned error: "+e+" "+q.Get("error_description"), nil)
		return
	}
	state := q.Get("state")
	cookie, err := r.Cookie(oidcStateCookie)
	if err != nil || state == "" || subtle.ConstantTimeCompare([]byte(state), []byte(cookie.Value)) != 1 {
		s.ssoFail(w, r, "state_mismatch", "OIDC state missing or does not match this browser", nil)
		return
	}
	st, err := s.store.ConsumeOIDCLoginState(ctx, state)
	if err != nil {
		s.ssoFail(w, r, "expired", "OIDC state unknown, used or expired", err)
		return
	}

	token, err := s.sso.oauth.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(st.CodeVerifier))
	if err != nil {
		s.ssoFail(w, r, "exchange_failed", "OIDC code exchange", err)
		return
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok {
		s.ssoFail(w, r, "invalid_token", "token response has no id_token", nil)
		return
	}
	idToken, err := s.sso.verifier.Verify(ctx, rawIDToken)
	if err != nil {
		s.ssoFail(w, r, "invalid_token", "ID token verification", err)
		return
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(st.Nonce)) != 1 {
		s.ssoFail(w, r, "invalid_token", "ID token nonce mismatch", nil)
		return
	}
	var claims struct {
		Email string   `json:"email"`
		AMR   []string `json:"amr"`
	}
	if err := idToken.Claims(&claims); err != nil {
		s.ssoFail(w, r, "invalid_token", "decode ID token claims", err)
		return
	}
	if s.sso.requiredAMR != "" && !slices.Contains(claims.AMR, s.sso.requiredAMR) {
		s.ssoFail(w, r, "mfa_required", fmt.Sprintf("ID token amr %v lacks required %q", claims.AMR, s.sso.requiredAMR), nil)
		return
	}

	var user *db.User
	if st.InviteTokenHash != "" {
		user = s.acceptInviteViaSSO(w, r, st.InviteTokenHash, idToken.Subject, claims.Email)
	} else {
		user, err = s.store.FindUserByIdentity(ctx, s.sso.key, idToken.Subject)
		if err != nil {
			s.ssoFail(w, r, "unavailable", "identity lookup", err)
			return
		}
		if user == nil {
			s.ssoFail(w, r, "not_linked", fmt.Sprintf("no enabled user linked to subject %q (email %q)", idToken.Subject, claims.Email), nil)
			return
		}
	}
	if user == nil {
		return // acceptInviteViaSSO already responded
	}

	if !s.startSession(w, r, user.ID) {
		return
	}
	s.recordAudit(r, user.Email, "auth.login", "portal", "all", map[string]any{"role": user.Role, "method": "sso"})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// acceptInviteViaSSO links the provider identity to the invited account. If the
// provider reports an email, it must match the invitation.
func (s *Server) acceptInviteViaSSO(w http.ResponseWriter, r *http.Request, inviteHash, subject, email string) *db.User {
	ctx := r.Context()
	inv, err := s.store.GetOpenInviteByHash(ctx, inviteHash)
	if err != nil {
		s.ssoFail(w, r, "invite_invalid", "invite no longer valid at SSO callback", err)
		return nil
	}
	if email != "" && !strings.EqualFold(email, inv.Email) {
		s.ssoFail(w, r, "invite_email_mismatch",
			fmt.Sprintf("SSO email %q does not match invitation for %q", email, inv.Email), nil)
		return nil
	}
	user, _, err := s.store.AcceptInviteByHash(ctx, inviteHash, db.Credentials{Provider: s.sso.key, Subject: subject})
	switch {
	case errors.Is(err, db.ErrIdentityTaken):
		s.ssoFail(w, r, "identity_taken", "SSO identity already linked to another user", err)
		return nil
	case errors.Is(err, db.ErrInviteInvalid):
		s.ssoFail(w, r, "invite_invalid", "invite consumed concurrently", err)
		return nil
	case err != nil:
		s.ssoFail(w, r, "unavailable", "accept invite via SSO", err)
		return nil
	}
	s.recordAudit(r, user.Email, "invite.accept", user.Email, "all", map[string]any{"purpose": inv.Purpose, "method": "sso"})
	return user
}

// ssoFail logs the detailed reason and sends the browser back to the login page
// with a short error code (details stay server-side).
func (s *Server) ssoFail(w http.ResponseWriter, r *http.Request, code, reason string, err error) {
	s.logger.Warn("SSO sign-in failed", "code", code, "reason", reason, "error", err)
	http.Redirect(w, r, "/login?sso_error="+url.QueryEscape(code), http.StatusSeeOther)
}
