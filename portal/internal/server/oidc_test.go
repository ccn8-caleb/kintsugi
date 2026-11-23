package server

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/oauth2-proxy/mockoidc"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
	"github.com/ccn8-caleb/kintsugi/portal/internal/config"
)

// ssoEnv starts a mock OIDC provider and a portal configured to use it.
func ssoEnv(t *testing.T, mutate ...func(*config.Config)) (*testEnv, *mockoidc.MockOIDC) {
	t.Helper()
	m, err := mockoidc.Run()
	if err != nil {
		t.Fatalf("start mock OIDC provider: %v", err)
	}
	t.Cleanup(func() { _ = m.Shutdown() })

	env := newTestEnv(t, append([]func(*config.Config){func(c *config.Config) {
		c.OIDC = config.OIDCConfig{
			IssuerURL:    m.Issuer(),
			ClientID:     m.ClientID,
			ClientSecret: m.ClientSecret,
			DisplayName:  "Mock IdP",
			Scopes:       []string{"openid", "email", "profile"},
		}
	}}, mutate...)...)
	return env, m
}

// mfaUser is a mock IdP user whose ID token carries an "amr" claim.
type mfaUser struct {
	*mockoidc.MockUser
	amr []string
}

func (u mfaUser) Claims(_ []string, c *mockoidc.IDTokenClaims) (jwt.Claims, error) {
	return &struct {
		*mockoidc.IDTokenClaims
		Email string   `json:"email"`
		AMR   []string `json:"amr"`
	}{c, u.Email, u.amr}, nil
}

func idpUser(email string) *mockoidc.MockUser {
	return &mockoidc.MockUser{Subject: "sub-" + auth.RandomToken()[:10], Email: email, EmailVerified: true}
}

// rawGet fetches an absolute URL without following redirects.
func (c *client) rawGet(abs string) response {
	c.t.Helper()
	resp, err := c.hc.Get(abs)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return response{Status: resp.StatusCode, Header: resp.Header, Raw: string(raw)}
}

func (c *client) postForm(path string, form url.Values) response {
	c.t.Helper()
	resp, err := c.hc.PostForm(c.base+path, form)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return response{Status: resp.StatusCode, Header: resp.Header, Raw: string(raw)}
}

// ssoSignIn drives a browser through start → provider → callback and returns
// the portal's final response plus the callback URL (for replay tests).
func ssoSignIn(t *testing.T, c *client, m *mockoidc.MockOIDC, user mockoidc.User, inviteToken string) (response, string) {
	t.Helper()
	form := url.Values{}
	if inviteToken != "" {
		form.Set("invite", inviteToken)
	}
	start := c.postForm("/api/v1/auth/oidc/start", form)
	loc := start.Header.Get("Location")
	if start.Status != http.StatusSeeOther || !strings.HasPrefix(loc, m.AuthorizationEndpoint()) {
		return start, ""
	}
	authURL, _ := url.Parse(loc)
	if authURL.Query().Get("code_challenge_method") != "S256" || authURL.Query().Get("nonce") == "" {
		t.Errorf("authorization request lacks PKCE S256 or nonce: %s", loc)
	}

	m.QueueUser(user)
	idp := c.rawGet(loc)
	callback := idp.Header.Get("Location")
	if idp.Status != http.StatusFound || callback == "" {
		t.Fatalf("mock provider did not redirect back: %d %s", idp.Status, idp.Raw)
	}
	return c.rawGet(callback), callback
}

func expectSSOResult(t *testing.T, what string, r response, wantLocation string) {
	t.Helper()
	if r.Status != http.StatusSeeOther || r.Header.Get("Location") != wantLocation {
		t.Errorf("%s: got %d → %q, want 303 → %q (%s)", what, r.Status, r.Header.Get("Location"), wantLocation, r.Raw)
	}
}

func TestSSOInviteThenSignIn(t *testing.T) {
	env, m := ssoEnv(t)
	email := "sso-" + auth.RandomToken()[:6] + "@test.local"
	inv := env.adminClient().invite(email, roleOperator)
	expectStatus(t, "invite", inv, http.StatusCreated)
	token := tokenFromLink(t, inv.Body["link"].(string))
	user := idpUser(strings.ToUpper(email)) // provider email casing shouldn't matter

	// Accept the invitation through SSO.
	c := env.client()
	r, _ := ssoSignIn(t, c, m, user, token)
	expectSSOResult(t, "accept invite via SSO", r, "/")
	ov := c.do("GET", "/api/v1/overview", nil)
	expectStatus(t, "overview after SSO enroll", ov, http.StatusOK)
	if role := ov.Body["operator"].(map[string]any)["role"]; role != roleOperator {
		t.Errorf("role = %v, want operator", role)
	}

	// The invitation is used up.
	expectStatus(t, "reuse invite", env.client().do("POST", "/api/v1/invites/open", map[string]string{"token": token}), http.StatusNotFound)

	// Later sign-ins match on the provider subject — even if the email changes at the IdP.
	user.Email = "renamed@elsewhere.example"
	r, _ = ssoSignIn(t, env.client(), m, user, "")
	expectSSOResult(t, "returning SSO sign-in", r, "/")

	// SSO-only users have no password to log in with.
	expectStatus(t, "password login for SSO-only user",
		env.client().do("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": "", "totp": "000000"}),
		http.StatusUnauthorized)

	// The admin listing shows the SSO identity.
	list := env.adminClient().do("GET", "/api/v1/admin/users", nil)
	if !strings.Contains(list.Raw, "oidc:"+m.Issuer()) {
		t.Error("admin listing does not show the linked OIDC identity")
	}
}

func TestSSOUnknownSubjectIsRejected(t *testing.T) {
	env, m := ssoEnv(t)
	// Same email as an existing user: must NOT be linked by email.
	r, _ := ssoSignIn(t, env.client(), m, idpUser(testAdminEmail), "")
	expectSSOResult(t, "unlinked identity", r, "/login?sso_error=not_linked")
}

func TestSSOInviteEmailMismatch(t *testing.T) {
	env, m := ssoEnv(t)
	inv := env.adminClient().invite("intended-"+auth.RandomToken()[:6]+"@test.local", roleViewer)
	token := tokenFromLink(t, inv.Body["link"].(string))

	r, _ := ssoSignIn(t, env.client(), m, idpUser("someone-else@test.local"), token)
	expectSSOResult(t, "mismatched email", r, "/login?sso_error=invite_email_mismatch")
	// The invitation is still usable by the right person.
	expectStatus(t, "invite still open", env.client().do("POST", "/api/v1/invites/open", map[string]string{"token": token}), http.StatusOK)
}

func TestSSOStateIsBoundAndSingleUse(t *testing.T) {
	env, m := ssoEnv(t)
	email := "state-" + auth.RandomToken()[:6] + "@test.local"
	token := tokenFromLink(t, env.adminClient().invite(email, roleViewer).Body["link"].(string))
	user := idpUser(email)

	c := env.client()
	r, callback := ssoSignIn(t, c, m, user, token)
	expectSSOResult(t, "first callback", r, "/")

	// Replaying the callback in the same browser: state cookie is gone.
	expectSSOResult(t, "replay", c.rawGet(callback), "/login?sso_error=state_mismatch")
	// Replaying from another browser (no state cookie at all).
	expectSSOResult(t, "other browser", env.client().rawGet(callback), "/login?sso_error=state_mismatch")
}

func TestSSOProviderErrorAndBadInvite(t *testing.T) {
	env, _ := ssoEnv(t)
	c := env.client()
	r := c.rawGet(env.http.URL + oidcCallbackPath + "?error=access_denied&state=x")
	expectSSOResult(t, "provider error", r, "/login?sso_error=provider_error")

	r = c.postForm("/api/v1/auth/oidc/start", url.Values{"invite": {auth.RandomToken()}})
	expectSSOResult(t, "start with bad invite", r, "/login?sso_error=invite_invalid")
}

func TestSSORequiredMFAClaim(t *testing.T) {
	env, m := ssoEnv(t, func(c *config.Config) { c.OIDC.RequiredAMR = "mfa" })
	email := "mfa-" + auth.RandomToken()[:6] + "@test.local"
	token := tokenFromLink(t, env.adminClient().invite(email, roleViewer).Body["link"].(string))
	base := idpUser(email)

	r, _ := ssoSignIn(t, env.client(), m, mfaUser{base, []string{"pwd"}}, token)
	expectSSOResult(t, "no mfa in amr", r, "/login?sso_error=mfa_required")

	r, _ = ssoSignIn(t, env.client(), m, mfaUser{base, []string{"pwd", "mfa"}}, token)
	expectSSOResult(t, "mfa in amr", r, "/")
}

func TestSSODisabledUserCannotSignIn(t *testing.T) {
	env, m := ssoEnv(t)
	email := "dis-" + auth.RandomToken()[:6] + "@test.local"
	admin := env.adminClient()
	token := tokenFromLink(t, admin.invite(email, roleViewer).Body["link"].(string))
	user := idpUser(email)
	r, _ := ssoSignIn(t, env.client(), m, user, token)
	expectSSOResult(t, "enroll", r, "/")

	expectStatus(t, "disable", admin.do("PATCH", "/api/v1/admin/users/"+env.userID(email),
		map[string]any{"disabled": true, "confirmCode": confirmCode(t, testTOTPSecret)}), http.StatusOK)
	r, _ = ssoSignIn(t, env.client(), m, user, "")
	expectSSOResult(t, "disabled user", r, "/login?sso_error=not_linked")
}

func TestSSONotConfigured(t *testing.T) {
	env := newTestEnv(t)
	c := env.client()
	expectStatus(t, "start", c.postForm("/api/v1/auth/oidc/start", url.Values{}), http.StatusNotFound)
	cfg := c.do("GET", "/api/v1/auth/config", nil)
	if sso, _ := cfg.Body["sso"].(map[string]any); sso["enabled"] != false {
		t.Errorf("sso config = %v, want disabled", cfg.Body["sso"])
	}
}
