package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/audit"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
)

const (
	// maxCLIReportBytes bounds an uploaded report (findings for a large repo
	// can exceed the default 1 MiB request limit).
	maxCLIReportBytes = 16 << 20
	maxFindingsPerRun = 50_000
	maxWarningsPerRun = 500
)

var (
	validFindingStatuses = map[string]bool{audit.StatusPass: true, audit.StatusDrift: true, audit.StatusViolation: true}
	validAlignmentStates = map[string]bool{"aligned": true, "drifted": true, "sleeping": true, "degraded": true}
)

// policyRules loads the rules from policy_rules, the single source of rules.
func (s *Server) policyRules(ctx context.Context) ([]audit.Rule, error) {
	rows, err := s.store.ListPolicyRules(ctx)
	if err != nil {
		return nil, err
	}
	rules := make([]audit.Rule, 0, len(rows))
	for _, r := range rows {
		rules = append(rules, audit.Rule{
			ID: r.ID, Scope: r.Scope, Environment: r.Environment, Severity: r.Severity,
			Description: r.Description, RequiredKeys: r.RequiredKeys, Enabled: r.Enabled,
		})
	}
	return rules, nil
}

// handleCLIPolicyRules gives the kintsugi-audit CLI the rules to evaluate.
func (s *Server) handleCLIPolicyRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.policyRules(r.Context())
	if err != nil {
		s.serverError(w, "load policy rules", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

// handleCLIReport stores a scan report uploaded by the kintsugi-audit CLI.
func (s *Server) handleCLIReport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxCLIReportBytes)
	var report audit.ReportPayload
	if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
		writeError(w, http.StatusBadRequest, "invalid report JSON: "+err.Error())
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
	if msg := s.validateReport(r.Context(), &report); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	runID, action, err := s.saveScanReport(r.Context(), report.Actor, report)
	if err != nil {
		s.serverError(w, "save CLI report", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":        "recorded",
		"runId":         runID,
		"action":        action,
		"findingsSaved": len(report.Findings),
		"fleetSaved":    len(report.FleetSnapshots),
	})
}

// validateReport checks an uploaded report before anything is stored; it
// returns a message for the client, or "" if the report is acceptable.
func (s *Server) validateReport(ctx context.Context, report *audit.ReportPayload) string {
	if report.Command == "" {
		return "command is required"
	}
	if len(report.Findings) > maxFindingsPerRun {
		return fmt.Sprintf("too many findings (%d; max %d)", len(report.Findings), maxFindingsPerRun)
	}
	if len(report.Warnings) > maxWarningsPerRun {
		report.Warnings = append(report.Warnings[:maxWarningsPerRun], "(further warnings truncated)")
	}
	rules, err := s.policyRules(ctx)
	if err != nil {
		return "could not load policy rules"
	}
	known := map[string]bool{}
	for _, rule := range rules {
		known[rule.ID] = true
	}
	for i, f := range report.Findings {
		switch {
		case !known[f.RuleID]:
			return fmt.Sprintf("finding %d: unknown rule %q", i, f.RuleID)
		case !validFindingStatuses[f.Status]:
			return fmt.Sprintf("finding %d: invalid status %q", i, f.Status)
		case f.ResourceName == "" || f.ResourceKind == "":
			return fmt.Sprintf("finding %d: resourceKind and resourceName are required", i)
		}
		if f.Environment == "" {
			report.Findings[i].Environment = report.Environment
		}
	}
	for i, snap := range report.FleetSnapshots {
		if snap.ClusterName == "" || !validAlignmentStates[snap.AlignmentState] {
			return fmt.Sprintf("fleet snapshot %d: clusterName and a valid alignmentState are required", i)
		}
	}
	return ""
}

// handleRunAudit runs a scan of the server's repository checkout and local Docker.
func (s *Server) handleRunAudit(w http.ResponseWriter, r *http.Request) {
	rules, err := s.policyRules(r.Context())
	if err != nil {
		s.serverError(w, "load policy rules", err)
		return
	}
	report := audit.RunScan(r.Context(), audit.Options{
		RepoRoot:        s.cfg.RepoRoot,
		Environment:     "development",
		Rules:           rules,
		Containers:      s.docker.List,
		ComposeProjects: s.cfg.AuditComposeProjects,
		Source:          "portal-scan",
	})

	runID, _, err := s.saveScanReport(r.Context(), userFrom(r).Email, report)
	if err != nil {
		s.serverError(w, "save audit scan", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runId": runID, "report": report})
}

// saveScanReport stores a run with its findings, snapshots and a
// cli.run.passed / cli.run.failed audit log entry, atomically.
func (s *Server) saveScanReport(ctx context.Context, actor string, report audit.ReportPayload) (runID, action string, err error) {
	action = "cli.run.passed"
	if report.ExitCode != 0 {
		action = "cli.run.failed"
	}
	in := db.AuditRunInput{
		Source:         report.Source,
		Environment:    report.Environment,
		Actor:          actor,
		Command:        report.Command,
		ExitCode:       report.ExitCode,
		DurationMs:     report.DurationMs,
		Summary:        report.OutputTail,
		Warnings:       report.Warnings,
		Findings:       report.Findings,
		FleetSnapshots: report.FleetSnapshots,
		AuditAction:    action,
		AuditMetadata: map[string]any{
			"exit_code":      report.ExitCode,
			"duration_ms":    report.DurationMs,
			"output_tail":    report.OutputTail,
			"findings_count": len(report.Findings),
			"warning_count":  len(report.Warnings),
			"fleet_count":    len(report.FleetSnapshots),
			"source":         report.Source,
		},
	}
	if report.Repo != nil {
		in.RepoRevision, in.RepoBranch, in.RepoDirty = report.Repo.Revision, report.Repo.Branch, &report.Repo.Dirty
		in.AuditMetadata["repo_revision"] = report.Repo.Revision
	}
	runID, err = s.store.RecordAuditRun(ctx, in)
	if err != nil {
		return "", "", err
	}
	return runID, action, nil
}

// handleAuditFindings returns the current compliance state: the latest run per
// source and environment, and all of their findings.
func (s *Server) handleAuditFindings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	runs, err := s.store.ListLatestRuns(ctx)
	if err != nil {
		s.serverError(w, "list audit runs", err)
		return
	}
	findings, err := s.store.ListCurrentFindings(ctx)
	if err != nil {
		s.serverError(w, "list findings", err)
		return
	}
	counts, err := s.store.GetComplianceCounts(ctx)
	if err != nil {
		s.serverError(w, "count findings", err)
		return
	}
	rules, err := s.policyRules(ctx)
	if err != nil {
		s.serverError(w, "load policy rules", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "counts": counts, "findings": findings, "rules": rules})
}

// handleAuditLog returns one page of the audit log (newest first).
// Query: limit (1–200, default 50), env (optional), before (cursor from the previous page).
func (s *Server) handleAuditLog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 50
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			writeError(w, http.StatusBadRequest, "limit must be between 1 and 200")
			return
		}
		limit = n
	}
	query := db.AuditLogQuery{Limit: limit, Environment: q.Get("env")}
	if query.Environment == "all" {
		query.Environment = ""
	}
	if v := q.Get("before"); v != "" {
		cursor, err := decodeAuditCursor(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid cursor")
			return
		}
		query.Before = cursor
	}

	entries, next, err := s.store.ListAuditLog(r.Context(), query)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusBadRequest, "invalid cursor")
		return
	}
	if err != nil {
		s.serverError(w, "list audit log", err)
		return
	}
	resp := map[string]any{"entries": entries, "next": nil}
	if next != nil {
		resp["next"] = encodeAuditCursor(next)
	}
	writeJSON(w, http.StatusOK, resp)
}

// Cursors are opaque to clients: base64url("<unix nanoseconds>_<entry id>").
func encodeAuditCursor(c *db.AuditCursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d_%s", c.CreatedAt.UnixNano(), c.ID)))
}

func decodeAuditCursor(s string) (*db.AuditCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	ts, id, ok := strings.Cut(string(raw), "_")
	if !ok {
		return nil, errors.New("malformed cursor")
	}
	nanos, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return nil, err
	}
	if !uuidPattern.MatchString(id) {
		return nil, errors.New("malformed cursor ID")
	}
	return &db.AuditCursor{CreatedAt: time.Unix(0, nanos), ID: id}, nil
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
