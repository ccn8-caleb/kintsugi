// Package config loads the portal server's configuration from the environment
// exactly once at startup.
package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Well-known local development defaults. They are only ever used when
// KINTSUGI_DEV_MODE=true, and each use logs a warning.
const (
	devAdminPassword   = "kintsugi-dev"
	devAdminTOTPSecret = "JBSWY3DPEHPK3PXP"
	devCLIToken        = "kintsugi-local-cli-token"
	devDatabaseURL     = "postgres://kintsugi:localdevpassword@localhost:5432/kintsugi_portal?sslmode=disable"
)

type Config struct {
	// DevMode allows the well-known local defaults above and the 2FA bypass.
	DevMode bool
	// Bypass2FA accepts "000000" as a TOTP code for every user. Requires DevMode.
	Bypass2FA bool

	Port string
	// PublicURL is the externally reachable base URL (no trailing slash), used
	// to build invitation links and the OIDC redirect URL.
	PublicURL   string
	DatabaseURL string
	GrafanaURL  string
	RepoRoot    string

	// Bootstrap admin, created on first start if the email does not exist yet.
	AdminEmail      string
	AdminPassword   string
	AdminTOTPSecret string

	// CLIToken authenticates kintsugi-audit report uploads.
	CLIToken string

	// CookieSecure marks the session cookie HTTPS-only. Defaults to true
	// outside dev mode; override with COOKIE_SECURE=true|false.
	CookieSecure bool
	// SessionIdleTimeout ends a session after this long without requests.
	SessionIdleTimeout time.Duration

	// OIDC single sign-on; disabled when IssuerURL is empty.
	OIDC OIDCConfig
}

type OIDCConfig struct {
	IssuerURL    string   // OIDC_ISSUER_URL, e.g. https://login.microsoftonline.com/<tenant>/v2.0
	ClientID     string   // OIDC_CLIENT_ID
	ClientSecret string   // OIDC_CLIENT_SECRET
	DisplayName  string   // OIDC_DISPLAY_NAME, shown on the sign-in button (default "SSO")
	Scopes       []string // OIDC_SCOPES, space-separated (default "openid email profile")
	// RequiredAMR, if set, must appear in the ID token's "amr" claim (e.g. "mfa")
	// so the portal only accepts sign-ins where the provider enforced MFA.
	RequiredAMR string // OIDC_REQUIRED_AMR
}

func (o OIDCConfig) Enabled() bool { return o.IssuerURL != "" }

// Load reads the configuration. Outside dev mode, every missing secret is
// collected and reported in a single error.
func Load(logger *slog.Logger) (Config, error) {
	cfg := Config{
		DevMode:    os.Getenv("KINTSUGI_DEV_MODE") == "true",
		Bypass2FA:  os.Getenv("DEV_BYPASS_2FA") == "true",
		Port:       envOrDefault("PORT", "9500"),
		GrafanaURL: envOrDefault("GRAFANA_URL", "http://localhost:3000"),
		RepoRoot:   envOrDefault("KINTSUGI_REPO_ROOT", filepath.Clean("..")),
		AdminEmail: envOrDefault("ADMIN_EMAIL", "admin@kintsugi.local"),
	}
	if cfg.Bypass2FA && !cfg.DevMode {
		return Config{}, fmt.Errorf("DEV_BYPASS_2FA=true requires KINTSUGI_DEV_MODE=true")
	}

	cfg.CookieSecure = !cfg.DevMode
	if v := os.Getenv("COOKIE_SECURE"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("COOKIE_SECURE: %w", err)
		}
		cfg.CookieSecure = b
	}
	if !cfg.CookieSecure && !cfg.DevMode {
		logger.Warn("COOKIE_SECURE=false outside dev mode: session cookies will be sent over plain HTTP")
	}

	idle, err := time.ParseDuration(envOrDefault("SESSION_IDLE_TIMEOUT", "1h"))
	if err != nil || idle <= 0 {
		return Config{}, fmt.Errorf("SESSION_IDLE_TIMEOUT must be a positive duration like 30m or 1h")
	}
	cfg.SessionIdleTimeout = idle

	s := secretLoader{logger: logger, devMode: cfg.DevMode}
	cfg.AdminPassword = s.get("ADMIN_PASSWORD", devAdminPassword)
	cfg.AdminTOTPSecret = s.get("ADMIN_TOTP_SECRET", devAdminTOTPSecret)
	cfg.CLIToken = s.get("CLI_API_TOKEN", devCLIToken)
	cfg.DatabaseURL = s.get("DATABASE_URL", devDatabaseURL)
	cfg.PublicURL = strings.TrimRight(s.get("PUBLIC_URL", "http://localhost:"+cfg.Port), "/")
	if len(s.missing) > 0 {
		return Config{}, fmt.Errorf("required settings are not set: %s (set them, or set KINTSUGI_DEV_MODE=true to use local dev defaults)",
			strings.Join(s.missing, ", "))
	}

	if u, err := url.Parse(cfg.PublicURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Config{}, fmt.Errorf("PUBLIC_URL must be an absolute http(s) URL, got %q", cfg.PublicURL)
	}

	oidc, err := loadOIDC()
	if err != nil {
		return Config{}, err
	}
	cfg.OIDC = oidc

	if cfg.Bypass2FA {
		logger.Warn("2FA bypass is enabled: the code 000000 is accepted for every user")
	}
	return cfg, nil
}

func loadOIDC() (OIDCConfig, error) {
	o := OIDCConfig{
		IssuerURL:    strings.TrimSpace(os.Getenv("OIDC_ISSUER_URL")),
		ClientID:     os.Getenv("OIDC_CLIENT_ID"),
		ClientSecret: os.Getenv("OIDC_CLIENT_SECRET"),
		DisplayName:  envOrDefault("OIDC_DISPLAY_NAME", "SSO"),
		Scopes:       strings.Fields(envOrDefault("OIDC_SCOPES", "openid email profile")),
		RequiredAMR:  os.Getenv("OIDC_REQUIRED_AMR"),
	}
	if !o.Enabled() {
		return o, nil
	}
	if o.ClientID == "" || o.ClientSecret == "" {
		return OIDCConfig{}, fmt.Errorf("OIDC_ISSUER_URL is set, so OIDC_CLIENT_ID and OIDC_CLIENT_SECRET are required")
	}
	if u, err := url.Parse(o.IssuerURL); err != nil || u.Scheme == "" || u.Host == "" {
		return OIDCConfig{}, fmt.Errorf("OIDC_ISSUER_URL must be an absolute URL, got %q", o.IssuerURL)
	}
	hasOpenID := false
	for _, s := range o.Scopes {
		hasOpenID = hasOpenID || s == "openid"
	}
	if !hasOpenID {
		return OIDCConfig{}, fmt.Errorf("OIDC_SCOPES must include openid")
	}
	return o, nil
}

// secretLoader reads required secrets. In dev mode a missing value falls back
// to a local default (with a warning); otherwise it is recorded in missing.
type secretLoader struct {
	logger  *slog.Logger
	devMode bool
	missing []string
}

func (l *secretLoader) get(key, devDefault string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	if !l.devMode {
		l.missing = append(l.missing, key)
		return ""
	}
	l.logger.Warn("using insecure local dev default", "var", key)
	return devDefault
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
