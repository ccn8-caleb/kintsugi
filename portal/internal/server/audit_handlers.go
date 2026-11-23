package server

import (
	"context"
	"fmt"
	"net/http"

	"github.com/ccn8-caleb/kintsugi/portal/internal/audit"
)

// handleCLIReport stores a scan report uploaded by the kintsugi-audit CLI.
func (s *Server) handleCLIReport(w http.ResponseWriter, r *http.Request) {
	var report audit.ReportPayload
	if err := decodeJSON(w, r, &report); err != nil || report.Command == "" {
		writeError(w, http.StatusBadRequest, "command is required")
		return
	}
	if report.Actor == "" {
		report.Actor = s.cfg.AdminEmail
	}
	if report.Environment == "" {
		report.Environment = "development"
	}
	if report.Source == "" {
		report.Source = "go-cli"
	}

	action, err := s.saveScanReport(r.Context(), report.Actor, report)
	if err != nil {
		s.logger.Error("failed to save CLI report", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to persist report")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":        "recorded",
		"action":        action,
		"findingsSaved": len(report.Findings),
		"fleetSaved":    len(report.FleetSnapshots),
	})
}

// handleRunAudit runs a scan of the local repository from the portal itself.
func (s *Server) handleRunAudit(w http.ResponseWriter, r *http.Request) {
	report := audit.RunScan(r.Context(), s.cfg.RepoRoot, "development")
	report.Source = "portal-scan"

	if _, err := s.saveScanReport(r.Context(), userFrom(r).Email, report); err != nil {
		s.logger.Error("failed to save audit scan", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to save scan results")
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// saveScanReport persists a report's findings and fleet snapshots, then writes
// a cli.run.passed / cli.run.failed audit entry. Returns that action name.
func (s *Server) saveScanReport(ctx context.Context, actor string, report audit.ReportPayload) (string, error) {
	if err := s.store.RecordPolicyFindings(ctx, report.Source, report.Findings); err != nil {
		return "", fmt.Errorf("record policy findings: %w", err)
	}
	for _, snap := range report.FleetSnapshots {
		if err := s.store.RecordFleetSnapshot(ctx, snap); err != nil {
			return "", fmt.Errorf("record fleet snapshot %s: %w", snap.ClusterName, err)
		}
	}

	action := "cli.run.passed"
	if report.ExitCode != 0 {
		action = "cli.run.failed"
	}
	meta := map[string]any{
		"exit_code":      report.ExitCode,
		"duration_ms":    report.DurationMs,
		"output_tail":    report.OutputTail,
		"findings_count": len(report.Findings),
		"fleet_count":    len(report.FleetSnapshots),
	}
	if err := s.store.RecordAudit(ctx, actor, action, report.Command, report.Environment, meta); err != nil {
		return "", fmt.Errorf("record audit entry: %w", err)
	}
	return action, nil
}
