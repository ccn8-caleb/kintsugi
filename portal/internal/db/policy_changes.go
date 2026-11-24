package db

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Policy change statuses.
const (
	ChangeDraft     = "draft"
	ChangeInReview  = "in_review"
	ChangeApproved  = "approved"
	ChangeLanded    = "landed"
	ChangeWithdrawn = "withdrawn"
)

// OpenChangeStatuses are the statuses of a change still in progress.
var OpenChangeStatuses = []string{ChangeDraft, ChangeInReview, ChangeApproved}

// ErrOpenChangeExists: a rule already has a change in progress.
var ErrOpenChangeExists = errors.New("this rule already has a change in progress")

// PolicyChange is a proposed change to one repository rule.
type PolicyChange struct {
	ID           string          `json:"id"`
	RuleID       string          `json:"ruleId"`
	Action       string          `json:"action"`               // upsert | delete
	Definition   json.RawMessage `json:"definition,omitempty"` // audit.Rule JSON (upsert)
	BaseRevision string          `json:"baseRevision"`
	Status       string          `json:"status"`
	ReviewNote   *string         `json:"reviewNote,omitempty"`
	CreatedBy    string          `json:"createdBy"`
	ReviewedBy   *string         `json:"reviewedBy,omitempty"`
	ApprovedAt   *time.Time      `json:"approvedAt,omitempty"`
	LandedAt     *time.Time      `json:"landedAt,omitempty"`
	CreatedAt    time.Time       `json:"createdAt"`
	UpdatedAt    time.Time       `json:"updatedAt"`
}

const policyChangeColumns = `id, rule_id, action, definition, base_revision, status, review_note,
	created_by, reviewed_by, approved_at, landed_at, created_at, updated_at`

func scanPolicyChange(row pgx.Row) (PolicyChange, error) {
	var c PolicyChange
	var def []byte
	err := row.Scan(&c.ID, &c.RuleID, &c.Action, &def, &c.BaseRevision, &c.Status, &c.ReviewNote,
		&c.CreatedBy, &c.ReviewedBy, &c.ApprovedAt, &c.LandedAt, &c.CreatedAt, &c.UpdatedAt)
	if len(def) > 0 {
		c.Definition = def
	}
	return c, err
}

// CreatePolicyChange stores a new draft.
func (s *Store) CreatePolicyChange(ctx context.Context, ruleID, action string, definition []byte, baseRevision, actor string) (PolicyChange, error) {
	c, err := scanPolicyChange(s.pool.QueryRow(ctx, `
		INSERT INTO policy_rule_changes (rule_id, action, definition, base_revision, created_by)
		VALUES ($1, $2, $3, $4, $5) RETURNING `+policyChangeColumns,
		ruleID, action, nullJSON(definition), baseRevision, actor))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return c, ErrOpenChangeExists
	}
	return c, err
}

func nullJSON(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

// PolicyChange loads one change (pgx.ErrNoRows if missing).
func (s *Store) PolicyChange(ctx context.Context, id string) (PolicyChange, error) {
	return scanPolicyChange(s.pool.QueryRow(ctx, `SELECT `+policyChangeColumns+` FROM policy_rule_changes WHERE id = $1`, id))
}

// ListPolicyChanges returns open changes, plus closed ones from the last 30 days, newest first.
func (s *Store) ListPolicyChanges(ctx context.Context) ([]PolicyChange, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+policyChangeColumns+` FROM policy_rule_changes
		WHERE status = ANY($1) OR updated_at > NOW() - INTERVAL '30 days'
		ORDER BY updated_at DESC`, OpenChangeStatuses)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PolicyChange{}
	for rows.Next() {
		c, err := scanPolicyChange(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// UpdatePolicyChangeDraft replaces a draft's definition and base revision.
func (s *Store) UpdatePolicyChangeDraft(ctx context.Context, id string, definition []byte, baseRevision string) (PolicyChange, error) {
	return scanPolicyChange(s.pool.QueryRow(ctx, `
		UPDATE policy_rule_changes SET definition = $2, base_revision = $3, updated_at = NOW()
		WHERE id = $1 AND status = 'draft' RETURNING `+policyChangeColumns,
		id, nullJSON(definition), baseRevision))
}

// TransitionPolicyChange moves a change from one of from to to; pgx.ErrNoRows
// if it is missing or not in an allowed status. A review (approve, request
// changes) records the reviewer and note.
func (s *Store) TransitionPolicyChange(ctx context.Context, id string, from []string, to, actor, note string, review bool) (PolicyChange, error) {
	return scanPolicyChange(s.pool.QueryRow(ctx, `
		UPDATE policy_rule_changes SET
			status = $3,
			reviewed_by = CASE WHEN $6 THEN $4 ELSE reviewed_by END,
			review_note = CASE WHEN $6 THEN NULLIF($5, '') ELSE review_note END,
			approved_at = CASE WHEN $3 = 'approved' THEN NOW() ELSE approved_at END,
			landed_at = CASE WHEN $3 = 'landed' THEN NOW() ELSE landed_at END,
			updated_at = NOW()
		WHERE id = $1 AND status = ANY($2) RETURNING `+policyChangeColumns,
		id, from, to, actor, note, review))
}
