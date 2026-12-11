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
	oidcPathPrefix  = "/api/v1/auth/oidc/"
	oidcStateCookie = "kintsugi_oidc_state"
	oidcStateTTL    = 10 * time.Minute
)

// oidcCallbackPath is where provider id redirects back to; register
// PUBLIC_URL + this path with the identity provider.
func oidcCallbackPath(id string) string { return oidcPathPrefix + id + "/callback" }

// ssoProvider is a configured OpenID Connect identity provider.
type ssoProvider struct {
	id   string // config ID, used in URLs
	name string // button label
	// key identifies this provider in auth_identities.provider ("oidc:<issuer>").
	// It is based on the issuer, so renaming the config ID keeps users linked.
	key          string
	oauth        *oauth2.Config
	verifier     *oidc.IDTokenVerifier
	subjectClaim string
	requiredAMR  string
}

// newSSOProvider runs OIDC discovery against the issuer. ctx must live as long
// as the server: go-oidc uses it to refresh the provider's signing keys.
func newSSOProvider(ctx context.Context, publicURL string, p config.OIDCProvider) (*ssoProvider, error) {
	provider, err := oidc.NewProvider(ctx, p.IssuerURL)
	if err != nil {
		return nil, fmt.Errorf("OIDC discovery for provider %q (%s): %w", p.ID, p.IssuerURL, err)
	}
	return &ssoProvider{
		id:   p.ID,
		name: p.DisplayName,
		key:  "oidc:" + p.IssuerURL,
		oauth: &oauth2.Config{
			ClientID:     p.ClientID,
			ClientSecret: p.ClientSecret,
			Endpoint:     provider.Endpoint(),
			RedirectURL:  publicURL + oidcCallbackPath(p.ID),
			Scopes:       p.Scopes,
		},
		verifier:     provider.Verifier(&oidc.Config{ClientID: p.ClientID}),
		subjectClaim: p.SubjectClaim,
		requiredAMR:  p.RequiredAMR,
	}, nil
}

// ssoProviderFor returns the provider named in the {provider} path segment, or
// writes 404 and returns nil.
func (s *Server) ssoProviderFor(w http.ResponseWriter, r *http.Request) *ssoProvider {
	id := r.PathValue("provider")
	for _, p := range s.sso {
		if p.id == id {
			return p
		}
	}
	http.NotFound(w, r)
	return nil
}

// ssoInfo tells the login and invite pages which sign-in buttons to show.
func (s *Server) ssoInfo() map[string]any {
	providers := make([]map[string]string, 0, len(s.sso))
	for _, p := range s.sso {
		providers = append(providers, map[string]string{"id": p.id, "name": p.name})
	}
	return map[string]any{"enabled": len(s.sso) > 0, "providers": providers}
}

// identityProviderNames maps auth_identities.provider keys to display names,
// so the admin page can show "Microsoft 365" instead of the issuer URL.
func (s *Server) identityProviderNames() map[string]string {
	names := map[string]string{"local": "Password + 2FA"}
	for _, p := range s.sso {
		names[p.key] = p.name
	}
	return names
}

// handleOIDCStart begins a sign-in: it stores the PKCE verifier and nonce
// server-side, binds the state to this browser with a cookie, and redirects to
// the provider. An optional "invite" form field links the sign-in to an invitation.
func (s *Server) handleOIDCStart(w http.ResponseWriter, r *http.Request) {
	p := s.ssoProviderFor(w, r)
	if p == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}

	st := db.OIDCLoginState{ProviderID: p.id, Nonce: auth.RandomToken(), CodeVerifier: oauth2.GenerateVerifier()}
	if invite := strings.TrimSpace(r.PostFormValue("invite")); invite != "" {
		ip := s.clientIP(r)
		if wait := s.invites.retryAfter(ip); wait > 0 {
			s.ssoFail(w, r, p, "rate_limited", "invite attempts rate limited", nil)
			return
		}
		st.InviteTokenHash = auth.HashToken(invite)
		if _, err := s.store.GetOpenInviteByHash(r.Context(), st.InviteTokenHash); err != nil {
			s.invites.fail(ip)
			s.ssoFail(w, r, p, "invite_invalid", "invite invalid at SSO start", err)
			return
		}
	}

	state := auth.RandomToken()
	if err := s.store.SaveOIDCLoginState(r.Context(), state, st, oidcStateTTL); err != nil {
		s.ssoFail(w, r, p, "unavailable", "save OIDC state", err)
		return
	}
	s.setOIDCStateCookie(w, state, int(oidcStateTTL.Seconds()))
	target := p.oauth.AuthCodeURL(state, oidc.Nonce(st.Nonce), oauth2.S256ChallengeOption(st.CodeVerifier))
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// handleOIDCCallback completes a sign-in: it checks state, exchanges the code
// (with PKCE), verifies the ID token and nonce, then signs in the linked user
// or accepts the pending invitation.
func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	p := s.ssoProviderFor(w, r)
	if p == nil {
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	s.setOIDCStateCookie(w, "", -1)

	if e := q.Get("error"); e != "" {
		s.ssoFail(w, r, p, "provider_error", "provider returned error: "+e+" "+q.Get("error_description"), nil)
		return
	}
	state := q.Get("state")
	cookie, err := r.Cookie(oidcStateCookie)
	if err != nil || state == "" || subtle.ConstantTimeCompare([]byte(state), []byte(cookie.Value)) != 1 {
		s.ssoFail(w, r, p, "state_mismatch", "OIDC state missing or does not match this browser", nil)
		return
	}
	st, err := s.store.ConsumeOIDCLoginState(ctx, state)
	if err != nil {
		s.ssoFail(w, r, p, "expired", "OIDC state unknown, used or expired", err)
		return
	}
	if st.ProviderID != p.id {
		s.ssoFail(w, r, p, "state_mismatch", fmt.Sprintf("flow started with provider %q returned via %q", st.ProviderID, p.id), nil)
		return
	}

	token, err := p.oauth.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(st.CodeVerifier))
	if err != nil {
		s.ssoFail(w, r, p, "exchange_failed", "OIDC code exchange", err)
		return
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok {
		s.ssoFail(w, r, p, "invalid_token", "token response has no id_token", nil)
		return
	}
	idToken, err := p.verifier.Verify(ctx, rawIDToken)
	if err != nil {
		s.ssoFail(w, r, p, "invalid_token", "ID token verification", err)
		return
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(st.Nonce)) != 1 {
		s.ssoFail(w, r, p, "invalid_token", "ID token nonce mismatch", nil)
		return
	}
	claims, err := parseIDClaims(idToken, p.subjectClaim)
	if err != nil {
		s.ssoFail(w, r, p, "invalid_token", "ID token claims", err)
		return
	}
	if p.requiredAMR != "" && !slices.Contains(claims.amr, p.requiredAMR) {
		s.ssoFail(w, r, p, "mfa_required", fmt.Sprintf("ID token amr %v lacks required %q", claims.amr, p.requiredAMR), nil)
		return
	}

	var user *db.User
	if st.InviteTokenHash != "" {
		user = s.acceptInviteViaSSO(w, r, p, st.InviteTokenHash, claims)
		if user == nil {
			return // already responded
		}
	} else {
		user, err = s.store.FindUserByIdentity(ctx, p.key, claims.subject)
		if err != nil {
			s.ssoFail(w, r, p, "unavailable", "identity lookup", err)
			return
		}
		if user == nil {
			s.ssoFail(w, r, p, "not_linked",
				fmt.Sprintf("no enabled user linked to %s %q (email %q)", p.subjectClaim, claims.subject, claims.email), nil)
			return
		}
	}

	if !s.startSession(w, r, user.ID) {
		return
	}
	s.recordAudit(r, user.Email, "auth.login", "portal", "all",
		map[string]any{"role": user.Role, "method": "sso", "provider": p.id})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

type idClaims struct {
	subject string
	email   string
	amr     []string
}

// parseIDClaims extracts the user identifier (from subjectClaim), email and amr.
func parseIDClaims(idToken *oidc.IDToken, subjectClaim string) (idClaims, error) {
	var all map[string]any
	if err := idToken.Claims(&all); err != nil {
		return idClaims{}, err
	}
	c := idClaims{}
	c.subject, _ = all[subjectClaim].(string)
	if c.subject == "" {
		return idClaims{}, fmt.Errorf("ID token has no %q claim", subjectClaim)
	}
	c.email, _ = all["email"].(string)
	if amr, ok := all["amr"].([]any); ok {
		for _, v := range amr {
			if s, ok := v.(string); ok {
				c.amr = append(c.amr, s)
			}
		}
	}
	return c, nil
}

// acceptInviteViaSSO links the provider identity to the invited account. The
// provider must report an email, and it must match the invitation: without one
// the portal can't tell whether the person signing in is the one invited.
func (s *Server) acceptInviteViaSSO(w http.ResponseWriter, r *http.Request, p *ssoProvider, inviteHash string, claims idClaims) *db.User {
	ctx := r.Context()
	inv, err := s.store.GetOpenInviteByHash(ctx, inviteHash)
	if err != nil {
		s.ssoFail(w, r, p, "invite_invalid", "invite no longer valid at SSO callback", err)
		return nil
	}
	if claims.email == "" {
		s.ssoFail(w, r, p, "invite_email_missing",
			fmt.Sprintf("ID token has no email claim; cannot check it against the invitation for %q", inv.Email), nil)
		return nil
	}
	if !strings.EqualFold(claims.email, inv.Email) {
		s.ssoFail(w, r, p, "invite_email_mismatch",
			fmt.Sprintf("SSO email %q does not match invitation for %q", claims.email, inv.Email), nil)
		return nil
	}
	user, _, err := s.store.AcceptInviteByHash(ctx, inviteHash, db.Credentials{Provider: p.key, Subject: claims.subject})
	switch {
	case errors.Is(err, db.ErrIdentityTaken):
		s.ssoFail(w, r, p, "identity_taken", "SSO identity already linked to another user", err)
		return nil
	case errors.Is(err, db.ErrInviteInvalid):
		s.ssoFail(w, r, p, "invite_invalid", "invite consumed concurrently", err)
		return nil
	case err != nil:
		s.ssoFail(w, r, p, "unavailable", "accept invite via SSO", err)
		return nil
	}
	s.recordAudit(r, user.Email, "invite.accept", user.Email, "all",
		map[string]any{"purpose": inv.Purpose, "method": "sso", "provider": p.id})
	return user
}

func (s *Server) setOIDCStateCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     oidcStateCookie,
		Value:    value,
		Path:     oidcPathPrefix,
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode, // sent on the provider's top-level redirect back
		MaxAge:   maxAge,
	})
}

// ssoFail logs the detailed reason and sends the browser back to the login page
// with a short error code (details stay server-side).
func (s *Server) ssoFail(w http.ResponseWriter, r *http.Request, p *ssoProvider, code, reason string, err error) {
	s.logger.Warn("SSO sign-in failed", "provider", p.id, "code", code, "reason", reason, "error", err)
	http.Redirect(w, r, "/login?sso_error="+url.QueryEscape(code), http.StatusSeeOther)
}
