package db

import (
	"context"
	"encoding/json"
	"time"
)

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

// RecordPolicyFindings inserts a batch of tag/label/alignment findings from a CLI or CI audit run.
func (s *Store) RecordPolicyFindings(ctx context.Context, source string, findings []PolicyFindingInput) error {
	if len(findings) == 0 {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for _, f := range findings {
		if f.MissingKeys == nil {
			f.MissingKeys = []string{}
		}
		if f.Details == nil {
			f.Details = map[string]any{}
		}
		detailsJSON, err := json.Marshal(f.Details)
		if err != nil {
			return err
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO policy_findings (rule_id, environment, resource_kind, resource_name, status, missing_keys, details, source)
			VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)
		`, f.RuleID, f.Environment, f.ResourceKind, f.ResourceName, f.Status, f.MissingKeys, string(detailsJSON), source)
		if err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

// RecordFleetSnapshot records a cluster's desired vs. observed revision and alignment state.
func (s *Store) RecordFleetSnapshot(ctx context.Context, snap FleetSnapshotInput) error {
	if snap.Summary == nil {
		snap.Summary = map[string]any{}
	}
	sumJSON, err := json.Marshal(snap.Summary)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO fleet_snapshots (cluster_name, environment, desired_revision, observed_revision, k8s_version, alignment_state, summary)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb)
	`, snap.ClusterName, snap.Environment, snap.DesiredRevision, snap.ObservedRevision, snap.K8sVersion, snap.AlignmentState, string(sumJSON))
	return err
}

// GetComplianceCounts aggregates the latest status per (rule_id, resource_kind, resource_name).
func (s *Store) GetComplianceCounts(ctx context.Context) (ComplianceCounts, error) {
	var counts ComplianceCounts
	err := s.pool.QueryRow(ctx, `
		WITH latest AS (
			SELECT DISTINCT ON (rule_id, resource_kind, resource_name) status
			FROM policy_findings
			ORDER BY rule_id, resource_kind, resource_name, observed_at DESC
		)
		SELECT
			COUNT(*) FILTER (WHERE status = 'pass'),
			COUNT(*) FILTER (WHERE status = 'drift'),
			COUNT(*) FILTER (WHERE status = 'violation')
		FROM latest
	`).Scan(&counts.Passing, &counts.Drifted, &counts.Violations)
	return counts, err
}

// ListLatestFindings returns the most recent unique resource evaluations.
func (s *Store) ListLatestFindings(ctx context.Context, limit int) ([]PolicyFinding, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (rule_id, resource_kind, resource_name)
			id, rule_id, environment, resource_kind, resource_name, status, missing_keys, details, source, observed_at
		FROM policy_findings
		ORDER BY rule_id, resource_kind, resource_name, observed_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PolicyFinding, 0, limit)
	for rows.Next() {
		var f PolicyFinding
		var rawDetails []byte
		if err := rows.Scan(&f.ID, &f.RuleID, &f.Environment, &f.ResourceKind, &f.ResourceName, &f.Status, &f.MissingKeys, &rawDetails, &f.Source, &f.ObservedAt); err != nil {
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
