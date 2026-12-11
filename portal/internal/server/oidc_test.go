package server

import (
	"encoding/json"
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

// startMockIdP starts an in-process OIDC provider.
func startMockIdP(t *testing.T) *mockoidc.MockOIDC {
	t.Helper()
	m, err := mockoidc.Run()
	if err != nil {
		t.Fatalf("start mock OIDC provider: %v", err)
	}
	t.Cleanup(func() { _ = m.Shutdown() })
	return m
}

func providerConfig(id string, m *mockoidc.MockOIDC) config.OIDCProvider {
	return config.OIDCProvider{
		ID:           id,
		DisplayName:  "Mock " + id,
		IssuerURL:    m.Issuer(),
		ClientID:     m.ClientID,
		ClientSecret: m.ClientSecret,
		Scopes:       []string{"openid", "email", "profile"},
		SubjectClaim: "sub",
	}
}

// ssoEnv starts one mock provider (ID "mock") and a portal configured to use it.
func ssoEnv(t *testing.T, mutate ...func(*config.Config)) (*testEnv, *mockoidc.MockOIDC) {
	t.Helper()
	m := startMockIdP(t)
	env := newTestEnv(t, append([]func(*config.Config){func(c *config.Config) {
		c.OIDCProviders = []config.OIDCProvider{providerConfig("mock", m)}
	}}, mutate...)...)
	return env, m
}

// claimUser is a mock IdP user with extra ID token claims (e.g. amr, oid).
type claimUser struct {
	*mockoidc.MockUser
	extra map[string]any
}

func (u claimUser) Claims(_ []string, c *mockoidc.IDTokenClaims) (jwt.Claims, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	claims := jwt.MapClaims{}
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil, err
	}
	claims["email"] = u.Email
	for k, v := range u.extra {
		claims[k] = v
	}
	return claims, nil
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

// ssoRedirect drives start → provider and returns the callback URL the
// provider sends the browser to, or the start response if it didn't redirect
// to the provider.
func ssoRedirect(t *testing.T, c *client, m *mockoidc.MockOIDC, providerID string, user mockoidc.User, inviteToken string) (string, response) {
	t.Helper()
	form := url.Values{}
	if inviteToken != "" {
		form.Set("invite", inviteToken)
	}
	start := c.postForm(oidcPathPrefix+providerID+"/start", form)
	loc := start.Header.Get("Location")
	if start.Status != http.StatusSeeOther || !strings.HasPrefix(loc, m.AuthorizationEndpoint()) {
		return "", start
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
	return callback, start
}

// ssoSignIn runs the whole browser flow and returns the portal's final response
// plus the callback URL (for replay tests).
func ssoSignIn(t *testing.T, c *client, m *mockoidc.MockOIDC, providerID string, user mockoidc.User, inviteToken string) (response, string) {
	t.Helper()
	callback, start := ssoRedirect(t, c, m, providerID, user, inviteToken)
	if callback == "" {
		return start, ""
	}
	return c.rawGet(callback), callback
}

func expectSSOResult(t *testing.T, what string, r response, wantLocation string) {
	t.Helper()
	if r.Status != http.StatusSeeOther || r.Header.Get("Location") != wantLocation {
		t.Errorf("%s: got %d → %q, want 303 → %q (%s)", what, r.Status, r.Header.Get("Location"), wantLocation, r.Raw)
	}
}

func inviteToken(t *testing.T, env *testEnv, email, role string) string {
	t.Helper()
	r := env.adminClient().invite(email, role)
	expectStatus(t, "invite "+email, r, http.StatusCreated)
	return tokenFromLink(t, r.Body["link"].(string))
}

func TestSSOInviteThenSignIn(t *testing.T) {
	env, m := ssoEnv(t)
	email := "sso-" + auth.RandomToken()[:6] + "@test.local"
	token := inviteToken(t, env, email, roleOperator)
	user := idpUser(strings.ToUpper(email)) // provider email casing shouldn't matter

	c := env.client()
	r, _ := ssoSignIn(t, c, m, "mock", user, token)
	expectSSOResult(t, "accept invite via SSO", r, "/")
	ov := c.do("GET", "/api/v1/overview", nil)
	expectStatus(t, "overview after SSO enroll", ov, http.StatusOK)
	if role := ov.Body["operator"].(map[string]any)["role"]; role != roleOperator {
		t.Errorf("role = %v, want operator", role)
	}

	expectStatus(t, "reuse invite", env.client().do("POST", "/api/v1/invites/open", map[string]string{"token": token}), http.StatusNotFound)

	// Later sign-ins match on the subject — even if the email changes at the IdP.
	user.Email = "renamed@elsewhere.example"
	r, _ = ssoSignIn(t, env.client(), m, "mock", user, "")
	expectSSOResult(t, "returning SSO sign-in", r, "/")

	expectStatus(t, "password login for SSO-only user",
		env.client().do("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": "", "totp": "000000"}),
		http.StatusUnauthorized)

	list := env.adminClient().do("GET", "/api/v1/admin/users", nil)
	names, _ := list.Body["providerNames"].(map[string]any)
	if names["oidc:"+m.Issuer()] != "Mock mock" {
		t.Errorf("providerNames = %v, want display name for the mock issuer", names)
	}
}

func TestSSOUnknownSubjectIsRejected(t *testing.T) {
	env, m := ssoEnv(t)
	// Same email as an existing user: must NOT be linked by email.
	r, _ := ssoSignIn(t, env.client(), m, "mock", idpUser(testAdminEmail), "")
	expectSSOResult(t, "unlinked identity", r, "/login?sso_error=not_linked")
}

func TestSSOInviteEmailMismatch(t *testing.T) {
	env, m := ssoEnv(t)
	token := inviteToken(t, env, "intended-"+auth.RandomToken()[:6]+"@test.local", roleViewer)
	r, _ := ssoSignIn(t, env.client(), m, "mock", idpUser("someone-else@test.local"), token)
	expectSSOResult(t, "mismatched email", r, "/login?sso_error=invite_email_mismatch")
	expectStatus(t, "invite still open", env.client().do("POST", "/api/v1/invites/open", map[string]string{"token": token}), http.StatusOK)
}

// An ID token without an email can't be checked against the invitation, so the
// invitation is refused and stays open (Entra users without a mailbox send none).
func TestSSOInviteWithoutEmailIsRefused(t *testing.T) {
	env, m := ssoEnv(t)
	token := inviteToken(t, env, "noemail-"+auth.RandomToken()[:6]+"@test.local", roleViewer)
	r, _ := ssoSignIn(t, env.client(), m, "mock", claimUser{idpUser(""), map[string]any{"email": nil}}, token)
	expectSSOResult(t, "no email claim", r, "/login?sso_error=invite_email_missing")
	expectStatus(t, "invite still open", env.client().do("POST", "/api/v1/invites/open", map[string]string{"token": token}), http.StatusOK)
}

func TestSSOStateIsBoundAndSingleUse(t *testing.T) {
	env, m := ssoEnv(t)
	email := "state-" + auth.RandomToken()[:6] + "@test.local"
	token := inviteToken(t, env, email, roleViewer)

	c := env.client()
	r, callback := ssoSignIn(t, c, m, "mock", idpUser(email), token)
	expectSSOResult(t, "first callback", r, "/")
	expectSSOResult(t, "replay", c.rawGet(callback), "/login?sso_error=state_mismatch")
	expectSSOResult(t, "other browser", env.client().rawGet(callback), "/login?sso_error=state_mismatch")
}

func TestSSOProviderErrorAndBadInvite(t *testing.T) {
	env, _ := ssoEnv(t)
	c := env.client()
	r := c.rawGet(env.http.URL + oidcCallbackPath("mock") + "?error=access_denied&state=x")
	expectSSOResult(t, "provider error", r, "/login?sso_error=provider_error")

	r = c.postForm(oidcPathPrefix+"mock/start", url.Values{"invite": {auth.RandomToken()}})
	expectSSOResult(t, "start with bad invite", r, "/login?sso_error=invite_invalid")

	expectStatus(t, "unknown provider", c.postForm(oidcPathPrefix+"nope/start", url.Values{}), http.StatusNotFound)
}

func TestSSORequiredMFAClaim(t *testing.T) {
	env, m := ssoEnv(t, func(c *config.Config) { c.OIDCProviders[0].RequiredAMR = "mfa" })
	email := "mfa-" + auth.RandomToken()[:6] + "@test.local"
	token := inviteToken(t, env, email, roleViewer)
	base := idpUser(email)

	r, _ := ssoSignIn(t, env.client(), m, "mock", claimUser{base, map[string]any{"amr": []string{"pwd"}}}, token)
	expectSSOResult(t, "no mfa in amr", r, "/login?sso_error=mfa_required")
	r, _ = ssoSignIn(t, env.client(), m, "mock", claimUser{base, map[string]any{"amr": []string{"pwd", "mfa"}}}, token)
	expectSSOResult(t, "mfa in amr", r, "/")
}

func TestSSOSubjectClaim(t *testing.T) {
	// Like Entra ID with SUBJECT_CLAIM=oid: "sub" differs per app registration,
	// "oid" is the stable user ID.
	env, m := ssoEnv(t, func(c *config.Config) { c.OIDCProviders[0].SubjectClaim = "oid" })
	email := "oid-" + auth.RandomToken()[:6] + "@test.local"
	token := inviteToken(t, env, email, roleViewer)
	oid := "00000000-aaaa-bbbb-cccc-" + auth.RandomToken()[:12]

	r, _ := ssoSignIn(t, env.client(), m, "mock", claimUser{idpUser(email), map[string]any{"oid": oid}}, token)
	expectSSOResult(t, "enroll with oid", r, "/")

	// A different "sub" with the same oid is the same person.
	r, _ = ssoSignIn(t, env.client(), m, "mock", claimUser{idpUser(email), map[string]any{"oid": oid}}, "")
	expectSSOResult(t, "same oid, new sub", r, "/")

	// Missing oid is rejected, not silently matched.
	r, _ = ssoSignIn(t, env.client(), m, "mock", idpUser(email), "")
	expectSSOResult(t, "no oid claim", r, "/login?sso_error=invalid_token")
}

func TestSSODisabledUserCannotSignIn(t *testing.T) {
	env, m := ssoEnv(t)
	email := "dis-" + auth.RandomToken()[:6] + "@test.local"
	token := inviteToken(t, env, email, roleViewer)
	user := idpUser(email)
	r, _ := ssoSignIn(t, env.client(), m, "mock", user, token)
	expectSSOResult(t, "enroll", r, "/")

	expectStatus(t, "disable", env.adminClient().do("PATCH", "/api/v1/admin/users/"+env.userID(email),
		map[string]any{"disabled": true, "confirmCode": confirmCode(t, testTOTPSecret)}), http.StatusOK)
	r, _ = ssoSignIn(t, env.client(), m, "mock", user, "")
	expectSSOResult(t, "disabled user", r, "/login?sso_error=not_linked")
}

func TestSSONotConfigured(t *testing.T) {
	env := newTestEnv(t)
	c := env.client()
	expectStatus(t, "start", c.postForm(oidcPathPrefix+"mock/start", url.Values{}), http.StatusNotFound)
	cfg := c.do("GET", "/api/v1/auth/config", nil)
	if sso, _ := cfg.Body["sso"].(map[string]any); sso["enabled"] != false {
		t.Errorf("sso config = %v, want disabled", cfg.Body["sso"])
	}
}

// multiSSOEnv runs two providers side by side, like Authentik + Microsoft 365.
func multiSSOEnv(t *testing.T) (*testEnv, *mockoidc.MockOIDC, *mockoidc.MockOIDC) {
	t.Helper()
	authentik, microsoft := startMockIdP(t), startMockIdP(t)
	env := newTestEnv(t, func(c *config.Config) {
		c.OIDCProviders = []config.OIDCProvider{providerConfig("authentik", authentik), providerConfig("microsoft", microsoft)}
	})
	return env, authentik, microsoft
}

func TestSSOMultipleProviders(t *testing.T) {
	env, authentik, microsoft := multiSSOEnv(t)

	cfg := env.client().do("GET", "/api/v1/auth/config", nil)
	providers, _ := cfg.Body["sso"].(map[string]any)["providers"].([]any)
	if len(providers) != 2 || providers[0].(map[string]any)["id"] != "authentik" || providers[1].(map[string]any)["id"] != "microsoft" {
		t.Fatalf("auth config providers = %v", providers)
	}

	email := "multi-" + auth.RandomToken()[:6] + "@test.local"
	user := idpUser(email)
	r, _ := ssoSignIn(t, env.client(), authentik, "authentik", user, inviteToken(t, env, email, roleViewer))
	expectSSOResult(t, "enroll via authentik", r, "/")

	// Identities are per provider: the same subject at another issuer is a different person.
	r, _ = ssoSignIn(t, env.client(), microsoft, "microsoft", user, "")
	expectSSOResult(t, "same subject at other provider", r, "/login?sso_error=not_linked")
}

func TestSSOCallbackCannotSwitchProvider(t *testing.T) {
	env, authentik, _ := multiSSOEnv(t)
	email := "mixup-" + auth.RandomToken()[:6] + "@test.local"
	c := env.client()
	callback, _ := ssoRedirect(t, c, authentik, "authentik", idpUser(email), inviteToken(t, env, email, roleViewer))
	if callback == "" {
		t.Fatal("no callback URL")
	}
	// Deliver authentik's code and state to the microsoft callback.
	swapped := strings.Replace(callback, oidcCallbackPath("authentik"), oidcCallbackPath("microsoft"), 1)
	expectSSOResult(t, "callback via other provider", c.rawGet(swapped), "/login?sso_error=state_mismatch")
}

// TestSSOLinkSecondProviderViaReset covers migrating a user from one provider
// to another: an admin "Reset Sign-in" link lets the user add the new provider
// while their existing SSO identity keeps working.
func TestSSOLinkSecondProviderViaReset(t *testing.T) {
	env, authentik, microsoft := multiSSOEnv(t)
	email := "migrate-" + auth.RandomToken()[:6] + "@test.local"
	akUser, msUser := idpUser(email), idpUser(email)

	r, _ := ssoSignIn(t, env.client(), authentik, "authentik", akUser, inviteToken(t, env, email, roleOperator))
	expectSSOResult(t, "enroll via authentik", r, "/")

	reset := env.adminClient().do("POST", "/api/v1/admin/users/"+env.userID(email)+"/reset",
		map[string]any{"confirmCode": confirmCode(t, testTOTPSecret)})
	expectStatus(t, "reset link", reset, http.StatusOK)
	link := tokenFromLink(t, reset.Body["link"].(string))

	r, _ = ssoSignIn(t, env.client(), microsoft, "microsoft", msUser, link)
	expectSSOResult(t, "link microsoft via reset link", r, "/")

	for name, p := range map[string]struct {
		m    *mockoidc.MockOIDC
		user *mockoidc.MockUser
	}{"authentik": {authentik, akUser}, "microsoft": {microsoft, msUser}} {
		c := env.client()
		r, _ := ssoSignIn(t, c, p.m, name, p.user, "")
		expectSSOResult(t, "sign in via "+name, r, "/")
		ov := c.do("GET", "/api/v1/overview", nil)
		if role := ov.Body["operator"].(map[string]any)["role"]; role != roleOperator {
			t.Errorf("%s: role = %v, want operator (same account)", name, role)
		}
	}
}
