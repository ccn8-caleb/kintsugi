-- User administration: disable accounts, SSO-only users, invitation-based enrollment.

-- SSO-only users and users who have not finished enrollment have no TOTP secret.
ALTER TABLE users ALTER COLUMN totp_secret DROP NOT NULL;

-- Disabled users cannot sign in; rows are kept so the audit trail stays meaningful.
ALTER TABLE users ADD COLUMN IF NOT EXISTS disabled_at TIMESTAMPTZ;
ALTER TABLE users ADD COLUMN IF NOT EXISTS last_login_at TIMESTAMPTZ;

-- Emails are compared case-insensitively.
CREATE UNIQUE INDEX IF NOT EXISTS users_email_lower_key ON users (lower(email));

-- One-time links for enrolling a new user ('enroll') or replacing an existing
-- user's credentials ('reset'). Only a SHA-256 hash of the token is stored.
CREATE TABLE IF NOT EXISTS user_invites (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash TEXT NOT NULL UNIQUE,
    purpose TEXT NOT NULL CHECK (purpose IN ('enroll', 'reset')),
    email TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('viewer', 'operator', 'admin')),
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    -- Generated when the link is first opened, so the QR code stays stable across reloads.
    pending_totp_secret TEXT,
    created_by TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((purpose = 'reset') = (user_id IS NOT NULL))
);

CREATE INDEX IF NOT EXISTS idx_user_invites_email ON user_invites (lower(email));
