package config

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var allVars = []string{
	"KINTSUGI_DEV_MODE", "DEV_BYPASS_2FA", "PORT", "PUBLIC_URL", "DATABASE_URL",
	"ADMIN_EMAIL", "ADMIN_PASSWORD", "ADMIN_TOTP_SECRET", "CLI_API_TOKEN",
	"COOKIE_SECURE", "SESSION_IDLE_TIMEOUT", "AUDIT_COMPOSE_PROJECTS", "AUDIT_RETENTION_DAYS", "METRICS_DISK_PATHS", "HOST_PROC_PATH", "LISTEN_ADDR", "TRUSTED_PROXIES", "LOG_REQUESTS", "PIPELINE_RETENTION_DAYS",
	"GITHUB_SOURCES_FILE", "GITHUB_SYNC_INTERVAL", "GITHUB_RETENTION_DAYS", "GITHUB_API_URL", "GITHUB_TOKEN_TEST",
	"OIDC_ISSUER_URL", "OIDC_PROVIDERS", "GRAFANA_ROOT_URL", "GRAFANA_URL",
	"SECRETS_BACKEND", "SECRETS_PREFIX", "SECRETS_MAX_AGE_DAYS", "SSM_ENDPOINT", "OPENBAO_ADDR", "OPENBAO_TOKEN", "OPENBAO_TOKEN_FILE", "OPENBAO_MOUNT", "OPENBAO_NAMESPACE",
}

// oidcVars returns the per-provider settings for id with valid defaults.
func oidcVars(id, issuer string, extra map[string]string) map[string]string {
	p := "OIDC_" + strings.ToUpper(strings.ReplaceAll(id, "-", "_")) + "_"
	vars := map[string]string{p + "ISSUER_URL": issuer, p + "CLIENT_ID": "client-" + id, p + "CLIENT_SECRET": "secret-" + id}
	for k, v := range extra {
		vars[p+k] = v
	}
	return vars
}

func merge(maps ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// setEnv clears every variable Load reads, then applies vars.
func setEnv(t *testing.T, vars map[string]string) {
	t.Helper()
	for _, k := range allVars {
		t.Setenv(k, "")
	}
	for _, id := range []string{"AUTHENTIK", "MICROSOFT", "MS"} {
		for _, k := range []string{"ISSUER_URL", "CLIENT_ID", "CLIENT_SECRET", "DISPLAY_NAME", "SCOPES", "SUBJECT_CLAIM", "REQUIRED_AMR"} {
			t.Setenv("OIDC_"+id+"_"+k, "")
		}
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
	if len(cfg.OIDCProviders) != 0 {
		t.Error("OIDC enabled without OIDC_PROVIDERS")
	}
	if len(cfg.MetricsDiskPaths) != 1 || cfg.MetricsDiskPaths[0] != "/" || cfg.HostProcPath != "/proc" {
		t.Errorf("metrics defaults: disks %v, proc %q", cfg.MetricsDiskPaths, cfg.HostProcPath)
	}
	if len(cfg.ListenAddrs) != 1 || cfg.ListenAddrs[0] != "" {
		t.Errorf("ListenAddrs = %q, want every interface outside dev mode", cfg.ListenAddrs)
	}
	if cfg.AuditRetention != 90*24*time.Hour || len(cfg.AuditComposeProjects) != 0 {
		t.Errorf("audit defaults: retention %v, projects %v", cfg.AuditRetention, cfg.AuditComposeProjects)
	}
	if cfg.PipelineRetention != 400*24*time.Hour {
		t.Errorf("pipeline retention default: %v", cfg.PipelineRetention)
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
	if strings.Join(cfg.ListenAddrs, ",") != "127.0.0.1,::1" {
		t.Errorf("dev mode ListenAddrs = %q, want loopback only", cfg.ListenAddrs)
	}
}

func TestListenAddr(t *testing.T) {
	dev := func(addr string) map[string]string {
		return map[string]string{"KINTSUGI_DEV_MODE": "true", "LISTEN_ADDR": addr}
	}
	valid := map[string]struct {
		vars map[string]string
		want string
	}{
		"dev, IPv4 loopback":   {dev("127.0.0.1"), "127.0.0.1"},
		"dev, localhost":       {dev("localhost"), "127.0.0.1,::1"},
		"prod, all interfaces": {prodEnv(map[string]string{"LISTEN_ADDR": "0.0.0.0"}), "0.0.0.0"},
		"prod, two addresses":  {prodEnv(map[string]string{"LISTEN_ADDR": "127.0.0.1, 100.64.0.7"}), "127.0.0.1,100.64.0.7"},
	}
	for name, c := range valid {
		t.Run(name, func(t *testing.T) {
			setEnv(t, c.vars)
			cfg, err := load(t)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(cfg.ListenAddrs, ","); got != c.want {
				t.Errorf("ListenAddrs = %q, want %q", got, c.want)
			}
		})
	}
}

func TestInvalidSettings(t *testing.T) {
	cases := map[string]map[string]string{
		"bypass without dev mode":     prodEnv(map[string]string{"DEV_BYPASS_2FA": "true"}),
		"dev mode on all interfaces":  {"KINTSUGI_DEV_MODE": "true", "LISTEN_ADDR": "0.0.0.0"},
		"dev mode on a tailnet IP":    {"KINTSUGI_DEV_MODE": "true", "LISTEN_ADDR": "127.0.0.1,100.64.0.7"},
		"LISTEN_ADDR not an IP":       prodEnv(map[string]string{"LISTEN_ADDR": "portal.example.com"}),
		"trust every IPv4 address":    prodEnv(map[string]string{"TRUSTED_PROXIES": "0.0.0.0/0"}),
		"trust every IPv6 address":    prodEnv(map[string]string{"TRUSTED_PROXIES": "10.0.1.0/24,::/0"}),
		"proxy not an IP":             prodEnv(map[string]string{"TRUSTED_PROXIES": "traefik"}),
		"proxy bad prefix":            prodEnv(map[string]string{"TRUSTED_PROXIES": "10.0.1.0/33"}),
		"bad COOKIE_SECURE":           prodEnv(map[string]string{"COOKIE_SECURE": "maybe"}),
		"bad LOG_REQUESTS":            prodEnv(map[string]string{"LOG_REQUESTS": "verbose"}),
		"bad idle timeout":            prodEnv(map[string]string{"SESSION_IDLE_TIMEOUT": "-5m"}),
		"bad retention":               prodEnv(map[string]string{"AUDIT_RETENTION_DAYS": "0"}),
		"bad pipeline retention":      prodEnv(map[string]string{"PIPELINE_RETENTION_DAYS": "a year"}),
		"bad GitHub interval":         prodEnv(map[string]string{"GITHUB_SYNC_INTERVAL": "-1"}),
		"bad GitHub retention":        prodEnv(map[string]string{"GITHUB_RETENTION_DAYS": "0"}),
		"GitHub API over http":        prodEnv(map[string]string{"GITHUB_API_URL": "http://api.github.com"}),
		"missing sources file":        prodEnv(map[string]string{"GITHUB_SOURCES_FILE": "/nonexistent/github-sources.json"}),
		"relative disk path":          prodEnv(map[string]string{"METRICS_DISK_PATHS": "/,data"}),
		"relative PUBLIC_URL":         prodEnv(map[string]string{"PUBLIC_URL": "portal.example.com"}),
		"legacy single-provider vars": prodEnv(map[string]string{"OIDC_ISSUER_URL": "https://idp.example"}),
		"provider without settings":   prodEnv(map[string]string{"OIDC_PROVIDERS": "authentik"}),
		"provider without secret": merge(prodEnv(map[string]string{"OIDC_PROVIDERS": "authentik"}),
			oidcVars("authentik", "https://auth.example/application/o/kintsugi/", map[string]string{"CLIENT_SECRET": ""})),
		"invalid provider id": prodEnv(map[string]string{"OIDC_PROVIDERS": "Bad_ID"}),
		"duplicate provider":  merge(prodEnv(map[string]string{"OIDC_PROVIDERS": "authentik,authentik"}), oidcVars("authentik", "https://a.example/", nil)),
		"same issuer twice": merge(prodEnv(map[string]string{"OIDC_PROVIDERS": "authentik,ms"}),
			oidcVars("authentik", "https://a.example/", nil), oidcVars("ms", "https://a.example/", nil)),
		"without openid scope": merge(prodEnv(map[string]string{"OIDC_PROVIDERS": "authentik"}),
			oidcVars("authentik", "https://a.example/", map[string]string{"SCOPES": "email profile"})),
		"relative issuer": merge(prodEnv(map[string]string{"OIDC_PROVIDERS": "authentik"}), oidcVars("authentik", "a.example", nil)),
		"entra common endpoint": merge(prodEnv(map[string]string{"OIDC_PROVIDERS": "microsoft"}),
			oidcVars("microsoft", "https://login.microsoftonline.com/common/v2.0", nil)),
		"entra organizations endpoint": merge(prodEnv(map[string]string{"OIDC_PROVIDERS": "microsoft"}),
			oidcVars("microsoft", "https://login.microsoftonline.com/organizations/v2.0", nil)),
		"entra v1 issuer": merge(prodEnv(map[string]string{"OIDC_PROVIDERS": "microsoft"}),
			oidcVars("microsoft", "https://login.microsoftonline.com/00000000-0000-0000-0000-000000000000/", nil)),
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

func TestOIDCProviders(t *testing.T) {
	const tenant = "11111111-2222-3333-4444-555555555555"
	setEnv(t, merge(
		prodEnv(map[string]string{"OIDC_PROVIDERS": " authentik , microsoft "}),
		oidcVars("authentik", "https://auth.example.com/application/o/kintsugi/", map[string]string{
			"DISPLAY_NAME": "Authentik", "REQUIRED_AMR": "mfa",
		}),
		oidcVars("microsoft", "https://login.microsoftonline.com/"+tenant+"/v2.0", map[string]string{
			"DISPLAY_NAME": "Microsoft 365", "SUBJECT_CLAIM": "oid",
		}),
	))
	cfg, err := load(t)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.OIDCProviders) != 2 {
		t.Fatalf("got %d providers, want 2", len(cfg.OIDCProviders))
	}
	a, m := cfg.OIDCProviders[0], cfg.OIDCProviders[1]
	if a.ID != "authentik" || a.DisplayName != "Authentik" || a.RequiredAMR != "mfa" || a.SubjectClaim != "sub" ||
		a.IssuerURL != "https://auth.example.com/application/o/kintsugi/" || strings.Join(a.Scopes, " ") != "openid email profile" {
		t.Errorf("authentik: %+v", a)
	}
	if m.ID != "microsoft" || m.DisplayName != "Microsoft 365" || m.SubjectClaim != "oid" || m.RequiredAMR != "" ||
		m.ClientID != "client-microsoft" {
		t.Errorf("microsoft: %+v", m)
	}
}

func TestTrustedProxies(t *testing.T) {
	setEnv(t, prodEnv(map[string]string{"TRUSTED_PROXIES": " 10.0.1.7/24, 192.168.1.5 ,::ffff:172.18.0.2, ::1"}))
	cfg, err := load(t)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range cfg.TrustedProxies {
		got = append(got, p.String())
	}
	if want := "10.0.1.0/24,192.168.1.5/32,172.18.0.2/32,::1/128"; strings.Join(got, ",") != want {
		t.Errorf("TrustedProxies = %v, want %s", got, want)
	}

	setEnv(t, prodEnv(nil))
	if cfg, _ := load(t); len(cfg.TrustedProxies) != 0 {
		t.Errorf("TrustedProxies default = %v, want none", cfg.TrustedProxies)
	}
}

func TestSecretsStoreSettings(t *testing.T) {
	blank := map[string]string{"SECRETS_BACKEND": "", "SECRETS_PREFIX": "", "SECRETS_MAX_AGE_DAYS": "", "SSM_ENDPOINT": "",
		"OPENBAO_ADDR": "", "OPENBAO_TOKEN": "", "OPENBAO_TOKEN_FILE": "", "OPENBAO_MOUNT": "", "OPENBAO_NAMESPACE": ""}
	load := func(extra map[string]string) (Config, error) {
		setEnv(t, prodEnv(merge(blank, extra)))
		return Load(slog.New(slog.NewTextHandler(io.Discard, nil)))
	}
	cfg, err := load(nil)
	if err != nil || cfg.SecretsBackend != "" || cfg.SecretsMaxAgeDays != 90 || cfg.OpenBaoMount != "secret" {
		t.Fatalf("defaults: %+v %v", cfg, err)
	}
	cfg, err = load(map[string]string{"SECRETS_BACKEND": "AWS-SSM", "SECRETS_PREFIX": "/kintsugi/", "SECRETS_MAX_AGE_DAYS": "30"})
	if err != nil || cfg.SecretsBackend != "aws-ssm" || cfg.SecretsMaxAgeDays != 30 {
		t.Errorf("ssm: %+v %v", cfg, err)
	}
	if _, err := load(map[string]string{"SECRETS_BACKEND": "openbao"}); err == nil || !strings.Contains(err.Error(), "OPENBAO_ADDR") {
		t.Errorf("openbao without address: %v", err)
	}
	tokenFile := filepath.Join(t.TempDir(), "token")
	_ = os.WriteFile(tokenFile, []byte("s.fromfile\n"), 0o600)
	cfg, err = load(map[string]string{"SECRETS_BACKEND": "vault", "OPENBAO_ADDR": "https://bao.example", "OPENBAO_TOKEN_FILE": tokenFile})
	if err != nil || cfg.SecretsBackend != "openbao" || cfg.OpenBaoToken != "s.fromfile" {
		t.Errorf("openbao from file: %+v %v", cfg, err)
	}
	for _, bad := range []map[string]string{{"SECRETS_BACKEND": "gcp"}, {"SECRETS_MAX_AGE_DAYS": "0"}, {"SECRETS_MAX_AGE_DAYS": "x"}} {
		if _, err := load(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestGrafanaURLName(t *testing.T) {
	cases := []struct {
		vars map[string]string
		want string
	}{
		{nil, "http://localhost:3300"},
		{map[string]string{"GRAFANA_URL": "http://old:3000"}, "http://old:3000"},
		{map[string]string{"GRAFANA_ROOT_URL": "https://grafana.example", "GRAFANA_URL": "http://old:3000"}, "https://grafana.example"},
	}
	for _, c := range cases {
		setEnv(t, prodEnv(c.vars))
		cfg, err := load(t)
		if err != nil || cfg.GrafanaURL != c.want {
			t.Errorf("%v: %q %v, want %q", c.vars, cfg.GrafanaURL, err, c.want)
		}
	}
}

func TestGitHubSettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sources.json")
	if err := os.WriteFile(path, []byte(`{"sources": [{"name": "public", "token_env": "GITHUB_TOKEN_TEST", "repositories": ["o/r"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	setEnv(t, prodEnv(nil))
	cfg, err := load(t)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.GitHubSources) != 0 || cfg.GitHubSyncInterval != 10*time.Minute || cfg.GitHubRetention != 365*24*time.Hour ||
		cfg.GitHubAPIURL != "https://api.github.com" {
		t.Fatalf("defaults: %+v %v %v %v", cfg.GitHubSources, cfg.GitHubSyncInterval, cfg.GitHubRetention, cfg.GitHubAPIURL)
	}

	setEnv(t, prodEnv(map[string]string{"GITHUB_SOURCES_FILE": path, "GITHUB_SYNC_INTERVAL": "0"}))
	if _, err := load(t); err == nil || !strings.Contains(err.Error(), "GITHUB_TOKEN_TEST is not set") {
		t.Fatalf("token unset: %v", err)
	}
	setEnv(t, prodEnv(map[string]string{"GITHUB_SOURCES_FILE": path, "GITHUB_SYNC_INTERVAL": "0", "GITHUB_TOKEN_TEST": "tok"}))
	cfg, err = load(t)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.GitHubSources) != 1 || cfg.GitHubSources[0].Token != "tok" || cfg.GitHubSyncInterval != 0 {
		t.Fatalf("sources: %+v %v", cfg.GitHubSources, cfg.GitHubSyncInterval)
	}
}
