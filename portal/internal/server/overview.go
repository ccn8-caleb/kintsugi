package server

import (
	"net/http"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

// handleOverview returns everything the dashboard pages render. Real data:
// operator, audit logs, compliance, fleet snapshots, Docker containers.
// Placeholder data: see demo.go.
func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	ctx := r.Context()

	audits, err := s.store.ListRecentAudits(ctx, 15)
	if err != nil {
		s.logger.Error("failed to fetch audit logs", "error", err)
		audits = []db.AuditEntry{}
	}
	complianceCounts, err := s.store.GetComplianceCounts(ctx)
	if err != nil {
		s.logger.Error("failed to get compliance counts", "error", err)
	}
	latestFindings, err := s.store.ListLatestFindings(ctx, 30)
	if err != nil {
		s.logger.Error("failed to list policy findings", "error", err)
		latestFindings = []db.PolicyFinding{}
	}
	fleetSnapshots, err := s.store.ListLatestFleetSnapshots(ctx)
	if err != nil {
		s.logger.Error("failed to list fleet snapshots", "error", err)
		fleetSnapshots = []db.FleetSnapshot{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"operator":       s.operatorInfo(user),
		"grafanaBaseUrl": s.cfg.GrafanaURL,
		"summary":        demoSummary(complianceCounts.Violations),
		"clusters":       demoClusters,
		"configs":        demoConfigs,
		"secrets":        demoSecrets,
		// Tells the UI which fields above are placeholders (see demo.go).
		"sampleData": demoFields,
		"compliance": map[string]any{
			"counts":   complianceCounts,
			"findings": latestFindings,
		},
		"fleetSnapshots": fleetSnapshots,
		"auditLogs":      audits,
		"dockerWatch":    docker.InspectWatched(ctx),
	})
}

// handleMe returns the signed-in user, for the page header on every page.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.operatorInfo(userFrom(r)))
}

func (s *Server) operatorInfo(user *db.User) map[string]any {
	return map[string]any{
		"email":         user.Email,
		"role":          user.Role,
		"twoFaEnforced": !s.cfg.Bypass2FA && user.TOTPEnabled,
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
