// Package config loads the portal server's configuration from the environment
// exactly once at startup.
package config

import (
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/github"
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
	// ListenAddrs are the IP addresses the server listens on (LISTEN_ADDR,
	// comma-separated). "" means every interface (the default outside dev
	// mode). Dev mode listens on loopback only (127.0.0.1 and ::1) and refuses
	// anything else: its well-known credentials and the 2FA bypass must never be
	// reachable from the network. Port forwarding to localhost still works.
	ListenAddrs []string
	// TrustedProxies are reverse proxies (IPs or CIDR ranges, TRUSTED_PROXIES,
	// comma-separated) whose X-Forwarded-For header is believed, so login
	// limits see the real client instead of the proxy. Empty = trust no one:
	// the TCP peer is the client.
	TrustedProxies []netip.Prefix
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
	// LogRequests logs every HTTP request when it starts and when it finishes
	// (LOG_REQUESTS): method, path without the query string, status and
	// duration. Off by default; the browser tests turn it on in CI.
	LogRequests bool
	// SessionIdleTimeout ends a session after this long without requests.
	SessionIdleTimeout time.Duration

	// AuditComposeProjects: containers in these Docker Compose projects are
	// checked by the docker_label rule even if they have no kintsugi.* labels
	// (AUDIT_COMPOSE_PROJECTS, comma-separated).
	AuditComposeProjects []string
	// AuditRetention: scan runs and fleet snapshots older than this are pruned,
	// keeping the latest of each (AUDIT_RETENTION_DAYS, default 90).
	AuditRetention time.Duration
	// PipelineRetention: pipeline records (bh run reports) that started longer
	// ago than this are deleted (PIPELINE_RETENTION_DAYS, default 400: a year
	// of trends, with a month to spare).
	PipelineRetention time.Duration

	// GitHub sync (decision 006, docs/design/github-repositories.md).
	// GitHubSources is empty when GITHUB_SOURCES_FILE is unset: sync is off.
	GitHubSources []github.Source
	// GitHubSyncInterval: time between scheduled syncs (GITHUB_SYNC_INTERVAL,
	// minutes, default 10; 0 turns the schedule off).
	GitHubSyncInterval time.Duration
	// GitHubRetention: closed pull requests, runs, deleted branches and sync
	// results older than this are deleted (GITHUB_RETENTION_DAYS, default 365).
	GitHubRetention time.Duration
	// GitHubAPIURL is GitHub's REST API (GITHUB_API_URL).
	GitHubAPIURL string

	// MetricsDiskPaths are the mount points whose usage the host storage card
	// shows (METRICS_DISK_PATHS, comma-separated, default "/").
	MetricsDiskPaths []string
	// HostProcPath is where host memory and load are read from
	// (HOST_PROC_PATH, default /proc).
	HostProcPath string

	// OIDCProviders are the single sign-on providers (empty = SSO disabled). See oidc.go.
	OIDCProviders []OIDCProvider

	// Secret store for Configs & Secrets (docs/design/secrets-inventory.md).
	// SecretsBackend is "aws-ssm", "openbao" or "" (repository and runtime only).
	SecretsBackend    string
	SecretsPrefix     string
	SecretsMaxAgeDays int
	SSMEndpoint       string // override for LocalStack/moto; AWS region and credentials come from the AWS SDK's usual chain
	OpenBaoAddr       string
	OpenBaoToken      string
	OpenBaoMount      string
	OpenBaoNamespace  string
}

// Load reads the configuration. Outside dev mode, every missing secret is
// collected and reported in a single error.
func Load(logger *slog.Logger) (Config, error) {
	cfg := Config{
		DevMode:    os.Getenv("KINTSUGI_DEV_MODE") == "true",
		Bypass2FA:  os.Getenv("DEV_BYPASS_2FA") == "true",
		Port:       envOrDefault("PORT", "9500"),
		GrafanaURL: grafanaURL(logger),
		RepoRoot:   envOrDefault("KINTSUGI_REPO_ROOT", filepath.Clean("..")),
		AdminEmail: envOrDefault("ADMIN_EMAIL", "admin@kintsugi.local"),
	}
	if cfg.Bypass2FA && !cfg.DevMode {
		return Config{}, fmt.Errorf("DEV_BYPASS_2FA=true requires KINTSUGI_DEV_MODE=true")
	}
	addrs, err := listenAddrs(os.Getenv("LISTEN_ADDR"), cfg.DevMode)
	if err != nil {
		return Config{}, err
	}
	cfg.ListenAddrs = addrs
	proxies, err := trustedProxies(os.Getenv("TRUSTED_PROXIES"))
	if err != nil {
		return Config{}, err
	}
	cfg.TrustedProxies = proxies

	if v := os.Getenv("LOG_REQUESTS"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("LOG_REQUESTS: %w", err)
		}
		cfg.LogRequests = b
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

	for _, p := range strings.Split(os.Getenv("AUDIT_COMPOSE_PROJECTS"), ",") {
		if p = strings.TrimSpace(p); p != "" {
			cfg.AuditComposeProjects = append(cfg.AuditComposeProjects, p)
		}
	}
	days, err := strconv.Atoi(envOrDefault("AUDIT_RETENTION_DAYS", "90"))
	if err != nil || days < 1 {
		return Config{}, fmt.Errorf("AUDIT_RETENTION_DAYS must be a whole number of days (at least 1)")
	}
	cfg.AuditRetention = time.Duration(days) * 24 * time.Hour
	days, err = strconv.Atoi(envOrDefault("PIPELINE_RETENTION_DAYS", "400"))
	if err != nil || days < 1 {
		return Config{}, fmt.Errorf("PIPELINE_RETENTION_DAYS must be a whole number of days (at least 1)")
	}
	cfg.PipelineRetention = time.Duration(days) * 24 * time.Hour
	if err := loadGitHub(&cfg); err != nil {
		return Config{}, err
	}

	for _, p := range strings.Split(envOrDefault("METRICS_DISK_PATHS", "/"), ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		} else if !filepath.IsAbs(p) {
			return Config{}, fmt.Errorf("METRICS_DISK_PATHS: %q must be an absolute path", p)
		}
		cfg.MetricsDiskPaths = append(cfg.MetricsDiskPaths, filepath.Clean(p))
	}
	cfg.HostProcPath = envOrDefault("HOST_PROC_PATH", "/proc")

	if err := loadSecretsStore(&cfg); err != nil {
		return Config{}, err
	}

	s := secretLoader{logger: logger, devMode: cfg.DevMode}
	cfg.AdminPassword = s.get("ADMIN_PASSWORD", devAdminPassword)
	cfg.AdminTOTPSecret = s.get("ADMIN_TOTP_SECRET", devAdminTOTPSecret)
	cfg.CLIToken = s.get("CLI_API_TOKEN", devCLIToken)
	cfg.DatabaseURL = s.get("DATABASE_URL", devDatabaseDefault())
	cfg.PublicURL = strings.TrimRight(s.get("PUBLIC_URL", "http://localhost:"+cfg.Port), "/")
	if len(s.missing) > 0 {
		return Config{}, fmt.Errorf("required settings are not set: %s (set them, or set KINTSUGI_DEV_MODE=true to use local dev defaults)",
			strings.Join(s.missing, ", "))
	}

	if u, err := url.Parse(cfg.PublicURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Config{}, fmt.Errorf("PUBLIC_URL must be an absolute http(s) URL, got %q", cfg.PublicURL)
	}

	providers, err := loadOIDCProviders()
	if err != nil {
		return Config{}, err
	}
	cfg.OIDCProviders = providers

	if cfg.Bypass2FA {
		logger.Warn("2FA bypass is enabled: the code 000000 is accepted for every user")
	}
	return cfg, nil
}

// loopbackAddrs is where dev mode listens by default.
var loopbackAddrs = []string{"127.0.0.1", "::1"}

// listenAddrs parses LISTEN_ADDR. In dev mode every address must be loopback.
func listenAddrs(value string, devMode bool) ([]string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		if devMode {
			return slices.Clone(loopbackAddrs), nil
		}
		return []string{""}, nil
	}
	var addrs []string
	for _, a := range strings.Split(value, ",") {
		a = strings.TrimSpace(a)
		if a == "localhost" {
			addrs = append(addrs, loopbackAddrs...)
			continue
		}
		ip, err := netip.ParseAddr(a)
		if err != nil {
			return nil, fmt.Errorf("LISTEN_ADDR: %q is not an IP address", a)
		}
		if devMode && !ip.Unmap().IsLoopback() {
			return nil, fmt.Errorf("LISTEN_ADDR=%s: dev mode only listens on loopback addresses (127.0.0.1, ::1); its default credentials and 2FA bypass must not be reachable from the network", a)
		}
		addrs = append(addrs, ip.String())
	}
	return addrs, nil
}

// trustedProxies parses TRUSTED_PROXIES: IP addresses or CIDR ranges.
// Ranges that cover everything are refused: they would let any client set
// its own address through X-Forwarded-For.
func trustedProxies(value string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, p := range strings.Split(value, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		var prefix netip.Prefix
		if strings.Contains(p, "/") {
			parsed, err := netip.ParsePrefix(p)
			if err != nil {
				return nil, fmt.Errorf("TRUSTED_PROXIES: %q is not an IP address or CIDR range", p)
			}
			prefix = parsed.Masked()
		} else {
			ip, err := netip.ParseAddr(p)
			if err != nil {
				return nil, fmt.Errorf("TRUSTED_PROXIES: %q is not an IP address or CIDR range", p)
			}
			ip = ip.Unmap()
			prefix = netip.PrefixFrom(ip, ip.BitLen())
		}
		if prefix.Bits() == 0 {
			return nil, fmt.Errorf("TRUSTED_PROXIES: %q would trust every address; list your proxy's address or network instead", p)
		}
		out = append(out, prefix)
	}
	return out, nil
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

// grafanaURL reads GRAFANA_ROOT_URL, the name the monitoring stack uses for the
// same address. GRAFANA_URL, its old name here, still works with a warning.
func grafanaURL(logger *slog.Logger) string {
	if v := os.Getenv("GRAFANA_ROOT_URL"); v != "" {
		return v
	}
	if v := os.Getenv("GRAFANA_URL"); v != "" {
		logger.Warn("GRAFANA_URL is deprecated; rename it to GRAFANA_ROOT_URL (the monitoring stack's name for the same address)")
		return v
	}
	return "http://localhost:3300"
}

// devDatabaseDefault is dev mode's DATABASE_URL: the local Compose database,
// with POSTGRES_PASSWORD (from portal/.env, exported by npm run dev) when set.
func devDatabaseDefault() string {
	if pw := os.Getenv("POSTGRES_PASSWORD"); pw != "" {
		return "postgres://kintsugi:" + url.QueryEscape(pw) + "@localhost:5432/kintsugi_portal?sslmode=disable"
	}
	return devDatabaseURL
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// loadSecretsStore reads the SECRETS_* and OPENBAO_* settings.
func loadSecretsStore(cfg *Config) error {
	cfg.SecretsBackend = strings.ToLower(strings.TrimSpace(os.Getenv("SECRETS_BACKEND")))
	cfg.SecretsPrefix = strings.TrimSpace(os.Getenv("SECRETS_PREFIX"))
	cfg.SecretsMaxAgeDays = 90
	if v := strings.TrimSpace(os.Getenv("SECRETS_MAX_AGE_DAYS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 3650 {
			return fmt.Errorf("SECRETS_MAX_AGE_DAYS must be a number of days (1–3650), got %q", v)
		}
		cfg.SecretsMaxAgeDays = n
	}
	cfg.SSMEndpoint = strings.TrimSpace(os.Getenv("SSM_ENDPOINT"))
	cfg.OpenBaoAddr = strings.TrimSpace(os.Getenv("OPENBAO_ADDR"))
	cfg.OpenBaoMount = envOrDefault("OPENBAO_MOUNT", "secret")
	cfg.OpenBaoNamespace = strings.TrimSpace(os.Getenv("OPENBAO_NAMESPACE"))
	cfg.OpenBaoToken = strings.TrimSpace(os.Getenv("OPENBAO_TOKEN"))
	if file := strings.TrimSpace(os.Getenv("OPENBAO_TOKEN_FILE")); file != "" && cfg.OpenBaoToken == "" {
		raw, err := os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("OPENBAO_TOKEN_FILE: %w", err)
		}
		cfg.OpenBaoToken = strings.TrimSpace(string(raw))
	}
	switch cfg.SecretsBackend {
	case "", "aws-ssm":
	case "openbao", "vault":
		cfg.SecretsBackend = "openbao"
		if cfg.OpenBaoAddr == "" || cfg.OpenBaoToken == "" {
			return fmt.Errorf("SECRETS_BACKEND=openbao needs OPENBAO_ADDR and OPENBAO_TOKEN (or OPENBAO_TOKEN_FILE)")
		}
	default:
		return fmt.Errorf("SECRETS_BACKEND must be aws-ssm, openbao or empty, got %q", cfg.SecretsBackend)
	}
	return nil
}

func loadGitHub(cfg *Config) error {
	days, err := strconv.Atoi(envOrDefault("GITHUB_RETENTION_DAYS", "365"))
	if err != nil || days < 1 {
		return fmt.Errorf("GITHUB_RETENTION_DAYS must be a whole number of days (at least 1)")
	}
	cfg.GitHubRetention = time.Duration(days) * 24 * time.Hour
	mins, err := strconv.Atoi(envOrDefault("GITHUB_SYNC_INTERVAL", "10"))
	if err != nil || mins < 0 {
		return fmt.Errorf("GITHUB_SYNC_INTERVAL must be a whole number of minutes (0 turns the schedule off)")
	}
	cfg.GitHubSyncInterval = time.Duration(mins) * time.Minute
	cfg.GitHubAPIURL = envOrDefault("GITHUB_API_URL", "https://api.github.com")
	if u, err := url.Parse(cfg.GitHubAPIURL); err != nil || u.Host == "" || (u.Scheme != "https" && !(cfg.DevMode && u.Scheme == "http")) {
		return fmt.Errorf("GITHUB_API_URL must be an absolute https URL")
	}
	if path := os.Getenv("GITHUB_SOURCES_FILE"); path != "" {
		sources, err := github.LoadSources(path, os.Getenv)
		if err != nil {
			return err
		}
		cfg.GitHubSources = sources
	}
	return nil
}
