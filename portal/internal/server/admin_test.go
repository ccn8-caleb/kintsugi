package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
)

// adminClient returns a client signed in as the bootstrap admin.
func (e *testEnv) adminClient() *client {
	c := e.client()
	c.mustLogin(testAdminEmail, testTOTPSecret)
	return c
}

func confirmCode(t *testing.T, secret string) string {
	t.Helper()
	allowCodeReuse(t, secret)
	code, err := auth.TOTPCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// tokenFromLink extracts the raw token from an invitation link.
func tokenFromLink(t *testing.T, link string) string {
	t.Helper()
	_, token, ok := strings.Cut(link, "/invite#token=")
	if !ok || token == "" {
		t.Fatalf("unexpected invite link %q", link)
	}
	return token
}

func (e *testEnv) userID(email string) string {
	e.t.Helper()
	var id string
	if err := e.pool.QueryRow(context.Background(), `SELECT id FROM users WHERE lower(email) = lower($1)`, email).Scan(&id); err != nil {
		e.t.Fatalf("lookup %s: %v", email, err)
	}
	return id
}

func (c *client) invite(email, role string) response {
	c.t.Helper()
	return c.do("POST", "/api/v1/admin/invites", map[string]string{
		"email": email, "role": role, "confirmCode": confirmCode(c.t, testTOTPSecret),
	})
}

// enroll opens an invite link and completes it with a password and TOTP, returning the new TOTP secret.
func enroll(t *testing.T, c *client, token, password string) (string, response) {
	t.Helper()
	open := c.do("POST", "/api/v1/invites/open", map[string]string{"token": token})
	expectStatus(t, "open invite", open, http.StatusOK)
	totp, _ := open.Body["totp"].(map[string]any)
	secret, _ := totp["secret"].(string)
	if secret == "" || !strings.HasPrefix(totp["qr"].(string), "data:image/png;base64,") {
		t.Fatalf("open invite returned no TOTP secret/QR: %s", open.Raw)
	}
	accept := c.do("POST", "/api/v1/invites/accept", map[string]string{
		"token": token, "password": password, "totp": confirmCode(t, secret),
	})
	return secret, accept
}

func TestInviteEnrollmentFlow(t *testing.T) {
	env := newTestEnv(t)
	admin := env.adminClient()
	email := "New.Operator+" + auth.RandomToken()[:6] + "@Test.Local"

	r := admin.invite(email, roleOperator)
	expectStatus(t, "create invite", r, http.StatusCreated)
	link, _ := r.Body["link"].(string)
	if !strings.HasPrefix(link, env.cfg.PublicURL+"/invite#token=") {
		t.Fatalf("link %q does not use PUBLIC_URL", link)
	}
	token := tokenFromLink(t, link)

	// Opening twice keeps the same TOTP secret, so a reload doesn't break a scanned QR code.
	newUser := env.client()
	first := newUser.do("POST", "/api/v1/invites/open", map[string]string{"token": token})
	second := newUser.do("POST", "/api/v1/invites/open", map[string]string{"token": token})
	if first.Body["totp"].(map[string]any)["secret"] != second.Body["totp"].(map[string]any)["secret"] {
		t.Error("TOTP secret changed between opens")
	}
	if first.Body["email"] != strings.ToLower(email) {
		t.Errorf("invite email = %v, want lower-cased %s", first.Body["email"], strings.ToLower(email))
	}

	weak := newUser.do("POST", "/api/v1/invites/accept", map[string]string{"token": token, "password": "short", "totp": "123456"})
	expectStatus(t, "weak password", weak, http.StatusBadRequest)
	badCode := newUser.do("POST", "/api/v1/invites/accept", map[string]string{"token": token, "password": testPassword, "totp": "000000"})
	expectStatus(t, "wrong TOTP", badCode, http.StatusBadRequest)

	secret, accept := enroll(t, newUser, token, testPassword)
	expectStatus(t, "accept invite", accept, http.StatusOK)

	// Accepting signs the user in with the invited role.
	ov := newUser.do("GET", "/api/v1/overview", nil)
	expectStatus(t, "overview after enroll", ov, http.StatusOK)
	if role := ov.Body["operator"].(map[string]any)["role"]; role != roleOperator {
		t.Errorf("role = %v, want operator", role)
	}

	// The link is single-use.
	reuse := env.client().do("POST", "/api/v1/invites/open", map[string]string{"token": token})
	expectStatus(t, "reuse invite", reuse, http.StatusNotFound)

	// Normal password + TOTP login works afterwards (any email casing).
	fresh := env.client()
	fresh.mustLogin(strings.ToUpper(email), secret)
}

func TestAdminMutationsRequireStepUp(t *testing.T) {
	env := newTestEnv(t)
	admin := env.adminClient()
	r := admin.do("POST", "/api/v1/admin/invites", map[string]string{
		"email": "stepup-" + auth.RandomToken()[:6] + "@test.local", "role": roleViewer, "confirmCode": "000000",
	})
	expectStatus(t, "invite with wrong code", r, http.StatusForbidden)
	if r.Body["code"] != "step_up_failed" {
		t.Errorf("error code = %v, want step_up_failed", r.Body["code"])
	}
	r = admin.do("POST", "/api/v1/admin/invites", map[string]string{
		"email": "stepup2-" + auth.RandomToken()[:6] + "@test.local", "role": roleViewer,
	})
	expectStatus(t, "invite without code", r, http.StatusForbidden)
}

func TestNonAdminsCannotAdminister(t *testing.T) {
	env := newTestEnv(t)
	for _, role := range []string{roleViewer, roleOperator} {
		c := env.client()
		c.mustLogin(env.createUser(role, testTOTPSecret), testTOTPSecret)
		expectStatus(t, role+" list users", c.do("GET", "/api/v1/admin/users", nil), http.StatusForbidden)
		expectStatus(t, role+" invite", c.invite("x-"+auth.RandomToken()[:6]+"@test.local", roleAdmin), http.StatusForbidden)
		// Settings is open to every role (the Users tab and its API are admin-only).
		expectStatus(t, role+" settings page", c.do("GET", "/settings", nil), http.StatusOK)
	}
	for _, page := range []string{"/admin", "/admin.html"} {
		r := env.adminClient().do("GET", page, nil)
		if r.Status != http.StatusMovedPermanently || r.Header.Get("Location") != "/settings#users" {
			t.Errorf("GET %s: status %d location %q, want redirect to /settings#users", page, r.Status, r.Header.Get("Location"))
		}
	}
}

func TestDisableAndEnableUser(t *testing.T) {
	env := newTestEnv(t)
	admin := env.adminClient()
	email := env.createUser(roleViewer, testOtherSecret)
	user := env.client()
	user.mustLogin(email, testOtherSecret)

	patch := func(body map[string]any) response {
		body["confirmCode"] = confirmCode(t, testTOTPSecret)
		return admin.do("PATCH", "/api/v1/admin/users/"+env.userID(email), body)
	}

	expectStatus(t, "disable", patch(map[string]any{"disabled": true}), http.StatusOK)
	expectStatus(t, "existing session after disable", user.do("GET", "/api/v1/overview", nil), http.StatusUnauthorized)
	expectStatus(t, "login while disabled", env.client().login(email, testOtherSecret), http.StatusUnauthorized)

	expectStatus(t, "enable", patch(map[string]any{"disabled": false}), http.StatusOK)
	env.client().mustLogin(email, testOtherSecret)

	r := patch(map[string]any{"role": roleOperator})
	expectStatus(t, "promote", r, http.StatusOK)
	if r.Body["role"] != roleOperator {
		t.Errorf("role after promote = %v", r.Body["role"])
	}
	expectStatus(t, "invalid role", patch(map[string]any{"role": "superuser"}), http.StatusBadRequest)
}

func TestAdminCannotChangeOwnAccount(t *testing.T) {
	env := newTestEnv(t)
	admin := env.adminClient()
	self := env.userID(testAdminEmail)
	code := confirmCode(t, testTOTPSecret)
	expectStatus(t, "self demote", admin.do("PATCH", "/api/v1/admin/users/"+self,
		map[string]any{"role": roleViewer, "confirmCode": code}), http.StatusConflict)
	expectStatus(t, "self delete", admin.do("DELETE", "/api/v1/admin/users/"+self,
		map[string]any{"confirmCode": code}), http.StatusConflict)
	expectStatus(t, "self reset", admin.do("POST", "/api/v1/admin/users/"+self+"/reset",
		map[string]any{"confirmCode": code}), http.StatusConflict)
}

func TestAdminCanManageOtherAdmins(t *testing.T) {
	// The last-admin guard is defence in depth: admins cannot change their own
	// account, so whoever acts on another admin is itself an enabled admin.
	// Check the reachable behaviour and the guard's underlying count.
	env := newTestEnv(t)
	ctx := context.Background()
	target := env.createUser(roleAdmin, testOtherSecret)
	targetID := env.userID(target)
	admin := env.adminClient()

	r := admin.do("PATCH", "/api/v1/admin/users/"+targetID, map[string]any{"role": roleViewer, "confirmCode": confirmCode(t, testTOTPSecret)})
	expectStatus(t, "demote other admin", r, http.StatusOK)

	n, err := env.store.CountOtherActiveAdmins(ctx, env.userID(testAdminEmail))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `UPDATE users SET disabled_at = NOW() WHERE role = 'admin' AND email <> $1 AND disabled_at IS NULL`, testAdminEmail); err != nil {
		t.Fatal(err)
	}
	n2, _ := env.store.CountOtherActiveAdmins(ctx, env.userID(testAdminEmail))
	if n2 != 0 || n < n2 {
		t.Errorf("CountOtherActiveAdmins after disabling others = %d (before %d), want 0", n2, n)
	}
	if _, err := env.pool.Exec(ctx, `UPDATE users SET disabled_at = NULL WHERE role = 'admin'`); err != nil {
		t.Fatal(err)
	}
}

func TestResetCredentials(t *testing.T) {
	env := newTestEnv(t)
	admin := env.adminClient()
	email := env.createUser(roleViewer, testOtherSecret)
	user := env.client()
	user.mustLogin(email, testOtherSecret)

	r := admin.do("POST", "/api/v1/admin/users/"+env.userID(email)+"/reset",
		map[string]any{"confirmCode": confirmCode(t, testTOTPSecret)})
	expectStatus(t, "reset", r, http.StatusOK)
	token := tokenFromLink(t, r.Body["link"].(string))

	expectStatus(t, "old session after reset", user.do("GET", "/api/v1/overview", nil), http.StatusUnauthorized)
	expectStatus(t, "old credentials after reset", env.client().login(email, testOtherSecret), http.StatusUnauthorized)

	newPassword := "a brand new passphrase"
	secret, accept := enroll(t, env.client(), token, newPassword)
	expectStatus(t, "accept reset", accept, http.StatusOK)

	code := confirmCode(t, secret)
	login := env.client().do("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": newPassword, "totp": code})
	expectStatus(t, "login with new credentials", login, http.StatusOK)
}

func TestDeleteUserAndRevokeInvite(t *testing.T) {
	env := newTestEnv(t)
	admin := env.adminClient()
	email := env.createUser(roleViewer, testOtherSecret)
	id := env.userID(email)

	expectStatus(t, "delete", admin.do("DELETE", "/api/v1/admin/users/"+id,
		map[string]any{"confirmCode": confirmCode(t, testTOTPSecret)}), http.StatusOK)
	expectStatus(t, "login after delete", env.client().login(email, testOtherSecret), http.StatusUnauthorized)
	expectStatus(t, "delete again", admin.do("DELETE", "/api/v1/admin/users/"+id,
		map[string]any{"confirmCode": confirmCode(t, testTOTPSecret)}), http.StatusNotFound)
	expectStatus(t, "malformed id", admin.do("DELETE", "/api/v1/admin/users/not-a-uuid",
		map[string]any{"confirmCode": confirmCode(t, testTOTPSecret)}), http.StatusNotFound)

	inv := admin.invite("revoke-"+auth.RandomToken()[:6]+"@test.local", roleViewer)
	expectStatus(t, "invite", inv, http.StatusCreated)
	token := tokenFromLink(t, inv.Body["link"].(string))
	inviteID := inv.Body["invite"].(map[string]any)["id"].(string)
	expectStatus(t, "revoke", admin.do("DELETE", "/api/v1/admin/invites/"+inviteID, nil), http.StatusOK)
	expectStatus(t, "open revoked", env.client().do("POST", "/api/v1/invites/open", map[string]string{"token": token}), http.StatusNotFound)

	list := admin.do("GET", "/api/v1/admin/users", nil)
	expectStatus(t, "list", list, http.StatusOK)
	if strings.Contains(list.Raw, "pending_totp_secret") || strings.Contains(list.Raw, "PasswordHash") {
		t.Error("admin listing leaks secrets")
	}
}

func TestInviteForExistingEmailRejected(t *testing.T) {
	env := newTestEnv(t)
	expectStatus(t, "invite existing", env.adminClient().invite(strings.ToUpper(testAdminEmail), roleViewer), http.StatusConflict)
}

func TestInviteTokenGuessingIsLimited(t *testing.T) {
	env := newTestEnv(t)
	c := env.client()
	for i := 0; i < 10; i++ {
		r := c.do("POST", "/api/v1/invites/open", map[string]string{"token": auth.RandomToken()})
		expectStatus(t, "bad token", r, http.StatusNotFound)
	}
	r := c.do("POST", "/api/v1/invites/open", map[string]string{"token": auth.RandomToken()})
	expectStatus(t, "11th bad token", r, http.StatusTooManyRequests)
}

func TestSSOOnlyUserStepUpUsesSessionAge(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	email := env.createUser(roleAdmin, testOtherSecret)
	c := env.client()
	c.mustLogin(email, testOtherSecret)
	// Turn this admin into an SSO-only user (no local TOTP).
	if _, err := env.pool.Exec(ctx, `UPDATE users SET totp_secret = NULL, totp_enabled = FALSE WHERE email = $1`, email); err != nil {
		t.Fatal(err)
	}
	invite := func() response {
		return c.do("POST", "/api/v1/admin/invites", map[string]string{"email": "sso-" + auth.RandomToken()[:6] + "@test.local", "role": roleViewer})
	}
	expectStatus(t, "fresh session", invite(), http.StatusCreated)

	if _, err := env.pool.Exec(ctx, `UPDATE sessions SET created_at = NOW() - INTERVAL '1 hour' WHERE user_id = $1`, env.userID(email)); err != nil {
		t.Fatal(err)
	}
	r := invite()
	expectStatus(t, "old session", r, http.StatusForbidden)
	if r.Body["code"] != "reauth_required" {
		t.Errorf("code = %v, want reauth_required", r.Body["code"])
	}
}
