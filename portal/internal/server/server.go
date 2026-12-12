// Package server wires the portal's HTTP routes, middleware and handlers.
package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/config"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
	"github.com/ccn8-caleb/kintsugi/portal/internal/github"
)

const sessionCookie = "kintsugi_session"

type Server struct {
	cfg    config.Config
	store  *db.Store
	logger *slog.Logger
	ui     fs.FS // built Astro site (ui/dist)
	logins *loginGuard
	// invites limits invalid invitation-token guesses per client IP.
	invites *failureLimiter
	// genTokens limits invalid generation-token guesses (VSCode extension) per client IP.
	genTokens *failureLimiter
	// docker reads local containers (docker.Client, cached briefly; see sources.go).
	docker ContainerSource
	// sampler collects per-container resource stats in the background (started by ListenAndServe).
	sampler StatsSource
	// host reads host memory, load and disk usage.
	host HostSource
	// started is when the server was created (for the uptime card).
	started time.Time
	// sso lists the configured OIDC providers in display order (empty = SSO off).
	sso []*ssoProvider
	// secretsCache holds the Configs & Secrets inventory and the secret store client.
	secretsCache secretsCache
	// github syncs repositories from GitHub (nil when GITHUB_SOURCES_FILE is unset).
	github *github.Syncer
	// githubInterval is the scheduled sync interval in minutes (0 = off):
	// GITHUB_SYNC_INTERVAL, or the admin's setting. githubWake tells the
	// schedule it changed.
	githubInterval atomic.Int64
	githubWake     chan struct{}
}

// New builds the server. When OIDC is configured it runs provider discovery,
// so ctx must stay alive for the server's lifetime (signing keys refresh with it).
func New(ctx context.Context, cfg config.Config, store *db.Store, logger *slog.Logger, ui fs.FS) (*Server, error) {
	s := &Server{
		cfg: cfg, store: store, logger: logger, ui: ui,
		logins:     newLoginGuard(),
		invites:    newFailureLimiter(10, 15*time.Minute, 15*time.Minute),
		genTokens:  newFailureLimiter(10, 15*time.Minute, 15*time.Minute),
		started:    time.Now(),
		githubWake: make(chan struct{}, 1),
		host:       procHost{procDir: cfg.HostProcPath, diskPaths: cfg.MetricsDiskPaths},
	}
	dockerClient := docker.NewClientFromEnv()
	s.docker, s.sampler = dockerClient, dockerClient.NewSampler(statsInterval)
	secretStore, err := newSecretStore(ctx, cfg.SecretsBackend, cfg.SecretsPrefix, cfg.SSMEndpoint, cfg.OpenBaoAddr, cfg.OpenBaoToken, cfg.OpenBaoMount, cfg.OpenBaoNamespace)
	if err != nil {
		logger.Error("secret store unavailable", "backend", cfg.SecretsBackend, "error", err)
		secretStore, s.secretsCache.storeErr = unavailableStore{name: cfg.SecretsBackend}, err
	}
	s.secretsCache.store = secretStore
	s.githubInterval.Store(int64(cfg.GitHubSyncInterval / time.Minute))
	if len(cfg.GitHubSources) > 0 {
		gh, err := github.NewSyncer(cfg.GitHubSources, cfg.GitHubAPIURL, nil, store, logger, cfg.GitHubRetention)
		if err != nil {
			return nil, fmt.Errorf("GitHub sync: %w", err)
		}
		s.github = gh
		logger.Info("GitHub sync enabled", "sources", len(cfg.GitHubSources), "interval", cfg.GitHubSyncInterval)
	}
	for _, pc := range cfg.OIDCProviders {
		p, err := newSSOProvider(ctx, cfg.PublicURL, pc)
		if err != nil {
			return nil, err
		}
		s.sso = append(s.sso, p)
		logger.Info("OIDC provider enabled", "provider", p.id, "issuer", pc.IssuerURL, "redirect_url", p.oauth.RedirectURL)
	}
	return s, nil
}

// Handler returns the fully routed HTTP handler with security middleware applied.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, r := range s.routes() {
		mux.HandleFunc(r.pattern, s.wrap(r))
	}

	// Static UI (session-gated except for the login page and assets)
	mux.Handle("/", s.uiHandler())

	// CSRF: reject state-changing cross-origin browser requests. Non-browser
	// clients (the CLI) send no Origin/Sec-Fetch-Site headers and are allowed.
	csrf := http.NewCrossOriginProtection()
	h := securityHeaders(csrf.Handler(mux))
	if s.cfg.LogRequests {
		h = logRequests(s.logger, h)
	}
	return h
}

// listen opens a listener per configured address (cfg.ListenAddrs; "" = all
// interfaces). If IPv6 is unavailable, ::1 is skipped as long as another
// address works, so dev mode still runs on IPv4-only hosts.
func (s *Server) listen() ([]net.Listener, error) {
	hosts := s.cfg.ListenAddrs
	if len(hosts) == 0 {
		hosts = []string{""}
	}
	var listeners []net.Listener
	for _, host := range hosts {
		l, err := net.Listen("tcp", net.JoinHostPort(host, s.cfg.Port))
		if err != nil {
			if host == "::1" && len(hosts) > 1 {
				s.logger.Warn("IPv6 loopback unavailable; not listening on ::1", "error", err)
				continue
			}
			for _, open := range listeners {
				_ = open.Close()
			}
			return nil, err
		}
		listeners = append(listeners, l)
	}
	if len(listeners) == 0 {
		return nil, errors.New("no address to listen on")
	}
	return listeners, nil
}

// ListenAndServe serves until ctx is cancelled, then shuts down gracefully.
func (s *Server) ListenAndServe(ctx context.Context) error {
	listeners, err := s.listen()
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	go s.runMaintenance(ctx)
	go s.sampler.Run(ctx)
	go s.runGitHubSync(ctx)
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	addrs := make([]string, len(listeners))
	for i, l := range listeners {
		addrs[i] = l.Addr().String()
	}
	s.logger.Info("kintsugi portal listening", "url", fmt.Sprintf("http://localhost:%s", s.cfg.Port), "addresses", addrs)

	errs := make(chan error, len(listeners))
	for _, l := range listeners {
		go func() { errs <- srv.Serve(l) }()
	}
	for range listeners {
		if err := <-errs; !errors.Is(err, http.ErrServerClosed) {
			_ = srv.Close() // stop the other listeners too
			return err
		}
	}
	return nil
}

// runMaintenance periodically deletes stale sessions and old rate-limit state.
func (s *Server) runMaintenance(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n, err := s.store.DeleteStaleSessions(ctx, s.cfg.SessionIdleTimeout); err != nil {
				s.logger.Error("failed to delete stale sessions", "error", err)
			} else if n > 0 {
				s.logger.Info("deleted stale sessions", "count", n)
			}
			if runs, snaps, err := s.store.PruneAuditHistory(ctx, s.cfg.AuditRetention); err != nil {
				s.logger.Error("failed to prune audit history", "error", err)
			} else if runs+snaps > 0 {
				s.logger.Info("pruned audit history", "runs", runs, "fleet_snapshots", snaps)
			}
			if n, err := s.store.PrunePipelineRecords(ctx, s.cfg.PipelineRetention); err != nil {
				s.logger.Error("failed to prune pipeline records", "error", err)
			} else if n > 0 {
				s.logger.Info("pruned pipeline records", "records", n)
			}
			if n, err := s.store.PruneGitHub(ctx, s.cfg.GitHubRetention); err != nil {
				s.logger.Error("failed to prune GitHub data", "error", err)
			} else if n > 0 {
				s.logger.Info("pruned GitHub data", "rows", n)
			}
			if err := s.store.DeleteExpiredOIDCLoginStates(ctx); err != nil {
				s.logger.Error("failed to delete expired OIDC login states", "error", err)
			}
			s.expireGenerations(ctx)
			s.logins.sweep()
			s.invites.sweep()
			s.genTokens.sweep()
		}
	}
}
