package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/ccn8-caleb/kintsugi/portal/internal/config"
)

func TestRoleEnforcement(t *testing.T) {
	env := newTestEnv(t)
	cases := []struct {
		role                string
		overview, mutations int
	}{
		{roleViewer, http.StatusOK, http.StatusForbidden},
		{roleOperator, http.StatusOK, http.StatusOK},
		{roleAdmin, http.StatusOK, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.role, func(t *testing.T) {
			c := env.client()
			c.mustLogin(env.createUser(tc.role, testTOTPSecret), testTOTPSecret)
			expectStatus(t, "overview", c.do("GET", "/api/v1/overview", nil), tc.overview)
			me := c.do("GET", "/api/v1/me", nil)
			expectStatus(t, "me", me, http.StatusOK)
			if me.Body["role"] != tc.role {
				t.Errorf("me role = %v, want %s", me.Body["role"], tc.role)
			}
			expectStatus(t, "rotate", c.do("POST", "/api/v1/secrets/rotate", map[string]string{"key": "K", "value": "V"}), tc.mutations)
			expectStatus(t, "audit run", c.do("POST", "/api/v1/audit/run", nil), tc.mutations)
		})
	}
}

func TestUnauthenticatedAccess(t *testing.T) {
	env := newTestEnv(t)
	c := env.client()
	expectStatus(t, "overview", c.do("GET", "/api/v1/overview", nil), http.StatusUnauthorized)
	expectStatus(t, "me", c.do("GET", "/api/v1/me", nil), http.StatusUnauthorized)
	expectStatus(t, "rotate", c.do("POST", "/api/v1/secrets/rotate", map[string]string{"key": "K", "value": "V"}), http.StatusUnauthorized)
	r := c.do("GET", "/", nil)
	expectStatus(t, "index page", r, http.StatusSeeOther)
	if loc := r.Header.Get("Location"); loc != "/login" {
		t.Errorf("redirect to %q, want /login", loc)
	}
	expectStatus(t, "login page", c.do("GET", "/login", nil), http.StatusOK)
	expectStatus(t, "invite page", c.do("GET", "/invite", nil), http.StatusOK)
	expectStatus(t, "admin page", c.do("GET", "/admin", nil), http.StatusSeeOther)
	expectStatus(t, "admin API", c.do("GET", "/api/v1/admin/users", nil), http.StatusUnauthorized)
}

func TestCrossOriginRequestsRejected(t *testing.T) {
	env := newTestEnv(t)
	c := env.client()
	c.mustLogin(testAdminEmail, testTOTPSecret)

	r := c.do("POST", "/api/v1/secrets/rotate", map[string]string{"key": "K", "value": "V"},
		"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site")
	expectStatus(t, "cross-site POST", r, http.StatusForbidden)

	r = c.do("POST", "/api/v1/secrets/rotate", map[string]string{"key": "K", "value": "V"},
		"Origin", env.http.URL, "Sec-Fetch-Site", "same-origin")
	expectStatus(t, "same-origin POST", r, http.StatusOK)

	// The CLI sends neither header and must keep working.
	r = c.do("POST", "/api/v1/cli/report", map[string]string{"command": "ci"}, "Authorization", "Bearer "+testCLIToken)
	expectStatus(t, "CLI report", r, http.StatusOK)
}

func TestLoginLockout(t *testing.T) {
	env := newTestEnv(t)
	email := env.createUser(roleViewer, testTOTPSecret)
	c := env.client()

	for i := 0; i < 5; i++ {
		r := c.do("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": "wrong", "totp": "000000"})
		expectStatus(t, "wrong password", r, http.StatusUnauthorized)
	}
	r := c.login(email, testTOTPSecret)
	expectStatus(t, "correct login while locked", r, http.StatusTooManyRequests)
	if r.Header.Get("Retry-After") == "" {
		t.Error("429 without Retry-After")
	}

	// Lockout is per account: another user from the same client is unaffected.
	other := env.createUser(roleViewer, testTOTPSecret)
	expectStatus(t, "other account", c.login(other, testTOTPSecret), http.StatusOK)
}

func TestWrongTOTPCountsAsFailure(t *testing.T) {
	env := newTestEnv(t)
	email := env.createUser(roleViewer, testTOTPSecret)
	c := env.client()
	for i := 0; i < 5; i++ {
		c.do("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": testPassword, "totp": "000000"})
	}
	expectStatus(t, "after 5 bad codes", c.login(email, testTOTPSecret), http.StatusTooManyRequests)
}

func TestDevBypassCode(t *testing.T) {
	email := ""
	env := newTestEnv(t, func(c *config.Config) { c.Bypass2FA = true; c.DevMode = true })
	email = env.createUser(roleViewer, testTOTPSecret)
	c := env.client()
	r := c.do("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": testPassword, "totp": "000000"})
	expectStatus(t, "bypass code with bypass on", r, http.StatusOK)

	env2 := newTestEnv(t)
	r = env2.client().do("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": testPassword, "totp": "000000"})
	expectStatus(t, "bypass code with bypass off", r, http.StatusUnauthorized)
}

func TestSessionIdleTimeout(t *testing.T) {
	env := newTestEnv(t)
	email := env.createUser(roleViewer, testTOTPSecret)
	c := env.client()
	c.mustLogin(email, testTOTPSecret)
	expectStatus(t, "fresh session", c.do("GET", "/api/v1/overview", nil), http.StatusOK)

	_, err := env.pool.Exec(context.Background(), `
		UPDATE sessions SET last_seen_at = NOW() - INTERVAL '2 hours'
		WHERE user_id = (SELECT id FROM users WHERE email = $1)`, email)
	if err != nil {
		t.Fatal(err)
	}
	expectStatus(t, "idle session", c.do("GET", "/api/v1/overview", nil), http.StatusUnauthorized)

	n, err := env.store.DeleteStaleSessions(context.Background(), testSessionIdle)
	if err != nil || n < 1 {
		t.Errorf("DeleteStaleSessions = %d, %v; want >= 1 removed", n, err)
	}
}

func TestLogoutEndsSession(t *testing.T) {
	env := newTestEnv(t)
	c := env.client()
	c.mustLogin(testAdminEmail, testTOTPSecret)
	expectStatus(t, "logout", c.do("POST", "/api/v1/auth/logout", nil), http.StatusOK)
	expectStatus(t, "after logout", c.do("GET", "/api/v1/overview", nil), http.StatusUnauthorized)
}

func TestSessionCookieAndHeaders(t *testing.T) {
	env := newTestEnv(t, func(c *config.Config) { c.CookieSecure = true })
	r := env.client().login(testAdminEmail, testTOTPSecret)
	expectStatus(t, "login", r, http.StatusOK)

	cookie := r.Header.Get("Set-Cookie")
	for _, attr := range []string{"HttpOnly", "Secure", "SameSite=Lax"} {
		if !strings.Contains(cookie, attr) {
			t.Errorf("session cookie missing %s: %s", attr, cookie)
		}
	}
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Cache-Control":          "no-store",
	} {
		if got := r.Header.Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}
