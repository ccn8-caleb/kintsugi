package server

import (
	"net/http"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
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
		// Tells the UI which fields above are placeholders (see demo.go).
		"sampleData": demoFields,
		"compliance": map[string]any{"counts": complianceCounts},
		// Parts of this response that could not be loaded.
		"errors":         errs,
		"fleetSnapshots": fleetSnapshots,
		"auditLogs":      audits,
		"dockerWatch":    s.watch(ctx),
	})
}

// grafanaContainersDashboard is the path of the per-container dashboard. The
// uid is part of what Kintsugi needs from Grafana (docs/platform-requirements.md).
const grafanaContainersDashboard = "/d/kintsugi-containers"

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
