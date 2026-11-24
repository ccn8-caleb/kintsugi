package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
)

// APITokenPrefix starts every personal access token, so they are easy to spot
// (for example by secret scanners) and to tell apart from other tokens.
const APITokenPrefix = "kpat_"

// MaxAPITokensPerUser limits active (unrevoked, unexpired) tokens per user.
const MaxAPITokensPerUser = 20

var ErrTooManyTokens = errors.New("you already have the maximum number of active tokens; revoke one first")

// APIToken is a personal access token as listed (never the secret itself).
type APIToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
}

const apiTokenColumns = `id, name, prefix, created_at, expires_at, last_used_at, revoked_at`

func scanAPIToken(row pgx.Row) (APIToken, error) {
	var t APIToken
	err := row.Scan(&t.ID, &t.Name, &t.Prefix, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &t.RevokedAt)
	return t, err
}

// CreateAPIToken stores a new token and returns it with the raw secret (shown once).
func (s *Store) CreateAPIToken(ctx context.Context, userID, name string, expiresAt time.Time) (APIToken, string, error) {
	var active int
	if err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM api_tokens WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > NOW()`, userID,
	).Scan(&active); err != nil {
		return APIToken{}, "", err
	}
	if active >= MaxAPITokensPerUser {
		return APIToken{}, "", ErrTooManyTokens
	}
	raw := APITokenPrefix + auth.RandomToken()
	t, err := scanAPIToken(s.pool.QueryRow(ctx, `
		INSERT INTO api_tokens (user_id, name, token_hash, prefix, expires_at)
		VALUES ($1, $2, $3, $4, $5) RETURNING `+apiTokenColumns,
		userID, name, auth.HashToken(raw), raw[:len(APITokenPrefix)+6], expiresAt))
	return t, raw, err
}

// ListAPITokens returns a user's tokens, newest first (revoked and expired ones
// from the last 30 days included, so the list explains what stopped working).
func (s *Store) ListAPITokens(ctx context.Context, userID string) ([]APIToken, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+apiTokenColumns+` FROM api_tokens
		WHERE user_id = $1 AND COALESCE(revoked_at, expires_at) > NOW() - INTERVAL '30 days'
		ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []APIToken{}
	for rows.Next() {
		t, err := scanAPIToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeAPIToken revokes one of the user's tokens (ErrNotFound if not theirs or already revoked).
func (s *Store) RevokeAPIToken(ctx context.Context, userID, id string) (APIToken, error) {
	t, err := scanAPIToken(s.pool.QueryRow(ctx, `
		UPDATE api_tokens SET revoked_at = NOW()
		WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL RETURNING `+apiTokenColumns, id, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

// GetTokenUser returns the user a live token belongs to (nil if the token is
// unknown, revoked or expired, or its user is disabled) and notes its use.
func (s *Store) GetTokenUser(ctx context.Context, rawToken string) (*User, error) {
	var u User
	err := s.pool.QueryRow(ctx, `
		UPDATE api_tokens t
		SET last_used_at = NOW()
		FROM users u
		WHERE u.id = t.user_id
		  AND t.token_hash = $1
		  AND t.revoked_at IS NULL
		  AND t.expires_at > NOW()
		  AND u.disabled_at IS NULL
		RETURNING u.id, u.email, u.role, COALESCE(u.totp_secret, ''), u.totp_enabled, t.id`,
		auth.HashToken(rawToken)).Scan(&u.ID, &u.Email, &u.Role, &u.TOTPSecret, &u.TOTPEnabled, &u.TokenID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}
