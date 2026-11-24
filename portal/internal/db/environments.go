package db

import (
	"context"
	"encoding/json"
	"fmt"
)

// EnvironmentUsage counts the rows that refer to an environment slug.
type EnvironmentUsage struct {
	PolicyRules    int `json:"policyRules"`
	Findings       int `json:"findings"`
	FleetSnapshots int `json:"fleetSnapshots"`
	AuditRuns      int `json:"auditRuns"`
}

func (u EnvironmentUsage) Total() int {
	return u.PolicyRules + u.Findings + u.FleetSnapshots + u.AuditRuns
}

// environmentTables are the tables whose environment column holds a slug.
var environmentTables = []string{"policy_rules", "policy_findings", "fleet_snapshots", "audit_runs"}

// EnvironmentUsage returns how many rows refer to slug.
func (s *Store) EnvironmentUsage(ctx context.Context, slug string) (EnvironmentUsage, error) {
	var u EnvironmentUsage
	err := s.pool.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM policy_rules WHERE environment = $1),
			(SELECT COUNT(*) FROM policy_findings WHERE environment = $1),
			(SELECT COUNT(*) FROM fleet_snapshots WHERE environment = $1),
			(SELECT COUNT(*) FROM audit_runs WHERE environment = $1)`, slug,
	).Scan(&u.PolicyRules, &u.Findings, &u.FleetSnapshots, &u.AuditRuns)
	return u, err
}

// SaveSettingReassigning stores a portal setting and, in the same transaction,
// moves every row referring to each environment slug in reassign (old → new).
func (s *Store) SaveSettingReassigning(ctx context.Context, key string, value any, actor string, reassign map[string]string) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
	for from, to := range reassign {
		for _, table := range environmentTables {
			// table comes from the fixed list above, never from input.
			if _, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE %s SET environment = $2 WHERE environment = $1`, table), from, to); err != nil {
				return fmt.Errorf("reassign %s in %s: %w", from, table, err)
			}
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO portal_settings (key, value, updated_by) VALUES ($1, $2::jsonb, $3)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		key, string(raw), actor); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
