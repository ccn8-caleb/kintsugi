-- Short-lived state for in-flight OIDC sign-ins (authorization code flow with PKCE).
-- Keyed by a hash of the `state` parameter; rows are deleted when used or expired.
CREATE TABLE IF NOT EXISTS oidc_login_states (
    state_hash TEXT PRIMARY KEY,
    nonce TEXT NOT NULL,
    code_verifier TEXT NOT NULL,
    -- Set when the sign-in accepts an invitation: hash of the invite token.
    invite_token_hash TEXT,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_oidc_login_states_expires_at ON oidc_login_states (expires_at);
