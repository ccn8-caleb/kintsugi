package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPersonalAccessTokens(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	viewerEmail := env.createUser(roleViewer, testTOTPSecret)
	viewer := env.client()
	viewer.mustLogin(viewerEmail, testTOTPSecret)
	operator := roleClient(t, env, roleOperator)

	expectStatus(t, "no name", viewer.do("POST", "/api/v1/me/tokens", map[string]any{"name": " "}), http.StatusBadRequest)
	expectStatus(t, "too long", viewer.do("POST", "/api/v1/me/tokens", map[string]any{"name": "x", "expiresInDays": 400}), http.StatusBadRequest)
	r := viewer.do("POST", "/api/v1/me/tokens", map[string]any{"name": "VSCode on my laptop"})
	expectStatus(t, "create", r, http.StatusCreated)
	secret := r.Body["secret"].(string)
	tokenID := r.Body["token"].(map[string]any)["id"].(string)
	if !strings.HasPrefix(secret, "kpat_") || len(secret) != len("kpat_")+48 || strings.Contains(r.Raw, `"tokenHash"`) {
		t.Fatalf("create = %s", r.Raw)
	}
	list := viewer.do("GET", "/api/v1/me/tokens", nil)
	if strings.Contains(list.Raw, secret) || !strings.Contains(list.Raw, `"prefix":"`+secret[:11]+`"`) {
		t.Errorf("list must show the prefix, never the secret: %s", list.Raw)
	}

	// A cookie-less client with the token acts as the user, with the user's role.
	bearer := func(method, path string, body any) response {
		return env.client().do(method, path, body, "Authorization", "Bearer "+secret)
	}
	if me := bearer("GET", "/api/v1/me", nil); me.Status != http.StatusOK || me.Body["email"] != viewerEmail {
		t.Errorf("me via token = %d %s", me.Status, me.Raw)
	}
	expectStatus(t, "viewer route", bearer("GET", "/api/v1/policies", nil), http.StatusOK)
	expectStatus(t, "operator route with a viewer token", bearer("POST", "/api/v1/policy-changes",
		map[string]any{"action": "delete", "ruleId": "tf-required-tags"}), http.StatusForbidden)

	// Tokens can't manage tokens or users.
	expectStatus(t, "list tokens via token", bearer("GET", "/api/v1/me/tokens", nil), http.StatusForbidden)
	expectStatus(t, "create token via token", bearer("POST", "/api/v1/me/tokens", map[string]any{"name": "x"}), http.StatusForbidden)
	adminSecret := env.adminClient().do("POST", "/api/v1/me/tokens", map[string]any{"name": "admin"}).Body["secret"].(string)
	expectStatus(t, "admin users via token", env.client().do("GET", "/api/v1/admin/users", nil, "Authorization", "Bearer "+adminSecret), http.StatusForbidden)

	// Another user can't revoke it; its owner can, and it stops working at once.
	expectStatus(t, "other user revokes", operator.do("DELETE", "/api/v1/me/tokens/"+tokenID, nil), http.StatusNotFound)
	expectStatus(t, "revoke", viewer.do("DELETE", "/api/v1/me/tokens/"+tokenID, nil), http.StatusOK)
	expectStatus(t, "revoked token", bearer("GET", "/api/v1/me", nil), http.StatusUnauthorized)
	expectStatus(t, "revoke twice", viewer.do("DELETE", "/api/v1/me/tokens/"+tokenID, nil), http.StatusNotFound)

	// Expired tokens and disabled users don't authenticate.
	var userID string
	if err := env.pool.QueryRow(ctx, `SELECT id FROM users WHERE email = $1`, viewerEmail).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	_, expired, err := env.store.CreateAPIToken(ctx, userID, "old", time.Now().Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	expectStatus(t, "expired", env.client().do("GET", "/api/v1/me", nil, "Authorization", "Bearer "+expired), http.StatusUnauthorized)
	_, live, _ := env.store.CreateAPIToken(ctx, userID, "live", time.Now().Add(time.Hour))
	expectStatus(t, "live", env.client().do("GET", "/api/v1/me", nil, "Authorization", "Bearer "+live), http.StatusOK)
	if _, err := env.pool.Exec(ctx, `UPDATE users SET disabled_at = NOW() WHERE id = $1`, userID); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, "disabled user", env.client().do("GET", "/api/v1/me", nil, "Authorization", "Bearer "+live), http.StatusUnauthorized)
	expectStatus(t, "garbage", env.client().do("GET", "/api/v1/me", nil, "Authorization", "Bearer kpat_nope"), http.StatusUnauthorized)

	var n int
	_ = env.pool.QueryRow(ctx, `SELECT COUNT(*) FROM audit_logs WHERE action IN ('token.create', 'token.revoke') AND actor_email = $1`, viewerEmail).Scan(&n)
	if n != 2 {
		t.Errorf("audit entries for create and revoke = %d", n)
	}
}
