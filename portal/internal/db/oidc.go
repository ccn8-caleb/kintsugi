package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
)

// OIDCLoginState is the server-side half of an in-flight OIDC sign-in.
type OIDCLoginState struct {
	ProviderID      string // config ID of the provider the flow was started with
	Nonce           string
	CodeVerifier    string
	InviteTokenHash string // empty unless the sign-in accepts an invitation
}

// SaveOIDCLoginState stores state for a sign-in started with the raw state value.
func (s *Store) SaveOIDCLoginState(ctx context.Context, rawState string, st OIDCLoginState, ttl time.Duration) error {
	var invite *string
	if st.InviteTokenHash != "" {
		invite = &st.InviteTokenHash
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO oidc_login_states (state_hash, provider_id, nonce, code_verifier, invite_token_hash, expires_at)
		VALUES ($1, $2, $3, $4, $5, NOW() + make_interval(secs => $6))`,
		auth.HashToken(rawState), st.ProviderID, st.Nonce, st.CodeVerifier, invite, ttl.Seconds())
	return err
}

// ConsumeOIDCLoginState deletes and returns the state for rawState. Each state
// can be used once; unknown or expired states return ErrNotFound.
func (s *Store) ConsumeOIDCLoginState(ctx context.Context, rawState string) (OIDCLoginState, error) {
	var st OIDCLoginState
	var live bool
	err := s.pool.QueryRow(ctx, `
		DELETE FROM oidc_login_states
		WHERE state_hash = $1
		RETURNING provider_id, nonce, code_verifier, COALESCE(invite_token_hash, ''), expires_at > NOW()`,
		auth.HashToken(rawState)).Scan(&st.ProviderID, &st.Nonce, &st.CodeVerifier, &st.InviteTokenHash, &live)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !live) {
		return OIDCLoginState{}, ErrNotFound
	}
	if err != nil {
		return OIDCLoginState{}, err
	}
	return st, nil
}

// DeleteExpiredOIDCLoginStates removes abandoned sign-in attempts.
func (s *Store) DeleteExpiredOIDCLoginStates(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM oidc_login_states WHERE expires_at <= NOW()`)
	return err
}

// GetOpenInviteByHash returns a usable invitation by token hash, or ErrInviteInvalid.
func (s *Store) GetOpenInviteByHash(ctx context.Context, tokenHash string) (Invite, error) {
	inv, err := scanInvite(s.pool.QueryRow(ctx, `
		SELECT `+inviteColumns+` FROM user_invites
		WHERE token_hash = $1 AND used_at IS NULL AND expires_at > NOW()`, tokenHash))
	if errors.Is(err, pgx.ErrNoRows) {
		return Invite{}, ErrInviteInvalid
	}
	return inv, err
}
