package server

import (
	"net/http"
	"strings"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

// handleOverview returns the overview page's panels (summary cards come from /api/v1/dashboard). Real data: operator, recent
// audit log entries, compliance counts, fleet snapshots, Docker containers.
// Placeholder data: see demo.go. Each part degrades independently: a failing
// source is logged and reported in "errors" instead of failing the whole page.
func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	ctx := r.Context()
	errs := []string{}

	audits, _, err := s.store.ListAuditLog(ctx, db.AuditLogQuery{Limit: 5})
	if err != nil {
		s.logger.Error("failed to fetch audit logs", "error", err)
		errs = append(errs, "auditLogs")
		audits = []db.AuditEntry{}
	}
	complianceCounts, err := s.store.GetComplianceCounts(ctx)
	if err != nil {
		s.logger.Error("failed to get compliance counts", "error", err)
		errs = append(errs, "compliance")
	}
	fleetSnapshots, err := s.store.ListLatestFleetSnapshots(ctx)
	if err != nil {
		s.logger.Error("failed to list fleet snapshots", "error", err)
		errs = append(errs, "fleetSnapshots")
		fleetSnapshots = []db.FleetSnapshot{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"operator":       s.operatorInfo(r, user),
		"grafanaBaseUrl": s.cfg.GrafanaURL,
		"clusters":       demoClusters,
		"configs":        demoConfigs,
		"secrets":        demoSecrets,
		// Tells the UI which fields above are placeholders (see demo.go).
		"sampleData": demoFields,
		"compliance": map[string]any{"counts": complianceCounts},
		// Parts of this response that could not be loaded.
		"errors":         errs,
		"fleetSnapshots": fleetSnapshots,
		"auditLogs":      audits,
		"dockerWatch":    s.docker.Watch(ctx),
	})
}

// grafanaContainersDashboard is the path of the per-container dashboard. The
// uid is fixed in infra/monitoring/dashboards/containers.go (ContainersUID).
const grafanaContainersDashboard = "/d/kintsugi-containers"

type containersResponse struct {
	docker.WatchReport
	// GrafanaDashboardURL is the container dashboard; the UI adds
	// ?var-container=<name> to open it for one container.
	GrafanaDashboardURL string `json:"grafanaDashboardUrl"`
}

// handleContainers returns the containers labelled kintsugi.watch=true and the daemon status.
func (s *Server) handleContainers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, containersResponse{
		WatchReport:         s.docker.Watch(r.Context()),
		GrafanaDashboardURL: strings.TrimRight(s.cfg.GrafanaURL, "/") + grafanaContainersDashboard,
	})
}

// handleMe returns the signed-in user, for the page header on every page.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.operatorInfo(r, userFrom(r)))
}

func (s *Server) operatorInfo(r *http.Request, user *db.User) map[string]any {
	return map[string]any{
		"email":         user.Email,
		"role":          user.Role,
		"twoFaEnforced": !s.bypass2FA(r) && user.TOTPEnabled,
		"hasTotp":       user.TOTPEnabled && user.TOTPSecret != "",
	}
}

// handleRotateSecret records a rotation request. It does not yet write to a
// secret store: only the audit entry is real.
func (s *Server) handleRotateSecret(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	var req struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := decodeJSON(w, r, &req); err != nil || req.Key == "" || req.Value == "" {
		writeError(w, http.StatusBadRequest, "key and value required")
		return
	}

	// The value is discarded: no secret store is connected yet (see demo.go).
	s.recordAudit(r, user.Email, "secret.rotate.requested", req.Key, "production",
		map[string]any{"secret_store": "not_connected"})
	s.logger.Info("secret rotation requested (no secret store connected; value discarded)",
		"actor", user.Email, "secret_key", req.Key)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":  "recorded",
		"key":     req.Key,
		"stored":  false,
		"message": "Rotation request recorded in the audit log. No secret store is connected yet, so the value was not saved.",
	})
}
