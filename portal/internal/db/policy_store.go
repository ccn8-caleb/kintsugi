package db

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// PolicyRule is a row of policy_rules (see audit.Rule for semantics).
type PolicyRule struct {
	ID           string
	Scope        string
	Environment  string
	Severity     string
	Description  string
	RequiredKeys []string
	Enabled      bool
}

type PolicyFindingInput struct {
	RuleID       string         `json:"ruleId"`
	Environment  string         `json:"environment"`
	ResourceKind string         `json:"resourceKind"`
	ResourceName string         `json:"resourceName"`
	Status       string         `json:"status"` // "pass" | "drift" | "violation"
	MissingKeys  []string       `json:"missingKeys"`
	Details      map[string]any `json:"details"`
}

type PolicyFinding struct {
	ID           string         `json:"id"`
	RunID        string         `json:"runId"`
	RuleID       string         `json:"ruleId"`
	Environment  string         `json:"environment"`
	ResourceKind string         `json:"resourceKind"`
	ResourceName string         `json:"resourceName"`
	Status       string         `json:"status"`
	MissingKeys  []string       `json:"missingKeys"`
	Details      map[string]any `json:"details"`
	Source       string         `json:"source"`
	ObservedAt   time.Time      `json:"observedAt"`
}

type FleetSnapshotInput struct {
	ClusterName      string         `json:"clusterName"`
	Environment      string         `json:"environment"`
	DesiredRevision  string         `json:"desiredRevision"`
	ObservedRevision string         `json:"observedRevision"`
	K8sVersion       string         `json:"k8sVersion"`
	AlignmentState   string         `json:"alignmentState"` // "aligned" | "drifted" | "sleeping" | "degraded"
	Summary          map[string]any `json:"summary"`
}

type FleetSnapshot struct {
	ID               string         `json:"id"`
	ClusterName      string         `json:"clusterName"`
	Environment      string         `json:"environment"`
	DesiredRevision  string         `json:"desiredRevision"`
	ObservedRevision string         `json:"observedRevision"`
	K8sVersion       string         `json:"k8sVersion"`
	AlignmentState   string         `json:"alignmentState"`
	Summary          map[string]any `json:"summary"`
	RecordedAt       time.Time      `json:"recordedAt"`
}

type ComplianceCounts struct {
	Passing    int `json:"passing"`
	Drifted    int `json:"drifted"`
	Violations int `json:"violations"`
}

// AuditRunInput is one scan to record, with everything it produced.
type AuditRunInput struct {
	Source, Environment, Actor, Command string
	ExitCode                            int
	DurationMs                          int64
	Summary                             string
	Warnings                            []string
	RepoRevision, RepoBranch            string // empty when unknown
	RepoDirty                           *bool
	Findings                            []PolicyFindingInput
	FleetSnapshots                      []FleetSnapshotInput
	// AuditAction and AuditMetadata describe the audit_logs entry written in
	// the same transaction (e.g. "cli.run.failed").
	AuditAction   string
	AuditMetadata map[string]any
}

// AuditRun is a recorded scan.
type AuditRun struct {
	ID           string           `json:"id"`
	Source       string           `json:"source"`
	Environment  string           `json:"environment"`
	Actor        string           `json:"actor"`
	Command      string           `json:"command"`
	ExitCode     int              `json:"exitCode"`
	DurationMs   int64            `json:"durationMs"`
	Summary      string           `json:"summary"`
	Warnings     []string         `json:"warnings"`
	RepoRevision *string          `json:"repoRevision,omitempty"`
	RepoBranch   *string          `json:"repoBranch,omitempty"`
	RepoDirty    *bool            `json:"repoDirty,omitempty"`
	Counts       ComplianceCounts `json:"counts"`
	CreatedAt    time.Time        `json:"createdAt"`
}

func (s *Store) ListPolicyRules(ctx context.Context) ([]PolicyRule, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, scope, environment, severity, description, required_keys, enabled
		FROM policy_rules ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PolicyRule{}
	for rows.Next() {
		var r PolicyRule
		if err := rows.Scan(&r.ID, &r.Scope, &r.Environment, &r.Severity, &r.Description, &r.RequiredKeys, &r.Enabled); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RecordAuditRun stores a scan, its findings and fleet snapshots, and its
// audit log entry in one transaction: either all of it is saved or none.
func (s *Store) RecordAuditRun(ctx context.Context, in AuditRunInput) (string, error) {
	var runID string
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		warnings := in.Warnings
		if warnings == nil {
			warnings = []string{}
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO audit_runs (source, environment, actor, command, exit_code, duration_ms, summary, warnings,
			                        repo_revision, repo_branch, repo_dirty)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), NULLIF($10, ''), $11)
			RETURNING id`,
			in.Source, in.Environment, in.Actor, in.Command, in.ExitCode, in.DurationMs, in.Summary, warnings,
			in.RepoRevision, in.RepoBranch, in.RepoDirty,
		).Scan(&runID)
		if err != nil {
			return fmt.Errorf("insert run: %w", err)
		}

		batch := &pgx.Batch{}
		for _, f := range in.Findings {
			missing := f.MissingKeys
			if missing == nil {
				missing = []string{}
			}
			details, err := json.Marshal(nonNilMap(f.Details))
			if err != nil {
				return err
			}
			batch.Queue(`
				INSERT INTO policy_findings (run_id, rule_id, environment, resource_kind, resource_name, status, missing_keys, details, source)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9)`,
				runID, f.RuleID, f.Environment, f.ResourceKind, f.ResourceName, f.Status, missing, string(details), in.Source)
		}
		for _, snap := range in.FleetSnapshots {
			summary, err := json.Marshal(nonNilMap(snap.Summary))
			if err != nil {
				return err
			}
			batch.Queue(`
				INSERT INTO fleet_snapshots (cluster_name, environment, desired_revision, observed_revision, k8s_version, alignment_state, summary)
				VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb)`,
				snap.ClusterName, snap.Environment, snap.DesiredRevision, snap.ObservedRevision, snap.K8sVersion, snap.AlignmentState, string(summary))
		}
		meta, err := json.Marshal(nonNilMap(in.AuditMetadata))
		if err != nil {
			return err
		}
		batch.Queue(`
			INSERT INTO audit_logs (actor_email, action, target, environment, metadata)
			VALUES ($1, $2, $3, $4, $5::jsonb)`,
			in.Actor, in.AuditAction, in.Command, in.Environment, string(meta))

		results := tx.SendBatch(ctx, batch)
		for i := 0; i < batch.Len(); i++ {
			if _, err := results.Exec(); err != nil {
				results.Close()
				return fmt.Errorf("insert run data: %w", err)
			}
		}
		return results.Close()
	})
	return runID, err
}

// latestRunsCTE selects the newest run per (source, environment): together
// they make up the current compliance state.
const latestRunsCTE = `
	latest AS (
		SELECT DISTINCT ON (source, environment) id
		FROM audit_runs
		ORDER BY source, environment, created_at DESC
	)`

// ListLatestRuns returns the newest run per (source, environment), with counts.
func (s *Store) ListLatestRuns(ctx context.Context) ([]AuditRun, error) {
	rows, err := s.pool.Query(ctx, `
		WITH `+latestRunsCTE+`
		SELECT r.id, r.source, r.environment, r.actor, r.command, r.exit_code, r.duration_ms, r.summary, r.warnings,
		       r.repo_revision, r.repo_branch, r.repo_dirty, r.created_at,
		       COUNT(f.id) FILTER (WHERE f.status = 'pass'),
		       COUNT(f.id) FILTER (WHERE f.status = 'drift'),
		       COUNT(f.id) FILTER (WHERE f.status = 'violation')
		FROM audit_runs r
		JOIN latest l ON l.id = r.id
		LEFT JOIN policy_findings f ON f.run_id = r.id
		GROUP BY r.id
		ORDER BY r.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditRun{}
	for rows.Next() {
		var r AuditRun
		if err := rows.Scan(&r.ID, &r.Source, &r.Environment, &r.Actor, &r.Command, &r.ExitCode, &r.DurationMs, &r.Summary, &r.Warnings,
			&r.RepoRevision, &r.RepoBranch, &r.RepoDirty, &r.CreatedAt,
			&r.Counts.Passing, &r.Counts.Drifted, &r.Counts.Violations); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetComplianceCounts totals the findings of the latest runs.
func (s *Store) GetComplianceCounts(ctx context.Context) (ComplianceCounts, error) {
	var c ComplianceCounts
	err := s.pool.QueryRow(ctx, `
		WITH `+latestRunsCTE+`
		SELECT COUNT(*) FILTER (WHERE f.status = 'pass'),
		       COUNT(*) FILTER (WHERE f.status = 'drift'),
		       COUNT(*) FILTER (WHERE f.status = 'violation')
		FROM policy_findings f JOIN latest l ON l.id = f.run_id`,
	).Scan(&c.Passing, &c.Drifted, &c.Violations)
	return c, err
}

// ListCurrentFindings returns every finding of the latest runs, worst first.
func (s *Store) ListCurrentFindings(ctx context.Context) ([]PolicyFinding, error) {
	rows, err := s.pool.Query(ctx, `
		WITH `+latestRunsCTE+`
		SELECT f.id, f.run_id, f.rule_id, f.environment, f.resource_kind, f.resource_name, f.status,
		       f.missing_keys, f.details, f.source, f.observed_at
		FROM policy_findings f JOIN latest l ON l.id = f.run_id
		ORDER BY CASE f.status WHEN 'violation' THEN 0 WHEN 'drift' THEN 1 ELSE 2 END,
		         f.resource_name, f.rule_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PolicyFinding{}
	for rows.Next() {
		var f PolicyFinding
		var rawDetails []byte
		if err := rows.Scan(&f.ID, &f.RunID, &f.RuleID, &f.Environment, &f.ResourceKind, &f.ResourceName, &f.Status,
			&f.MissingKeys, &rawDetails, &f.Source, &f.ObservedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(rawDetails, &f.Details)
		out = append(out, f)
	}
	return out, rows.Err()
}

// ListLatestFleetSnapshots returns the newest alignment snapshot per cluster.
func (s *Store) ListLatestFleetSnapshots(ctx context.Context) ([]FleetSnapshot, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (cluster_name)
			id, cluster_name, environment, desired_revision, observed_revision, k8s_version, alignment_state, summary, recorded_at
		FROM fleet_snapshots
		ORDER BY cluster_name, recorded_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]FleetSnapshot, 0)
	for rows.Next() {
		var fs FleetSnapshot
		var rawSum []byte
		if err := rows.Scan(&fs.ID, &fs.ClusterName, &fs.Environment, &fs.DesiredRevision, &fs.ObservedRevision, &fs.K8sVersion, &fs.AlignmentState, &rawSum, &fs.RecordedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(rawSum, &fs.Summary)
		out = append(out, fs)
	}
	return out, rows.Err()
}

// PruneAuditHistory deletes runs (with their findings) and fleet snapshots
// older than retention, always keeping the latest run per (source,
// environment) and the latest snapshot per cluster. audit_logs is never pruned.
func (s *Store) PruneAuditHistory(ctx context.Context, retention time.Duration) (runs, snapshots int64, err error) {
	tag, err := s.pool.Exec(ctx, `
		WITH `+latestRunsCTE+`
		DELETE FROM audit_runs
		WHERE created_at < NOW() - make_interval(secs => $1)
		  AND id NOT IN (SELECT id FROM latest)`, retention.Seconds())
	if err != nil {
		return 0, 0, err
	}
	runs = tag.RowsAffected()
	tag, err = s.pool.Exec(ctx, `
		DELETE FROM fleet_snapshots f
		WHERE recorded_at < NOW() - make_interval(secs => $1)
		  AND recorded_at < (SELECT MAX(recorded_at) FROM fleet_snapshots g WHERE g.cluster_name = f.cluster_name)`,
		retention.Seconds())
	if err != nil {
		return runs, 0, err
	}
	return runs, tag.RowsAffected(), nil
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}
