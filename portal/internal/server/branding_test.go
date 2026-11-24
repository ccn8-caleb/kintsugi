package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestBrandingValidation(t *testing.T) {
	b := Branding{Name: "  Acme Ops  ", LoginMessage: " Authorised staff only.\r\nCall x123. "}
	if p := b.normalize(); len(p) > 0 || b.Name != "Acme Ops" || b.LoginMessage != "Authorised staff only.\nCall x123." {
		t.Errorf("normalize = %+v, %v", b, p)
	}
	bad := Branding{Name: "Two\nLines", LoginMessage: strings.Repeat("x", 501)}
	if p := strings.Join(bad.normalize(), "\n"); !strings.Contains(p, "line breaks") || !strings.Contains(p, "500") {
		t.Errorf("problems = %s", p)
	}
	empty := Branding{Name: " "}
	if p := empty.normalize(); len(p) == 0 {
		t.Error("an empty name should be rejected")
	}
}

func TestBrandingAPI(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	reset := func() { _, _ = env.pool.Exec(ctx, `DELETE FROM portal_settings WHERE key = 'branding'`) }
	reset()
	t.Cleanup(reset)

	anon := env.client()
	cfg := anon.do("GET", "/api/v1/auth/config", nil)
	if b, _ := cfg.Body["branding"].(map[string]any); b["name"] != "Kintsugi" || b["loginMessage"] != "" {
		t.Errorf("default branding = %s", cfg.Raw)
	}

	brand := map[string]any{"name": "Acme Ops", "loginMessage": "Authorised staff only."}
	expectStatus(t, "anonymous", anon.do("PUT", "/api/v1/settings/branding", brand), http.StatusUnauthorized)
	expectStatus(t, "operator", roleClient(t, env, roleOperator).do("PUT", "/api/v1/settings/branding", brand), http.StatusForbidden)
	expectStatus(t, "admin", env.adminClient().do("PUT", "/api/v1/settings/branding", brand), http.StatusOK)
	expectStatus(t, "invalid", env.adminClient().do("PUT", "/api/v1/settings/branding", map[string]any{"name": ""}), http.StatusBadRequest)

	cfg = anon.do("GET", "/api/v1/auth/config", nil)
	if b, _ := cfg.Body["branding"].(map[string]any); b["name"] != "Acme Ops" || b["loginMessage"] != "Authorised staff only." {
		t.Errorf("saved branding = %s", cfg.Raw)
	}
}
