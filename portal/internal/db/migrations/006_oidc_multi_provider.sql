-- Multiple OIDC providers: remember which provider a sign-in was started with,
-- so a callback for one provider cannot complete a flow started with another.
ALTER TABLE oidc_login_states ADD COLUMN IF NOT EXISTS provider_id TEXT NOT NULL DEFAULT '';
