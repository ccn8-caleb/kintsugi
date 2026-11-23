// Package server wires the portal's HTTP routes, middleware and handlers.
package server

import (
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/ccn8-caleb/kintsugi/portal/internal/config"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
)

const sessionCookie = "kintsugi_session"

type Server struct {
	cfg    config.Config
	store  *db.Store
	logger *slog.Logger
	ui     fs.FS // built Astro site (ui/dist)
}

func New(cfg config.Config, store *db.Store, logger *slog.Logger, ui fs.FS) *Server {
	return &Server{cfg: cfg, store: store, logger: logger, ui: ui}
}

// Handler returns the fully routed HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})

	// Authentication
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/v1/auth/config", s.handleAuthConfig)

	// Dashboard data
	mux.HandleFunc("GET /api/v1/overview", s.requireSession(s.handleOverview))
	mux.HandleFunc("POST /api/v1/secrets/rotate", s.requireSession(s.handleRotateSecret))

	// Audit scans: uploaded by the kintsugi-audit CLI, or run on demand from the UI
	mux.HandleFunc("POST /api/v1/cli/report", s.requireCLIToken(s.handleCLIReport))
	mux.HandleFunc("POST /api/v1/audit/run", s.requireSession(s.handleRunAudit))

	// Static UI (session-gated except for the login page and assets)
	mux.Handle("/", s.uiHandler())

	return mux
}

func (s *Server) ListenAndServe() error {
	addr := ":" + s.cfg.Port
	s.logger.Info("kintsugi portal listening", "url", fmt.Sprintf("http://localhost:%s", s.cfg.Port))
	return http.ListenAndServe(addr, s.Handler())
}
