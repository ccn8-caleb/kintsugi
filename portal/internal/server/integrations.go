package server

// Settings → Integrations: read-only status of what is configured through
// environment variables. Never returns secrets, only whether they are set.

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

const integrationCheckTimeout = 3 * time.Second

func (s *Server) handleIntegrations(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	daemon := s.docker.Watch(ctx).Daemon
	dockerHost := os.Getenv("DOCKER_HOST")
	if dockerHost == "" {
		dockerHost = "unix:///var/run/docker.sock (default)"
	}
	dockerInfo := map[string]any{"state": daemon.State, "message": daemon.Message, "host": dockerHost}
	if info, err := s.docker.Info(ctx); err == nil {
		dockerInfo["version"] = info.ServerVersion
		dockerInfo["os"] = info.OperatingSystem
	}

	sso := []map[string]any{}
	for _, p := range s.cfg.OIDCProviders {
		name := p.DisplayName
		if name == "" {
			name = p.ID
		}
		sso = append(sso, map[string]any{"id": p.ID, "name": name, "issuer": p.IssuerURL, "requiredAmr": p.RequiredAMR})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"docker":  dockerInfo,
		"grafana": s.checkGrafana(ctx),
		"sso":     sso,
		"cli":     map[string]any{"tokenConfigured": s.cfg.CLIToken != ""},
		"secrets": s.secretsInventory(ctx, false).Store,
		"portal": map[string]any{
			"publicUrl":            s.cfg.PublicURL,
			"devMode":              s.cfg.DevMode,
			"bypass2fa":            s.cfg.Bypass2FA,
			"auditComposeProjects": s.cfg.AuditComposeProjects,
		},
	})
}

// checkGrafana calls Grafana's unauthenticated health endpoint.
func (s *Server) checkGrafana(ctx context.Context) map[string]any {
	base := strings.TrimRight(s.cfg.GrafanaURL, "/")
	out := map[string]any{"url": base, "configured": base != "", "reachable": false}
	if base == "" {
		out["message"] = "GRAFANA_ROOT_URL is not set"
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, integrationCheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/health", nil)
	if err != nil {
		out["message"] = err.Error()
		return out
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		out["message"] = "not reachable from the portal: " + err.Error()
		return out
	}
	res.Body.Close()
	out["reachable"] = res.StatusCode == http.StatusOK
	out["message"] = fmt.Sprintf("GET /api/health: HTTP %d", res.StatusCode)
	return out
}
