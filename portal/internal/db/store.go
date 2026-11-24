package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type Store struct {
	pool *pgxpool.Pool
}

type User struct {
	ID           string
	Email        string
	PasswordHash string
	Role         string
	TOTPSecret   string // empty for SSO-only users
	TOTPEnabled  bool
	// AuthenticatedAt is when the current session was created (zero outside a session).
	AuthenticatedAt time.Time
	// TokenID is set when the request authenticated with a personal access
	// token instead of a browser session.
	TokenID string
}

type AuditEntry struct {
	ID          string         `json:"id"`
	ActorEmail  string         `json:"actorEmail"`
	Action      string         `json:"action"`
	Target      string         `json:"target"`
	Environment string         `json:"environment"`
	Metadata    map[string]any `json:"metadata"`
	CreatedAt   time.Time      `json:"createdAt"`
}

func NewStore(ctx context.Context, databaseURL string) (*Store, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("create pgx pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	s := &Store{pool: pool}
	if err := s.migrate(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}
	return s, nil
}

func (s *Store) Close() {
	s.pool.Close()
}

func (s *Store) migrate(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			filename TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`)
	if err != nil {
		return err
	}

	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE filename = $1)`, name).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}

		sqlBytes, err := fs.ReadFile(migrationsFS, "migrations/"+name)
		if err != nil {
			return err
		}

		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sqlBytes)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("apply %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (filename) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) EnsureBootstrapAdmin(ctx context.Context, email, plainPassword, totpSecret string) error {
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE lower(email) = lower($1))`, email).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(plainPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var userID string
	err = tx.QueryRow(ctx, `
		INSERT INTO users (email, password_hash, role, totp_secret, totp_enabled)
		VALUES ($1, $2, 'admin', $3, TRUE)
		RETURNING id
	`, email, string(hash), totpSecret).Scan(&userID)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO auth_identities (user_id, provider, subject)
		VALUES ($1, 'local', $2)
	`, userID, email)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// dummyPasswordHash is compared against when no user matches, to equalise timing.
var dummyPasswordHash, _ = bcrypt.GenerateFromPassword([]byte("kintsugi-timing-equaliser"), bcrypt.DefaultCost)

// AuthenticatePassword returns the user if the password matches an enabled
// account that has a local password; otherwise nil.
func (s *Store) AuthenticatePassword(ctx context.Context, email, plainPassword string) (*User, error) {
	var u User
	var disabled bool
	err := s.pool.QueryRow(ctx, `
		SELECT id, email, COALESCE(password_hash, ''), role, COALESCE(totp_secret, ''), totp_enabled,
		       disabled_at IS NOT NULL
		FROM users
		WHERE lower(email) = lower($1)
	`, email).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Role, &u.TOTPSecret, &u.TOTPEnabled, &disabled)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (disabled || u.PasswordHash == "")) {
		// Spend the same bcrypt time as a real check so response timing doesn't
		// reveal whether the email exists, is disabled, or is SSO-only.
		_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(plainPassword))
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(plainPassword)); err != nil {
		return nil, nil
	}
	return &u, nil
}

func (s *Store) CreateSession(ctx context.Context, userID, rawToken string, ttl time.Duration) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO sessions (token_hash, user_id, two_fa_verified, expires_at)
		VALUES ($1, $2, TRUE, $3)
	`, auth.HashToken(rawToken), userID, time.Now().Add(ttl))
	return err
}

// GetSessionUser returns the user for a live session and marks the session as
// active. Sessions past their absolute expiry, or idle for longer than
// idleTimeout, are treated as absent.
func (s *Store) GetSessionUser(ctx context.Context, rawToken string, idleTimeout time.Duration) (*User, error) {
	var u User
	err := s.pool.QueryRow(ctx, `
		UPDATE sessions s
		SET last_seen_at = NOW()
		FROM users u
		WHERE u.id = s.user_id
		  AND s.token_hash = $1
		  AND s.two_fa_verified = TRUE
		  AND s.expires_at > NOW()
		  AND s.last_seen_at > NOW() - make_interval(secs => $2)
		  AND u.disabled_at IS NULL
		RETURNING u.id, u.email, u.role, COALESCE(u.totp_secret, ''), u.totp_enabled, s.created_at
	`, auth.HashToken(rawToken), idleTimeout.Seconds()).Scan(&u.ID, &u.Email, &u.Role, &u.TOTPSecret, &u.TOTPEnabled, &u.AuthenticatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// MarkLogin records a successful sign-in.
func (s *Store) MarkLogin(ctx context.Context, userID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET last_login_at = NOW() WHERE id = $1`, userID)
	return err
}

func (s *Store) DeleteSession(ctx context.Context, rawToken string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, auth.HashToken(rawToken))
	return err
}

// DeleteStaleSessions removes sessions that are expired or idle, returning how many were removed.
func (s *Store) DeleteStaleSessions(ctx context.Context, idleTimeout time.Duration) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM sessions
		WHERE expires_at <= NOW() OR last_seen_at <= NOW() - make_interval(secs => $1)
	`, idleTimeout.Seconds())
	return tag.RowsAffected(), err
}

func (s *Store) RecordAudit(ctx context.Context, actorEmail, action, target, env string, metadata map[string]any) error {
	if metadata == nil {
		metadata = map[string]any{}
	}
	metaJSON, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO audit_logs (actor_email, action, target, environment, metadata)
		VALUES ($1, $2, $3, $4, $5::jsonb)
	`, actorEmail, action, target, env, string(metaJSON))
	return err
}

// AuditLogQuery selects a page of the audit log, newest first.
type AuditLogQuery struct {
	Limit int
	// Environment filters to entries for that environment or "all"; empty means every entry.
	Environment string
	// Before continues after the last entry of the previous page (keyset pagination).
	Before *AuditCursor
}

// AuditCursor identifies a position in the audit log.
type AuditCursor struct {
	CreatedAt time.Time
	ID        string
}

// ListAuditLog returns up to q.Limit entries and, if more exist, the cursor for the next page.
func (s *Store) ListAuditLog(ctx context.Context, q AuditLogQuery) ([]AuditEntry, *AuditCursor, error) {
	var beforeTime *time.Time
	var beforeID *string
	if q.Before != nil {
		beforeTime, beforeID = &q.Before.CreatedAt, &q.Before.ID
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, actor_email, action, target, environment, metadata, created_at
		FROM audit_logs
		WHERE ($1 = '' OR environment = $1 OR environment = 'all')
		  AND ($2::timestamptz IS NULL OR (created_at, id) < ($2, $3::uuid))
		ORDER BY created_at DESC, id DESC
		LIMIT $4
	`, q.Environment, beforeTime, beforeID, q.Limit+1)
	if isInvalidUUID(err) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	entries := make([]AuditEntry, 0, q.Limit)
	for rows.Next() {
		var e AuditEntry
		var rawMeta []byte
		if err := rows.Scan(&e.ID, &e.ActorEmail, &e.Action, &e.Target, &e.Environment, &rawMeta, &e.CreatedAt); err != nil {
			return nil, nil, err
		}
		_ = json.Unmarshal(rawMeta, &e.Metadata)
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if len(entries) <= q.Limit {
		return entries, nil, nil
	}
	entries = entries[:q.Limit]
	last := entries[len(entries)-1]
	return entries, &AuditCursor{CreatedAt: last.CreatedAt, ID: last.ID}, nil
}
