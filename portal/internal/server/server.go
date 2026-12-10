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
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/config"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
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
	// docker reads local containers (cached briefly; see internal/docker).
	docker *docker.Client
	// sampler collects per-container resource stats in the background (started by ListenAndServe).
	sampler *docker.Sampler
	// started is when the server was created (for the uptime card).
	started time.Time
	// sso lists the configured OIDC providers in display order (empty = SSO off).
	sso []*ssoProvider
	// secretsCache holds the Configs & Secrets inventory and the secret store client.
	secretsCache secretsCache
}

// New builds the server. When OIDC is configured it runs provider discovery,
// so ctx must stay alive for the server's lifetime (signing keys refresh with it).
func New(ctx context.Context, cfg config.Config, store *db.Store, logger *slog.Logger, ui fs.FS) (*Server, error) {
	s := &Server{
		cfg: cfg, store: store, logger: logger, ui: ui,
		logins:    newLoginGuard(),
		invites:   newFailureLimiter(10, 15*time.Minute, 15*time.Minute),
		genTokens: newFailureLimiter(10, 15*time.Minute, 15*time.Minute),
		docker:    docker.NewClientFromEnv(),
		started:   time.Now(),
	}
	s.sampler = s.docker.NewSampler(statsInterval)
	secretStore, err := newSecretStore(ctx, cfg.SecretsBackend, cfg.SecretsPrefix, cfg.SSMEndpoint, cfg.OpenBaoAddr, cfg.OpenBaoToken, cfg.OpenBaoMount, cfg.OpenBaoNamespace)
	if err != nil {
		logger.Error("secret store unavailable", "backend", cfg.SecretsBackend, "error", err)
		secretStore, s.secretsCache.storeErr = unavailableStore{name: cfg.SecretsBackend}, err
	}
	s.secretsCache.store = secretStore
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

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})

	// Authentication
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/v1/auth/config", s.handleAuthConfig)
	mux.HandleFunc("POST /api/v1/auth/oidc/{provider}/start", s.handleOIDCStart)
	mux.HandleFunc("GET /api/v1/auth/oidc/{provider}/callback", s.handleOIDCCallback)

	// Dashboard data
	mux.HandleFunc("GET /api/v1/me", s.requireSession(s.handleMe))
	mux.HandleFunc("GET /api/v1/me/tokens", s.requireSession(sessionOnly(s.handleListTokens)))
	mux.HandleFunc("POST /api/v1/me/tokens", s.requireSession(sessionOnly(s.handleCreateToken)))
	mux.HandleFunc("DELETE /api/v1/me/tokens/{id}", s.requireSession(sessionOnly(s.handleRevokeToken)))
	mux.HandleFunc("GET /api/v1/overview", s.requireRole(roleViewer, s.handleOverview))
	mux.HandleFunc("GET /api/v1/secrets", s.requireRole(roleViewer, s.handleSecretsInventory))
	mux.HandleFunc("GET /api/v1/workloads", s.requireRole(roleViewer, s.handleWorkloads))
	mux.HandleFunc("PUT /api/v1/me/container-view", s.requireRole(roleViewer, s.handleSetContainerView))
	mux.HandleFunc("GET /api/v1/dashboard", s.requireRole(roleViewer, s.handleDashboard))
	mux.HandleFunc("PUT /api/v1/me/dashboard", s.requireRole(roleViewer, s.handleSetDashboardCards))
	mux.HandleFunc("PUT /api/v1/settings/branding", s.requireRole(roleAdmin, s.handleSetBranding))
	mux.HandleFunc("GET /api/v1/settings/integrations", s.requireRole(roleOperator, s.handleIntegrations))
	mux.HandleFunc("GET /api/v1/environments", s.requireRole(roleViewer, s.handleGetEnvironments))
	mux.HandleFunc("PUT /api/v1/settings/environments", s.requireRole(roleAdmin, s.handleSetEnvironments))
	mux.HandleFunc("GET /api/v1/settings/hosting-cost", s.requireRole(roleViewer, s.handleGetHostingCost))
	mux.HandleFunc("PUT /api/v1/settings/hosting-cost", s.requireRole(roleAdmin, s.handleSetHostingCost))

	// Audit scans: uploaded by the kintsugi-audit CLI, or run on demand from the UI
	mux.HandleFunc("GET /api/v1/cli/policy-rules", s.requireCLIToken(s.handleCLIPolicyRules))
	mux.HandleFunc("POST /api/v1/cli/report", s.requireCLIToken(s.handleCLIReport))
	mux.HandleFunc("POST /api/v1/cli/pipeline-report", s.requireCLIToken(s.handleCLIPipelineReport))
	mux.HandleFunc("GET /api/v1/pipelines", s.requireRole(roleViewer, s.handleListPipelines))
	mux.HandleFunc("GET /api/v1/pipelines/run", s.requireRole(roleViewer, s.handleGetPipelineRun))
	mux.HandleFunc("GET /api/v1/pipelines/steps", s.requireRole(roleViewer, s.handlePipelineSteps))
	mux.HandleFunc("POST /api/v1/audit/run", s.requireRole(roleOperator, s.handleRunAudit))
	mux.HandleFunc("GET /api/v1/policies", s.requireRole(roleViewer, s.handleListPolicies))
	mux.HandleFunc("POST /api/v1/policies/dry-run", s.requireRole(roleViewer, s.handlePolicyDryRun))
	mux.HandleFunc("POST /api/v1/policies/check", s.requireRole(roleViewer, s.handlePolicyCheck))
	mux.HandleFunc("POST /api/v1/policy-changes", s.requireRole(roleOperator, s.handleCreatePolicyChange))
	mux.HandleFunc("PUT /api/v1/policy-changes/{id}", s.requireRole(roleOperator, s.handleUpdatePolicyChange))
	mux.HandleFunc("POST /api/v1/policy-changes/{id}/submit", s.requireRole(roleOperator, s.policyTransition("submit")))
	mux.HandleFunc("POST /api/v1/policy-changes/{id}/withdraw", s.requireRole(roleOperator, s.policyTransition("withdraw")))
	mux.HandleFunc("POST /api/v1/policy-changes/{id}/approve", s.requireRole(roleAdmin, s.policyTransition("approve")))
	mux.HandleFunc("POST /api/v1/policy-changes/{id}/request-changes", s.requireRole(roleAdmin, s.policyTransition("request-changes")))
	mux.HandleFunc("POST /api/v1/policy-changes/{id}/land", s.requireRole(roleOperator, s.handlePolicyChangeLand))
	mux.HandleFunc("GET /api/v1/audit/findings", s.requireRole(roleViewer, s.handleAuditFindings))
	mux.HandleFunc("GET /api/v1/audit/log", s.requireRole(roleViewer, s.handleAuditLog))

	// User administration (admin only; mutations also require step-up confirmation)
	mux.HandleFunc("GET /api/v1/admin/users", s.requireRole(roleAdmin, sessionOnly(s.handleListUsers)))
	mux.HandleFunc("PATCH /api/v1/admin/users/{id}", s.requireRole(roleAdmin, sessionOnly(s.handleUpdateUser)))
	mux.HandleFunc("POST /api/v1/admin/users/{id}/reset", s.requireRole(roleAdmin, sessionOnly(s.handleResetUser)))
	mux.HandleFunc("DELETE /api/v1/admin/users/{id}", s.requireRole(roleAdmin, sessionOnly(s.handleDeleteUser)))
	mux.HandleFunc("POST /api/v1/admin/invites", s.requireRole(roleAdmin, sessionOnly(s.handleCreateInvite)))
	mux.HandleFunc("DELETE /api/v1/admin/invites/{id}", s.requireRole(roleAdmin, sessionOnly(s.handleRevokeInvite)))

	// Template builder: blocks and templates. Viewers see published versions and
	// can preview them; operators create and edit drafts; admins publish.
	for _, kind := range []struct{ name, path string }{{"block", "/api/v1/template-blocks"}, {"template", "/api/v1/templates"}} {
		mux.HandleFunc("POST "+kind.path+"/{id}/submit", s.requireRole(roleOperator, s.transition(kind.name, "submit")))
		mux.HandleFunc("POST "+kind.path+"/{id}/publish", s.requireRole(roleAdmin, s.transition(kind.name, "publish")))
		mux.HandleFunc("POST "+kind.path+"/{id}/request-changes", s.requireRole(roleAdmin, s.transition(kind.name, "request-changes")))
		mux.HandleFunc("POST "+kind.path+"/{id}/deprecate", s.requireRole(roleAdmin, s.transition(kind.name, "deprecate")))
		mux.HandleFunc("DELETE "+kind.path+"/{id}", s.requireRole(roleOperator, s.handleCatalogDelete(kind.name)))
		mux.HandleFunc("POST "+kind.path+"/{id}/hide", s.requireRole(roleAdmin, s.handleCatalogHide(kind.name, true)))
		mux.HandleFunc("POST "+kind.path+"/{id}/unhide", s.requireRole(roleAdmin, s.handleCatalogHide(kind.name, false)))
	}
	mux.HandleFunc("GET /api/v1/template-blocks", s.requireRole(roleViewer, s.handleListBlocks))
	mux.HandleFunc("GET /api/v1/template-blocks/{id}", s.requireRole(roleViewer, s.handleGetBlock))
	mux.HandleFunc("POST /api/v1/template-blocks/{id}/render", s.requireRole(roleViewer, s.handleRenderBlock))
	mux.HandleFunc("POST /api/v1/template-blocks", s.requireRole(roleOperator, s.handleCreateBlock))
	mux.HandleFunc("PUT /api/v1/template-blocks/{id}", s.requireRole(roleOperator, s.handleUpdateBlock))
	mux.HandleFunc("POST /api/v1/template-blocks/{id}/new-version", s.requireRole(roleOperator, s.handleNewBlockVersion))
	mux.HandleFunc("GET /api/v1/templates", s.requireRole(roleViewer, s.handleListTemplates))
	mux.HandleFunc("GET /api/v1/templates/{id}", s.requireRole(roleViewer, s.handleGetTemplate))
	mux.HandleFunc("POST /api/v1/templates", s.requireRole(roleOperator, s.handleCreateTemplate))
	mux.HandleFunc("PUT /api/v1/templates/{id}", s.requireRole(roleOperator, s.handleUpdateTemplate))
	mux.HandleFunc("POST /api/v1/templates/{id}/new-version", s.requireRole(roleOperator, s.handleNewTemplateVersion))
	mux.HandleFunc("POST /api/v1/templates/preview", s.requireRole(roleViewer, s.handlePreview))
	mux.HandleFunc("POST /api/v1/templates/{id}/generate", s.requireRole(roleViewer, s.handleGenerate))
	mux.HandleFunc("GET /api/v1/generations", s.requireRole(roleViewer, s.handleListGenerations))
	mux.HandleFunc("GET /api/v1/generations/{id}", s.requireRole(roleViewer, s.handleGetGeneration))
	mux.HandleFunc("GET /api/v1/generations/{id}/zip", s.requireRole(roleViewer, s.handleGenerationZip))
	mux.HandleFunc("POST /api/v1/generations/{id}/regenerate", s.requireRole(roleViewer, s.handleRegenerate))

	// VSCode extension (no session; the generation's one-time token is the credential)
	mux.HandleFunc("GET /api/v1/generations/{id}/files", s.handleFetchGenerationFiles)
	mux.HandleFunc("POST /api/v1/generations/{id}/applied", s.handleGenerationApplied)

	// Invitation acceptance (public; the one-time token is the credential)
	mux.HandleFunc("POST /api/v1/invites/open", s.handleOpenInvite)
	mux.HandleFunc("POST /api/v1/invites/accept", s.handleAcceptInvite)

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
