package config

import (
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

var allVars = []string{
	"KINTSUGI_DEV_MODE", "DEV_BYPASS_2FA", "PORT", "PUBLIC_URL", "DATABASE_URL",
	"ADMIN_EMAIL", "ADMIN_PASSWORD", "ADMIN_TOTP_SECRET", "CLI_API_TOKEN",
	"COOKIE_SECURE", "SESSION_IDLE_TIMEOUT",
	"OIDC_ISSUER_URL", "OIDC_CLIENT_ID", "OIDC_CLIENT_SECRET", "OIDC_DISPLAY_NAME", "OIDC_SCOPES", "OIDC_REQUIRED_AMR",
}

// setEnv clears every variable Load reads, then applies vars.
func setEnv(t *testing.T, vars map[string]string) {
	t.Helper()
	for _, k := range allVars {
		t.Setenv(k, "")
	}
	for k, v := range vars {
		t.Setenv(k, v)
	}
}

func prodEnv(extra map[string]string) map[string]string {
	vars := map[string]string{
		"ADMIN_PASSWORD":    "a-real-password",
		"ADMIN_TOTP_SECRET": "JBSWY3DPEHPK3PXP",
		"CLI_API_TOKEN":     "real-token",
		"DATABASE_URL":      "postgres://u:p@db/kintsugi",
		"PUBLIC_URL":        "https://portal.example.com/",
	}
	for k, v := range extra {
		vars[k] = v
	}
	return vars
}

func load(t *testing.T) (Config, error) {
	t.Helper()
	return Load(slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestMissingSecretsOutsideDevMode(t *testing.T) {
	setEnv(t, nil)
	_, err := load(t)
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, name := range []string{"ADMIN_PASSWORD", "ADMIN_TOTP_SECRET", "CLI_API_TOKEN", "DATABASE_URL", "PUBLIC_URL"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not mention %s: %v", name, err)
		}
	}
}

func TestProductionDefaults(t *testing.T) {
	setEnv(t, prodEnv(nil))
	cfg, err := load(t)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.CookieSecure {
		t.Error("CookieSecure should default to true outside dev mode")
	}
	if cfg.PublicURL != "https://portal.example.com" {
		t.Errorf("PublicURL = %q, want trailing slash trimmed", cfg.PublicURL)
	}
	if cfg.SessionIdleTimeout != time.Hour || cfg.Port != "9500" {
		t.Errorf("idle=%v port=%s", cfg.SessionIdleTimeout, cfg.Port)
	}
	if cfg.OIDC.Enabled() {
		t.Error("OIDC enabled without OIDC_ISSUER_URL")
	}
}

func TestDevModeDefaults(t *testing.T) {
	setEnv(t, map[string]string{"KINTSUGI_DEV_MODE": "true", "DEV_BYPASS_2FA": "true"})
	cfg, err := load(t)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CookieSecure || !cfg.Bypass2FA || cfg.AdminPassword == "" || cfg.PublicURL != "http://localhost:9500" {
		t.Errorf("unexpected dev config: %+v", cfg)
	}
}

func TestInvalidSettings(t *testing.T) {
	cases := map[string]map[string]string{
		"bypass without dev mode": prodEnv(map[string]string{"DEV_BYPASS_2FA": "true"}),
		"bad COOKIE_SECURE":       prodEnv(map[string]string{"COOKIE_SECURE": "maybe"}),
		"bad idle timeout":        prodEnv(map[string]string{"SESSION_IDLE_TIMEOUT": "-5m"}),
		"relative PUBLIC_URL":     prodEnv(map[string]string{"PUBLIC_URL": "portal.example.com"}),
		"OIDC without client":     prodEnv(map[string]string{"OIDC_ISSUER_URL": "https://idp.example"}),
		"OIDC without openid":     prodEnv(map[string]string{"OIDC_ISSUER_URL": "https://idp.example", "OIDC_CLIENT_ID": "c", "OIDC_CLIENT_SECRET": "s", "OIDC_SCOPES": "email profile"}),
		"OIDC relative issuer":    prodEnv(map[string]string{"OIDC_ISSUER_URL": "idp.example", "OIDC_CLIENT_ID": "c", "OIDC_CLIENT_SECRET": "s"}),
	}
	for name, vars := range cases {
		t.Run(name, func(t *testing.T) {
			setEnv(t, vars)
			if _, err := load(t); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestOIDCConfig(t *testing.T) {
	setEnv(t, prodEnv(map[string]string{
		"OIDC_ISSUER_URL":    "https://login.example.com/tenant/v2.0",
		"OIDC_CLIENT_ID":     "client",
		"OIDC_CLIENT_SECRET": "secret",
		"OIDC_DISPLAY_NAME":  "Entra ID",
		"OIDC_REQUIRED_AMR":  "mfa",
	}))
	cfg, err := load(t)
	if err != nil {
		t.Fatal(err)
	}
	o := cfg.OIDC
	if !o.Enabled() || o.DisplayName != "Entra ID" || o.RequiredAMR != "mfa" ||
		strings.Join(o.Scopes, " ") != "openid email profile" {
		t.Errorf("unexpected OIDC config: %+v", o)
	}
}
