package db

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---- Preferences and settings ----------------------------------------------------

// DashboardCards returns the user's chosen summary cards, or nil for the default layout.
func (s *Store) DashboardCards(ctx context.Context, userID string) ([]string, error) {
	var cards []string
	err := s.pool.QueryRow(ctx, `SELECT dashboard_cards FROM user_preferences WHERE user_id = $1`, userID).Scan(&cards)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return cards, err
}

// SetDashboardCards saves the user's card layout; nil resets it to the default.
func (s *Store) SetDashboardCards(ctx context.Context, userID string, cards []string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO user_preferences (user_id, dashboard_cards) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET dashboard_cards = EXCLUDED.dashboard_cards, updated_at = NOW()`,
		userID, cards)
	return err
}

// DashboardView returns how the user's summary is drawn, or "" for the default.
func (s *Store) DashboardView(ctx context.Context, userID string) (string, error) {
	var view *string
	err := s.pool.QueryRow(ctx, `SELECT dashboard_view FROM user_preferences WHERE user_id = $1`, userID).Scan(&view)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && view == nil) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return *view, nil
}

// SetDashboardView saves how the user's summary is drawn; "" resets it to the default.
func (s *Store) SetDashboardView(ctx context.Context, userID, view string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO user_preferences (user_id, dashboard_view) VALUES ($1, NULLIF($2, ''))
		ON CONFLICT (user_id) DO UPDATE SET dashboard_view = EXCLUDED.dashboard_view, updated_at = NOW()`,
		userID, view)
	return err
}

// Setting loads a portal setting into dst; found is false when it was never set.
func (s *Store) Setting(ctx context.Context, key string, dst any) (found bool, err error) {
	var raw []byte
	err = s.pool.QueryRow(ctx, `SELECT value FROM portal_settings WHERE key = $1`, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(raw, dst)
}

// DeleteSetting removes a portal setting (back to its default).
func (s *Store) DeleteSetting(ctx context.Context, key string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM portal_settings WHERE key = $1`, key)
	return err
}

// SetSetting stores a portal setting.
func (s *Store) SetSetting(ctx context.Context, key string, value any, actor string) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO portal_settings (key, value, updated_by) VALUES ($1, $2::jsonb, $3)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		key, string(raw), actor)
	return err
}

// ---- Counts for summary cards -------------------------------------------------------

// PortalCounts are cheap aggregate counts shown on the overview.
type PortalCounts struct {
	AuditEvents24h     int
	SignIns24h         int
	ActiveUsers        int
	DisabledUsers      int
	PendingInvites     int
	PublishedTemplates int
	InReview           int // blocks + templates waiting for review
	LastRun            *AuditRunSummary
}

type AuditRunSummary struct {
	Source    string
	ExitCode  int
	Warnings  int
	CreatedAt time.Time
}

func (s *Store) PortalCounts(ctx context.Context) (PortalCounts, error) {
	var c PortalCounts
	err := s.pool.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM audit_logs WHERE created_at > NOW() - INTERVAL '24 hours'),
			(SELECT COUNT(*) FROM audit_logs WHERE action = 'auth.login' AND created_at > NOW() - INTERVAL '24 hours'),
			(SELECT COUNT(*) FROM users WHERE disabled_at IS NULL),
			(SELECT COUNT(*) FROM users WHERE disabled_at IS NOT NULL),
			(SELECT COUNT(*) FROM user_invites WHERE used_at IS NULL AND expires_at > NOW()),
			(SELECT COUNT(DISTINCT slug) FROM templates WHERE status = 'published'),
			(SELECT COUNT(*) FROM templates WHERE status = 'in_review') + (SELECT COUNT(*) FROM template_blocks WHERE status = 'in_review')`,
	).Scan(&c.AuditEvents24h, &c.SignIns24h, &c.ActiveUsers, &c.DisabledUsers, &c.PendingInvites, &c.PublishedTemplates, &c.InReview)
	if err != nil {
		return c, err
	}
	var run AuditRunSummary
	err = s.pool.QueryRow(ctx, `
		SELECT source, exit_code, cardinality(warnings), created_at FROM audit_runs ORDER BY created_at DESC LIMIT 1`,
	).Scan(&run.Source, &run.ExitCode, &run.Warnings, &run.CreatedAt)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return c, err
	default:
		c.LastRun = &run
	}
	return c, nil
}

// ContainerView returns the user's Platform Containers view, or "" for the default.
func (s *Store) ContainerView(ctx context.Context, userID string) (string, error) {
	var view *string
	err := s.pool.QueryRow(ctx, `SELECT container_view FROM user_preferences WHERE user_id = $1`, userID).Scan(&view)
	if errors.Is(err, pgx.ErrNoRows) || view == nil {
		return "", nil
	}
	return *view, err
}

// SetContainerView saves the user's Platform Containers view.
func (s *Store) SetContainerView(ctx context.Context, userID, view string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO user_preferences (user_id, container_view) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET container_view = EXCLUDED.container_view, updated_at = NOW()`,
		userID, view)
	return err
}
